// Installs the speech servers on this Mac, and shows how far that is.
import {$, confirm, describe, report} from "./ui.js";
import {progressText, size} from "./view.mjs";

// onChange follows a new state, onReady a finished installation.
export function setUpInstaller({call, onChange, onReady}) {
  const now = {available: false, installed: false, running: false, tried: false, size: ""};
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
    settle();
    if (now.running) report("here-status", progressText(p));
    if (p.state === "stopped") report("here-status", "Stopped. It goes on from there the next time.");
    if (p.state === "done") report("here-status", "Both speech servers run on this Mac.", "good");
    if (p.state === "failed") say(p.code, p.problem);
    if (p.state === "running" || p.state === "stopped") $("install-problem").textContent = "";
    if (p.state === state) return;
    state = p.state;
    if (state !== "running") plan();
    if (state === "done") onReady();
    onChange();
  }

  // What Settings offers.
  function settle() {
    $("here-set").hidden = now.running || now.installed;
    $("here-stop").hidden = !now.running;
    $("here-remove").hidden = now.running || !now.installed;
    $("here-text").textContent = now.installed ? "Shotcaller installed Earshot and Mouthpiece here. They start when you log in." :
      `Shotcaller can install Earshot and Mouthpiece here, and then uses them instead of the servers above. ${now.size}`;
  }

  const say = (code, problem) => {
    const text = {
      offline: "This Mac has no internet connection, or a download server doesn't answer. Try again, and it goes on where it stopped.",
      disk_full: "There is not enough free space on this Mac. Make some room, then try again.",
      unsupported: "The speech servers need a Mac with Apple Silicon and macOS 14 or later. You can use another Mac that has them.",
    }[code] ?? `It didn't work: ${problem}`;
    $("install-problem").textContent = text;
    report("here-status", text, "error");
  };

  async function plan() {
    const p = await call("InstallPlan").catch(() => ({available: false}));
    now.available = p.available && p.code !== "unsupported";
    $("install").hidden = !p.available;
    if (!now.available) $("elsewhere").open = true;
    $("install-start").hidden = p.code === "unsupported";
    now.installed = Boolean(p.installed);
    now.size = p.bytes > 0 ? `Downloads ${size(p.bytes)}, once.` : "";
    $("install-size").textContent = now.size;
    $("here").hidden = !p.available;
    settle();
    if (p.code) say(p.code, p.problem);
    $("install-start").textContent = state === "stopped" ? "Continue" : now.tried ? "Try again" : "Set up on this Mac";
    onChange();
  }

  const install = async () => {
    now.tried = true;
    try {
      await call("Install");
      draw(await call("InstallProgress"));
    } catch (error) {
      say("", describe(error));
    }
  };
  const stop = () => call("StopInstall").catch((error) => say("", describe(error)));
  for (const id of ["install-start", "here-set"]) $(id).addEventListener("click", install);
  for (const id of ["install-stop", "here-stop"]) $(id).addEventListener("click", stop);
  $("here-remove").addEventListener("click", async () => {
    if (!await confirm("Remove Earshot, Mouthpiece and what they downloaded from this Mac? Other apps that use them here lose them too.", "Remove")) return;
    $("here-remove").disabled = true;
    report("here-status", "Removing…");
    try {
      await call("RemoveServers");
      report("here-status", "Removed.");
      state = "";
      await onReady();
    } catch (error) {
      say("", describe(error));
    }
    $("here-remove").disabled = false;
    await plan();
  });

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
