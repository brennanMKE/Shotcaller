// Part of the page only in scripts/test-ui.sh.
const fakes = globalThis.fakes = {
  chimes: 0, spoken: [], runs: {}, sound: null, onBlock: null, heard: [],
  agents: {problem: "", settings: "runner.json", runners: [{name: "This computer", os: "test", clis: [], online: true,
    agents: [{name: "Elliot", cli: "claude", model: "haiku"}, {name: "Mina", cli: "codex"}]}]},
  handlers: {
    Startup: () => ({os: "test", autoCheck: false, problem: ""}),
    Agents: () => fakes.agents,
    Ask: (id, runner, agent, text) => new Promise((resolve, reject) => { fakes.runs[text] = {id, runner, agent, resolve, reject}; }),
    Interrupt: (id) => {
      const run = Object.values(fakes.runs).find((r) => r.id === id);
      run.reject(Object.assign(new Error("the request was stopped"), {cause: {code: "interrupted"}}));
    },
    Speak: (text) => { fakes.spoken.push(text); return btoa("sound"); },
    Transcribe: () => { const text = fakes.heard.shift(); if (text instanceof Error) throw text; return {text}; },
  },
  play: async () => {
    let end;
    const done = new Promise((resolve) => { end = () => { fakes.sound = null; resolve(); }; });
    return fakes.sound = {done, stop: end};
  },
  openMicrophone: async (onBlock) => {
    fakes.onBlock = onBlock;
    return {sampleRate: 16000, settings: {}, stop: () => { fakes.onBlock = null; }};
  },
};
const Call = {
  ByName: async (name, ...args) => {
    const method = name.split(".").at(-1);
    return method in fakes.handlers ? fakes.handlers[method](...args) : RealCall.ByName(name, ...args);
  },
};
