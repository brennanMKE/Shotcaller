// Settings for runners on other computers.
import {$, button, confirm, describe, element, report} from "./ui.js";

const kinds = {
  tailnet: "Tailscale, the best choice",
  private: "this network only",
  public: "may be reachable from the internet",
  loopback: "only through a tunnel of your own",
};
const every = "every"; // the choice for all addresses

export function setUpRunners({call}) {
  let listening = null;

  const fail = (error) => report("runners-status", describe(error), "error");

  async function load() {
    try {
      drawRunners(await call("PairedRunners"));
      listening = await call("RunnerListener");
      drawListener();
    } catch (error) {
      fail(error);
    }
  }

  function drawRunners(runners) {
    $("runners").replaceChildren(...runners.map((r) => {
      const seen = r.lastConnected ? `last seen ${new Date(r.lastConnected).toLocaleString([], {dateStyle: "medium", timeStyle: "short"})}` : "never connected";
      const about = element("div", {className: "about"}, r.name,
        element("small", {className: "hint", textContent: `${r.computer} · ${r.os} · ${r.online ? "connected" : seen}`}));
      if (r.problem) {
        const problem = element("small", {textContent: r.problem});
        problem.toggleAttribute("data-error", true);
        about.append(problem);
      }
      return element("li", {}, about, button("Remove", async () => {
        if (!await confirm(`Remove ${r.name}? It must be paired again before it can connect, and its running requests stop.`, "Remove")) return;
        try {
          await call("RemoveRunner", r.id);
        } catch (error) {
          fail(error);
        }
        load();
      }, `Remove ${r.name}`));
    }));
  }

  function drawListener() {
    const {address, port, every: all, listening: on, problem, addresses} = listening;
    const options = [new Option("Nobody", ""),
      ...addresses.map((a) => new Option(`${a.address} (${kinds[a.kind] ?? a.interface})`, a.address)),
      new Option("Every address of this computer", every)];
    if (address && !all && !addresses.some((a) => a.address === address)) options.push(new Option(`${address} (not available now)`, address));
    $("listener").replaceChildren(...options);
    $("listener").value = all ? every : address;
    if (document.activeElement !== $("listener-port")) $("listener-port").value = port;
    report("listener-status", problem || (on ? "Paired computers can connect." : ""), problem ? "error" : "good");
    $("pair").disabled = !on;
    if (!on) closeCode();
  }

  async function listen() {
    const choice = $("listener").value;
    const all = choice === every;
    if (all && !listening.every && !await confirm("This opens a port on every network that this computer joins, also public Wi-Fi. A runner still needs its key. Use one address if you can.", "Open it")) {
      return drawListener();
    }
    try {
      // With every address, the one it had is still what runners are told.
      await call("SetRunnerListener", all ? listening.address || listening.addresses[0]?.address || "" : choice, Number($("listener-port").value) || 0, all);
      report("runners-status", "");
    } catch (error) {
      fail(error);
    }
    load();
  }
  $("listener").addEventListener("change", listen);
  $("listener-port").addEventListener("change", listen);

  function closeCode() {
    $("pairing").hidden = true;
    $("pairing-code").value = "";
  }

  $("pair").addEventListener("click", async () => {
    try {
      const {text, expires} = await call("NewPairingCode");
      $("pairing-code").value = text;
      $("pairing").hidden = false;
      report("pairing-status", `It works once, until ${new Date(expires).toLocaleTimeString([], {timeStyle: "short"})}.`);
      $("pairing-code").focus();
      $("pairing-code").select();
    } catch (error) {
      fail(error);
    }
  });
  $("pairing-copy").addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText($("pairing-code").value);
      report("pairing-status", "Copied.", "good");
    } catch { // not every web view allows it
      $("pairing-code").select();
      report("pairing-status", "Press Control+C or Command+C to copy it.");
    }
  });
  $("pairing-cancel").addEventListener("click", () => {
    closeCode();
    call("CancelPairingCode").catch(fail);
  });

  // The data of a "pairing" event.
  function paired({state, runner}) {
    if (state !== "paired") {
      return report("runners-status", "A computer sent wrong codes, so it is refused until the next code. If it is yours, cancel and pair again.", "error");
    }
    closeCode();
    report("runners-status", `${runner.name} is paired.`, "good");
    load();
  }

  return {load, paired};
}
