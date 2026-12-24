import test from "node:test";
import assert from "node:assert/strict";
import {TurnDetector} from "./turn.mjs";

const rate = 16000;
// Pushes seconds of sound in 20 ms blocks and returns the turns that ended.
function feed(detector, parts) {
  const turns = [];
  for (const [seconds, level] of parts) {
    for (let i = 0; i < Math.round(seconds * 50); i++) {
      const turn = detector.push(new Float32Array(rate / 50).map((_, j) => j % 2 ? level : -level));
      if (turn) turns.push(turn.length / 50);
    }
  }
  return turns;
}

test("silence and steady noise are not turns", () => {
  assert.deepEqual(feed(new TurnDetector(rate), [[5, 0], [20, 0.005]]), []);
});
test("a click is not a turn", () => {
  assert.deepEqual(feed(new TurnDetector(rate), [[1, 0], [0.1, 0.3], [3, 0]]), []);
});
test("speech then silence is one turn with sound from before it", () => {
  const [seconds, ...rest] = feed(new TurnDetector(rate), [[2, 0], [2, 0.1], [3, 0]]);
  assert.deepEqual(rest, []);
  assert.ok(Math.abs(seconds - 3.5) < 0.1, `${seconds} s`);
});
test("a short pause stays in the turn, a long one ends it", () => {
  assert.equal(feed(new TurnDetector(rate), [[1, 0.1], [0.8, 0], [1, 0.1], [2, 0]]).length, 1);
  assert.equal(feed(new TurnDetector(rate), [[1, 0.1], [2, 0], [1, 0.1], [2, 0]]).length, 2);
});
test("endless sound is cut", () => {
  const [seconds, ...rest] = feed(new TurnDetector(rate, {longest: 5}), [[5.5, 0.1]]);
  assert.deepEqual(rest, []);
  assert.ok(Math.abs(seconds - 5) < 0.05, `${seconds} s`);
});
