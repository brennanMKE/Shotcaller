import assert from "node:assert/strict";
import test from "node:test";
import {play} from "./microphone.js";

let contexts = [];
class FakeContext {
  constructor() {
    Object.assign(this, {state: "running", currentTime: 0, resumed: 0, closed: false, sources: [], audioWorklet: {addModule: async () => {}}});
    contexts.push(this);
  }
  async resume() { this.resumed++; if (this.hangs) await new Promise(() => {}); }
  async close() { this.closed = true; }
  async decodeAudioData() { return {duration: 30}; }
  createBufferSource() {
    const source = {connect() {}, start() {}, stop() { source.onended(); }};
    this.sources.push(source);
    return source;
  }
}
globalThis.AudioContext = FakeContext;

const settle = () => new Promise((resolve) => setImmediate(resolve));

test("sound that the system suspends does not hold up the app", async (t) => {
  t.mock.timers.enable({apis: ["setInterval", "setTimeout"]});
  const clip = new Uint8Array(4);
  let ended = false;
  const wait = async (seconds, plays) => {
    for (let i = 0; i < seconds; i++) {
      if (plays) contexts.at(-1).currentTime++;
      t.mock.timers.tick(1000);
      await settle();
    }
  };
  const start = async () => { ended = false; const sound = await play(clip); sound.done.then(() => { ended = true; }); return sound; };

  let sound = await start();
  await wait(20, true);
  assert.equal(ended, false, "a long clip");
  await wait(3, false);
  assert.equal(contexts[0].resumed, 1);
  await wait(20, true); // it goes on
  assert.equal(ended, false, "a short break");
  sound.stop();
  await settle();
  assert.equal(ended, true);

  await start();
  await wait(7, false);
  assert.equal(ended, true, "it never goes on");
  assert.equal(contexts[0].closed, true);

  await start(); // on a new one
  assert.equal(contexts.length, 2);
  contexts[1].sources[0].onended();
  await settle();

  Object.assign(contexts[1], {state: "suspended", hangs: true});
  const refused = assert.rejects(play(clip), /does not start/);
  await settle();
  t.mock.timers.tick(5000);
  await refused;
  await start();
  assert.equal(contexts.length, 3);
  contexts[2].sources[0].onended();
});
