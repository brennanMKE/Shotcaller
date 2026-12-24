// What the dock says about the app's state: the first that fits. The mark is a
// glyph in index.html, state one or two words, and detail one line.
// trouble is what trouble() returned; undefined means that nobody knows yet.
export function shown({phase, wrong, needs, step, checking, microphone, holding, manual, setup, ended, trouble}) {
  const now = (mark, state, detail = "") => ({mark, state, detail});
  if (wrong) return now("off", "Something is wrong", wrong);
  if (phase === "hearing") return now("hearing", "Hearing you");
  if (phase === "pausing") return now("hearing", "Hearing you", manual ? "Go on, or press Stop and send." : "Go on, or wait…");
  if (phase === "finishing turn") return now("hearing", "Transcribing");
  if (needs) return now("needs", "Needs you", needs);
  if (phase === "speaking") return now("speaking", "Speaking", "In a computer-generated voice.");
  if (phase === "working") return now("working", "Working", step);
  if (checking) return now("off", "Checking", "You will hear two short sets of tones.");
  if (microphone === "waiting") return now("off", "Starting", "Waiting for the microphone…");
  const silent = trouble && !trouble.deaf && trouble.text;
  if (phase === "listening") return trouble?.deaf ? now("off", "Not ready", trouble.text) : now("listening", "Listening", silent || "The microphone is on.");
  if (setup) return now("off", "Not set up yet");
  if (ended) return now("needs", "Needs you", "An earlier request has ended.");
  if (trouble?.deaf) return now("off", "Not ready", trouble.text);
  return now("off", "Not listening", silent || (holding ? "Hold the button or the space bar." : trouble === null ? "Ready. The speech servers answer." : ""));
}

const why = {unreachable: "is not reachable", needs_token: "needs a token", token_refused: "refused the token", unable: "can't work now", other: "is another kind of server"};

// Whether the app can be used normally, from the rows of each kind of server:
// null if it can, undefined if that is not known, or what is missing. deaf means
// that it can't hear anyone.
export function trouble({earshot, mouthpiece}) {
  if (!earshot || !mouthpiece) return undefined;
  const wrong = (rows) => {
    const saved = rows.filter((r) => r.saved);
    if (saved.some((r) => r.inUse)) return "";
    return saved.length ? why[saved.find((r) => !["unreachable", "unable"].includes(r.state))?.state ?? saved[0].state] ?? "does not work" : "has no address";
  };
  const [hears, speaks] = [wrong(earshot), wrong(mouthpiece)];
  if (hears && speaks) return {deaf: true, text: hears === speaks && hears === "is not reachable" ? "Earshot and Mouthpiece are not reachable. You can type, and read the answers." : `Earshot ${hears}, and Mouthpiece ${speaks}. You can type, and read the answers.`};
  if (hears) return {deaf: true, text: `Earshot ${hears}, so it can't hear you. You can type.`};
  if (speaks) return {deaf: false, text: `Mouthpiece ${speaks}, so answers are only shown.`};
  return null;
}

// Bytes as people write them.
export function size(bytes) {
  if (bytes < 1e6) return "less than 1 MB";
  if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(1)} GB`;
  return `${Math.round(bytes / 1e6)} MB`;
}

// How far the installation of the speech servers is, and how long it takes.
export function progressText({done, total, seconds, servers = []}) {
  const starts = servers.some((s) => s.state !== "done") && total > 0 && done >= total;
  if (starts) return "Starting the speech servers…";
  if (!total) return "Preparing…";
  const far = `${size(done).replace("less", "Less")} of ${size(total)}`;
  if (seconds < 0) return `${far}. Working out how long it takes…`;
  if (seconds < 60) return `${far}. Ready in less than a minute.`;
  if (seconds < 90 * 60) {
    const minutes = Math.round(seconds / 60);
    return `${far}. Ready in about ${minutes} ${minutes === 1 ? "minute" : "minutes"}.`;
  }
  return `${far}. Ready in about ${Math.round(seconds / 3600)} hours.`;
}
