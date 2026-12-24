import {Call, Events} from "/wails/runtime.js";
import {decibels, encodeWAV, fromBase64, rms, toBase64} from "./audio.mjs";
import {setUpApprovals} from "./approvals.js";
import {checkComputer} from "./check.js";
import {Conversation} from "./conversation.mjs";
import {devEvent} from "./debug.mjs";
import {setUpHistory} from "./history.js";
import {setUpInstaller} from "./install.js";
import {heard, know, languageName, speaks} from "./language.mjs";
import {render} from "./markdown.mjs";
import {chime, openMicrophone, play} from "./microphone.js";
import {setUpRunners} from "./runners.js";
import {setUpSettings} from "./settings.js";
import {phrase} from "./phrases.mjs";
import {Speaker} from "./speaker.mjs";
import {Listener} from "./talk.mjs";
import {$, button, describe, element, show} from "./ui.js";
import {shown, trouble} from "./view.mjs";
import {setUpWaiting} from "./waiting.js";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const mode = () => $("mode").value; // speakers, headset or hold
const longWork = 30_000; // milliseconds; worth a notification

let agents = {runners: [], problem: "", settings: ""};
let checking = false;
let pageState = ""; // what the tray shows
let problem = ""; // shown until the next request
let languagesOf = ""; // the servers that said which languages they know
let unwell; // what trouble() says about the speech servers

const speaker = new Speaker({
  synth: (text, language) => timed("mouthpiece", {characters: text.length}, async () => fromBase64(await call("Speak", text, language))),
  play,
  onChange: () => draw(),
  onError: (error) => {
    fail(`Could not speak: ${describe(error)}`);
    settings.look(false, true);
  },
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
  onAway: () => showWaiting(),
  onUnsent: (text) => { $("text").value ||= text; },
  elsewhere: () => atWork,
});

let colors = ""; // the theme and whether it is light or dark, as last told to the other window
const settings = setUpSettings({
  call,
  busy: () => talk.active.some((r) => r.to.runner === "local"),
  onChange: (now) => {
    if (colors !== (colors = `${now.theme} ${now.appearance}`)) Events.Emit("colors", {theme: now.theme, appearance: now.appearance}); // the developer window follows
    talk.options.progress = now.progress;
    speaks(now.language);
    offer();
    if (talk.microphone !== "off" && listeningAs !== listeningWith()) stopListening();
    listener.tune();
    drawGuide();
    draw();
  },
  onAgents: (local, saved) => {
    // The one that was just renamed or added takes the place of one that is gone.
    const now = chosen();
    if (saved && ((now?.runner === "local" && now.agent === saved.before) || !everyAgent().some((a) => optionValue(a) === $("agent").value))) {
      selectAgent({runner: "local", agent: saved.now});
    }
    drawGuide();
  },
  onServers: (rows) => {
    for (const name of ["earshot", "mouthpiece"]) works[name] = Boolean(rows[name]?.some((r) => r.inUse));
    const used = ["earshot", "mouthpiece"].map((name) => rows[name]?.find((r) => r.inUse)).map((r) => r && `${r.url} ${r.version}`);
    if (used.every(Boolean) && used.join() !== languagesOf) {
      languagesOf = used.join();
      call("Languages").then(offer, () => { languagesOf = ""; });
    }
    unwell = trouble(rows);
    drawGuide();
    draw();
  },
  onHistoryDeleted: () => talk.remove(),
});
const past = setUpHistory({
  call,
  open: (c) => {
    restore(c);
    go("talk");
  },
  onDeleted: (ids) => talk.remove(ids),
});

// History names the runner. The page uses its id, because a name can be reused.
// Until the runner connects, only its name is known.
const agentOf = (c) => ({runner: agents.runners.find((r) => r.id === c.runner || r.name === c.runner)?.id ?? c.runner, agent: c.agent});
const runnerName = (id) => agents.runners.find((r) => r.id === id)?.name ?? id;

function restore(c) {
  selectAgent(agentOf(c));
  talk.show(agentOf(c), c.items);
}

const runners = setUpRunners({call});
const drawWaiting = setUpWaiting({call, stop: (id) => call("Interrupt", id), onDismiss: () => showWaiting()});
let asking = []; // approvals that wait for a click
const showApprovals = setUpApprovals({
  call,
  onChange: (items) => {
    asking = items;
    draw();
  },
  onFresh: ([first]) => {
    speaker.say({text: phrase($("language").value || "en", "permission"), kind: "notice", fixed: true});
    if (settings.current?.notify) call("NotifyApproval", first.agent).catch(() => {});
  },
});

let atWork = []; // ids of earlier requests that may still be running
let ended = false; // an earlier request waits to be dismissed
let announced = null; // answers that were waiting and have been mentioned

async function showWaiting() {
  const items = await drawWaiting(talk.active.map((r) => r.id));
  if (!items) return;
  const ready = items.filter((w) => w.state === "answered").map((w) => w.id);
  if (announced && ready.some((id) => !announced.includes(id))) {
    speaker.say({text: phrase($("language").value || "en", "ready"), kind: "notice", fixed: true});
  }
  announced = ready;
  atWork = items.filter((w) => w.state === "working" || w.state === "away").map((w) => w.id);
  ended = items.length > atWork.length;
  for (const run of talk.runs) if (run.state === "away" && !atWork.includes(run.id)) run.state = "apart";
  draw();
}

function selectAgent(agent) {
  wanted = {runner: agent.runner, agent: agent.agent};
  localStorage.setItem("agent", optionValue(wanted));
  drawAgents();
}

// Opens a view, and a section of it.
function go(view, section, open = settings.open) {
  const fresh = $(view).hidden;
  show(view);
  if (view === "history") past.load();
  if (view === "settings" && fresh) {
    runners.load();
    open();
  }
  if (section) {
    $(section).scrollIntoView();
    $(section).focus({preventScroll: true});
  }
}

function fail(message) {
  problem = message;
  draw();
}

// What only a person can go on with, most urgent first.
const needs = () => asking.length ? `${asking[0].agent} waits for your permission.` :
  talk.choice ? "Which agent do you mean?" :
  talk.doubted ? "Did you say that, or did the app?" :
  talk.unheard ? "Try again, or say more." : "";

function draw() {
  const phase = talk.phase;
  const wrong = problem || (talk.unheard ? "" : talk.problem);
  const holding = mode() === "hold";
  const on = talk.microphone === "on";
  const manual = !holding && settings.current?.automatic === false;
  const now = shown({phase, wrong, holding, manual, trouble: unwell, checking, ended, needs: needs(), step: talk.active.at(-1)?.step, microphone: talk.microphone, setup});
  if ($("orb").dataset.state !== now.mark) {
    $("orb").dataset.state = now.mark;
    $("orb").querySelector("use").setAttribute("href", `#g-${now.mark}`);
  }
  for (const [id, words] of [["state", now.state], ["status", now.detail]]) if ($(id).textContent !== words) $(id).textContent = words;
  $("status").title = now.detail;
  const bad = Boolean(wrong) || Boolean(unwell && now.detail === unwell.text);
  $("status").toggleAttribute("data-error", bad);
  $("listen").textContent = holding ? (on ? "Talk now" : talk.microphone === "waiting" ? "Wait…" : "Hold to talk") :
    on ? (manual && talk.hearing ? "Stop and send" : "Stop listening") : "Start listening";
  $("listen").setAttribute("aria-pressed", String(on));
  $("listen").disabled = checking || (!holding && talk.microphone === "waiting") || (!on && !chosen()?.online);
  $("mode").disabled = checking;
  $("fix").hidden = !bad;
  $("done").hidden = !talk.hearing || holding || manual;
  $("discard").hidden = !talk.hearing;
  $("unheard").hidden = !talk.unheard;
  $("unheard-text").textContent = talk.problem;
  $("new").disabled = !chosen() || talk.active.some((r) => optionValue(r.to) === $("agent").value);
  $("quiet").disabled = !speaker.speaking;
  $("again").hidden = !talk.silenced;
  $("stop").disabled = !talk.stoppable.length;
  const partial = talk.partial && `${talk.partial} …`;
  $("partial").hidden = !partial;
  if ($("partial").textContent !== partial) {
    $("partial").textContent = partial;
    if (partial) $("partial").scrollIntoView({block: "nearest"});
  }
  $("doubted").hidden = !talk.doubted;
  $("doubted-text").textContent = `Heard “${talk.doubted}”, which the app had just said itself.`;
  $("send").disabled = checking || !chosen()?.online;
  drawChoice();
  $("attention").hidden = [...$("attention").children].every((part) => part.hidden);
  $("needs").hidden = !needs() && !ended;
  drawLog();
  tellDeveloper(phase);
  const state = {phase, micOn: on, speaking: speaker.speaking, working: !$("stop").disabled, needs: !$("needs").hidden};
  if (pageState === (pageState = JSON.stringify(state))) return;
  showState();
}

// One at a time, because calls made together can arrive in any order.
let showing = false;
async function showState() {
  if (showing) return;
  showing = true;
  for (let shown = ""; shown !== pageState;) {
    shown = pageState;
    await call("SetState", JSON.parse(shown)).catch(() => {});
  }
  showing = false;
}

let drawnChoice = null;
function drawChoice() {
  if (talk.choice === drawnChoice) return;
  drawnChoice = talk.choice;
  $("choice").hidden = !drawnChoice;
  $("choices").replaceChildren(...(drawnChoice?.agents ?? []).map((a) => button(`${a.agent} on ${a.runnerName}`, () => talk.choose(a))));
}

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
      row = {agent: Object.assign(part("agent"), {dir: "auto"}), times: element("p", {className: "times"}), text: null,
        stop: Object.assign(button("Stop", () => talk.stopAgents(run.id)), {className: "stop"})};
      row.item = element("li", {}, element("p", {className: "you", dir: "auto", textContent: run.text}), row.agent, row.times, row.stop);
      rows.set(run, row);
      grown = row.item;
    }
    const next = before ? before.nextSibling : $("log").firstChild;
    if (next !== row.item) $("log").insertBefore(row.item, next);
    before = row.item;
    const waits = talk.waiting(run);
    const text = run.answer ?? (run.state === "failed" ? run.error || "It failed." : run.state === "stopped" ? "Stopped." :
      run.state === "away" ? "The connection was lost. The answer will appear above when it is back." :
      run.state === "apart" ? "The connection was lost, so this went on under Earlier requests." :
      run.delivery === "steered" ? "Added to the request before it." : waits ? "Waiting for the request before it." : "");
    if (row.text !== text) {
      row.text = text;
      row.agent.replaceChildren(...render(text));
      row.agent.toggleAttribute("data-error", run.state === "failed");
      grown = row.item;
    }
    row.agent.hidden = !text;
    row.times.textContent = several ? `${run.to.agent} on ${runnerName(run.to.runner)}` : "";
    row.times.hidden = !several;
    // One run is stopped with the button in the dock.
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

// The agent that requests go to. One that is not connected stays chosen, so
// that nothing goes to another agent instead.
function chosen() {
  if (!$("agent").value) return undefined;
  return everyAgent().find((a) => optionValue(a) === $("agent").value) ?? {...wanted, runnerName: runnerName(wanted.runner), online: false};
}

let wanted = null; // the agent that a person chose last
try {
  const [runner, agent] = JSON.parse(localStorage.getItem("agent"));
  wanted = {runner, agent};
} catch { /* nothing was chosen yet */ }

function drawAgents() {
  const all = everyAgent();
  const options = all.map((a) => new Option(`${a.agent} on ${a.runnerName} (${a.cli}${a.online ? "" : ", offline"})`, optionValue(a)));
  if (wanted) wanted = agentOf(wanted);
  const value = wanted && optionValue(wanted);
  if (wanted && !options.some((o) => o.value === value)) {
    // It stays chosen, so that nothing goes to another agent by itself.
    const gone = agents.runners.some((r) => r.id === wanted.runner && r.online);
    options.push(new Option(`${wanted.agent} (${gone ? "no longer set up" : "not connected"})`, value));
  }
  $("agent").replaceChildren(...options);
  if (wanted) $("agent").value = value;
  $("agent").disabled = !options.length;
  return all.length;
}

let agentLoads = 0;
async function showAgents() {
  const mine = ++agentLoads;
  const next = await call("Agents");
  if (mine !== agentLoads) return; // a later call knows more
  agents = next;
  for (const run of talk.runs) run.to = agentOf(run.to);
  const count = drawAgents();
  const online = agents.runners.some((r) => r.online);
  let note = "";
  if (agents.problem) note = agents.problem;
    else if (!online) note = "Starting the runner…";
  $("agents").textContent = note;
  $("agents").toggleAttribute("data-error", Boolean(agents.problem));
  drawGuide();
  draw();
}

// Fills the list of languages. Before the servers have said theirs, it keeps
// what is there, and always what was chosen.
let languages = ["en", "ko"];
function offer(known = languages) {
  if (known.length) languages = known;
  know(languages);
  const chosen = settings.current?.language ?? "";
  const names = languages.map((code) => [code, languageName(code)]).sort((a, b) => a[1].localeCompare(b[1]));
  if (chosen && !languages.includes(chosen)) names.push([chosen, `${languageName(chosen)}, not known to these servers`]);
  $("language").replaceChildren(...[["", "Any language"], ...names].map(([value, textContent]) => element("option", {value, textContent})));
  $("language").value = chosen;
}

const works = {earshot: false, mouthpiece: false, microphone: false};
const installer = setUpInstaller({call, onChange: drawGuide, onReady: () => settings.load().then(() => settings.look())});
Events.On("install", (event) => installer.draw(event.data));

let setup = 0; // the step of the first-run guide that comes next; 0 if none is missing

// The first-run guide: until the person closes it, and whenever there is no agent.
// Only what is missing is on the screen; the controls come when they can be used.
function drawGuide() {
  const none = agents.runners.some((r) => r.online) && !everyAgent().length;
  const open = Boolean(settings.current) && (!settings.current.setup_done || none);
  $("guide").hidden = $("guide-back").hidden = !open;
  setup = 0;
  const ready = Boolean(chosen()?.online);
  if (open) {
    const steps = [
      ["servers", works.earshot && works.mouthpiece, "It can hear and speak", installer.now.running ? "Setting up the voice" : "Set up the voice"],
      ["agent", ready, `${chosen()?.agent} is ready`, "Add an agent"],
      ["microphone", works.microphone, "The microphone works", "Allow the microphone"],
    ];
    // The voice installs by itself, so the next step can be done meanwhile.
    const going = (name) => name === "servers" && installer.now.running;
    setup = (steps.findIndex(([name, done]) => !done && !going(name)) + 1) || (steps.findIndex(([, done]) => !done) + 1);
    for (const [i, [name, done, yes, no]] of steps.entries()) {
      const step = $(`step-${name}`);
      step.toggleAttribute("data-done", done);
      step.toggleAttribute("data-now", i + 1 === setup);
      step.querySelector("span").textContent = done ? yes : no;
      step.querySelector(".todo").hidden = done || (i + 1 !== setup && !going(name));
    }
    const left = steps.filter(([, done]) => !done).length;
    $("guide-intro").textContent = !left ? `Everything is ready. Select Start listening and say something to ${chosen()?.agent}.` :
      `Say what you want, and hear the answer. ${left === 1 ? "One thing is" : `${{2: "Two", 3: "Three"}[left]} things are`} missing:`;
    $("guide-back").querySelector("span").textContent = setup ? `Next: ${steps[setup - 1][3]}` : "Everything is ready.";
  }
  $("hello").hidden = !open || Boolean(setup);
  // Without the speech servers and the microphone, a person can still type.
  $("setup-done").hidden = !open || !ready;
  $("setup-done").textContent = setup ? "Skip this and type" : "Done";
  document.body.toggleAttribute("data-setup", Boolean(setup));
}

const listener = new Listener({
  open: (onBlock) => openMicrophone(measured(onBlock), {device: settings.current?.microphone, onLost: microphoneLost}),
  transcribe: async (blocks, sampleRate) => {
    try {
      const got = await timed("earshot", {seconds: blocks.reduce((n, b) => n + b.length, 0) / sampleRate}, () => call("Transcribe", toBase64(encodeWAV(blocks, sampleRate)), $("language").value));
      heard(got.language);
      return got.text;
    } catch (error) {
      error.code = error.cause?.code;
      if (error.code !== "no_speech") settings.look(false, true);
      throw error;
    }
  },
  onTurn: (text, ended) => {
    problem = "";
    talk.turn(text, ended);
  },
  onHearing: (on) => {
    if (on !== talk.hearing) dev("turn", {what: on || "over"});
    talk.hear(on);
  },
  onPartial: (partial) => talk.set({partial}),
  deaf: () => mode() === "speakers" && speaker.sounding,
  wait: () => (settings.current?.wait_ms ?? 250) / 1000,
  automatic: () => settings.current?.automatic ?? true,
});
// What an open microphone depends on.
const listeningWith = () => [mode() === "hold", settings.current?.microphone].join();
let listeningAs = "";
let opening = null; // the latest openWith()

async function openWith(start) {
  const mine = opening = {};
  problem = talk.problem = "";
  listeningAs = listeningWith();
  talk.set({microphone: "waiting"});
  try {
    if (!await start()) return;
    works.microphone = true;
    talk.set({microphone: "on"});
    drawGuide();
  } catch (error) {
    if (opening !== mine) return;
    pressed = latched = false;
    talk.set({microphone: "off"});
    fail(`Could not use the microphone: ${describe(error)}`);
  }
}

function microphoneLost() {
  stopListening();
  fail("The microphone stopped. Check that it is connected, and start listening again.");
}

function stopListening() {
  pressed = latched = false;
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
  if (talk.microphone !== "on") return void openWith(() => listener.start());
  if (!settings.current?.automatic) listener.finish(); // the second press sends
  stopListening();
}

$("listen").addEventListener("click", (event) => {
  if (mode() !== "hold") toggleListening();
  else if (!event.detail) actions.talk(); // not a pointer: a screen reader, or the Return key
});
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
  if (event.code !== "Space" || !pressed || latched) return;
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
function discard() {
  listener.discard();
  if (pressed) { // the press is over too
    pressed = latched = false;
    talk.set({microphone: "off"});
  }
}
$("discard").addEventListener("click", discard);
$("discard-unheard").addEventListener("click", () => {
  talk.forget();
  discard();
});
$("quiet").addEventListener("click", () => talk.stopSpeaking());
$("again").addEventListener("click", () => talk.sayAgain());
$("send-doubted").addEventListener("click", () => talk.sendDoubted());
$("stop").addEventListener("click", () => talk.stopAgents());
$("agent").addEventListener("change", () => {
  const [runner, agent] = JSON.parse($("agent").value);
  selectAgent({runner, agent});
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
addEventListener("keydown", (event) => {
  if ($("confirm").open) return;
  if (event.key === "Escape" && speaker.speaking) return talk.stopSpeaking();
  if (!(event.metaKey || event.ctrlKey) || event.altKey) return;
  if (event.shiftKey) {
    if (event.key.toLowerCase() === "d") call("OpenDeveloper");
    return;
  }
  if (event.key === ",") go("settings");
  else if (event.key.toLowerCase() === "n" && !$("talk").hidden) $("new").click();
  else return;
  event.preventDefault();
});
// Cards and the dock can take room from the conversation: its end stays in view.
let atEnd = true;
$("stream").addEventListener("scroll", () => { atEnd = $("stream").scrollHeight - $("stream").scrollTop - $("stream").clientHeight < 40; });
new ResizeObserver(() => { if (atEnd && $("guide").hidden) $("stream").scrollTop = $("stream").scrollHeight; }).observe($("stream"));
$("guide-find").addEventListener("click", () => go("settings", "servers", settings.find));
for (const b of document.querySelectorAll("nav button, #guide-back button")) b.addEventListener("click", () => go(b.dataset.view));
for (const b of document.querySelectorAll("[data-open]")) b.addEventListener("click", () => go("settings", b.dataset.open));
$("allow").addEventListener("click", async () => {
  if (talk.microphone !== "off") return; // that asks for it too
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
Events.On("accept", ({data}) => {
  dev("agent", {what: data.delivery, id: short(data.id)});
  talk.accept(data.id, data.delivery);
});
Events.On("step", ({data}) => {
  dev("agent", {what: "step", id: short(data.id)});
  talk.step(data.id, data.text);
});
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

async function runCheck(onResult) {
  if (talk.microphone !== "off") stopListening();
  checking = true;
  draw();
  const results = await checkComputer({
    checkEarshot: () => call("CheckEarshot"),
    checkMouthpiece: () => call("CheckMouthpiece"),
  }, onResult);
  checking = false;
  draw();
  return results;
}

// The developer window, while it is open.
let devOpen = false;
const dev = (kind, fields) => { if (devOpen) Events.Emit("dev", devEvent(kind, fields)); };
const short = (id) => id.slice(-4);
const canCheck = () => !checking && !talk.active.length && !speaker.speaking;
Events.On("developer", ({data}) => {
  devOpen = data;
  told.clear();
  draw();
});
Events.On("dev-check", async () => {
  if (!canCheck()) return;
  const say = (text) => Events.Emit("dev-checking", text);
  say("Checking. You will hear two short sets of tones.");
  await runCheck((result) => Events.Emit("dev-result", result));
  say("Check finished.");
});
$("developer").addEventListener("click", () => call("OpenDeveloper"));

const told = new Map(); // what the developer window knows of each run
function tellDeveloper(phase) {
  if (!devOpen) return;
  const once = (key, value, send) => {
    const text = JSON.stringify(value);
    if (told.get(key) !== text) send();
    told.set(key, text);
  };
  const state = {phase, microphone: talk.microphone, mode: mode(), automatic: settings.current?.automatic, checking, busy: !canCheck()};
  once("state", state, () => dev("state", state));
  for (const run of talk.runs) {
    const id = short(run.id);
    once(run.id, run.state, () => dev("agent", {what: run.state === "working" ? "asked" : run.state, id, agent: run.to.agent, computer: runnerName(run.to.runner)}));
    if (Object.keys(run.times).length) once(`${run.id} times`, run.times, () => dev("times", {id, ...run.times}));
  }
}

// Measures the sound ten times a second.
function measured(onBlock) {
  let blocks = [], next = 0;
  return (block) => {
    onBlock(block);
    if (!devOpen) return;
    blocks.push(block);
    if (performance.now() < next) return;
    next = performance.now() + 100;
    dev("level", {db: Math.max(-99, decibels(rms(blocks)))});
    blocks = [];
  };
}

// Tells how long a call to a speech server took.
async function timed(server, about, work) {
  const start = performance.now();
  try {
    const result = await work();
    dev("speech", {server, ...about, ms: performance.now() - start});
    return result;
  } catch (error) {
    dev("speech", {server, ...about, ms: performance.now() - start, error: error.cause?.code ?? "failed"});
    throw error;
  }
}

const startup = await call("Startup");
if (startup.autoCheck) {
  const results = [];
  const save = (complete) => call("SaveCheck",
    JSON.stringify({os: startup.os, userAgent: navigator.userAgent, complete, results}, null, 2), complete);
  await save(false);
  await runCheck((result) => {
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
  settings.look(settings.current.discovery, true);
  installer.start();
}
