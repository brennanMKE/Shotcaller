import test from "node:test";
import assert from "node:assert/strict";
import {Listener} from "./talk.mjs";

const rate = 1000;
function rig() {
  const r = {turns: [], hearing: [], speaking: false, open: 0, feed: null, slow: null};
  r.listener = new Listener({
    open: async (onBlock) => {
      if (r.slow) await r.slow;
      r.open++;
      r.feed = onBlock;
      return {sampleRate: rate, stop: () => { r.open--; }};
    },
    onTurn: (blocks) => r.turns.push(blocks.reduce((n, b) => n + b.length, 0) / rate),
    onHearing: (on) => { if (r.hearing.at(-1) !== on) r.hearing.push(on); },
    deaf: () => r.speaking,
  });
  r.sound = (seconds, level) => { for (let i = 0; i < seconds * 50; i++) r.feed(new Float32Array(rate / 50).fill(level)); };
  return r;
}

test("listening gives a turn after a pause", async () => {
  const r = rig();
  assert.equal(await r.listener.start(), true);
  r.sound(1, 0.001); r.sound(1, 0.2); r.sound(2, 0.001);
  assert.deepEqual([r.turns.length, r.hearing.slice(0, 2)], [1, [false, true]]);
  r.listener.stop();
  assert.deepEqual([r.open, r.hearing.at(-1)], [0, false]);
});

test("the app's own voice and its last echo are ignored", async () => {
  const r = rig();
  await r.listener.start();
  r.speaking = true; r.sound(3, 0.2);
  r.speaking = false; r.sound(0.2, 0.2); r.sound(3, 0.001);
  assert.deepEqual([r.turns, r.hearing], [[], [false]]);
});

test("a turn can be ended or discarded by hand", async () => {
  const r = rig();
  await r.listener.start();
  r.sound(1, 0.2);
  r.listener.finish(); r.listener.finish();
  assert.equal(r.turns.length, 1);
  r.sound(1, 0.2); r.listener.discard(); r.sound(2, 0.001);
  assert.deepEqual([r.turns.length, r.hearing.at(-1), r.open], [1, false, 1]);
  await r.listener.press();
  r.sound(1, 0.2); r.listener.discard();
  assert.deepEqual([r.listener.release(), r.turns.length, r.open], [false, 1, 0]);
});

test("holding a button records only while it is held", async () => {
  const r = rig();
  await r.listener.press();
  assert.deepEqual([r.open, r.hearing], [1, [true]]);
  r.sound(1, 0.001);
  assert.equal(r.listener.release(), true);
  assert.deepEqual([r.turns, r.open], [[1], 0]);
});

test("a short press sends nothing", async () => {
  const r = rig();
  await r.listener.press();
  r.sound(0.1, 0.2);
  assert.equal(r.listener.release(), false);
  assert.deepEqual([r.turns, r.open, r.hearing], [[], 0, [true, false]]);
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
