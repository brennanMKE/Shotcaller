import {Call, Events} from "/wails/runtime.js";
import {encodeWAV, fromBase64, toBase64} from "./audio.mjs";
import {setUpApprovals} from "./approvals.js";
import {checkComputer} from "./check.js";
import {Conversation} from "./conversation.mjs";
import {setUpHistory} from "./history.js";
import {render} from "./markdown.mjs";
import {chime, openMicrophone, play} from "./microphone.js";
import {setUpRunners} from "./runners.js";
import {setUpSettings} from "./settings.js";
import {phrase} from "./phrases.mjs";
import {Speaker} from "./speaker.mjs";
import {Listener} from "./talk.mjs";
import {$, button, describe, element, report, show} from "./ui.js";
import {setUpWaiting} from "./waiting.js";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const mode = () => $("mode").value; // speakers, headset or hold
const longWork = 30_000; // milliseconds; worth a notification

let agents = {runners: [], problem: "", settings: ""};
let checking = false;
let pageState = ""; // what the tray shows
let problem = ""; // shown until the next request

const speaker = new Speaker({
  synth: async (text, language) => fromBase64(await call("Speak", text, language)),
  play,
  onChange: () => draw(),
  onError: (error) => fail(`Could not speak: ${describe(error)}`),
});
const talk = new Conversation({
  speaker,
  ask: ({id, to, text}) => call("Ask", id, to.runner, to.agent, text),
  interrupt: (id) => call("Interrupt", id),
  agents: everyAgent,
  selected: chosen,
  select: selectAgent,
  chime: () => chime().catch(() => {}),
  onChange: () => draw(),
  onEnd: (run, took) => {
    if (took > longWork && settings.current?.notify) call("Notify", run.to.agent, run.state === "done").catch(() => {});
  },
});

const settings = setUpSettings({
  call,
  busy: () => talk.active.some((r) => r.to.runner === "local"),
  onChange: (now) => {
    talk.options.progress = now.progress;
    if (talk.microphone !== "off" && listeningAs !== listeningWith()) stopListening();
    drawGuide();
    draw();
  },
  onAgents: () => drawGuide(),
  onHistoryDeleted: () => { for (const a of everyAgent()) talk.show(a); },
});
const past = setUpHistory({
  call,
  open: (c) => {
    restore(c);
    go("talk");
  },
  onDeleted: (c) => talk.show(agentOf(c)),
});

// History names the runner. The page uses its id, because a name can be reused.
const agentOf = (c) => ({runner: agents.runners.find((r) => r.name === c.runner)?.id ?? c.runner, agent: c.agent});
const runnerName = (id) => agents.runners.find((r) => r.id === id)?.name ?? id;

function restore(c) {
  selectAgent(agentOf(c));
  talk.show(agentOf(c), c.items);
}

const runners = setUpRunners({call});
const drawWaiting = setUpWaiting({call, stop: (id) => call("Interrupt", id)});
const drawApprovals = setUpApprovals({call});

async function showApprovals() {
  const fresh = await drawApprovals();
  if (!fresh.length) return;
  speaker.say({text: phrase($("language").value || "en", "permission"), kind: "notice", fixed: true});
  if (settings.current?.notify) call("NotifyApproval", fresh[0].agent).catch(() => {});
}

let announced = null; // answers that were waiting and have been mentioned

async function showWaiting() {
  const items = await drawWaiting(talk.active.map((r) => r.id));
  const ready = items.filter((w) => w.state === "answered").map((w) => w.id);
  if (announced && ready.some((id) => !announced.includes(id))) {
    speaker.say({text: phrase($("language").value || "en", "ready"), kind: "notice", fixed: true});
  }
  announced = ready;
}

function selectAgent(agent) {
  if (!everyAgent().some((a) => optionValue(a) === optionValue(agent))) return;
  $("agent").value = optionValue(agent);
  localStorage.setItem("agent", $("agent").value);
}

// Opens a view, and a section of it.
function go(view, section) {
  show(view);
  if (view === "history") past.load();
  if (view === "settings") runners.load();
  if (section) {
    $(section).scrollIntoView();
    $(section).focus({preventScroll: true});
  }
}

function fail(message) {
  problem = message;
  draw();
}

const phases = {
  "idle": "",
  "listening": "Listening. The microphone is on.",
  "hearing": "Hearing you…",
  "finishing turn": "Transcribing…",
  "working": "Working…",
  "speaking": "Speaking in a computer-generated voice…",
};

function draw() {
  const phase = talk.phase;
  const step = talk.active.at(-1)?.step;
  const wrong = problem || talk.problem;
  const holding = mode() === "hold";
  $("status").textContent = wrong || (talk.microphone === "waiting" ? "Waiting for the microphone…" :
    phase === "working" && step ? step : phases[phase]);
  $("status").toggleAttribute("data-error", Boolean(wrong));
  $("status").toggleAttribute("data-live", talk.microphone === "on");
  $("listen").textContent = holding ? (talk.microphone === "on" ? "Talk now" : talk.microphone === "waiting" ? "Wait…" : "Hold to talk") :
    talk.microphone === "on" ? "Stop listening" : "Start listening";
  $("listen").setAttribute("aria-pressed", String(talk.microphone === "on"));
  $("listen").disabled = checking || (!holding && talk.microphone === "waiting");
  $("mode").disabled = checking;
  $("fix").hidden = !wrong;
  $("done").hidden = !talk.hearing || holding;
  $("retry").hidden = !talk.unheard;
  $("discard").hidden = !talk.unheard && !talk.hearing;
  $("new").disabled = !chosen() || talk.active.some((r) => optionValue(r.to) === $("agent").value);
  $("quiet").disabled = !speaker.speaking;
  $("again").hidden = !talk.silenced;
  $("stop").disabled = !talk.active.some((r) => r.state === "working");
  $("send").disabled = checking || !chosen()?.online;
  $("check").disabled = checking || Boolean(talk.active.length) || speaker.speaking;
  drawChoice();
  drawLog();
  const state = {phase, micOn: talk.microphone === "on", speaking: speaker.speaking, working: !$("stop").disabled};
  if (pageState === (pageState = JSON.stringify(state))) return;
  call("SetState", state).catch(() => {});
}

let drawnChoice = null;
function drawChoice() {
  if (talk.choice === drawnChoice) return;
  drawnChoice = talk.choice;
  $("choice").hidden = !drawnChoice;
  $("choices").replaceChildren(...(drawnChoice?.agents ?? []).map((a) => button(`${a.agent} on ${a.runnerName}`, () => talk.choose(a))));
}

const seconds = (ms) => `${(ms / 1000).toFixed(1)} s`;

const rows = new Map(); // run → its row

function drawLog() {
  for (const [run, row] of rows) {
    if (talk.runs.includes(run)) continue;
    row.item.remove();
    rows.delete(run);
  }
  const several = everyAgent().length > 1;
  let before = null, grown = null;
  for (const run of talk.runs) {
    let row = rows.get(run);
    if (!row) {
      const part = (className) => element("div", {className});
      row = {agent: part("agent"), times: element("p", {className: "times"}), text: null,
        stop: Object.assign(button("Stop", () => talk.stopAgents(run.id)), {className: "stop"})};
      row.item = element("li", {}, element("p", {className: "you", textContent: run.text}), row.agent, row.times, row.stop);
      rows.set(run, row);
      grown = row.item;
    }
    const next = before ? before.nextSibling : $("log").firstChild;
    if (next !== row.item) $("log").insertBefore(row.item, next);
    before = row.item;
    const waits = talk.waiting(run);
    const text = run.answer ?? (run.state === "failed" ? run.error || "It failed." : run.state === "stopped" ? "Stopped." :
      run.state === "away" ? "The connection was lost. The answer will appear above when it is back." :
      run.delivery === "steered" ? "Added to the request before it." : waits ? "Waiting for the request before it." : "");
    if (row.text !== text) {
      row.text = text;
      row.agent.replaceChildren(...render(text));
      row.agent.toggleAttribute("data-error", run.state === "failed");
      grown = row.item;
    }
    row.agent.hidden = !text;
    const name = several ? [`${run.to.agent} on ${runnerName(run.to.runner)}`] : [];
    row.times.textContent = [...name, ...Object.entries(run.times).map(([k, v]) => `${k} ${seconds(v)}`)].join(" · ");
    row.times.hidden = !row.times.textContent;
    // One run is stopped with the button at the top.
    row.stop.hidden = run.state !== "working" || talk.active.length < 2;
    row.stop.textContent = waits ? "Remove" : "Stop";
    row.stop.setAttribute("aria-label", `${row.stop.textContent}: ${run.text}`);
  }
  grown?.scrollIntoView({block: "nearest"});
}

// Runner and agent names can contain anything, so options carry them as JSON.
const optionValue = ({runner, agent}) => JSON.stringify([runner, agent]);

function everyAgent() {
  return agents.runners.flatMap((r) => (r.agents ?? []).map((a) => ({runner: r.id, runnerName: r.name, agent: a.name, cli: a.cli, online: r.online})));
}

function chosen() {
  return everyAgent().find((a) => optionValue(a) === $("agent").value);
}

async function showAgents() {
  agents = await call("Agents");
  const before = $("agent").value || localStorage.getItem("agent");
  const options = everyAgent().map((a) => Object.assign(document.createElement("option"),
    {value: optionValue(a), textContent: `${a.agent} on ${a.runnerName} (${a.cli}${a.online ? "" : ", offline"})`}));
  $("agent").replaceChildren(...options);
  if (options.some((o) => o.value === before)) $("agent").value = before;
  $("agent").disabled = !options.length;
  const online = agents.runners.some((r) => r.online);
  let note = "";
  if (agents.problem) note = agents.problem;
  else if (online && !options.length) note = "No agent is set up. Add one in Settings.";
  else if (!online) note = "Starting the runner…";
  $("agents").textContent = note;
  $("agents").toggleAttribute("data-error", Boolean(agents.problem));
  drawGuide();
  draw();
}

const works = {earshot: false, mouthpiece: false, microphone: false};

// The first-run guide, until the person closes it.
function drawGuide() {
  const open = settings.current && !settings.current.setup_done;
  $("guide").hidden = !open;
  if (!open) return;
  const ready = Boolean(chosen()?.online);
  const steps = {
    servers: [works.earshot && works.mouthpiece, "Both speech servers work.", "Tell Shotcaller where Earshot and Mouthpiece run."],
    microphone: [works.microphone, "The microphone works.", "Let Shotcaller use the microphone."],
    agent: [ready, `${chosen()?.agent} is ready.`, "Add an agent, and the folder it works in."],
    hello: [talk.runs.some((r) => r.answer), "The agent has answered.", "Try it."],
  };
  for (const [name, [done, yes, no]] of Object.entries(steps)) {
    const step = $(`step-${name}`);
    step.toggleAttribute("data-done", done);
    step.querySelector("span").textContent = done ? `✓ ${yes}` : no;
    step.querySelector("button").hidden = done;
  }
  $("hello").disabled = !ready;
  $("setup-done").textContent = Object.values(steps).every(([done]) => done) ? "Done" : "Close this guide";
}

async function testServers() {
  for (const name of ["earshot", "mouthpiece"]) works[name] = await settings.test(name);
  drawGuide();
}

const listener = new Listener({
  open: (onBlock) => openMicrophone(onBlock, {device: settings.current?.microphone}),
  onTurn: (blocks, sampleRate) => talk.turn(async () =>
    (await call("Transcribe", toBase64(encodeWAV(blocks, sampleRate)), $("language").value)).text),
  onHearing: (on) => talk.hear(on),
  deaf: () => mode() === "speakers" && speaker.speaking,
  silence: () => (settings.current?.pause_ms ?? 1200) / 1000,
});
// What an open microphone depends on.
const listeningWith = () => [mode() === "hold", settings.current?.microphone, settings.current?.pause_ms].join();
let listeningAs = "";

async function openWith(start) {
  problem = talk.problem = "";
  listeningAs = listeningWith();
  talk.set({microphone: "waiting"});
  try {
    if (await start()) talk.set({microphone: "on"});
  } catch (error) {
    talk.set({microphone: "off"});
    fail(`Could not use the microphone: ${describe(error)}`);
  }
}

function stopListening() {
  listener.stop();
  talk.set({microphone: "off"});
}

let pressed = false;
function press() {
  if (pressed || checking) return;
  pressed = true;
  openWith(() => listener.press());
}
function release() {
  if (!pressed) return;
  pressed = latched = false;
  listener.release();
  talk.set({microphone: "off"});
}

function toggleListening() {
  if (checking || talk.microphone === "waiting") return;
  if (talk.microphone === "on") stopListening();
  else openWith(() => listener.start());
}

$("listen").addEventListener("click", () => { if (mode() !== "hold") toggleListening(); });
$("listen").addEventListener("pointerdown", (event) => {
  if (mode() !== "hold" || event.button) return;
  $("listen").setPointerCapture?.(event.pointerId);
  press();
});
for (const name of ["pointerup", "pointercancel", "lostpointercapture"]) $("listen").addEventListener(name, release);
// The space bar works anywhere but in a field or on another button.
const talkKey = (event) => event.code === "Space" && mode() === "hold" && !$("talk").hidden && !event.target.closest("input, select, textarea, button:not(#listen), summary");
addEventListener("keydown", (event) => {
  if (!talkKey(event)) return;
  event.preventDefault();
  if (!event.repeat) press();
});
addEventListener("keyup", (event) => {
  if (event.code !== "Space" || !pressed) return;
  event.preventDefault();
  release();
});
// The key may come up in another window. The system-wide shortcut works there.
addEventListener("blur", () => { if (!latched) release(); });

let latched = false; // pressed with the shortcut or the tray, until the next time
const actions = {
  talk() {
    if (mode() !== "hold") return toggleListening();
    if (pressed) return release();
    latched = true;
    press();
  },
  microphone: () => actions.talk(),
  quiet: () => talk.stopSpeaking(),
  stop: () => talk.stopAgents(),
};
Events.On("action", ({data}) => actions[data]?.());

$("done").addEventListener("click", () => listener.finish());
$("retry").addEventListener("click", () => talk.retry());
$("discard").addEventListener("click", () => {
  if (!talk.hearing) return talk.forget();
  listener.discard();
  if (pressed) { // the press is over too
    pressed = latched = false;
    talk.set({microphone: "off"});
  }
});
$("quiet").addEventListener("click", () => talk.stopSpeaking());
$("again").addEventListener("click", () => talk.sayAgain());
$("stop").addEventListener("click", () => talk.stopAgents());
$("agent").addEventListener("change", () => {
  localStorage.setItem("agent", $("agent").value);
  drawGuide();
  draw();
});
$("new").addEventListener("click", async () => {
  const {runner, agent} = chosen();
  try {
    await call("NewConversation", runner, agent);
    talk.show({runner, agent});
  } catch (error) {
    fail(describe(error));
  }
});
for (const b of document.querySelectorAll("nav button")) b.addEventListener("click", () => go(b.dataset.view));
for (const b of document.querySelectorAll("[data-open]")) b.addEventListener("click", () => go("settings", b.dataset.open));
$("allow").addEventListener("click", async () => {
  await openWith(async () => {
    (await openMicrophone(() => {}, {})).stop();
    works.microphone = true;
    return false;
  });
  if (works.microphone) talk.set({microphone: "off"});
  drawGuide();
});
$("hello").addEventListener("click", () => talk.say("Hello! Please introduce yourself in one sentence."));
$("setup-done").addEventListener("click", () => settings.save({setup_done: true}));
$("compose").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = $("text").value.trim();
  if (!text || $("send").disabled) return;
  $("text").value = "";
  problem = "";
  talk.say(text);
});
Events.On("accept", ({data}) => talk.accept(data.id, data.delivery));
Events.On("step", ({data}) => talk.step(data.id, data.text));
Events.On("agents", () => {
  showAgents();
  showWaiting();
  if (!$("settings").hidden) runners.load();
});
Events.On("waiting", showWaiting);
Events.On("approvals", showApprovals);
Events.On("listener", runners.load);
Events.On("pairing", ({data}) => runners.paired(data));
Events.On("history", ({data}) => fail(data.problem));

function addResult({name, ok, detail}) {
  const item = document.createElement("li");
  item.toggleAttribute("data-failed", !ok);
  const extra = typeof detail === "string" ? detail :
    Object.entries(detail).map(([k, v]) => `${k} ${v}`).join(", ");
  item.textContent = `${ok ? "Passed" : "Failed"}: ${name}${extra ? ` (${extra})` : ""}`;
  $("results").append(item);
}

async function runCheck(onResult = addResult) {
  if (talk.microphone !== "off") stopListening();
  checking = true;
  $("results").replaceChildren();
  draw();
  report("checking", "Checking. You will hear two short sets of tones.");
  const results = await checkComputer({
    checkEarshot: () => call("CheckEarshot"),
    checkMouthpiece: () => call("CheckMouthpiece"),
  }, onResult);
  report("checking", "Check finished.");
  checking = false;
  draw();
  return results;
}
$("check").addEventListener("click", () => runCheck());

const startup = await call("Startup");
if (startup.autoCheck) {
  const results = [];
  const save = (complete) => call("SaveCheck",
    JSON.stringify({os: startup.os, userAgent: navigator.userAgent, complete, results}, null, 2), complete);
  await save(false);
  await runCheck((result) => {
    addResult(result);
    results.push(result);
    save(false);
  });
  await save(true);
} else {
  if (startup.problem) fail(`Something needs fixing: ${startup.problem}`);
  await settings.load();
  await showAgents();
  await showWaiting();
  await showApprovals();
  const last = await call("LastConversation");
  if (last && !talk.runs.length) {
    restore(last);
  }
  if (!settings.current.setup_done) testServers();
}
