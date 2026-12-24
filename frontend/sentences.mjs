// Splits an answer into pieces to speak one at a time.
import {language} from "./language.mjs";
export {language};

const abbreviations = new Set(["mr", "mrs", "ms", "dr", "prof", "st", "vs", "etc", "e.g", "i.e", "approx", "no", "fig", "inc", "ltd", "jr", "sr", "a.m", "p.m"]);
const shortest = 25; // Latin letters; shorter sentences join the next one

// A Korean syllable or a Chinese character takes about as long to say as two letters.
const size = (text) => text.length + (text.match(/[\uac00-\ud7a3\u4e00-\u9fff]/g)?.length ?? 0);

export function sentences(text, longest = 400) {
  const found = [];
  for (const line of text.split(/\n+/)) {
    let start = 0;
    // An end mark counts only before a space, so 3.14 and v2.0 stay whole.
    // The Chinese ones need none.
    for (const m of line.matchAll(/[.!?…؟۔।]+["'”’)\]]*(?=\s|$)|[。！？]+["'”’)\]」』]*/g)) {
      if (m[0][0] === "." && !endsSentence(line.slice(start, m.index), line.slice(m.index + m[0].length))) continue;
      found.push(line.slice(start, m.index + m[0].length));
      start = m.index + m[0].length;
    }
    found.push(line.slice(start));
  }
  const out = [];
  for (const sentence of found.map((s) => s.trim().replace(/\s+/g, " ")).filter(Boolean)) {
    const last = out.at(-1);
    if (last && size(last) < shortest && language(last) === language(sentence) && last.length + sentence.length < longest) {
      out[out.length - 1] = `${last} ${sentence}`;
    } else {
      out.push(...cut(sentence, longest));
    }
  }
  return out;
}

function endsSentence(before, after) {
  const word = before.trim().split(/[\s("'“‘]+/).at(-1) ?? "";
  if (/^\p{Lu}$/u.test(word)) return false; // an initial, as in J. Smith
  if (/^\d+$/.test(before.trim())) return false; // a list number
  if (!abbreviations.has(word.toLowerCase())) return true;
  // "at 5 p.m. The" ends a sentence and "e.g. The" does not. "No." may be an answer.
  if (/^[ap]\.m$|^etc$|^inc$|^ltd$|^[js]r$/i.test(word)) return /^\s*(\p{Lu}|$)/u.test(after);
  if (/^no$/i.test(word)) return !/^\s*\d/.test(after);
  return !after.trim();
}

// Cuts a text that is too long at the last comma or space that fits.
function cut(text, longest) {
  const out = [];
  while (text.length > longest) {
    const part = text.slice(0, longest);
    let at = Math.max(part.lastIndexOf(", "), part.lastIndexOf("; "), part.lastIndexOf(": ")) + 1;
    if (at < longest / 3) at = part.lastIndexOf(" ");
    if (at <= 0) at = /[\ud800-\udbff]/.test(part.at(-1)) ? longest - 1 : longest;
    out.push(text.slice(0, at).trim());
    text = text.slice(at).trim();
  }
  if (text) out.push(text);
  return out;
}
