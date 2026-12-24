import test from "node:test";
import assert from "node:assert/strict";
import {Conversation} from "./conversation.mjs";
import {Speaker} from "./speaker.mjs";
import {activity} from "./phrases.mjs";

const settle = async () => { for (let i = 0; i < 40; i++) await null; };
const failure = (message, code) => Object.assign(new Error(message), {cause: {code}});

// Everything around the conversation is under the test's control.
function rig(options) {
  const r = {played: [], chimes: 0, interrupted: [], runs: {}, timers: [], sound: null, clock: 0};
  const speaker = new Speaker({
    synth: async (text) => text,
    play: async (text) => {
      assert.equal(r.sound, null, "sounds overlap");
      r.played.push(text);
      let end;
      const done = new Promise((resolve) => { end = () => { r.sound = null; resolve(); }; });
      return r.sound = {done, stop: end};
    },
    onChange: () => {},
  });
  let id = 0;
  r.talk = new Conversation({
    speaker, options,
    ask: (run) => new Promise((resolve, reject) => { r.runs[run.id] = {resolve, reject}; }),
    interrupt: (i) => r.interrupted.push(i),
    chime: () => r.chimes++,
    setTimer: (fn, ms) => { const t = {fn, at: r.clock + ms}; r.timers.push(t); return t; },
    clearTimer: (t) => { r.timers = r.timers.filter((x) => x !== t); },
    now: () => r.clock,
    newID: () => String(++id),
  });
  r.after = async (seconds) => {
    const end = r.clock + seconds * 1000;
    for (let t; (t = r.timers.filter((x) => x.at <= end).sort((a, b) => a.at - b.at)[0]);) {
      r.timers = r.timers.filter((x) => x !== t);
      r.clock = t.at;
      t.fn();
      await settle();
      if (r.sound) { r.sound.stop(); await settle(); }
    }
    r.clock = end;
  };
  r.answer = async (n, spoken = "All done.") => { r.runs[n].resolve({spoken, full: `Full: ${spoken}`}); await settle(); };
  r.finish = async () => { r.sound.stop(); await settle(); };
  return r;
}

test("a request, its answer, and the phases", async () => {
  const r = rig();
  assert.equal(r.talk.phase, "idle");
  r.talk.set({microphone: "on"});
  assert.equal(r.talk.phase, "listening");
  r.talk.set({hearing: true});
  assert.equal(r.talk.phase, "hearing");
  r.talk.set({hearing: false, finishing: true});
  assert.equal(r.talk.phase, "finishing turn");
  r.talk.set({finishing: false});
  r.talk.request("hi", "a");
  assert.deepEqual([r.talk.phase, r.chimes], ["working", 1]);
  await r.answer(1);
  assert.deepEqual([r.talk.phase, r.played, r.talk.runs[0].answer], ["speaking", ["All done."], "Full: All done."]);
  await r.finish();
  assert.equal(r.talk.phase, "listening");
});

test("long work gives limited progress and then the answer", async () => {
  const r = rig();
  r.talk.request("run the tests", "a");
  await r.after(40);
  assert.deepEqual(r.played, []);
  for (let i = 0; i < 50; i++) r.talk.step("1", `Running go test ./pkg${i}`);
  await r.after(140); // 180 s in all
  assert.deepEqual(r.played, Array(3).fill("Still working. I'm running commands."));
  await r.answer(1);
  assert.equal(r.played.at(-1), "All done.");
  await r.finish(); await r.after(600);
  assert.equal(r.played.length, 4);
});

test("an answer waits for a progress line that is playing", async () => {
  const r = rig();
  r.talk.request("테스트 해 줘", "a");
  r.clock = 45000; r.timers.pop().fn(); await settle();
  await r.answer(1, "끝났습니다.");
  assert.deepEqual(r.played, ["아직 작업하고 있어요."]);
  await r.finish();
  assert.equal(r.played[1], "끝났습니다.");
});

test("progress can be turned off", async () => {
  const r = rig({progress: false});
  r.talk.request("run the tests", "a");
  await r.after(600);
  assert.deepEqual(r.played, []);
});

test("silence while speaking keeps the answer and offers it again", async () => {
  const r = rig();
  r.talk.request("one", "a");
  r.talk.request("two", "b");
  await r.answer(1);
  r.talk.stopSpeaking(); await settle();
  assert.deepEqual([r.talk.phase, r.interrupted, r.talk.runs[0].answer], ["working", [], "Full: All done."]);
  r.talk.sayAgain(); await settle();
  assert.deepEqual([r.played, r.talk.replay], [["All done.", "All done."], null]);
  await r.finish();
  await r.answer(2, "The second one."); // the other agent was not stopped
  assert.equal(r.played.at(-1), "The second one.");
});

test("stopping the agent while it works", async () => {
  const r = rig();
  const over = r.talk.request("one", "a");
  r.talk.stopAgents(); r.talk.stopAgents();
  assert.deepEqual([r.interrupted, r.talk.runs[0].state], [["1"], "stopping"]);
  r.runs[1].reject(failure("stopped", "interrupted")); await over;
  assert.deepEqual([r.talk.runs[0].state, r.talk.phase, r.played, r.timers], ["stopped", "idle", [], []]);
  r.talk.request("two", "a"); await r.answer(2); // the conversation goes on
  assert.deepEqual(r.played, ["All done."]);
});

test("a late answer from a stopped run has no effect", async () => {
  const r = rig();
  const over = r.talk.request("one", "a");
  r.talk.stopAgents();
  await r.answer(1); await over;
  assert.deepEqual([r.played, r.talk.runs[0].answer], [[], undefined]);
  assert.equal(r.talk.phase, "idle");
});

test("stopping the agent while another answer is spoken does not silence it", async () => {
  const r = rig();
  r.talk.request("one", "a"); r.talk.request("two", "b");
  await r.answer(1);
  r.talk.stopAgents();
  assert.deepEqual([r.interrupted, r.talk.phase], [["2"], "speaking"]);
  r.talk.stopSpeaking();
  r.talk.stopAgents(); // nothing left to stop
  assert.deepEqual(r.interrupted, ["2"]);
});

test("failures are spoken and shown", async () => {
  for (const [code, said] of [["offline", "I lost the connection to that computer."], ["failed", "That didn't work. The details are on the screen."], ["interrupted", "Stopped."]]) {
    const r = rig();
    const over = r.talk.request("one", "a");
    r.runs[1].reject(failure("why", code)); await over; await settle();
    assert.deepEqual([r.played, r.talk.runs[0].error], [[said], "why"]);
  }
});

test("steps become a kind of work", () => {
  assert.deepEqual(["Reading /a/b.go", "Running go test", "Editing x", "Searching for y", "", "Thinking"].map(activity),
    ["reading", "running", "editing", "searching", "working", "working"]);
});
