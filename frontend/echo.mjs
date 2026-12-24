// Recognizes the app's own voice in what the microphone heard.
import {letters, words} from "./words.mjs";

// Whether everything in heard was just spoken by the app. A few wrong letters
// are allowed, because speech recognition makes them.
export function isEcho(heard, spoken) {
  const h = letters(heard), s = letters(spoken);
  if (!h || !s) return false;
  // One short word, such as "yes", could be the person's own.
  if (words(heard).length < 2 && h.length < 8) return h === s;
  return within(h, s) <= Math.floor(h.length * 0.2);
}

// The fewest changes that turn needle into some part of text.
function within(needle, text) {
  let row = new Array(text.length + 1).fill(0);
  for (let i = 1; i <= needle.length; i++) {
    const next = [i];
    for (let j = 1; j <= text.length; j++) {
      next.push(Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + (needle[i - 1] === text[j - 1] ? 0 : 1)));
    }
    row = next;
  }
  return Math.min(...row);
}
