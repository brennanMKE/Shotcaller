// Hosts that agents want to reach. Only a click answers: speech can be misheard.
import {$, button, element, report} from "./ui.js";

const still = 700; // milliseconds; a click just after the list moved was meant for something else

export function setUpApprovals({call}) {
  let shown = [], loads = 0, moved = 0;

  const show = () => { $("approvals").hidden = !shown.length && !$("approvals-status").textContent; };

  // Returns the ones that were not there before.
  return async function load() {
    const mine = ++loads;
    const items = await call("Approvals");
    if (mine !== loads) return []; // a later call knows more
    const fresh = items.filter((a) => !shown.some((s) => s.id === a.id));
    const ids = (list) => list.map((a) => a.id).join();
    if (ids(items) === ids(shown)) { // keep the focus where it is
      show();
      return fresh;
    }
    if (fresh.length) report("approvals-status", "");
    shown = items;
    moved = performance.now();
    show();
    $("approvals-list").replaceChildren(...items.map((a) => {
      const decide = (allow) => async () => {
        if (performance.now() - moved < still) return;
        const inTime = await call("Decide", a.id, allow);
        report("approvals-status", inTime ? "" : "That came too late, so it was refused.", "error");
        await load();
        show();
      };
      return element("li", {}, element("p", {}, `${a.agent} on ${a.runnerName} wants to connect to `, element("strong", {textContent: a.host}), "."),
        element("div", {className: "row"}, button("Refuse", decide(false)), button("Allow for this request", decide(true))));
    }));
    return fresh;
  };
}
