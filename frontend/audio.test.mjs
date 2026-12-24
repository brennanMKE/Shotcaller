import test from "node:test";
import assert from "node:assert/strict";
import {decibels, encodeWAV, fromBase64, rms, toBase64} from "./audio.mjs";

test("WAV has a correct header and clipped samples", () => {
  const wav = encodeWAV([new Float32Array([0, 1, -1]), new Float32Array([2, -2])], 48000);
  const view = new DataView(wav.buffer);
  assert.equal(Buffer.from(wav.subarray(0, 4)).toString(), "RIFF");
  assert.equal(Buffer.from(wav.subarray(8, 16)).toString(), "WAVEfmt ");
  assert.equal(view.getUint32(4, true), wav.length - 8);
  assert.equal(view.getUint32(24, true), 48000);
  assert.equal(view.getUint32(28, true), 96000);
  assert.equal(view.getUint32(40, true), 10);
  assert.deepEqual([0, 1, 2, 3, 4].map((i) => view.getInt16(44 + i * 2, true)),
    [0, 32767, -32768, 32767, -32768]);
});

test("base64 round trip covers more than one chunk", () => {
  const bytes = Uint8Array.from({length: 100000}, (_, i) => i % 256);
  assert.deepEqual(fromBase64(toBase64(bytes)), bytes);
});

test("levels", () => {
  assert.equal(rms([]), 0);
  assert.equal(decibels(0), -120);
  assert.equal(decibels(rms([new Float32Array([0.1, -0.1])])), -20);
});
