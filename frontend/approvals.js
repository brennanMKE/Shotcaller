// Hosts that agents want to reach. Only a click answers: speech can be misheard.
import {$, button, element, report, steady} from "./ui.js";

// onChange(approvals) follows every change, and onFresh(approvals) new ones.
export function setUpApprovals({call, onChange, onFresh}) {
  let shown = [], loads = 0;
  const list = steady("approvals-list");

  const show = () => { $("approvals").hidden = !shown.length && !$("approvals-status").textContent; };

  async function load() {
    const mine = ++loads;
    const items = await call("Approvals");
    if (mine !== loads) return; // a later call knows more
    const fresh = items.filter((a) => !shown.some((s) => s.id === a.id));
    const ids = (list) => list.map((a) => a.id).join();
    if (ids(items) === ids(shown)) return show(); // keep the focus where it is
    if (fresh.length) report("approvals-status", "");
    shown = items;
    show();
    $("approvals-list").replaceChildren(...items.map(row));
    list.moved();
    onChange(items);
    if (fresh.length) onFresh(fresh);
  }

  function row(a) {
    const buttons = [["Refuse", false], ["Allow for this request", true]].map(([text, allow]) => button(text, async () => {
      if (!list.ok()) return;
      for (const b of buttons) b.disabled = true; // a second click would come too late
      const inTime = await call("Decide", a.id, allow);
      report("approvals-status", inTime ? "" : "That came too late, so it was refused.", "error");
      await load();
      show();
      onChange(shown);
    }));
    buttons[1].className = "primary";
    return element("li", {}, element("p", {}, `${a.agent} on ${a.runnerName} wants to connect to `, element("strong", {textContent: a.host}), "."),
      element("div", {className: "row"}, ...buttons));
  }
  return load;
}
