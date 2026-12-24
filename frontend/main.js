import {Call, Events} from "/wails/runtime.js";
import {encodeWAV, fromBase64, toBase64} from "./audio.mjs";
import {checkComputer} from "./check.js";
import {openMicrophone, play} from "./microphone.js";
import {TurnDetector} from "./turn.mjs";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const $ = (id) => document.getElementById(id);
const describe = (error) => error?.message || String(error);

let microphone = null; // open while listening is on
let busy = false; // a request is being transcribed, answered or spoken
let playing = null;
let request = null; // the id of the request an agent has
let agents = {runners: [], problem: "", settings: ""};
let stopped = false; // the user stopped the current request

function show(message, error = false) {
  $("status").textContent = message;
  $("status").toggleAttribute("data-error", error);
}

function update() {
  $("listen").textContent = microphone ? "Stop listening" : "Start listening";
  $("listen").setAttribute("aria-pressed", String(Boolean(microphone)));
  $("stop").disabled = !busy;
  $("check").disabled = busy;
  $("send").disabled = busy || !chosen()?.online;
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
  update();
}

const ready = () => show(microphone ? "Listening. The microphone is on." : "");

function say(who, text) {
  const item = document.createElement("li");
  item.className = who;
  item.textContent = text;
  $("log").append(item);
  item.scrollIntoView({block: "end"});
}

async function toggleListening() {
  if (microphone) {
    microphone.stop();
    microphone = null;
    update();
    if (!busy) ready();
    return;
  }
  $("listen").disabled = true;
  show("Waiting for the microphone…");
  try {
    let detector = null;
    const opened = await openMicrophone((block) => {
      if (!detector) return;
      // Until echo cancellation is proven, ignore sound while busy, or the
      // app would answer its own voice.
      if (busy) return detector.reset();
      const turn = detector.push(block);
      if (turn) takeTurn(() => transcribe(turn, opened.sampleRate));
      else if (detector.hearing) show("Hearing you…");
    });
    detector = new TurnDetector(opened.sampleRate);
    microphone = opened;
    ready();
  } catch (error) {
    show(`Could not use the microphone: ${describe(error)}`, true);
  }
  $("listen").disabled = false;
  update();
}

async function transcribe(blocks, sampleRate) {
  show("Transcribing…");
  const wav = toBase64(encodeWAV(blocks, sampleRate));
  try {
    return (await call("Transcribe", wav, $("language").value)).text.trim();
  } catch (error) {
    if (describe(error).includes("(no_speech)")) return "";
    throw error;
  }
}

// One request, from words to spoken answer.
async function takeTurn(getText) {
  if (busy) return;
  const times = [];
  let from = performance.now();
  const lap = (name) => {
    const now = performance.now();
    times.push(`${name} ${((now - from) / 1000).toFixed(1)} s`);
    from = now;
  };
  busy = true;
  stopped = false;
  update();
  try {
    const text = await getText();
    lap("text");
    if (text && !stopped) {
      say("you", text);
      const to = chosen();
      if (!to) throw new Error("There is no agent to ask.");
      show("Working…");
      request = crypto.randomUUID();
      const answer = await call("Ask", request, to.runner, to.agent, text).finally(() => { request = null; });
      lap("answer");
      say("agent", answer.full);
      if (!stopped) await speak(answer.spoken, () => lap("sound"));
      say("times", times.join(" · "));
    }
    ready();
  } catch (error) {
    if (stopped) ready();
    else show(describe(error), true);
  }
  playing = null;
  busy = false;
  update();
}

async function speak(text, onSound) {
  show("Speaking in a computer-generated voice…");
  // Mouthpiece needs a language: Hangul means Korean.
  const language = /[\uac00-\ud7a3]/.test(text) ? "ko" : "en";
  const audio = fromBase64(await call("Speak", text, language));
  if (stopped) return;
  playing = await play(audio);
  onSound();
  await playing.done;
}

$("listen").addEventListener("click", toggleListening);

$("stop").addEventListener("click", () => {
  stopped = true;
  playing?.stop();
  if (request) call("Interrupt", request);
});

$("compose").addEventListener("submit", (event) => {
  event.preventDefault();
  const text = $("text").value.trim();
  if (!text || $("send").disabled) return;
  $("text").value = "";
  takeTurn(async () => text);
});

Events.On("step", ({data}) => { if (data.id === request) show(data.text); });
Events.On("agents", showAgents);
$("agent").addEventListener("change", update);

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
  busy = true;
  update();
  $("listen").disabled = $("stop").disabled = true;
  $("results").replaceChildren();
  show("Checking. You will hear two short sets of tones.");
  const results = await checkComputer({
    checkEarshot: () => call("CheckEarshot"),
    checkMouthpiece: () => call("CheckMouthpiece"),
  }, onResult);
  show("Check finished.");
  busy = false;
  $("listen").disabled = false;
  update();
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
  if (startup.problem) show(`Something needs fixing: ${startup.problem}`, true);
  await showAgents();
}
