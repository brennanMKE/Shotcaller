import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";
import {progressText, shown, size, trouble} from "./view.mjs";

test("the dock shows the most important state", () => {
  // Each step takes away what was shown before.
  const s = {phase: "pausing", wrong: "No microphone", needs: "Elliot waits.", step: "Reading", checking: true, microphone: "waiting", holding: true, setup: 2, ended: true};
  const steps = [
    [{}, "Something is wrong", "No microphone"],
    [{wrong: ""}, "Hearing you", "Go on, or wait…"],
    [{phase: "hearing"}, "Hearing you", ""],
    [{phase: "finishing turn"}, "Transcribing", ""],
    [{phase: "speaking"}, "Needs you", "Elliot waits."],
    [{needs: ""}, "Speaking", "In a computer-generated voice."],
    [{phase: "working"}, "Working", "Reading"],
    [{step: undefined}, "Working", ""],
    [{phase: "idle"}, "Checking", "You will hear two short sets of tones."],
    [{checking: false}, "Starting", "Waiting for the microphone…"],
    [{microphone: "on", phase: "listening"}, "Listening", "The microphone is on."],
    [{microphone: "off", phase: "idle"}, "Not set up yet", ""],
    [{setup: 0}, "Needs you", "An earlier request has ended."],
    [{ended: false, trouble: {deaf: true, text: "No Earshot"}}, "Not ready", "No Earshot"],
    [{phase: "listening"}, "Not ready", "No Earshot"],
    [{trouble: {deaf: false, text: "No Mouthpiece"}}, "Listening", "No Mouthpiece"],
    [{phase: "idle"}, "Not listening", "No Mouthpiece"],
    [{trouble: null}, "Not listening", "Hold the button or the space bar."],
    [{holding: false}, "Not listening", "Ready. The speech servers answer."],
    [{trouble: undefined}, "Not listening", ""],
    [{phase: "pausing", manual: true}, "Hearing you", "Go on, or press Stop and send."],
  ];
  for (const [change, state, detail] of steps) {
    Object.assign(s, change);
    const got = shown(s);
    assert.deepEqual([got.state, got.detail], [state, detail]);
    assert.ok(readFileSync(new URL("index.html", import.meta.url), "utf8").includes(`id="g-${got.mark}"`));
  }
});

test("whether the app can be used normally", () => {
  const row = (state, inUse = state === "works") => ({saved: true, state, inUse});
  const say = (earshot, mouthpiece) => trouble({earshot, mouthpiece})?.text;
  assert.equal(trouble({earshot: null, mouthpiece: []}), undefined);
  assert.equal(trouble({earshot: [row("unreachable"), row("works")], mouthpiece: [row("works")]}), null);
  assert.equal(say([row("works")], [row("unreachable"), row("token_refused")]), "Mouthpiece refused the token, so answers are only shown.");
  assert.equal(say([row("unreachable")], [row("works")]), "Earshot is not reachable, so it can't hear you. You can type.");
  assert.equal(say([row("unreachable")], [row("unreachable")]), "Earshot and Mouthpiece are not reachable. You can type, and read the answers.");
  // One that was only found is not used.
  assert.equal(say([{saved: false, state: "found"}], [row("needs_token")]), "Earshot has no address, and Mouthpiece needs a token. You can type, and read the answers.");
});

test("sizes and times of an installation", () => {
  assert.deepEqual([0, 162e6, 1.61e9].map(size), ["less than 1 MB", "162 MB", "1.6 GB"]);
  const text = (more) => progressText({done: 5e8, total: 1e9, seconds: 100, servers: [{state: "running"}], ...more});
  assert.equal(text({}), "500 MB of 1.0 GB. Ready in about 2 minutes.");
  assert.equal(text({seconds: 70}), "500 MB of 1.0 GB. Ready in about 1 minute.");
  assert.equal(text({seconds: 20}), "500 MB of 1.0 GB. Ready in less than a minute.");
  assert.equal(text({seconds: 3 * 3600}), "500 MB of 1.0 GB. Ready in about 3 hours.");
  assert.equal(text({seconds: -1}), "500 MB of 1.0 GB. Working out how long it takes…");
  assert.equal(text({total: 0, done: 0}), "Preparing…");
  assert.equal(text({done: 1e9}), "Starting the speech servers…");
});
