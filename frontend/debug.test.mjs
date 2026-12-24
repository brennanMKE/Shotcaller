import assert from "node:assert/strict";
import test from "node:test";
import {devEvent} from "./debug.mjs";

test("nothing that was said reaches the developer window", () => {
  const said = "Read /Users/me/secret plans.txt";
  for (const kind of ["state", "level", "turn", "speech", "agent", "times"]) {
    const all = Object.fromEntries(["phase", "microphone", "mode", "automatic", "checking", "busy", "db", "what", "characters", "server", "seconds", "ms", "error", "id", "text", "answer", "sound", "step", "request"].map((k) => [k, said]));
    assert.deepEqual(devEvent(kind, all), {kind});
  }
  assert.deepEqual(devEvent("agent", {what: "asked", id: "7f3a", agent: "Elliot", computer: "x".repeat(99), text: said}), {kind: "agent", what: "asked", id: "7f3a", agent: "Elliot", computer: "x".repeat(80)});
  assert.deepEqual(devEvent("speech", {server: "earshot", seconds: 5.6, ms: 1100, error: "no_speech"}), {kind: "speech", server: "earshot", seconds: 5.6, ms: 1100, error: "no_speech"});
  assert.throws(() => devEvent("answer", {}));
});
