import test from "node:test";
import assert from "node:assert/strict";
import {Conversation} from "./conversation.mjs";
import {Speaker} from "./speaker.mjs";
import {activity} from "./phrases.mjs";

const settle = async () => { for (let i = 0; i < 40; i++) await null; };
const failure = (message, code) => Object.assign(new Error(message), {cause: {code}});

// Everything around the conversation is under the test's control.
const team = ["Elliot", "Mina"].map((agent) => ({runner: "desk", agent, online: true}));
const [elliot, mina] = team;

function rig(options, agents = team) {
  const r = {played: [], chimes: 0, interrupted: [], runs: {}, timers: [], sound: null, clock: 0, selected: agents[0]};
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
    speaker, options, agents: () => agents, selected: () => r.selected, select: (a) => { r.selected = agents.find((x) => x.agent === a.agent); },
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
  r.talk.hear(true);
  assert.equal(r.talk.phase, "hearing");
  let heard;
  const turn = r.talk.turn(() => new Promise((resolve) => { heard = resolve; }));
  assert.equal(r.talk.phase, "finishing turn");
  heard(""); await turn;
  r.talk.request("hi", elliot);
  assert.deepEqual([r.talk.phase, r.chimes], ["working", 1]);
  await r.answer(1);
  assert.deepEqual([r.talk.phase, r.played, r.talk.runs[0].answer], ["speaking", ["All done."], "Full: All done."]);
  await r.finish();
  assert.equal(r.talk.phase, "listening");
});

test("long work gives limited progress and then the answer", async () => {
  const r = rig();
  r.talk.request("run the tests", elliot);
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
  r.talk.request("테스트 해 줘", elliot);
  r.clock = 45000; r.timers.pop().fn(); await settle();
  await r.answer(1, "끝났습니다.");
  assert.deepEqual(r.played, ["아직 작업하고 있어요."]);
  await r.finish();
  assert.equal(r.played[1], "끝났습니다.");
});

test("progress can be turned off", async () => {
  const r = rig({progress: false});
  r.talk.request("run the tests", elliot);
  await r.after(600);
  assert.deepEqual(r.played, []);
});

test("silence while speaking keeps the answer and offers it again", async () => {
  const r = rig();
  r.talk.request("one", elliot);
  r.talk.request("two", mina);
  await r.answer(1);
  r.talk.stopSpeaking(); await settle();
  assert.deepEqual([r.talk.phase, r.interrupted, r.talk.runs[0].answer], ["working", [], "Full: All done."]);
  r.talk.sayAgain(); await settle();
  assert.deepEqual([r.played, r.talk.silenced], [["All done.", "All done."], false]);
  await r.finish();
  await r.answer(2, "The second one."); // the other agent was not stopped
  assert.equal(r.played.at(-1), "From Mina. The second one.");
});

test("stopping the agent while it works", async () => {
  const r = rig();
  const over = r.talk.request("one", elliot);
  r.talk.stopAgents(); r.talk.stopAgents();
  assert.deepEqual([r.interrupted, r.talk.runs[0].state], [["1"], "stopping"]);
  r.runs[1].reject(failure("stopped", "interrupted")); await over;
  assert.deepEqual([r.talk.runs[0].state, r.talk.phase, r.played, r.timers], ["stopped", "idle", [], []]);
  r.talk.request("two", elliot); await r.answer(2); // the conversation goes on
  assert.deepEqual(r.played, ["All done."]);
});

test("a late answer from a stopped run has no effect", async () => {
  const r = rig();
  const over = r.talk.request("one", elliot);
  r.talk.stopAgents();
  await r.answer(1); await over;
  assert.deepEqual([r.played, r.talk.runs[0].answer], [[], undefined]);
  assert.equal(r.talk.phase, "idle");
});

test("stopping the agent while another answer is spoken does not silence it", async () => {
  const r = rig();
  r.talk.request("one", elliot); r.talk.request("two", mina);
  await r.answer(1);
  r.talk.stopAgents();
  assert.deepEqual([r.interrupted, r.talk.phase], [["2"], "speaking"]);
  r.talk.stopSpeaking();
  r.talk.stopAgents(); // nothing left to stop
  assert.deepEqual(r.interrupted, ["2"]);
});

test("failures are spoken and shown", async () => {
  for (const [code, said] of [["offline", "That computer isn't connected."], ["failed", "That didn't work. The details are on the screen."], ["away", "I lost that computer, and the answer will come when it is back."], ["interrupted", "Stopped."]]) {
    const r = rig();
    const over = r.talk.request("one", elliot);
    r.runs[1].reject(failure("why", code)); await over; await settle();
    assert.deepEqual([r.played, r.talk.runs[0].error], [[said], "why"]);
  }
});

test("steps become a kind of work", () => {
  assert.deepEqual(["Reading /a/b.go", "Running go test", "Editing x", "Searching for y", "", "Thinking"].map(activity),
    ["reading", "running", "editing", "searching", "working", "working"]);
});

const say = (r, text) => r.talk.turn(async () => { if (text instanceof Error) throw text; return text; });

test("spoken commands", async () => {
  const r = rig();
  await say(r, "Run the tests."); await say(r, "Stop."); await settle();
  assert.deepEqual([r.interrupted, r.played], [["1"], ["Stopped."]]);
  await r.finish();
  r.runs[1].reject(failure("stopped", "interrupted")); await settle();
  await say(r, "Stop the server, please.");
  assert.deepEqual([r.talk.runs[1].text, r.interrupted.length], ["Stop the server, please.", 1]);
  await r.answer(2, "The server is down."); await r.finish();
  await say(r, "다시 말해 줘."); await settle();
  assert.equal(r.played.at(-1), "The server is down.");
  await say(r, "Be quiet."); await settle();
  assert.deepEqual([r.sound, r.talk.silenced, r.talk.runs.length], [null, true, 2]);
  await say(r, "그만해."); await settle();
  assert.equal(r.played.at(-1), "실행 중인 작업이 없어요.");
});

test("follow-ups that wait and that join", async () => {
  const r = rig();
  await say(r, "Run the tests."); await say(r, "And the linter."); await say(r, "And the build.");
  r.talk.accept("1", "started"); r.talk.accept("2", "queued"); r.talk.accept("3", "queued");
  assert.deepEqual(r.talk.runs.map((x) => r.talk.waiting(x)), [false, true, true]);
  r.talk.stopAgents("2"); r.runs[2].reject(failure("stopped", "interrupted")); await settle();
  assert.deepEqual([r.interrupted, r.played, r.talk.active.length], [["2"], [], 2]);
  await r.answer(1);
  assert.equal(r.talk.waiting(r.talk.runs[2]), false);
  await r.finish(); await r.answer(3, "It builds."); await r.finish();

  await say(r, "One more."); await say(r, "With this detail.");
  r.talk.accept("5", "steered");
  await r.answer(4, "Both done."); r.runs[5].resolve({spoken: "", full: ""}); await settle(); await r.finish();
  assert.deepEqual(r.played, ["All done.", "It builds.", "Both done."]);
  assert.equal(r.talk.phase, "idle");
});

test("stopping everything begins with the newest", async () => {
  const r = rig();
  await say(r, "One"); await say(r, "Two");
  r.talk.stopAgents();
  assert.deepEqual(r.interrupted, ["2", "1"]);
});

test("names choose the agent", async () => {
  const r = rig();
  await say(r, "Mina, run the tests."); await say(r, "What time is it?");
  assert.deepEqual(r.talk.runs.map((x) => [x.to.agent, x.text]), [["Mina", "run the tests."], ["Elliot", "What time is it?"]]);
  await Promise.all([r.answer(1), r.answer(2, "It is noon.")]); // one at a time
  assert.deepEqual(r.played, ["From Mina. All done."]);
  await r.finish();
  assert.equal(r.played.at(-1), "It is noon.");
  await r.finish();
  await say(r, "Mina."); await settle();
  assert.deepEqual([r.selected.agent, r.played.at(-1), r.talk.runs.length], ["Mina", "You are now talking to Mina.", 2]);
});

test("a question which agent was meant outlives other commands, and says what was not sent", async () => {
  const two = ["desk", "attic"].map((runner) => ({runner, agent: "Elliot", online: true}));
  const r = rig(undefined, two);
  await say(r, "Elliot, fix the login bug."); await say(r, "Be quiet.");
  assert.equal(r.talk.choice?.text, "fix the login bug.");
  await say(r, "Run the tests.");
  assert.deepEqual([r.talk.choice, r.talk.problem.includes("fix the login bug."), r.talk.runs.length], [null, true, 1]);
});

test("words without an agent are given back", async () => {
  const r = rig(undefined, [undefined]);
  r.talk.agents = () => [];
  let kept = "";
  r.talk.onUnsent = (text) => { kept = text; };
  await say(r, "Run the tests.");
  assert.deepEqual([kept, r.talk.runs.length], ["Run the tests.", 0]);
});

test("the same name on two computers waits for a choice", async () => {
  const two = [{runner: "desk", agent: "Elliot"}, {runner: "attic", agent: "Elliot"}];
  const r = rig(undefined, two);
  await say(r, "Elliot, run the tests."); await settle();
  assert.deepEqual([r.talk.runs.length, r.talk.choice.agents.length, r.played.length], [0, 2, 1]);
  r.talk.choose(r.talk.choice.agents[1]); await settle();
  assert.deepEqual([r.talk.runs[0].to, r.talk.runs[0].text, r.talk.choice, r.sound], [two[1], "run the tests.", null, null]);
});

const long = "All forty tests pass on this computer. I changed two files in the project.";

test("talking over an answer stops it, and not the agent", async () => {
  const r = rig();
  await say(r, "One"); await say(r, "Mina, two"); await r.answer(1, long);
  r.talk.hear(true); await settle();
  assert.deepEqual([r.sound, r.talk.phase, r.interrupted], [null, "hearing", []]);
  await say(r, "Which files did you change?"); await settle();
  assert.deepEqual([r.sound, r.talk.silenced, r.talk.runs.length, r.played.length], [null, false, 3, 1]);
  await r.answer(2); // nothing is held any more
  assert.equal(r.played.at(-1), "From Mina. All done.");
});

test("a noise or the app's own voice does not end an answer", async () => {
  for (const heard of ["", failure("nothing", "no_speech"), "All forty tests pass on this computer"]) {
    const r = rig();
    await say(r, "One"); await r.answer(1, long);
    r.talk.hear(true); await say(r, heard); await settle();
    assert.deepEqual([r.played, r.talk.runs.length, r.talk.problem], [Array(2).fill("All forty tests pass on this computer."), 1, ""]);
    await r.finish();
    assert.equal(r.played.at(-1), "I changed two files in the project.");
  }
  const r = rig(); // speech that was too short to be a turn
  await say(r, "One"); await r.answer(1, long);
  r.talk.hear(true); r.talk.hear(false); await settle();
  assert.equal(r.played.length, 2);
});

test("an answer waits while someone is talking", async () => {
  const r = rig();
  await say(r, "One");
  r.talk.hear(true);
  await r.answer(1);
  assert.deepEqual(r.played, []);
  r.talk.hear(false); await settle();
  assert.deepEqual(r.played, ["All done."]);
});

test("turns are handled in order, and a failed one is reported", async () => {
  const r = rig();
  let first;
  r.talk.turn(() => new Promise((resolve) => { first = resolve; }));
  const second = say(r, "Second"); await settle();
  assert.equal(r.talk.runs.length, 0);
  first("First"); await second;
  assert.deepEqual(r.talk.runs.map((x) => x.text), ["First", "Second"]);
  await say(r, failure("Earshot is busy", "busy"));
  assert.deepEqual([r.talk.problem, r.talk.finishing], ["Earshot is busy", 0]);
  await say(r, "And more");
  assert.deepEqual([r.talk.problem, r.talk.unheard, r.talk.runs.at(-1).text], ["Earshot is busy", true, "And more"], "it still waits");
  r.talk.forget();
  let tries = 0;
  const flaky = () => r.talk.turn(async () => { if (!tries++) throw failure("Earshot is busy", "busy"); return "Third"; });
  await flaky();
  await r.talk.retry();
  assert.deepEqual([r.talk.problem, r.talk.unheard, r.talk.runs.at(-1).text], ["", false, "Third"]);
  tries = 0; await flaky(); r.talk.forget();
  assert.deepEqual([r.talk.problem, r.talk.retry(), r.talk.runs.length], ["", undefined, 4]);
});

test("a late answer is shown and not read out", async () => {
  const r = rig();
  await say(r, "One");
  r.runs[1].resolve({spoken: "Old news.", full: "Old news.", late: true}); await settle();
  assert.deepEqual([r.played, r.talk.runs[0].answer], [["An earlier answer is ready on the screen."], "Old news."]);
  await r.finish(); await say(r, "Say that again."); await settle();
  assert.equal(r.played.at(-1), "Old news.");
});

test("a stop reaches requests without a connection", async () => {
  const r = rig();
  let elsewhere = [];
  r.talk.elsewhere = () => elsewhere;
  r.talk.say("Build it");
  r.runs[1].reject(failure("lost", "away")); await settle(); await r.finish();
  elsewhere = ["old"];
  assert.deepEqual(r.talk.stoppable, ["1", "old"]);
  r.talk.say("stop", {spoken: true}); await settle();
  assert.deepEqual([r.interrupted, r.played.at(-1), r.talk.runs[0].state], [["1", "old"], "Stopped.", "stopped"]);
});

test("words like the app's own can still be sent, and commands always count", async () => {
  const r = rig();
  r.talk.say("Clean up"); await r.answer(1, "Should I delete the file or keep it?");
  await r.talk.turn(async () => "Keep it."); await settle();
  assert.deepEqual([r.talk.doubted, r.talk.runs.length, r.played.length], ["Keep it.", 1, 2]);
  r.talk.sendDoubted(); await settle();
  assert.deepEqual([r.talk.doubted, r.talk.runs.at(-1).text], ["", "Keep it."]);
  await r.answer(2, "Say stop to end it.");
  r.talk.say("More");
  await r.talk.turn(async () => "Stop."); await settle();
  assert.deepEqual(r.interrupted, ["3"]);
});

test("a noise keeps the turn that waits to be tried again", async () => {
  const r = rig();
  let works = false;
  await r.talk.turn(async () => { if (!works) throw failure("Earshot is busy", "busy"); return "Hello"; });
  await r.talk.turn(async () => { throw failure("nothing", "no_speech"); });
  assert.deepEqual([r.talk.problem, r.talk.unheard], ["Earshot is busy", true]);
  works = true;
  await r.talk.retry();
  assert.deepEqual([r.talk.runs.at(-1).text, r.talk.problem, r.talk.unheard], ["Hello", "", false]);
});

test("deleted answers are not said again", async () => {
  const r = rig();
  r.talk.say("One"); await r.answer(1); await r.finish();
  r.talk.say("Two"); await r.answer(2); await r.finish();
  r.talk.remove(["1"]);
  assert.deepEqual([r.talk.runs.map((x) => x.id), r.talk.last.id], [["2"], "2"]);
  r.talk.remove();
  assert.deepEqual([r.talk.runs, r.talk.last], [[], null]);
});
