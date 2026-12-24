import test from "node:test";
import assert from "node:assert/strict";
import {Speaker} from "./speaker.mjs";

const settle = async () => { for (let i = 0; i < 20; i++) await null; };
const [A, B, C] = ["This is the first long sentence.", "This is the second long sentence.", "This is the third long sentence."];

// A speaker whose clips and sounds finish only when the test says so.
function rig(options = {}) {
  const r = {made: [], played: [], errors: [], overlap: false, ready: {}, sound: null};
  r.speaker = new Speaker({
    synth: (text) => {
      r.made.push(text);
      return new Promise((resolve, reject) => { r.ready[text] = {resolve: () => resolve(text), reject}; if (!options.slow) resolve(text); });
    },
    play: async (text) => {
      if (r.sound) r.overlap = true;
      r.played.push(text);
      let end;
      const done = new Promise((resolve) => { end = () => { r.sound = null; resolve(); }; });
      r.sound = {done, stop: end};
      return r.sound;
    },
    onError: (e) => r.errors.push(e.message),
  });
  r.finish = async () => { r.sound.stop(); await settle(); };
  return r;
}

test("plays in order and makes the next clip early", async () => {
  const r = rig();
  let sounds = 0;
  const done = r.speaker.say({text: `${A} ${B} ${C}`, onSound: () => sounds++});
  await settle();
  assert.deepEqual([r.played, r.made], [[A], [A, B]]);
  await r.finish(); await r.finish();
  assert.deepEqual([r.played, r.made], [[A, B, C], [A, B, C]]);
  assert.ok(r.speaker.speaking);
  await r.finish();
  assert.equal(await done, "done");
  assert.deepEqual([r.speaker.speaking, r.overlap, sounds], [false, false, 1]);
});

test("sound starts after the first sentence is ready", async () => {
  const r = rig({slow: true});
  r.speaker.say({text: `${A} ${B} ${C}`});
  await settle();
  assert.deepEqual([r.played, r.made], [[], [A]]);
  r.ready[A].resolve(); await settle();
  assert.deepEqual([r.played, r.made], [[A], [A, B]]);
  await r.finish(); // the second is slow
  assert.deepEqual(r.played, [A]);
  r.ready[B].resolve(); await settle();
  assert.deepEqual(r.played, [A, B]);
});

test("a failed clip is skipped", async () => {
  const r = rig({slow: true});
  const done = r.speaker.say({text: `${A} ${B} ${C}`});
  r.ready[A].resolve(); await settle();
  r.ready[B].reject(new Error("busy"));
  await r.finish();
  r.ready[C].resolve(); await settle();
  assert.deepEqual([r.played, r.errors], [[A, C], ["busy"]]);
  await r.finish();
  assert.equal(await done, "done");
});

test("stopping halfway discards late clips and can go on from there", async () => {
  const r = rig({slow: true});
  const done = r.speaker.say({text: `${A} ${B} ${C}`});
  const waiting = r.speaker.say({text: "Something else."});
  r.ready[A].resolve(); await settle();
  await r.finish();
  const cut = r.speaker.stop();
  assert.deepEqual([await done, await waiting, cut.from], ["stopped", "dropped", 1]);
  r.ready[B].resolve(); await settle();
  assert.deepEqual([r.played, r.speaker.speaking], [[A], false]);
  r.speaker.say(cut);
  await settle(); r.ready[B].resolve(); await settle();
  assert.deepEqual(r.played, [A, B]);
});

test("stopping one kind lets the rest play", async () => {
  const r = rig();
  r.speaker.say({text: A, kind: "progress"});
  r.speaker.say({text: B, kind: "answer"});
  await settle();
  r.speaker.stop((item) => item.kind === "progress"); await settle();
  assert.deepEqual([r.played, r.overlap], [[A, B], false]);
});

test("pausing goes on with the sentence that was cut, before the rest", async () => {
  const r = rig();
  const done = r.speaker.say({text: `${A} ${B}`});
  r.speaker.say({text: C});
  await settle(); await r.finish();
  r.speaker.pause(); await settle();
  assert.deepEqual([r.played, r.sound, r.speaker.speaking], [[A, B], null, false]);
  r.speaker.say({text: "Something new."}); await settle(); // waits too
  assert.equal(r.played.length, 2);
  r.speaker.resume(); await settle();
  await r.finish(); await r.finish(); await r.finish();
  assert.deepEqual([r.played, await done, r.overlap], [[A, B, B, C, "Something new."], "done", false]);
});

test("after a real interruption only the cut item is forgotten", async () => {
  const r = rig();
  const done = r.speaker.say({text: A});
  r.speaker.say({text: C});
  await settle();
  r.speaker.pause();
  assert.equal(r.speaker.dropCut().text, A);
  assert.equal(r.speaker.dropCut(), null);
  r.speaker.resume(); await settle();
  assert.deepEqual([r.played, await done, r.speaker.recent], [[A, C], "stopped", [A, C]]);
});

test("stale items are dropped and fixed phrases are made once", async () => {
  const r = rig();
  const first = r.speaker.say({text: A, fixed: true});
  const stale = r.speaker.say({text: B, fresh: () => false});
  await settle(); await r.finish();
  assert.deepEqual([await first, await stale], ["done", "dropped"]);
  r.speaker.say({text: A, fixed: true}); await settle();
  assert.deepEqual([r.made, r.played], [[A], [A, A]]);
});

test("a server that is gone is not asked for every sentence", async () => {
  const errors = [];
  const speaker = new Speaker({synth: async () => { throw new Error("gone"); }, play: async () => {}, onError: (e) => errors.push(e)});
  assert.equal(await speaker.say({text: `${A} ${B} ${C} ${A} ${B}`}), "done");
  assert.equal(errors.length, 2);
});
