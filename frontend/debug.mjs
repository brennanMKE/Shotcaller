// What the main window tells the developer window. No request, transcript,
// answer or step ever goes there: everything passes this list, and a text only
// passes if it is a code or the name of an agent or a computer.
const number = (v) => Number.isFinite(v) ? v : undefined;
const flag = (v) => typeof v === "boolean" ? v : undefined;
const code = (v) => typeof v === "string" && /^[\w-]{1,40}$/.test(v) ? v : undefined;
const name = (v) => typeof v === "string" && v ? v.slice(0, 80) : undefined;
const one = (...allowed) => (v) => allowed.includes(v) ? v : undefined;

const kinds = {
  state: {phase: one("idle", "listening", "hearing", "pausing", "finishing turn", "working", "speaking"), microphone: one("off", "waiting", "on"),
    mode: one("speakers", "headset", "hold"), automatic: flag, checking: flag, busy: flag},
  level: {db: number},
  turn: {what: one("speaking", "transcribing", "waiting", "over", "sent"), characters: number},
  speech: {server: one("earshot", "mouthpiece"), seconds: number, characters: number, ms: number, error: code},
  agent: {what: one("asked", "step", "steered", "queued", "done", "failed", "stopped", "away", "apart"), id: code, agent: name, computer: name},
  times: {id: code, text: number, answer: number, sound: number},
};

export function devEvent(kind, fields) {
  const out = {kind};
  for (const [key, check] of Object.entries(kinds[kind])) {
    const value = check(fields[key]);
    if (value !== undefined) out[key] = value;
  }
  return out;
}
