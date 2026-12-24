import test from "node:test";
import assert from "node:assert/strict";
import {Listener} from "./talk.mjs";

const rate = 1000;
const settle = async () => { for (let i = 0; i < 40; i++) await null; };
const failure = (code) => Object.assign(new Error(code), {code});

// A listener that hears made-up sound; texts are the transcripts in order.
function rig(texts = []) {
  const r = {turns: [], hearing: [], partial: [], sent: [], speaking: false, open: 0, feed: null, slow: null, clock: 0, again: null};
  r.listener = new Listener({
    open: async (onBlock) => {
      if (r.slow) await r.slow;
      r.open++;
      r.feed = onBlock;
      return {sampleRate: rate, stop: () => { r.open--; }};
    },
    transcribe: async (blocks, sampleRate) => {
      assert.equal(sampleRate, rate);
      r.sent.push(Math.round(blocks.reduce((n, b) => n + b.length, 0) / rate * 10) / 10);
      const text = texts.shift();
      if (text instanceof Error) throw text;
      return text;
    },
    onTurn: (text, ended) => {
      r.again = text;
      r.ended = ended;
      text().then((t) => r.turns.push(t), (e) => r.turns.push(e.code));
    },
    onHearing: (state) => { if (r.hearing.at(-1) !== state) r.hearing.push(state); },
    onPartial: (text) => r.partial.push(text),
    deaf: () => r.speaking, now: () => r.clock,
  });
  r.sound = async (seconds, level) => {
    for (let i = 0; i < Math.round(seconds * 50); i++) {
      r.clock += 20;
      r.feed(new Float32Array(rate / 50).fill(level));
      await settle();
    }
  };
  r.retry = async () => { r.again().then((t) => r.turns.push(t), (e) => r.turns.push(e.code)); await settle(); };
  return r;
}

test("listening gives a turn after a pause", async () => {
  const r = rig(["Run the tests."]);
  assert.equal(await r.listener.start(), true);
  await r.sound(1, 0.001); await r.sound(1, 0.2); await r.sound(0.8, 0.001);
  assert.deepEqual([r.turns, r.partial, r.hearing], [[], ["Run the tests."], [false, "speaking", "transcribing", "waiting"]]);
  await r.sound(0.2, 0.001);
  assert.deepEqual([r.turns, r.hearing.at(-1), r.sent], [["Run the tests."], false, [1.9]]);
  assert.ok(Math.abs(r.ended - 2000) <= 40, `${r.ended}`);
  r.listener.stop();
  assert.deepEqual([r.open, r.hearing.at(-1)], [0, false]);
});

test("the wait for more, and ending turns by hand, can change while listening", async () => {
  const r = rig(["Take the first file and", "delete it.", "Now the", "second."]);
  await r.listener.start();
  await r.sound(0.1, 0.001);
  r.listener.wait = () => 2; r.listener.tune();
  await r.sound(1, 0.2); await r.sound(2, 0.001); await r.sound(1, 0.2); await r.sound(3, 0.001);
  assert.deepEqual(r.turns, ["Take the first file and delete it."]);
  r.listener.automatic = () => false; r.listener.tune();
  await r.sound(1, 0.2); await r.sound(20, 0.001); await r.sound(1, 0.2);
  assert.equal(r.turns.length, 1);
  r.listener.finish(); r.listener.stop(); // the second press of the button
  await r.sound(0, 0); await new Promise(setImmediate);
  assert.deepEqual(r.turns.slice(1), ["Now the second."]);
});

test("a noise is no turn", async () => {
  const r = rig([failure("no_speech")]);
  await r.listener.start();
  await r.sound(1, 0.2); await r.sound(2, 0.001);
  assert.deepEqual([r.turns, r.hearing.at(-1)], [[], false]);
});

test("the app's own voice and its last echo are ignored", async () => {
  const r = rig();
  await r.listener.start();
  r.speaking = true; await r.sound(3, 0.2);
  r.speaking = false; await r.sound(0.2, 0.2); await r.sound(3, 0.001);
  assert.deepEqual([r.turns, r.hearing, r.sent], [[], [false], []]);
});

test("a turn can be ended or discarded by hand", async () => {
  const r = rig(["One", "Two", "Three"]);
  await r.listener.start();
  await r.sound(1, 0.2);
  r.listener.finish(); r.listener.finish(); await settle();
  assert.deepEqual(r.turns, ["One"]);
  await r.sound(1, 0.2); r.listener.discard(); await r.sound(2, 0.001);
  assert.deepEqual([r.turns.length, r.hearing.at(-1), r.open], [1, false, 1]);
  await r.listener.press();
  await r.sound(1, 0.2); r.listener.discard();
  assert.deepEqual([r.listener.release(), r.turns.length, r.open], [false, 1, 0]);
});

test("stopping sends a sentence that was complete, and forgets half a one", async () => {
  const r = rig(["One and", "Two"]);
  await r.listener.start();
  await r.sound(1, 0.2); await r.sound(1, 0.001);
  r.listener.stop(); await settle();
  assert.deepEqual([r.turns, r.open], [["One and"], 0]);
  await r.listener.start();
  await r.sound(1, 0.2);
  r.listener.stop(); await settle();
  assert.equal(r.turns.length, 1);
});

test("a turn that failed can be tried again, also after stopping", async () => {
  const r = rig([failure("unauthorized"), failure("unauthorized"), "One"]);
  await r.listener.start();
  await r.sound(1, 0.2); await r.sound(0.7, 0.001);
  assert.deepEqual([r.turns, r.hearing.at(-1)], [["unauthorized"], false]);
  await r.sound(3, 0.001);
  assert.equal(r.turns.length, 1);
  await r.retry();
  r.listener.stop();
  await r.retry();
  assert.deepEqual(r.turns, ["unauthorized", "unauthorized", "One"]);
});

test("saying more tries a failed turn again", async () => {
  const r = rig([failure("unauthorized"), "One,", "two."]);
  await r.listener.start();
  await r.sound(1, 0.2); await r.sound(2, 0.001); await r.sound(1, 0.2); await r.sound(2, 0.001);
  assert.deepEqual(r.turns, ["unauthorized", "One, two."]);
});

test("a failed turn can be discarded", async () => {
  const r = rig([failure("unauthorized"), "Two."]);
  await r.listener.start();
  await r.sound(1, 0.2); await r.sound(2, 0.001);
  r.listener.discard();
  await r.sound(1, 0.2); await r.sound(2, 0.001);
  assert.deepEqual(r.turns, ["unauthorized", "Two."]);
});

test("holding a button records only while it is held", async () => {
  const r = rig(["Held"]);
  await r.listener.press();
  assert.deepEqual([r.open, r.hearing], [1, ["speaking"]]);
  await r.sound(1, 0.001);
  assert.equal(r.listener.release(), true); await settle();
  assert.deepEqual([r.turns, r.sent, r.open], [["Held"], [1], 0]);
});

test("a short press sends nothing", async () => {
  const r = rig();
  await r.listener.press();
  await r.sound(0.1, 0.2);
  assert.equal(r.listener.release(), false);
  assert.deepEqual([r.turns, r.open, r.hearing], [[], 0, ["speaking", false]]);
});

test("a press that ends before the microphone opens leaves it closed", async () => {
  const r = rig();
  let ready;
  r.slow = new Promise((resolve) => { ready = resolve; });
  const pressed = r.listener.press();
  r.listener.release();
  ready();
  assert.deepEqual([await pressed, r.open, r.turns, r.hearing], [false, 0, [], [false]]);
});
