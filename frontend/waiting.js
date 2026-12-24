// Requests that outlived their connection or the app: their answers, and the
// ones that need a person to decide.
import {render} from "./markdown.mjs";
import {$, button, element} from "./ui.js";

const states = {
  working: "Still working.",
  away: "Its computer is not connected. It may still be working.",
  failed: "It failed.",
  unknown: "Nobody knows whether this was done, so look before you ask again.",
  not_started: "It never began. You can ask again.",
};

export function setUpWaiting({call, stop}) {
  // shown() lists requests that the conversation still shows as running.
  return async function load(shown) {
    const items = (await call("Waiting")).filter((w) => !shown.includes(w.id));
    $("waiting").hidden = !items.length;
    $("waiting-list").replaceChildren(...items.map((w) => {
      const ended = w.state !== "working" && w.state !== "away";
      const body = element("div", {className: "agent"});
      body.append(...(w.answer?.full ? render(w.answer.full) : [states[w.state] ?? "It ended without an answer of its own.", w.error ? ` (${w.error})` : ""]));
      const asked = new Date(w.asked).toLocaleString([], {dateStyle: "medium", timeStyle: "short"});
      return element("li", {}, element("p", {className: "times", textContent: `${w.agent} on ${w.runnerName} · asked ${asked}`}), body,
        ended ? button("Dismiss", async () => { await call("Dismiss", w.id); load(shown); }) : button("Stop", () => stop(w.id)));
    }));
    return items;
  };
}
