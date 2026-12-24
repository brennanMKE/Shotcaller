// The developer window. The main window hears, speaks and measures; this one
// only shows what debug.mjs lets through, and what Go says.
import {Call, Events} from "/wails/runtime.js";
import {$, describe, element, paint, report} from "./ui.js";

const call = (method, ...args) => Call.ByName(`main.Service.${method}`, ...args);
const most = 500; // lines
let lines = [], paused = false;

function log(kind, text) {
  if (paused) return;
  const now = new Date();
  lines.push(`${now.toLocaleTimeString("en-GB")}.${String(now.getMilliseconds()).padStart(3, "0")}  ${kind.padEnd(10)} ${text}`);
  lines = lines.slice(-most);
  const {scrollTop, scrollHeight, clientHeight} = $("dev-log");
  $("dev-log").textContent = lines.join("\n");
  if (scrollHeight - scrollTop - clientHeight < 40) $("dev-log").scrollTop = $("dev-log").scrollHeight;
}

const seconds = (ms) => ms === undefined ? "" : `${(ms / 1000).toFixed(1)} s`;

const shows = {
  state({phase, microphone, mode, automatic, checking, busy}) {
    const text = [phase, `microphone ${microphone}`, mode, automatic ? "sends by itself" : "sends with the button"].join(" · ");
    if ($("dev-state").textContent !== text) log("state", text);
    $("dev-state").textContent = text;
    $("check").disabled = checking || busy;
    if (microphone !== "on") level("off", -80);
  },
  level: ({db}) => level(`${db.toFixed(1)} dB`, db),
  turn: ({what, characters}) => log("turn", what + (characters === undefined ? "" : `, ${characters} characters`)),
  speech: ({server, seconds: length, characters, ms, error}) => log(server, `${length === undefined ? `${characters} characters` : `${length.toFixed(1)} s of sound`} in ${seconds(ms)}${error ? `: ${error}` : ""}`),
  agent: ({what, id, agent, computer}) => log("agent", [`${what} ${id}`, agent && `${agent} on ${computer}`].filter(Boolean).join(" · ")),
  times({id, text, answer, sound}) {
    const row = element("tr", {id: `time-${id}`}, ...[id, seconds(text), seconds(answer), seconds(sound)].map((v) => element("td", {textContent: v})));
    const old = $(row.id);
    if (old) old.replaceWith(row);
    else $("dev-times").prepend(row);
    while ($("dev-times").children.length > 20) $("dev-times").lastChild.remove();
  },
};

function level(text, db) {
  $("dev-level").querySelector("meter").value = db;
  $("dev-level").querySelector("code").textContent = text;
}

Events.On("dev", ({data}) => shows[data.kind]?.(data));
Events.On("colors", ({data}) => paint(data)); // chosen in the main window's Settings

async function connections() {
  const [{runners, problem}, listener, version] = await Promise.all([call("Agents"), call("RunnerListener"), call("Version")]);
  $("dev-versions").textContent = [`Shotcaller ${version}`, ...runners.map((r) => `runner ${r.name} ${r.build || "?"}`)].join(" · ");
  $("dev-connections").textContent = [
    ...runners.map((r) => `${r.name}  ${r.online ? "connected" : "not connected"}  ${r.os}  ${r.build}  ${(r.agents ?? []).map((a) => `${a.name} (${a.cli})`).join(", ")}`),
    ...(problem ? [`problem: ${problem}`] : []),
    `listener  ${listener.listening ? `open at ${listener.every ? "every address" : listener.address}, port ${listener.port}` : "closed"}${listener.problem ? `: ${listener.problem}` : ""}`,
  ].join("\n");
}

async function servers(search) {
  const list = await call("Servers", search, true); // quiet: never makes the keychain ask
  $("dev-servers").textContent = ["earshot", "mouthpiece"].flatMap((kind) => list[kind].map((r) => `${kind}  ${r.state}${r.inUse ? ", in use" : ""}  ${r.url}  ${r.version}${r.problem ? `\n  ${r.problem}` : ""}`)).join("\n") || "None.";
  return list;
}

async function records() {
  const found = await call("FoundRecords");
  $("dev-records").textContent = found.map((r) => `${r.service}  "${r.name}"  ${r.host}:${r.port}\n  ${r.text.join("  ")}`).join("\n") || "Nothing yet.";
  return found.length;
}

const refresh = () => connections().catch((error) => log("problem", describe(error)));
for (const name of ["agents", "listener", "pairing", "approvals", "waiting"]) {
  Events.On(name, () => {
    log("connection", `${name} changed`);
    refresh();
  });
}

$("dev-find").addEventListener("click", async () => {
  $("dev-find").disabled = true;
  report("dev-find-status", "Looking… This takes 2 seconds.");
  try {
    const {problem} = await servers(true);
    const count = await records();
    report("dev-find-status", problem || `${count} found.`, problem ? "error" : "");
  } catch (error) {
    report("dev-find-status", describe(error), "error");
  }
  $("dev-find").disabled = false;
});

$("check").addEventListener("click", () => {
  $("results").replaceChildren();
  Events.Emit("dev-check", null);
});
Events.On("dev-checking", ({data}) => report("checking", data));
Events.On("dev-result", ({data: {name, ok, detail}}) => {
  const extra = typeof detail === "string" ? detail : Object.entries(detail).map(([k, v]) => `${k} ${v}`).join(", ");
  const item = element("li", {textContent: `${ok ? "Passed" : "Failed"}: ${name}${extra ? ` (${extra})` : ""}`});
  item.toggleAttribute("data-failed", !ok);
  $("results").append(item);
});

$("dev-pause").addEventListener("click", () => {
  paused = !paused;
  $("dev-pause").textContent = paused ? "Go on" : "Pause";
  $("dev-pause").setAttribute("aria-pressed", String(paused));
});
$("dev-clear").addEventListener("click", () => {
  lines = [];
  $("dev-log").textContent = "";
});
$("dev-copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(lines.join("\n"));
    $("dev-copy").textContent = "Copied";
  } catch { // not every web view allows it
    getSelection().selectAllChildren($("dev-log"));
    $("dev-copy").textContent = "Press Command+C or Control+C";
  }
  setTimeout(() => { $("dev-copy").textContent = "Copy log"; }, 2000);
});

Events.Emit("developer", true); // the main window begins to send
refresh();
records().catch(() => {});
servers(false).catch((error) => log("problem", describe(error)));
