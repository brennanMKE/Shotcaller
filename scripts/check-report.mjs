// Fails unless a --check report shows that the web view can capture and play.
// Speech servers are not needed for that, so their results are ignored.
import {readFileSync} from "node:fs";

const report = JSON.parse(readFileSync(process.argv[2], "utf8"));
const needed = ["Secure page", "Audio processing",
  "Microphone, echo cancellation on", "Microphone, echo cancellation off"];
const failed = needed.filter((name) => !report.results.find((r) => r.name === name)?.ok);
if (!report.complete) console.error("The check did not finish.");
if (failed.length) console.error(`Failed or missing: ${failed.join("; ")}`);
if (failed.length || !report.complete) process.exit(1);
console.log("Audio capture and playback work.");
