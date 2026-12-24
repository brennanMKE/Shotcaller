// The Settings view.
import {microphones} from "./microphone.js";
import {$, button, confirm, describe, element, paint, report} from "./ui.js";

const servers = {
  earshot: {title: "Earshot", example: "http://127.0.0.1:8090", unable: "Can't transcribe now"},
  mouthpiece: {title: "Mouthpiece", example: "http://127.0.0.1:8091", unable: "Can't speak now"},
};

const states = { // of a server: how it looks, and the words
  works: ["good", "Works"],
  unreachable: ["bad", "Not reachable"],
  needs_token: ["warn", "Needs a token"],
  token_refused: ["bad", "Token refused"],
  other: ["bad", "Another kind of server"],
  found: ["found", "Found"],
};

// onChange(settings) follows every change. busy(runner) says whether requests
// are running there. onServers(rows) follows each look at the
// servers, with what is known about each kind.
export function setUpSettings({call, onServers, onChange, onAgents, onHistoryDeleted, busy}) {
  let settings = null;
  let local = null; // the agents on this computer
  const rows = {earshot: null, mouthpiece: null}; // as Servers returned them
  let editing = ""; // the agent in the form; empty for a new one

  function use(next) {
    settings = next;
    draw();
    onChange(settings);
  }

  async function save(changes) {
    try {
      use(await call("SaveSettings", changes));
      report("settings-status", "");
      return true;
    } catch (error) {
      use(await call("Settings")); // some of it may be saved
      report("settings-status", describe(error), "error");
      $("settings-status").scrollIntoView({block: "center"});
      return false;
    }
  }

  // Selects an option, and adds one for a value that only the file can give.
  function select(id, value, name) {
    if (![...$(id).options].some((o) => o.value === String(value))) $(id).append(new Option(name, value));
    $(id).value = value;
  }

  function draw() {
    paint(settings);
    for (const choice of document.getElementsByName("theme")) choice.checked = choice.value === settings.theme;
    $("appearance").value = settings.appearance;
    $("mode").value = settings.listening === "push-to-talk" ? "hold" : settings.output;
    $("language").value = settings.language;
    $("voice").value = settings.voice;
    select("wait", settings.wait_ms, `${settings.wait_ms / 1000} seconds`);
    $("automatic").checked = settings.automatic;
    $("wait").disabled = !settings.automatic;
    $("progress").checked = settings.progress;
    $("notify").checked = settings.notify;
    $("discovery").checked = settings.discovery;
    $("find-hint").hidden = settings.discovery;
    $("shortcut").checked = settings.shortcut;
    $("history-on").checked = settings.history.on;
    select("history-days", settings.history.days, `${settings.history.days} days`);
    report("token-hint", settings.keychain ? "A token you type is kept in this computer's keychain." : "This computer has no keychain, so use token files.");
    drawMicrophones();
    for (const name of Object.keys(servers)) drawServer(name);
  }

  async function drawMicrophones() {
    const found = await microphones().catch(() => []);
    const names = found.map((m, i) => new Option(m.name || `Microphone ${i + 1}`, m.id));
    if (settings.microphone && !found.some((m) => m.id === settings.microphone)) names.push(new Option("One that is not connected", settings.microphone));
    $("microphone").replaceChildren(new Option("The system's choice", ""), ...names);
    $("microphone").value = settings.microphone;
  }

  const changing = {}; // a new token is being typed in place of the saved one
  function drawServer(name) {
    const form = $(name);
    if (!form.firstChild) {
      const {title, example} = servers[name];
      const field = (id, properties, text, ...more) => element("div", {id: `${name}-${id}-row`, className: "row"},
        Object.assign(element("input", {id: `${name}-${id}`, autocomplete: "off", spellcheck: false, ...properties})), element("button", {className: "small", textContent: text}), ...more);
      form.append(
        element("div", {className: "row"}, element("span", {id: `${name}-saved`, className: "hint"}),
          Object.assign(button("Change", () => {
            changing[name] = true;
            drawServer(name);
            $(`${name}-token`).focus();
          }, `Change the token of ${title}`), {id: `${name}-change`, className: "small"}),
          Object.assign(button("Remove token", async () => {
            if (await sure("Remove the token?") && await save({[name]: {token: "", token_file: ""}})) look();
          }), {id: `${name}-remove`, className: "small"})),
        field("token", {type: "password", placeholder: "Token", ariaLabel: `Token of ${title}`}, "Save", Object.assign(button("Use a file…", async () => {
          const file = await call("ChooseTokenFile");
          if (!file || !await sure("Use this file?") || !await save({[name]: {token_file: file}})) return;
          changing[name] = false;
          drawServer(name);
          look();
        }), {className: "small"})),
        element("details", {id: `${name}-token-help`, className: "hint"}, element("summary", {textContent: "How do I get a token?"}),
          element("p", {textContent: `On the Mac that runs ${title}, its owner enters this in Terminal. It shows the token once. The name says what the token is for.`}),
          element("pre", {id: `${name}-token-command`, textContent: `"$HOME/Library/Application Support/${title}/bin/${name}" token create "Shotcaller"`}),
          Object.assign(button("Copy the command", async (event) => {
            try {
              await navigator.clipboard.writeText($(`${name}-token-command`).textContent);
              event.target.textContent = "Copied";
            } catch { // not every web view allows it
              getSelection().selectAllChildren($(`${name}-token-command`));
            }
          }), {className: "small"}),
          element("p", {textContent: `If you use ${title} on several Macs, it also shows a command that lets the others accept the same token. "token list" shows all names, and "token revoke" with a name ends one. If it says "unknown command", ${title} needs an update first.`})),
        field("address", {placeholder: example, ariaLabel: `Address of ${title}`}, "Add"));
      form.addEventListener("submit", async (event) => {
        event.preventDefault();
        const address = $(`${name}-address`).value.trim(), token = $(`${name}-token`).value;
        if (!address && !token) return;
        if (!await save({[name]: {...(address && {urls: first(name, address)}), ...(token && {token})}})) return;
        $(`${name}-address`).value = $(`${name}-token`).value = "";
        changing[name] = false;
        drawServer(name);
        look();
      });
    }
    const {token_in, token_file} = settings[name];
    $(`${name}-saved`).textContent = {file: `The token is in ${token_file}`, keychain: "A token is in the keychain."}[token_in] ?? "No token is saved.";
    $(`${name}-remove`).hidden = $(`${name}-change`).hidden = !token_in;
    $(`${name}-token-row`).hidden = $(`${name}-token-help`).hidden = Boolean(token_in) && !changing[name];
    drawRows(name);
  }

  const first = (name, address) => [address, ...settings[name].urls.filter((url) => url !== address)]; // it is tried before the others

  const drawn = {};
  function drawRows(name) {
    // Until the first answer, the saved ones are there without a state.
    const list = rows[name] ?? settings[name].urls.map((url) => ({name: url, url, saved: true}));
    if (drawn[name] === (drawn[name] = JSON.stringify([list, settings[name].token_in]))) return; // keep the focus where it is
    const {title, unable} = servers[name];
    $(`${name}-list`).replaceChildren(...list.map((r, i) => {
      const chip = ([kind, text]) => element("span", {className: `chip ${kind}`, textContent: text});
      const chips = r.state === "unable" ? [["warn", unable]] : r.state ? [states[r.state], ...(r.unable && !r.saved ? [["warn", unable]] : [])] : [["found", "Checking…"]];
      const tailnet = /\.ts\.net([:/]|$)/.test(r.url); // it can be found without Tailscale, but not used
      const about = [r.name !== r.url && r.url, r.version && `version ${r.version}`, r.inUse && "in use", r.token && !["works", "needs_token", "token_refused"].includes(r.state) && "needs a token", r.open && "not encrypted",
        r.saved && r.found && "also found on this network", r.state === "unreachable" && tailnet && "Is Tailscale connected on this computer?", ["token_refused", "other"].includes(r.state) && r.problem];
      const use = async () => {
        if (!r.saved && (settings[name].token_in || r.open)) {
          const asks = [`Use ${r.name} at ${r.url} as ${title}?`, settings[name].token_in && `It will get your ${title} token.`, "Use only a computer that you know.",
            r.open && `The connection is not encrypted, so others on this network could read the token and ${name === "earshot" ? "hear what you say" : "what is said"}.`];
          if (!await confirm(asks.filter(Boolean).join(" "), "Use it")) return;
        }
        if (!await save({[name]: {urls: first(name, r.url)}})) return;
        await look();
        if (r.token && !settings[name].token_in) $(`${name}-token`).focus();
      };
      const remove = async () => {
        if (await save({[name]: {urls: settings[name].urls.filter((url) => url !== r.url)}})) look();
      };
      const buttons = element("div", {className: "row"});
      if (!r.saved && r.state !== "other") buttons.append(Object.assign(button("Use", use, `Use ${r.name} as ${title}`), {className: "small primary"}));
      if (r.saved && i && r.state === "works" && !r.inUse) buttons.append(Object.assign(button("Use first", use, `Use ${r.name} before the others`), {className: "small"}));
      if (r.saved) buttons.append(Object.assign(button("Remove", remove, `Remove ${r.name}`), {className: "small"}));
      return element("li", {}, element("div", {className: "about"}, element("div", {className: "row"}, element("strong", {textContent: r.name}), ...chips.map(chip)),
        element("p", {className: "hint", textContent: about.filter(Boolean).join(" · ")})), buttons);
    }));
  }

  // Asks how the servers are. With search it also looks on the network, which
  // needs a person's click the first time. A quiet look never makes the
  // keychain ask for something.
  let looks = 0, searching = null;
  async function look(search = false, quiet = false) {
    const mine = ++looks;
    if (search) {
      searching = mine;
      $("find").disabled = true;
      report("find-status", "Looking… This takes 2 seconds.");
    }
    try {
      const next = await call("Servers", search, quiet);
      if (mine === looks || search) {
        for (const name of Object.keys(servers)) {
          // A look without a search doesn't know what the last search found.
          const before = search ? [] : (rows[name] ?? []).filter((r) => r.found);
          rows[name] = next[name].map((r) => ({...before.find((b) => b.url === r.url && b.saved), ...r, ...(before.some((b) => b.url === r.url) && {found: true, name: before.find((b) => b.url === r.url).name})}));
          rows[name].push(...before.filter((b) => !b.saved && !rows[name].some((r) => r.url === b.url)));
          drawRows(name);
        }
        onServers(rows);
      }
      if (search) {
        const count = Object.values(rows).flat().filter((r) => r.found).length;
        report("find-status", next.problem || (count ? `Found ${count} ${count === 1 ? "server" : "servers"}. Use only a computer that you know.` :
          "Nothing was found on this network. If your computer asked whether Shotcaller may use the local network, allow it and look again. Servers on Tailscale are not found this way: type their address."), next.problem ? "error" : "");
      }
    } catch (error) {
      report("find-status", describe(error), "error");
    } finally {
      if (searching === mine) {
        searching = null;
        $("find").disabled = false;
        $("find").textContent = "Look again";
      }
    }
  }

  async function find() {
    if (searching) return;
    if (!settings.discovery) await save({discovery: true});
    await look(true);
  }
  $("find").addEventListener("click", find);
  $("discovery").addEventListener("change", () => save({discovery: $("discovery").checked}));
  setInterval(() => { if (settings && !searching) look(false, $("settings").hidden); }, 60_000);

  $("mode").addEventListener("change", () => save($("mode").value === "hold" ? {listening: "push-to-talk"} : {listening: "hands-free", output: $("mode").value}));
  for (const [id, change] of Object.entries({
    microphone: () => ({microphone: $("microphone").value}),
    language: () => ({language: $("language").value}),
    voice: () => ({voice: $("voice").value}),
    wait: () => ({wait_ms: Number($("wait").value)}),
    automatic: () => ({automatic: $("automatic").checked}),
    progress: () => ({progress: $("progress").checked}),
    "history-on": () => ({history: {...settings.history, on: $("history-on").checked}}),
    "history-days": () => ({history: {...settings.history, days: Number($("history-days").value)}}),
  })) $(id).addEventListener("change", () => save(change()));

  // The colors change at once. If they can't be saved, the saved ones come back.
  $("themes").addEventListener("change", ({target}) => {
    paint({...settings, theme: target.value});
    save({theme: target.value});
  });
  $("appearance").addEventListener("change", () => {
    paint({...settings, appearance: $("appearance").value});
    save({appearance: $("appearance").value});
  });

  // These need the system's agreement before they are saved.
  for (const [id, method] of [["notify", "SetNotifications"], ["shortcut", "SetShortcut"]]) {
    $(id).addEventListener("change", async () => {
      const on = $(id).checked;
      try {
        await call(method, on);
        await save({[id]: on});
      } catch (error) {
        $(id).checked = !on;
        report("settings-status", describe(error), "error");
      }
    });
  }

  $("delete-history").addEventListener("click", async () => {
    if (!await confirm("Delete all conversations on this computer? This can't be undone.", "Delete all")) return;
    try {
      await call("DeleteHistory");
      onHistoryDeleted();
      report("settings-status", "All conversations are deleted.");
    } catch (error) {
      report("settings-status", describe(error), "error");
    }
  });

  function useAgents(next, saved) {
    local = next;
    $("local-agents").replaceChildren(...local.agents.map((a) => element("li", {},
      element("div", {className: "about"}, a.name, element("small", {className: "hint", textContent: `${a.cli || "claude"}${a.model ? ` ${a.model}` : ""} in ${a.workspace}`})),
      button("Edit", () => edit(a), `Edit ${a.name}`),
      button("Remove", async () => {
        if (await confirm(`Remove ${a.name}? Its folder stays as it is.${warning()}`, "Remove")) change("RemoveAgent", a.name);
      }, `Remove ${a.name}`))));
    report("agents-status", local.problem, "error");
    onAgents(local, saved);
  }

  const warning = () => local && busy(local.runner) ? " Requests that are running on this computer will stop." : "";

  // The runner starts again when a token file changes, to hide it from agents.
  const sure = async (question) => !warning() || confirm(question + warning(), "Continue");

  function edit(agent) {
    editing = agent?.name ?? "";
    for (const field of ["name", "workspace", "model", "effort", "instructions"]) $(`agent-${field}`).value = agent?.[field] ?? "";
    $("agent-cli").value = agent?.cli || "claude";
    $("agent-access").value = agent?.access || "workspace";
    $("agent-network").value = agent?.network || "";
    report("agent-status", "");
    $("agent-form").hidden = false;
    $("agent-name").focus();
  }

  async function change(method, ...args) {
    const status = method === "SaveAgent" ? "agent-status" : "agents-status";
    report(status, "Saving…");
    try {
      const next = await call(method, ...args);
      report(status, "");
      useAgents(next, method === "SaveAgent" ? {before: args[0], now: args[1].name} : undefined);
      return true;
    } catch (error) {
      report(status, describe(error), "error");
      return false;
    }
  }

  $("add-agent").addEventListener("click", () => edit(null));
  $("agent-cancel").addEventListener("click", () => { $("agent-form").hidden = true; });
  $("choose-folder").addEventListener("click", async () => {
    try {
      const folder = await call("ChooseFolder", $("agent-workspace").value);
      if (folder) $("agent-workspace").value = folder;
    } catch (error) {
      report("agent-status", describe(error), "error");
    }
  });
  $("agent-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    if (warning() && !await confirm(`Save ${$("agent-name").value}?${warning()}`, "Save")) return;
    const agent = {};
    for (const field of ["name", "cli", "workspace", "access", "network", "model", "effort", "instructions"]) agent[field] = $(`agent-${field}`).value.trim();
    if (await change("SaveAgent", editing, agent)) $("agent-form").hidden = true;
  });

  return {
    async load() {
      use(await call("Settings"));
      $("version").textContent = `Shotcaller ${await call("Version")}`;
      $("shortcut-name").textContent = await call("Shortcut");
      useAgents(await call("LocalAgents"));
      for (const [id, method] of [["notify", "SetNotifications"], ["shortcut", "SetShortcut"]]) {
        if (settings[id]) call(method, true).catch((error) => report("settings-status", describe(error), "error"));
      }
    },
    save,
    look,
    find,
    // Follows when Settings opens.
    open: () => searching ? undefined : look(settings.discovery),
    get current() { return settings; },
    get local() { return local; },
  };
}
