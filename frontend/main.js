import {Call, Events} from "/wails/runtime.js";
import {encodeWAV, fromBase64, toBase64} from "./audio.mjs";
import {checkComputer} from "./check.js";
import {Conversation} from "./conversation.mjs";
import {chime, openMicrophone, play} from "./microphone.js";
import {Speaker} from "./speaker.mjs";
import {Listener} from "./talk.mjs";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const $ = (id) => document.getElementById(id);
const mode = () => $("mode").value; // speakers, headset or hold
const describe = (error) => error?.message || String(error);

let agents = {runners: [], problem: "", settings: ""};
let checking = false;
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
  select: (agent) => {
    $("agent").value = optionValue(agent);
    localStorage.setItem("agent", $("agent").value);
  },
  chime: () => chime().catch(() => {}),
  onChange: () => draw(),
});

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
  $("quiet").disabled = !speaker.speaking;
  $("again").hidden = !talk.silenced;
  $("stop").disabled = !talk.active.some((r) => r.state === "working");
  $("send").disabled = checking || !chosen()?.online;
  $("check").disabled = checking || Boolean(talk.active.length) || speaker.speaking;
  drawChoice();
  drawLog();
}

let drawnChoice = null;
function drawChoice() {
  if (talk.choice === drawnChoice) return;
  drawnChoice = talk.choice;
  $("choice").hidden = !drawnChoice;
  $("choices").replaceChildren(...(drawnChoice?.agents ?? []).map((agent) => {
    const button = Object.assign(document.createElement("button"), {type: "button", textContent: `${agent.agent} on ${agent.runner}`});
    button.addEventListener("click", () => talk.choose(agent));
    return button;
  }));
}

const seconds = (ms) => `${(ms / 1000).toFixed(1)} s`;

function drawLog() {
  const log = $("log");
  for (const run of talk.runs) {
    let item = document.getElementById(`run-${run.id}`);
    if (!item) {
      item = document.createElement("li");
      item.id = `run-${run.id}`;
      for (const part of ["you", "agent", "times"]) item.append(Object.assign(document.createElement("p"), {className: part}));
      const stop = Object.assign(document.createElement("button"), {type: "button", className: "stop"});
      stop.addEventListener("click", () => talk.stopAgents(run.id));
      item.append(stop);
      item.firstChild.textContent = run.text;
      log.append(item);
    }
    const [, agent, times, stop] = item.children;
    const text = run.answer ?? (run.state === "failed" ? run.error : run.state === "stopped" ? "Stopped." :
      run.delivery === "steered" ? "Added to the request before it." : talk.waiting(run) ? "Waiting for the request before it." : "");
    if (agent.textContent !== text) {
      agent.textContent = text;
      agent.toggleAttribute("data-error", run.state === "failed");
      item.scrollIntoView({block: "end"});
    }
    agent.hidden = !text;
    const name = everyAgent().length > 1 ? [`${run.to.agent} on ${run.to.runner}`] : [];
    times.textContent = [...name, ...Object.entries(run.times).map(([k, v]) => `${k} ${seconds(v)}`)].join(" · ");
    times.hidden = !times.textContent;
    // One run is stopped with the button at the top.
    stop.hidden = run.state !== "working" || talk.active.length < 2;
    stop.textContent = talk.waiting(run) ? "Remove" : "Stop";
    stop.setAttribute("aria-label", `${stop.textContent}: ${run.text}`);
  }
}

// Runner and agent names can contain anything, so options carry them as JSON.
const optionValue = ({runner, agent}) => JSON.stringify([runner, agent]);

function everyAgent() {
  return agents.runners.flatMap((r) => (r.agents ?? []).map((a) => ({runner: r.name, agent: a.name, cli: a.cli, online: r.online})));
}

function chosen() {
  return everyAgent().find((a) => optionValue(a) === $("agent").value);
}

async function showAgents() {
  agents = await call("Agents");
  const before = $("agent").value || localStorage.getItem("agent");
  const options = everyAgent().map((a) => Object.assign(document.createElement("option"),
    {value: optionValue(a), textContent: `${a.agent} on ${a.runner} (${a.cli}${a.online ? "" : ", offline"})`}));
  $("agent").replaceChildren(...options);
  if (options.some((o) => o.value === before)) $("agent").value = before;
  $("agent").disabled = !options.length;
  const online = agents.runners.some((r) => r.online);
  let note = "";
  if (agents.problem) note = agents.problem;
  else if (online && !options.length) note = `No agent is set up. Add one to ${agents.settings}, then open Shotcaller again. The README shows how.`;
  else if (!online) note = "Starting the runner…";
  $("agents").textContent = note;
  $("agents").toggleAttribute("data-error", Boolean(agents.problem));
  draw();
}

const listener = new Listener({
  open: openMicrophone,
  onTurn: (blocks, sampleRate) => talk.turn(async () =>
    (await call("Transcribe", toBase64(encodeWAV(blocks, sampleRate)), $("language").value)).text),
  onHearing: (on) => talk.hear(on),
  deaf: () => mode() === "speakers" && speaker.speaking,
});

async function openWith(start) {
  problem = talk.problem = "";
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
  pressed = false;
  listener.release();
  talk.set({microphone: "off"});
}

$("listen").addEventListener("click", () => {
  if (mode() === "hold") return;
  if (talk.microphone === "on") stopListening();
  else openWith(() => listener.start());
});
$("listen").addEventListener("pointerdown", (event) => {
  if (mode() !== "hold" || event.button) return;
  $("listen").setPointerCapture?.(event.pointerId);
  press();
});
for (const name of ["pointerup", "pointercancel", "lostpointercapture"]) $("listen").addEventListener(name, release);
// The space bar works anywhere but in a field or on another button.
const talkKey = (event) => event.code === "Space" && mode() === "hold" && !event.target.closest("input, select, textarea, button:not(#listen), summary");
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
addEventListener("blur", release); // the key may come up in another window

$("mode").value = localStorage.getItem("mode") ?? "speakers";
if (!$("mode").value) $("mode").value = "speakers";
$("mode").addEventListener("change", () => {
  localStorage.setItem("mode", mode());
  if (talk.microphone !== "off") stopListening();
  draw();
});

$("quiet").addEventListener("click", () => talk.stopSpeaking());
$("again").addEventListener("click", () => talk.sayAgain());
$("stop").addEventListener("click", () => talk.stopAgents());
$("agent").addEventListener("change", () => {
  localStorage.setItem("agent", $("agent").value);
  draw();
});
$("compose").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = $("text").value.trim();
  if (!text || $("send").disabled) return;
  $("text").value = "";
  problem = "";
  talk.say(text);
});
$("progress").checked = localStorage.getItem("progress") !== "off";
talk.options.progress = $("progress").checked;
$("progress").addEventListener("change", (event) => {
  talk.options.progress = event.target.checked;
  localStorage.setItem("progress", event.target.checked ? "on" : "off");
});

Events.On("accept", ({data}) => talk.accept(data.id, data.delivery));
Events.On("step", ({data}) => talk.step(data.id, data.text));
Events.On("agents", showAgents);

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
  $("checking").textContent = "Checking. You will hear two short sets of tones.";
  const results = await checkComputer({
    checkEarshot: () => call("CheckEarshot"),
    checkMouthpiece: () => call("CheckMouthpiece"),
  }, onResult);
  $("checking").textContent = "Check finished.";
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
  await showAgents();
}
