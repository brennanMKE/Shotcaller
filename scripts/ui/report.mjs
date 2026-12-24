// Prints a report of scripts/test-ui.sh, and fails unless everything passed.
import {readFileSync} from "node:fs";

const {complete, now, results, stalls = []} = JSON.parse(readFileSync(process.argv[2], "utf8"));
for (const {name, ok, detail} of results) console.log(`${ok ? "ok  " : "FAIL"} ${name}${detail ? `\n     ${detail}` : ""}`);
for (const stall of stalls) console.log(`slow ${stall}`);
if (!complete) console.log(`FAIL the page did not finish: ${now}`);
process.exit(complete && results.length && results.every((r) => r.ok) ? 0 : 1);
