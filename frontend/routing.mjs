// Decides which agent a request is for when it begins with a name.
import {letters, likeness, words} from "./words.mjs";

const greeting = /^(hey|hi|hello|ok|okay|안녕|저기)[\s,!.]+/i;
const similar = 0.66; // two wrong letters in a name of six

// agents are {name, ...}. Returns {to, text} for a clear name, {ask, text} with
// the agents it could be, or {to: null, text} when no agent is named.
export function route(text, agents) {
  const rest = text.trim().replace(greeting, "");
  let best = [];
  for (const agent of agents) {
    const match = startsWith(rest, agent.name);
    if (match) best.push({agent, ...match});
  }
  if (!best.length) return {to: null, text};
  if (best.some((b) => b.score === 1)) {
    // "Mina Kim" beats "Mina" when both were said.
    const longest = Math.max(...best.filter((b) => b.score === 1).map((b) => b.length));
    best = best.filter((b) => b.score === 1 && b.length === longest);
  } else {
    best.sort((a, b) => b.score - a.score);
    best = best.filter((b) => b.score > best[0].score - 0.2);
  }
  const request = best[0].rest;
  // A name alone chooses an agent for the next request.
  if (best.length === 1) return {to: best[0].agent, text: request};
  return {to: null, ask: best.map((b) => b.agent), text: request};
}

function startsWith(text, name) {
  const count = words(name).length;
  if (!count) return null;
  let best = null;
  // A name may be heard as one word more or less: "Eliot" or "Elly it".
  for (const n of [count, count + 1, count - 1]) {
    if (n < 1) continue;
    const m = text.match(new RegExp(`^(?:[^\\p{L}\\p{N}]*[\\p{L}\\p{N}]+){${n}}`, "u"));
    if (!m) continue;
    const heard = m[0], after = text.slice(heard.length);
    for (const [part, ending] of endings(heard)) {
      const score = likeness(part, name);
      // Something must show that the word is a name, unless it is exact.
      const addressed = ending || /^\s*[,:.!?，、]/.test(after) || !after.trim();
      if (score === 1 || (score >= similar && addressed && letters(name).length > 3)) {
        const found = {score, length: letters(name).length, rest: after.replace(/^[\s,:.!?，、]+/, "").trim()};
        if (!best || found.score > best.score) best = found;
      }
    }
  }
  return best;
}

// In Korean a name is often followed by 아, 야, 님 or 씨.
function* endings(heard) {
  yield [heard, false];
  const m = heard.match(/^(.*[\uac00-\ud7a3])(아|야|님|씨)$/u);
  if (m) yield [m[1], true];
}
