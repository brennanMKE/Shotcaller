// Compares words as they were heard, not as they are spelled.

export const words = (text) => text.toLowerCase().normalize("NFC").match(/[\p{L}\p{M}\p{N}]+/gu) ?? [];

// Hangul as its letters, so that a wrong vowel is one difference and not a
// whole syllable. Latin letters without their accents.
export const letters = (text) => words(text).join("").normalize("NFD").replace(/[\u0300-\u036f]/g, "");

// How many letters have to change to turn a into b.
export function distance(a, b) {
  let row = Array.from({length: b.length + 1}, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    const next = [i];
    for (let j = 1; j <= b.length; j++) {
      next.push(Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1)));
    }
    row = next;
  }
  return row[b.length];
}

// From 0 for nothing in common to 1 for the same letters.
export function likeness(a, b) {
  [a, b] = [letters(a), letters(b)];
  const longest = Math.max(a.length, b.length);
  return longest ? 1 - distance(a, b) / longest : 0;
}
