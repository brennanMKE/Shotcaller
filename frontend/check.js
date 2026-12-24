import {decibels, rms} from "./audio.mjs";
import {audioContext, openMicrophone} from "./microphone.js";

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function within(promise, ms, message) {
  let timer;
  const limit = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error(message)), ms); });
  return Promise.race([promise, limit]).finally(() => clearTimeout(timer));
}

// Records near-silence, then the same length with sound playing.
async function levels(echoCancellation) {
  let blocks = [];
  const mic = await openMicrophone((b) => blocks.push(b), {echoCancellation});
  try {
    const ctx = await audioContext();
    await sleep(1500);
    blocks = [];
    await sleep(1000);
    const quiet = blocks.slice(); // more blocks arrive while the tones start
    if (!quiet.length) throw new Error("The microphone opened but sent no samples");
    // Changing notes, because noise suppression removes a steady tone.
    const tone = ctx.createOscillator();
    const gain = ctx.createGain();
    gain.gain.value = 0.25;
    for (let i = 0; i < 20; i++) tone.frequency.setValueAtTime(300 + (i * 370) % 900, ctx.currentTime + i * 0.1);
    tone.connect(gain).connect(ctx.destination);
    tone.start();
    await sleep(1000);
    blocks = [];
    await sleep(1000);
    const loud = blocks.slice();
    tone.stop();
    return {
      sampleRate: mic.sampleRate,
      echoCancellation: mic.settings.echoCancellation ?? "not reported",
      quietDB: decibels(rms(quiet)),
      playingDB: decibels(rms(loud)),
    };
  } finally {
    mic.stop();
  }
}

// Runs every check, reporting each through onResult as {name, ok, detail}.
export async function checkComputer(api, onResult) {
  const results = [];
  const run = async (name, limit, body) => {
    let result;
    try {
      const detail = await within(Promise.resolve().then(body), limit, `No answer after ${limit / 1000} s`);
      result = {name, ok: true, detail: detail ?? ""};
    } catch (error) {
      result = {name, ok: false, detail: `${error.name}: ${error.message}`};
    }
    results.push(result);
    onResult(result);
  };
  await run("Secure page", 1000, () => {
    if (!window.isSecureContext) throw new Error(`${location.origin} is not a secure context`);
    return location.origin;
  });
  // Long limit: the operating system may be asking for permission.
  await run("Microphone, echo cancellation on", 60000, () => levels(true));
  await run("Microphone, echo cancellation off", 60000, () => levels(false));
  // After the microphone: without a click, WebKitGTK keeps sound suspended
  // until a page is recording.
  await run("Audio processing", 5000, async () => {
    const ctx = await audioContext();
    // Send a known signal through the same worklet that captures speech.
    const node = new AudioWorkletNode(ctx, "capture", {numberOfOutputs: 0});
    const source = ctx.createConstantSource();
    source.offset.value = 0.5;
    const block = new Promise((resolve) => {
      node.port.onmessage = (e) => { if (e.data.at(-1) === 0.5) resolve(e.data); };
    });
    source.connect(node);
    source.start();
    try { return {sampleRate: ctx.sampleRate, blockSize: (await block).length}; } finally { source.stop(); }
  });
  await run("Earshot", 15000, api.checkEarshot);
  await run("Mouthpiece", 15000, api.checkMouthpiece);
  return results;
}
