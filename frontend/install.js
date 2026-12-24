// Installs the speech servers on this Mac, and shows how far that is.
import {$, describe} from "./ui.js";
import {progressText, size} from "./view.mjs";

// onChange follows a new state, onReady a finished installation.
export function setUpInstaller({call, onChange, onReady}) {
  const now = {available: false, running: false, tried: false};
  let state = "";

  function draw(p) {
    now.running = p.state === "running";
    $("install-ready").hidden = now.running;
    $("install-going").hidden = !now.running;
    if (now.running) {
      $("install-bar").max = p.total || 1;
      // Without a value the bar only says that something happens.
      if (p.total && p.done < p.total) $("install-bar").value = p.done;
      else $("install-bar").removeAttribute("value");
      $("install-text").textContent = progressText(p);
    }
    if (p.state === "failed") say(p.code, p.problem);
    if (p.state === "running" || p.state === "stopped") $("install-problem").textContent = "";
    if (p.state === state) return;
    state = p.state;
    if (state === "stopped" || state === "failed") plan();
    if (state === "done") onReady();
    onChange();
  }

  const say = (code, problem) => {
    $("install-problem").textContent = {
      offline: "This Mac has no internet connection, or a download server doesn't answer. Try again, and it goes on where it stopped.",
      disk_full: "There is not enough free space on this Mac. Make some room, then try again.",
      unsupported: "The speech servers need a Mac with Apple Silicon and macOS 14 or later. You can use another Mac that has them.",
    }[code] ?? `It didn't work: ${problem}`;
  };

  async function plan() {
    const p = await call("InstallPlan").catch(() => ({available: false}));
    now.available = p.available && p.code !== "unsupported";
    $("install").hidden = !p.available;
    if (!now.available) $("elsewhere").open = true;
    $("install-start").hidden = p.code === "unsupported";
    $("install-size").textContent = p.bytes > 0 ? `Downloads ${size(p.bytes)}, once.` : "";
    if (p.code) say(p.code, p.problem);
    $("install-start").textContent = now.tried ? "Try again" : "Set up on this Mac";
    onChange();
  }

  $("install-start").addEventListener("click", async () => {
    now.tried = true;
    try {
      await call("Install");
      draw(await call("InstallProgress"));
    } catch (error) {
      say("", describe(error));
    }
  });
  $("install-stop").addEventListener("click", () => call("StopInstall").catch((error) => say("", describe(error))));

  return {
    now, draw,
    // Looks whether it is possible, and whether it already runs.
    async start() {
      const p = await call("InstallProgress").catch(() => null);
      if (p?.state) draw(p);
      if (p?.state !== "running") await plan();
    },
  };
}
