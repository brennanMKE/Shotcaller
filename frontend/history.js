// The History view.
import {$, button, confirm, describe, element, report} from "./ui.js";

const page = 30;

// open(transcript) shows a conversation to go on with. onDeleted(ids) follows a
// deletion, with the ids of its requests.
export function setUpHistory({call, open, onDeleted}) {
  let count = 0, asked = 0;

  async function load(more = false) {
    const mine = ++asked;
    if (!more) count = 0;
    try {
      const found = await call("Conversations", $("search").value.trim(), count, page);
      if (mine !== asked) return; // the person has typed more
      if (!more) $("conversations").replaceChildren();
      count += found.length;
      $("conversations").append(...found.map(row));
      $("more").hidden = found.length < page;
      report("history-status", count ? "" : $("search").value.trim() ? "Nothing found." : "No conversations yet.");
    } catch (error) {
      report("history-status", describe(error), "error");
    }
  }

  function row(c) {
    const when = new Date(c.updated).toLocaleString([], {dateStyle: "medium", timeStyle: "short"});
    const about = element("div", {className: "about"}, c.title,
      element("small", {className: "hint", textContent: `${c.agent} on ${c.runner} · ${when} · ${c.turns} ${c.turns === 1 ? "request" : "requests"}`}));
    const item = element("li", {}, about,
      button("Open", async () => {
        try {
          await call("ContinueConversation", c.id);
          open(await call("Conversation", c.id));
        } catch (error) {
          report("history-status", describe(error), "error");
        }
      }, `Open: ${c.title}`),
      button("Delete", async () => {
        if (!await confirm("Delete this conversation?", "Delete")) return;
        try {
          const {items} = await call("Conversation", c.id);
          await call("DeleteConversation", c.id);
          item.remove();
          count--;
          onDeleted(items.map((t) => t.id));
        } catch (error) {
          report("history-status", describe(error), "error");
        }
      }, `Delete: ${c.title}`));
    return item;
  }

  $("search").addEventListener("input", () => load());
  $("more").addEventListener("click", () => load(true));
  return {load};
}
