// Writes a Go build overlay whose page acts by itself, as user.js says.
import {readFileSync, writeFileSync} from "node:fs";
import {join, resolve} from "node:path";

const dir = process.argv[2];
const main = readFileSync("frontend/main.js", "utf8") + readFileSync("scripts/vm/user.js", "utf8");
writeFileSync(join(dir, "main.js"), main);
writeFileSync(join(dir, "overlay.json"), JSON.stringify({Replace: {
  [resolve("frontend/main.js")]: join(dir, "main.js"),
  [resolve("note.go")]: resolve("scripts/vm/note.go.txt"),
}}));
