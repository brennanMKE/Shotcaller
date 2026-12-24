import {Call, Events} from "/wails/runtime.js";
import {encodeWAV, fromBase64, toBase64} from "./audio.mjs";
import {checkComputer} from "./check.js";
import {Conversation} from "./conversation.mjs";
import {chime, openMicrophone, play} from "./microphone.js";
import {Speaker} from "./speaker.mjs";
import {TurnDetector} from "./turn.mjs";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const $ = (id) => document.getElementById(id);
const describe = (error) => error?.message || String(error);

let agents = {runners: [], problem: "", settings: ""};
let microphone = null; // open while listening is on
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
  $("status").textContent = problem || (talk.microphone === "waiting" ? "Waiting for the microphone…" :
    phase === "working" && step ? step : phases[phase]);
  $("status").toggleAttribute("data-error", Boolean(problem));
  $("listen").textContent = talk.microphone === "on" ? "Stop listening" : "Start listening";
  $("listen").setAttribute("aria-pressed", String(talk.microphone === "on"));
  $("listen").disabled = checking || talk.microphone === "waiting";
  $("quiet").disabled = !speaker.speaking;
  $("again").hidden = !talk.replay;
  $("stop").disabled = !talk.active.some((r) => r.state === "working");
  $("send").disabled = checking || Boolean(talk.active.length) || !chosen()?.online;
  $("check").disabled = checking || Boolean(talk.active.length) || speaker.speaking;
  drawLog();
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
      item.firstChild.textContent = run.text;
      log.append(item);
    }
    const [, agent, times] = item.children;
    const text = run.answer ?? (run.state === "failed" ? run.error : run.state === "stopped" ? "Stopped." : "");
    if (agent.textContent !== text) {
      agent.textContent = text;
      agent.toggleAttribute("data-error", run.state === "failed");
      item.scrollIntoView({block: "end"});
    }
    agent.hidden = !text;
    times.textContent = Object.entries(run.times).map(([k, v]) => `${k} ${seconds(v)}`).join(" · ");
    times.hidden = !run.answer;
  }
}

// Runner and agent names can contain anything, so options carry them as JSON.
const chosen = () => {
  const [runner, agent] = JSON.parse($("agent").value || "[]");
  const from = agents.runners.find((r) => r.name === runner);
  return from && {runner, agent, online: from.online};
};

async function showAgents() {
  agents = await call("Agents");
  const before = $("agent").value;
  const options = agents.runners.flatMap((r) => (r.agents ?? []).map((a) => {
    const option = document.createElement("option");
    option.value = JSON.stringify([r.name, a.name]);
    option.textContent = `${a.name} on ${r.name}${r.online ? "" : " (offline)"}`;
    return option;
  }));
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

async function toggleListening() {
  problem = "";
  if (microphone) {
    microphone.stop();
    microphone = null;
    talk.set({microphone: "off", hearing: false});
    return;
  }
  talk.set({microphone: "waiting"});
  try {
    let detector = null;
    const opened = await openMicrophone((block) => {
      if (!detector) return;
      // Until echo cancellation is proven, ignore sound while busy, or the
      // app would answer its own voice.
      if (talk.finishing || talk.active.length || speaker.speaking) return detector.reset();
      const turn = detector.push(block);
      if (turn) takeTurn(turn, opened.sampleRate);
      else if (detector.hearing !== talk.hearing) talk.set({hearing: detector.hearing});
    });
    detector = new TurnDetector(opened.sampleRate);
    microphone = opened;
    talk.set({microphone: "on"});
  } catch (error) {
    talk.set({microphone: "off"});
    fail(`Could not use the microphone: ${describe(error)}`);
  }
}

async function takeTurn(blocks, sampleRate) {
  const start = performance.now();
  problem = "";
  talk.set({hearing: false, finishing: true});
  let text = "";
  try {
    const wav = toBase64(encodeWAV(blocks, sampleRate));
    text = (await call("Transcribe", wav, $("language").value)).text.trim();
  } catch (error) {
    if (error.cause?.code !== "no_speech") problem = describe(error);
  }
  talk.set({finishing: false});
  if (text) request(text, performance.now() - start);
}

function request(text, heard) {
  const to = chosen();
  if (!to) return fail("There is no agent to ask.");
  problem = "";
  talk.request(text, to, heard);
}

$("listen").addEventListener("click", toggleListening);
$("quiet").addEventListener("click", () => talk.stopSpeaking());
$("again").addEventListener("click", () => talk.sayAgain());
$("stop").addEventListener("click", () => talk.stopAgents());
$("agent").addEventListener("change", draw);
$("compose").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = $("text").value.trim();
  if (!text || $("send").disabled) return;
  $("text").value = "";
  request(text);
});
$("progress").checked = localStorage.getItem("progress") !== "off";
talk.options.progress = $("progress").checked;
$("progress").addEventListener("change", (event) => {
  talk.options.progress = event.target.checked;
  localStorage.setItem("progress", event.target.checked ? "on" : "off");
});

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
  if (microphone) await toggleListening();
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
