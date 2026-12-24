// What the dock says about the app's state: the first that fits. The mark is a
// glyph in index.html, state one or two words, and detail one line.
export function shown({phase, wrong, needs, step, checking, microphone, holding, setup, ended}) {
  const now = (mark, state, detail = "") => ({mark, state, detail});
  if (wrong) return now("off", "Something is wrong", wrong);
  if (phase === "hearing") return now("hearing", "Hearing you");
  if (phase === "pausing") return now("hearing", "Hearing you", "Go on, or wait…");
  if (phase === "finishing turn") return now("hearing", "Transcribing");
  if (needs) return now("needs", "Needs you", needs);
  if (phase === "speaking") return now("speaking", "Speaking", "In a computer-generated voice.");
  if (phase === "working") return now("working", "Working", step);
  if (checking) return now("off", "Checking", "You will hear two short sets of tones.");
  if (microphone === "waiting") return now("off", "Starting", "Waiting for the microphone…");
  if (phase === "listening") return now("listening", "Listening", "The microphone is on.");
  if (setup) return now("off", "Not set up yet", `Step ${setup} of 4`);
  if (ended) return now("needs", "Needs you", "An earlier request has ended.");
  return now("off", "Not listening", holding ? "Hold the button or the space bar." : "");
}
