// Part of the page only in scripts/test-ui.sh.
const fakes = globalThis.fakes = {
  chimes: 0, spoken: [], runs: {}, sound: null, onBlock: null, heard: [],
  agents: {problem: "", settings: "runner.json", runners: [{id: "local", name: "This computer", os: "test", clis: [], online: true,
    agents: [{name: "Elliot", cli: "claude", model: "haiku"}, {name: "Mina", cli: "codex"}]}]},
  settings: {earshot: {urls: ["http://127.0.0.1:1"], token_file: "", token_in: "keychain"}, mouthpiece: {urls: ["http://127.0.0.1:2"], token_file: "", token_in: ""},
    microphone: "", language: "", voice: "female", listening: "hands-free", output: "speakers", wait_ms: 250, automatic: true, progress: true, shortcut: false, notify: false,
    history: {on: true, days: 0}, theme: "green", appearance: "system", setup_done: false, discovery: false, keychain: true, file: "config.json", problem: ""},
  local: {runner: "This computer", agents: [{name: "Elliot", cli: "claude", workspace: "/w"}], file: "runner.json", problem: ""},
  conversations: [{id: "c1", runner: "This computer", agent: "Elliot", title: "An old question", turns: 2, started: 1, updated: 2}],
  approvals: [], waiting: [], paired: [{id: "r1", name: "Attic", computer: "attic.local", os: "linux", build: "1", online: false, problem: ""}],
  listener: {address: "", port: 47800, every: false, listening: false, problem: "", addresses: [{address: "100.64.0.5", interface: "utun", kind: "tailnet"}]},
  plan: {}, progress: {state: ""}, state: null, calls: [], broken: {}, health: {"http://127.0.0.1:2": "unreachable"}, // the state of a server, by address
  network: {earshot: [{name: "Studio Mac", url: "http://studio.local:8090", token: true, version: "1.2 (0123456789ab)", unable: false, open: true}, {name: "Attic", url: "https://attic.example.ts.net/earshot", token: false, version: "", unable: true, open: false}], mouthpiece: []},
  handlers: {
    Settings: () => structuredClone(fakes.settings),
    SaveSettings: (c) => {
      if (fakes.broken.SaveSettings) throw new Error(fakes.broken.SaveSettings);
      const {earshot, mouthpiece, ...rest} = c;
      Object.assign(fakes.settings, rest);
      if (earshot && "token" in earshot) fakes.settings.earshot.token_in = earshot.token ? "keychain" : "";
      if (mouthpiece?.urls) fakes.settings.mouthpiece.urls = mouthpiece.urls;
      if (earshot?.urls) fakes.settings.earshot.urls = earshot.urls;
      fakes.calls.push(["SaveSettings", c]);
      return structuredClone(fakes.settings);
    },
    Servers: (search, quiet) => {
      fakes.calls.push(["Servers", search, quiet]);
      const list = (name) => {
        const found = search ? fakes.network[name] : [];
        const saved = fakes.settings[name].urls.map((url) => {
          const f = found.find((f) => f.url === url);
          return {name: new URL(url).hostname, version: "1.0", token: false, unable: false, open: false, problem: "", ...f, url, saved: true, found: Boolean(f), inUse: false, state: fakes.health[url] ?? "works"};
        });
        const used = saved.find((r) => r.state === "works");
        if (used) used.inUse = true;
        return [...saved, ...found.filter((f) => !saved.some((r) => r.url === f.url)).map((f) => ({...f, saved: false, found: true, inUse: false, problem: "", state: fakes.health[f.url] ?? "found"}))];
      };
      return {earshot: list("earshot"), mouthpiece: list("mouthpiece"), problem: ""};
    },
    Languages: () => ["ar", "de", "en", "ko"],
    InstallPlan: () => ({available: true, bytes: 1_900_000_000, problem: "", code: "", ...fakes.plan}),
    InstallProgress: () => fakes.progress,
    Install: () => { fakes.calls.push(["Install"]); fakes.progress = {state: "running", servers: [], done: 0, total: 0, seconds: -1, code: "", problem: ""}; },
    RemoveServers: () => { fakes.calls.push(["RemoveServers"]); fakes.plan = {}; },
    StopInstall: () => { fakes.calls.push(["StopInstall"]); },
    LocalAgents: () => structuredClone(fakes.local),
    SaveAgent: (name, agent) => { fakes.local.agents = [...fakes.local.agents.filter((a) => a.name !== name), agent]; return structuredClone(fakes.local); },
    RemoveAgent: (name) => { fakes.local.agents = fakes.local.agents.filter((a) => a.name !== name); return structuredClone(fakes.local); },
    Approvals: () => fakes.approvals,
    Decide: (id, allow) => { fakes.calls.push(["Decide", id, allow]); fakes.approvals = fakes.approvals.filter((a) => a.id !== id); return true; },
    Waiting: () => fakes.waiting,
    Dismiss: (id) => { fakes.waiting = fakes.waiting.filter((w) => w.id !== id); },
    PairedRunners: () => fakes.paired,
    RemoveRunner: (id) => { fakes.paired = fakes.paired.filter((r) => r.id !== id); },
    RunnerListener: () => fakes.listener,
    SetRunnerListener: (address, port, every) => { Object.assign(fakes.listener, {address, port, every, listening: Boolean(address)}); },
    NewPairingCode: () => ({text: "shotcaller://100.64.0.5:47800/pair#code", expires: "2026-12-24T10:00:00Z"}),
    CancelPairingCode: () => { fakes.calls.push(["Cancel"]); },
    Version: () => "1.2.3",
    Shortcut: () => "Control+Space",
    SetShortcut: () => { throw new Error("another app has that shortcut"); },
    SetNotifications: () => {}, NotifyApproval: () => {}, Notify: (...a) => { fakes.calls.push(["Notify", ...a]); },
    SetState: (s) => { fakes.state = s; },
    LastConversation: () => ({...fakes.conversations[0], items: [{id: "t1", request: "An old question", status: "completed", spoken: "Old.", full: "An **old** answer"}, {id: "t2", request: "And another", status: "interrupted"}]}),
    Conversations: (query) => fakes.conversations.filter((c) => c.title.toLowerCase().includes(query.toLowerCase())),
    Conversation: () => fakes.handlers.LastConversation(),
    ContinueConversation: (id) => { fakes.calls.push(["Continue", id]); },
    NewConversation: (...a) => { fakes.calls.push(["New", ...a]); },
    DeleteConversation: (id) => { fakes.conversations = fakes.conversations.filter((c) => c.id !== id); },
    DeleteHistory: () => { fakes.conversations = []; }, 
    Startup: () => ({os: "test", autoCheck: false, problem: ""}),
    Agents: () => fakes.agents,
    Ask: (id, runner, agent, text) => new Promise((resolve, reject) => { fakes.runs[text] = {id, runner, agent, resolve, reject}; }),
    Interrupt: (id) => {
      const run = Object.values(fakes.runs).find((r) => r.id === id);
      fakes.calls.push(["Interrupt", id]);
      run?.reject(Object.assign(new Error("the request was stopped"), {cause: {code: "interrupted"}}));
    },
    Speak: (text) => { fakes.spoken.push(text); return btoa("sound"); },
    Transcribe: () => { const text = fakes.heard.shift(); if (text instanceof Error) throw text; return {text}; },
  },
  play: async () => {
    let end;
    const done = new Promise((resolve) => { end = () => { fakes.sound = null; resolve(); }; });
    return fakes.sound = {done, stop: end};
  },
  openMicrophone: async (onBlock, {onLost} = {}) => {
    Object.assign(fakes, {onBlock, onLost});
    return {sampleRate: 16000, settings: {}, stop: () => { fakes.onBlock = null; }};
  },
};
const Call = {
  ByName: async (name, ...args) => {
    const method = name.split(".").at(-1);
    return method in fakes.handlers ? fakes.handlers[method](...args) : RealCall.ByName(name, ...args);
  },
};
