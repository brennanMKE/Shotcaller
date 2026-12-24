// Writes a Go build overlay that gives the page fake.js in place of the calls
// to Go and the sound, and runs user.js in the page.
import {readFileSync, writeFileSync} from "node:fs";
import {join, resolve} from "node:path";

const dir = process.argv[2];
const replace = (file, changes) => {
  let text = readFileSync(join("frontend", file), "utf8");
  for (const [from, to] of changes) {
    if (text.split(from).length !== 2) throw new Error(`${file} no longer has exactly one: ${from}`);
    text = text.replace(from, () => to);
  }
  writeFileSync(join(dir, file), text);
  return [resolve("frontend", file), join(dir, file)];
};
const user = readFileSync("scripts/ui/user.js", "utf8");
const fakes = readFileSync("scripts/ui/fakes.js", "utf8");
const Replace = Object.fromEntries([
  replace("main.js", [
    ["import {Call, Events} from \"/wails/runtime.js\";", "import {Call as RealCall, Events} from \"/wails/runtime.js\";\n" + fakes],

    ["const startup = await call(\"Startup\");", user + "\nqueueMicrotask(async () => { while (!agents.runners.length || !talk.runs.length) await call(\"Startup\").then(() => RealCall.ByName(\"main.Service.Startup\")); await runUser(); });\nconst startup = await call(\"Startup\");"],
  ]),
  replace("microphone.js", [
    ["export async function openMicrophone(", "export const openMicrophone = (...args) => globalThis.fakes.openMicrophone(...args);\nasync function realMicrophone("],
    ["export async function play(", "export const play = (...args) => globalThis.fakes.play(...args);\nasync function realPlay("],
    ["export async function chime(", "export const chime = async () => { globalThis.fakes.chimes++; };\nasync function realChime("],
  ]),
]);
Replace[resolve("probe_ui.go")] = resolve("scripts/ui/probe.go.txt");
writeFileSync(join(dir, "overlay.json"), JSON.stringify({Replace}));
