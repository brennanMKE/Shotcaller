import test from "node:test";
import assert from "node:assert/strict";
import {looksFinished, TurnController} from "./controller.mjs";
import {TranscriptionQueue} from "./queue.mjs";
import {Segmenter} from "./segmenter.mjs";

const rate = 16000;
const settle = async () => { for (let i = 0; i < 30; i++) await null; };
const failure = (code, retryAfter) => Object.assign(new Error(code), {code, retryAfter});

// Makes sound from parts of [seconds, level].
function sound(...parts) {
  const out = new Float32Array(Math.round(parts.reduce((n, [s]) => n + s, 0) * rate));
  let at = 0;
  for (const [s, level] of parts) for (const end = at + Math.round(s * rate); at < end; at++) out[at] = at % 2 ? level : -level;
  return out;
}

function split(samples, {block = 320, flush = false, ...options} = {}) {
  const r = {segments: [], starts: [], noises: 0};
  const s = new Segmenter(rate, {onSegment: (x) => r.segments.push(x), onSpeechStart: (at) => r.starts.push(at), onNoise: () => r.noises++, ...options});
  for (let at = 0; at < samples.length; at += block) s.push(samples.subarray(at, at + block));
  if (flush) s.flush();
  return Object.assign(r, {segmenter: s});
}
const near = (a, b, by = 0.05) => assert.ok(Math.abs(a - b) <= by, `${a} is not near ${b}`);

test("silence and steady noise have no speech, and are not kept", () => {
  const r = split(sound([5, 0], [60, 0.006]));
  assert.deepEqual([r.segments, r.starts], [[], []]);
  assert.ok(r.segmenter.frames.length <= 16);
});

test("two sentences are two segments, with the sound from before them", () => {
  const samples = sound([2, 0], [1, 0.1], [1, 0], [2, 0.1], [2, 0]);
  const {segments, starts} = split(samples);
  assert.equal(segments.length, 2);
  near(segments[0].start, 1.7); near(segments[0].end, 3.6); near(segments[1].start, 3.7); near(segments[1].end, 6.6);
  near(starts[0], 1.7);
  for (const s of segments) assert.deepEqual(s.samples, samples.slice(Math.round(s.start * rate), Math.round(s.end * rate)));
});

test("a short dip stays in the sentence, and a click is dropped", () => {
  assert.equal(split(sound([1, 0], [1, 0.1], [0.4, 0], [1, 0.1], [1, 0])).segments.length, 1);
  const r = split(sound([1, 0], [0.1, 0.3], [2, 0]));
  assert.deepEqual([r.segments, r.starts, r.noises], [[], [], 1]);
});

test("70 seconds of sound are cut at quiet places, and nothing is lost or repeated", () => {
  const samples = sound([27, 0.1], [0.1, 0.05], [42.9, 0.1]).map((x, i) => x * (1 + (i % 977) / 5000));
  const {segments} = split(samples, {flush: true});
  assert.equal(segments.length, 3);
  near(segments[0].end, 27.05, 0.1);
  const all = segments.flatMap((s) => [...s.samples]);
  assert.equal(all.length, samples.length);
  assert.ok(all.every((x, i) => x === samples[i]));
  for (const s of segments) assert.ok(s.samples.length <= 30 * rate);
});

test("the size of the blocks makes no difference", () => {
  const samples = sound([1, 0.001], [1, 0.1], [1, 0.001], [1.3, 0.1], [1, 0.001]);
  const want = split(samples).segments;
  for (const block of [1, 128, 441, 5000, samples.length]) assert.deepEqual(split(samples, {block}).segments, want);
});

test("flush gives what is there, and reset forgets it", () => {
  const r = split(sound([1, 0], [1, 0.1]), {flush: true});
  assert.equal(r.segments.length, 1);
  r.segmenter.push(sound([1, 0.1])); r.segmenter.reset(); r.segmenter.push(sound([2, 0]));
  assert.equal(r.segments.length, 1);
});

// A queue whose requests and timers are under the test's control.
function queue(options) {
  const r = {asked: [], texts: [], errors: [], full: [], timers: []};
  r.queue = new TranscriptionQueue({
    transcribe: (segment, {signal}) => new Promise((resolve, reject) => { r.asked.push({name: segment.name, resolve, reject, signal}); }),
    onText: (text, segment) => r.texts.push([segment.name, text]), onError: (e) => r.errors.push(e.code), onFull: (f) => r.full.push(f),
    setTimer: (fn, ms) => { r.timers.push({fn, ms}); return r.timers.length; }, clearTimer: () => { r.timers = []; }, ...options,
  });
  r.add = (name, seconds = 1) => r.queue.add({name, start: 0, end: seconds});
  r.tick = async () => { r.timers.shift().fn(); await settle(); };
  return r;
}

test("one request at a time, in order, and no speech is an empty text", async () => {
  const r = queue();
  r.add("a"); r.add("b"); r.add("c"); await settle();
  assert.equal(r.asked.length, 1);
  r.asked[0].resolve(" One. "); await settle();
  r.asked[1].reject(failure("no_speech")); await settle();
  r.asked[2].resolve("Three."); await settle();
  assert.deepEqual([r.texts, r.queue.pending, r.errors], [[["a", "One."], ["b", ""], ["c", "Three."]], 0, []]);
});

test("a busy server is asked again, later each time", async () => {
  const r = queue({attempts: 4});
  r.add("a"); await settle();
  r.asked[0].reject(failure("busy")); await settle();
  assert.equal(r.timers[0].ms, 500); await r.tick();
  r.asked[1].reject(failure("unavailable", 7)); await settle();
  assert.equal(r.timers[0].ms, 7000); await r.tick();
  r.asked[2].resolve("Yes."); await settle();
  assert.deepEqual([r.texts, r.errors], [[["a", "Yes."]], []]);
});

test("a final failure keeps the piece until someone decides", async () => {
  const r = queue({attempts: 2});
  r.add("a"); r.add("b"); await settle();
  r.asked[0].reject(failure("network")); await settle(); await r.tick();
  r.asked[1].reject(failure("network")); await settle();
  assert.deepEqual([r.errors, r.timers.length, r.asked.length], [["network"], 0, 2]);
  r.queue.retry(); await settle();
  r.asked[2].reject(failure("unauthorized")); await settle();
  assert.deepEqual([r.errors, r.timers.length], [["network", "unauthorized"], 0]); // not tried again by itself
  r.queue.skip(); await settle();
  assert.deepEqual([r.texts, r.asked.at(-1).name], [[["a", ""]], "b"]);
});

test("cancel aborts, and a late text is ignored", async () => {
  const r = queue();
  r.add("a"); r.add("b"); await settle();
  r.queue.cancel();
  assert.equal(r.asked[0].signal.aborted, true);
  r.asked[0].resolve("Late."); await settle();
  assert.deepEqual([r.texts, r.queue.pending], [[], 0]);
  r.add("c"); await settle();
  assert.equal(r.asked.at(-1).name, "c");
});

test("the waiting audio is limited", async () => {
  const r = queue({limit: 10});
  assert.deepEqual([r.add("a", 6), r.add("b", 5), r.full], [true, false, [true]]);
  await settle(); r.asked[0].resolve("x"); await settle();
  assert.deepEqual([r.add("c", 5), r.full], [true, [true, false]]);
});

// A controller that hears made-up sound; texts are the answers in order.
function controller(texts, options = {}) {
  const r = {turns: [], partial: [], events: [], asked: 0, slow: null};
  r.turn = new TurnController({sampleRate: rate, queue: {attempts: 1},
    transcribe: async () => {
      const text = texts[r.asked++];
      if (r.slow) await r.slow;
      if (text instanceof Error) throw text;
      return text;
    },
    onTurn: (text) => { r.turns.push(text); r.events.push("turn"); }, onPartial: (t) => r.partial.push(t), onSpeechStart: () => r.events.push("start"),
    onSpeechEnd: (why) => r.events.push(why), onEmpty: () => r.events.push("empty"), onError: (e) => r.events.push(e.code), ...options});
  // Lets the texts arrive after each 20 ms of sound.
  r.hear = async (...parts) => { const s = sound(...parts); for (let at = 0; at < s.length; at += 320) { r.turn.push(s.subarray(at, at + 320)); await settle(); } };
  return r;
}

test("one sentence and silence are one turn", async () => {
  const r = controller(["Run the tests."]);
  await r.hear([1, 0], [1, 0.1], [1.1, 0]);
  assert.deepEqual([r.turns, r.partial], [[], ["Run the tests."]]);
  await r.hear([0.2, 0]);
  assert.deepEqual([r.turns, r.events, r.turn.open], [["Run the tests."], ["start", "pause", "turn"], false]);
  await r.hear([5, 0]);
  assert.equal(r.turns.length, 1);
});

test("a pause to think is part of the turn", async () => {
  const r = controller(["Take the first file and", "delete it."]);
  await r.hear([1, 0.1], [2, 0], [1, 0.1], [2, 0]);
  assert.deepEqual([r.turns, r.partial], [["Take the first file and delete it."], ["Take the first file and", "Take the first file and delete it."]]);
});

test("unfinished text waits longer", async () => {
  const r = controller(["Take the first file and"]);
  await r.hear([1, 0.1], [2.4, 0]);
  assert.equal(r.turns.length, 0);
  await r.hear([0.2, 0]);
  assert.equal(r.turns.length, 1);
});

test("a slow transcription delays the turn, and speech meanwhile belongs to it", async () => {
  const r = controller(["One.", "Two."]);
  let ready; r.slow = new Promise((resolve) => { ready = resolve; });
  await r.hear([1, 0.1], [2, 0], [1, 0.1], [3, 0]);
  assert.deepEqual([r.turns, r.turn.transcribing], [[], true]);
  ready(); await settle();
  assert.deepEqual(r.turns, ["One. Two."]);
});

test("two turns, and noise alone gives none", async () => {
  const r = controller(["One.", "Two.", ""]);
  await r.hear([1, 0.1], [2, 0], [1, 0.1], [2, 0]);
  assert.deepEqual(r.turns, ["One.", "Two."]);
  r.events.length = 0;
  await r.hear([1, 0.1], [3, 0]);
  assert.deepEqual([r.turns.length, r.events], [2, ["start", "pause", "noise", "empty"]]);
});

test("finish and cancel", async () => {
  const r = controller(["One.", "Two."]);
  await r.hear([1, 0.1]);
  r.turn.finish(); await settle();
  assert.deepEqual(r.turns, ["One."]);
  await r.hear([1, 0.1], [0.7, 0]);
  r.turn.cancel(); await r.hear([3, 0]);
  assert.deepEqual([r.turns, r.turn.open], [["One."], false]);
  r.turn.finish(); await settle(); // nothing to end
  assert.equal(r.turns.length, 1);
});

test("a piece that fails holds the turn", async () => {
  const r = controller(["First,", failure("unavailable"), "second."]);
  await r.hear([1, 0.1], [0.8, 0], [1, 0.1], [4, 0]);
  assert.deepEqual([r.turns, r.events.at(-1), r.turn.open], [[], "unavailable", true]);
  r.turn.retry(); await settle(); await r.hear([0.1, 0]);
  assert.deepEqual(r.turns, ["First, second."]);
});

test("the client's own sound is ignored", async () => {
  const r = controller(["One.", "Two."]);
  await r.hear([0.5, 0.1]);
  r.turn.ignore(true);
  await r.hear([3, 0.2]);
  assert.deepEqual([r.turns, r.events, r.asked, r.turn.open], [[], ["start", "ignored"], 0, false]);
  r.turn.ignore(false);
  await r.hear([1, 0], [1, 0.1], [2, 0]);
  assert.deepEqual(r.turns, ["One."]);
});

test("a client can judge the text itself, also slowly", async () => {
  let decide; const r = controller(["Hello"], {finished: () => new Promise((resolve) => { decide = resolve; })});
  await r.hear([1, 0.1], [1.5, 0]);
  assert.equal(r.turns.length, 0);
  decide(true); await settle();
  assert.deepEqual(r.turns, ["Hello"]);
});

test("what looks finished", () => {
  for (const t of ["Yes.", "Is it ready?", "He said \"no.\"", "네.", "테스트를 실행해 주세요."]) assert.ok(looksFinished(t), t);
  for (const t of ["Take this and.", "First,", "Well...", "Um.", "그리고.", "Take this", "음."]) assert.ok(!looksFinished(t), t);
});
