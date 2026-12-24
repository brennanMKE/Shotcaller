// Sample handling with no browser dependencies, so Node can test it.

export function rms(blocks) {
  let sum = 0, count = 0;
  for (const block of blocks) {
    for (const s of block) sum += s * s;
    count += block.length;
  }
  return count ? Math.sqrt(sum / count) : 0;
}

export function decibels(level) {
  return level > 0 ? Math.max(-120, Math.round(200 * Math.log10(level)) / 10) : -120;
}

// Encodes mono float samples as a 16-bit PCM WAV at their own sample rate.
export function encodeWAV(blocks, sampleRate) {
  const length = blocks.reduce((n, b) => n + b.length, 0);
  const view = new DataView(new ArrayBuffer(44 + length * 2));
  const ascii = (at, s) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  ascii(0, "RIFF");
  view.setUint32(4, 36 + length * 2, true);
  ascii(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  ascii(36, "data");
  view.setUint32(40, length * 2, true);
  let at = 44;
  for (const block of blocks) {
    for (const s of block) {
      const v = Math.max(-1, Math.min(1, s));
      view.setInt16(at, Math.round(v < 0 ? v * 0x8000 : v * 0x7fff), true);
      at += 2;
    }
  }
  return new Uint8Array(view.buffer);
}

export function toBase64(bytes) {
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(s);
}

export function fromBase64(text) {
  return Uint8Array.from(atob(text), (c) => c.charCodeAt(0));
}
