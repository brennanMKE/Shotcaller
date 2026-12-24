// The listener and the conversation together: whatever a person does, the voice
// goes on and the next words arrive.
import test from "node:test";
import assert from "node:assert/strict";
import {Conversation} from "./conversation.mjs";
import {Speaker} from "./speaker.mjs";
import {Listener} from "./talk.mjs";

const rate = 1000;
const settle = async () => { for (let i = 0; i < 80; i++) await null; };

async function rig() {
  const r = {asked: [], said: [], pending: [], feed: null};
  const speaker = new Speaker({synth: async (text) => text, play: async (text) => { r.said.push(text); return {done: Promise.resolve(), stop() {}}; }});
  const agent = {runner: "local", agent: "Elliot", online: true};
  let id = 0;
  r.talk = new Conversation({speaker, agents: () => [agent], selected: () => agent, interrupt() {}, setTimer: () => 0, clearTimer() {}, newID: () => String(++id),
    ask: async (run) => { r.asked.push(run.text); return {spoken: "Done.", full: "Done."}; }});
  r.listener = new Listener({
    open: async (onBlock) => { r.feed = onBlock; return {sampleRate: rate, stop() {}}; },
    transcribe: () => new Promise((resolve, reject) => r.pending.push({resolve, reject})),
    onTurn: (text, ended) => r.talk.turn(text, ended), onHearing: (state) => r.talk.hear(state), onPartial: (partial) => r.talk.set({partial}),
    deaf: () => false,
  });
  r.sound = async (seconds, level) => { for (let i = 0; i < seconds * 50; i++) { r.feed(new Float32Array(rate / 50).fill(level)); await settle(); } };
  r.speak = () => r.sound(1, 0.2);
  r.quiet = (seconds = 0.8) => r.sound(seconds, 0.001);
  r.text = async (text) => { r.pending.shift()?.resolve(text); await settle(); };
  r.fail = async () => { r.pending.shift().reject(Object.assign(new Error("no"), {code: "unauthorized"})); await settle(); };
  r.retry = async () => { r.talk.retry(); await settle(); };
  r.discard = async () => { if (!r.talk.hearing) r.talk.forget(); r.listener.discard(); await settle(); };
  r.stop = async () => { r.listener.stop(); await settle(); };
  // Whether everything still works, and what was asked before.
  r.works = async (want) => {
    await settle();
    assert.deepEqual([r.asked, r.talk.finishing, r.talk.partial], [want, 0, ""]);
    await r.stop();
    r.said.length = 0;
    r.talk.say("Typed"); await settle();
    assert.deepEqual(r.said, ["Done."], "the voice goes on");
    await r.listener.start();
    await r.speak(); await r.quiet(); await r.text("Later."); await r.quiet(3);
    assert.deepEqual([r.asked.at(-1), r.talk.phase], ["Later.", "idle"]);
  };
  await r.listener.start();
  return r;
}

test("done, then stop before the text is there", async () => {
  const r = await rig();
  await r.speak(); r.listener.finish(); await r.stop(); await r.text("Run it.");
  await r.works(["Run it."]);
});
test("done, and speaking on", async () => {
  const r = await rig();
  await r.speak(); r.listener.finish(); await r.speak(); await r.text("One."); await r.quiet(); await r.text("Two."); await r.quiet();
  await r.works(["One.", "Two."]);
});
test("done in a pause leaves no words behind", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); r.listener.finish(); await r.text("Say it."); await r.quiet(3);
  await r.works(["Say it."]);
});
test("a failure, more words, stop, and try again", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail();
  await r.speak(); await r.stop(); await r.retry(); await r.text("One.");
  await r.works(["One."]);
});
test("a failure, more words, discard", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail(); await r.speak(); await r.discard(); r.pending = [];
  assert.equal(r.talk.unheard, false);
  await r.works([]);
});
test("a failure, then only noise, and try again", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail();
  await r.speak(); await r.quiet(); await r.text(""); await r.text(""); await r.quiet(3); await r.retry();
  await r.works([]);
});
test("a failure, try again, and stop, with a text that looks unfinished", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail(); await r.retry(); await r.stop(); await r.text("One and");
  await r.works(["One and"]);
});
test("a failure, try again, more words, and stop", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail(); await r.retry(); await r.speak(); await r.stop(); await r.text("One.");
  await r.works(["One."]);
});
test("two failures after done", async () => {
  const r = await rig();
  await r.speak(); r.listener.finish(); await r.speak(); r.listener.finish(); await r.fail(); await r.retry(); await r.text("One."); await r.text("Two.");
  await r.works(["One.", "Two."]);
});
test("stopping in the middle of a sentence", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.text("Half and"); await r.speak(); await r.stop();
  await r.works([]);
});
test("discarding the next words keeps the turn that was sent", async () => {
  const r = await rig();
  await r.speak(); r.listener.finish(); await r.speak(); await r.quiet(); await r.discard(); await r.text("One."); await r.text("Two."); await r.quiet(3);
  await r.works(["One."]);
});
test("a failure after discarding the next words", async () => {
  const r = await rig();
  await r.speak(); r.listener.finish(); await r.speak(); await r.discard(); await r.fail(); await r.retry(); await r.text("One.");
  await r.works(["One."]);
});
test("a failure, stop, and new words", async () => {
  const r = await rig();
  await r.speak(); await r.quiet(); await r.fail(); await r.stop(); await r.listener.start();
  await r.speak(); await r.quiet(); await r.text("Two."); await r.quiet();
  assert.equal(r.talk.unheard, true);
  await r.retry(); await r.text("One.");
  await r.works(["Two.", "One."]);
});
test("two held turns fail", async () => {
  const r = await rig();
  for (let i = 0; i < 2; i++) { await r.listener.press(); await r.speak(); r.listener.release(); await settle(); await r.fail(); }
  await r.retry(); await r.text("One."); assert.equal(r.talk.unheard, true); await r.retry(); await r.text("Two.");
  await r.works(["One.", "Two."]);
});
test("the microphone is lost while a button is held", async () => {
  const r = await rig();
  await r.listener.press(); await r.speak(); await r.stop(); await r.text("One.");
  await r.works(["One."]);
});
