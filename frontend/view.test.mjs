import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";
import {shown} from "./view.mjs";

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
    [{microphone: "off", phase: "idle"}, "Not set up yet", "Step 2 of 4"],
    [{setup: 0}, "Needs you", "An earlier request has ended."],
    [{ended: false}, "Not listening", "Hold the button or the space bar."],
    [{holding: false}, "Not listening", ""],
  ];
  for (const [change, state, detail] of steps) {
    Object.assign(s, change);
    const got = shown(s);
    assert.deepEqual([got.state, got.detail], [state, detail]);
    assert.ok(readFileSync(new URL("index.html", import.meta.url), "utf8").includes(`id="g-${got.mark}"`));
  }
});
