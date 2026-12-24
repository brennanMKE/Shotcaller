// The Settings view.
import {microphones} from "./microphone.js";
import {$, button, confirm, describe, element, report} from "./ui.js";

const servers = {
  earshot: {title: "Earshot", about: "turns speech into text", example: "http://127.0.0.1:8090"},
  mouthpiece: {title: "Mouthpiece", about: "reads answers aloud", example: "http://127.0.0.1:8091"},
};

// Whether others on the network could listen. Tailscale encrypts by itself.
const open = (url) => /^http:/.test(url) && !/^http:\/\/[^/:]+\.ts\.net([:/]|$)/.test(url);

// onChange(settings) follows every change. busy(runner) says whether requests
// are running there. onTest(name, ok) follows each test of a server.
export function setUpSettings({call, onTest, onChange, onAgents, onHistoryDeleted, busy}) {
  let settings = null;
  let local = null; // the agents on this computer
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
    $("mode").value = settings.listening === "push-to-talk" ? "hold" : settings.output;
    $("language").value = settings.language;
    $("voice").value = settings.voice;
    select("pause", settings.pause_ms, `${settings.pause_ms / 1000} seconds`);
    $("progress").checked = settings.progress;
    $("notify").checked = settings.notify;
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

  function drawServer(name) {
    const form = $(name);
    if (!form.firstChild) {
      const {title, about, example} = servers[name];
      form.append(element("h3", {textContent: title}), element("p", {className: "hint", textContent: `${title} ${about}.`}),
        element("div", {className: "fields"},
          element("label", {htmlFor: `${name}-urls`, textContent: "Addresses"}),
          element("textarea", {id: `${name}-urls`, rows: 2, spellcheck: false, placeholder: example}),
          element("label", {htmlFor: `${name}-token`, textContent: "Token"}),
          element("span", {className: "row"},
            element("input", {id: `${name}-token`, type: "password", autocomplete: "off"}),
            button("Use a file…", async () => {
              const file = await call("ChooseTokenFile");
              if (file && await sure("Use this file?") && await save({[name]: {token_file: file}})) test(name);
            }))),
        element("p", {id: `${name}-saved`, className: "hint"}),
        element("p", {id: `${name}-status`}),
        element("ul", {id: `${name}-found`, className: "plain"}),
        element("div", {className: "row"}, Object.assign(button("Find on this network", () => find(name)), {id: `${name}-find`}), button("Test", () => test(name)), element("button", {textContent: "Save"}),
          Object.assign(button("Remove token", async () => { if (await sure("Remove the token?")) save({[name]: {token: "", token_file: ""}}); }), {id: `${name}-remove`})));
      $(`${name}-status`).setAttribute("role", "status");
      form.addEventListener("submit", async (event) => {
        event.preventDefault();
        if (!await save({[name]: typed(name)})) return;
        drawAddresses(name);
        $(`${name}-token`).value = "";
        test(name);
      });
    }
    const server = settings[name];
    if ($(`${name}-urls`).value === ($(`${name}-urls`).dataset.drawn ?? "")) drawAddresses(name); // nothing typed
    $(`${name}-saved`).textContent = {file: `The token is in ${server.token_file}`, keychain: "A token is in the keychain."}[server.token_in] ?? "No token is saved.";
    $(`${name}-remove`).hidden = !server.token_in;
  }

  function drawAddresses(name) {
    $(`${name}-urls`).value = settings[name].urls.join("\n");
    $(`${name}-urls`).dataset.drawn = $(`${name}-urls`).value;
  }

  const typed = (name) => ({
    urls: $(`${name}-urls`).value.split(/\s+/).filter(Boolean),
    ...($(`${name}-token`).value && {token: $(`${name}-token`).value}),
  });

  // Lists the servers that announce themselves. Anyone on the network can do
  // that, so an address is used only after a click, and gets a token only with
  // Test or Save.
  async function find(name) {
    const {title} = servers[name];
    $(`${name}-find`).disabled = true;
    $(`${name}-found`).replaceChildren();
    report(`${name}-status`, "Looking…");
    try {
      const found = await call("FindServers", name);
      $(`${name}-found`).replaceChildren(...found.map((server) => element("li", {},
        element("div", {className: "about"}, server.name, element("small", {className: "hint", textContent: [server.url, server.version && `version ${server.version}`, server.token && "needs a token", open(server.url) && "not encrypted", server.unable && `can't ${name === "earshot" ? "transcribe" : "speak"} now`].filter(Boolean).join(", ")})),
        button("Use", () => {
          $(`${name}-urls`).value = [...new Set([server.url, ...typed(name).urls])].join("\n");
          $(`${name}-found`).replaceChildren();
          report(`${name}-status`, server.token && !settings[name].token_in && !$(`${name}-token`).value ? "Enter its token, then select Save." : "Select Save to use it.");
        }, `Use ${server.name}`))));
      report(`${name}-status`, found.length ? "Use only a computer that you know. It gets your token when you select Test or Save." :
        `No ${title} was found on this network. If the system asked whether Shotcaller may use the local network, allow it and look again. Otherwise type the address, for example if you reach it over Tailscale.`);
    } catch (error) {
      report(`${name}-status`, describe(error), "error");
    } finally {
      $(`${name}-find`).disabled = false;
    }
  }

  // Tests what is in the form, saved or not.
  async function test(name) {
    report(`${name}-status`, "Testing…");
    try {
      await call("TestServer", name, typed(name));
      report(`${name}-status`, "It works.", "good");
      onTest(name, true);
      return true;
    } catch (error) {
      const tailnet = typed(name).urls.some((url) => /\.ts\.net([:/]|$)/.test(url)); // it can be found without Tailscale, but not used
      report(`${name}-status`, describe(error) + (tailnet ? " Is Tailscale connected on this computer?" : ""), "error");
      onTest(name, false);
      return false;
    }
  }

  $("mode").addEventListener("change", () => save($("mode").value === "hold" ? {listening: "push-to-talk"} : {listening: "hands-free", output: $("mode").value}));
  for (const [id, change] of Object.entries({
    microphone: () => ({microphone: $("microphone").value}),
    language: () => ({language: $("language").value}),
    voice: () => ({voice: $("voice").value}),
    pause: () => ({pause_ms: Number($("pause").value)}),
    progress: () => ({progress: $("progress").checked}),
    "history-on": () => ({history: {...settings.history, on: $("history-on").checked}}),
    "history-days": () => ({history: {...settings.history, days: Number($("history-days").value)}}),
  })) $(id).addEventListener("change", () => save(change()));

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
    test,
    get current() { return settings; },
    get local() { return local; },
  };
}
