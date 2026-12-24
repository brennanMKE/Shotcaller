// The scripted user. Nothing here waits for a timer, because a locked screen
// stops them.
{
  const results = [];
  const save = (complete) => RealCall.ByName("main.Service.SaveCheck", JSON.stringify({complete, results}), complete);
  // Lets the page finish everything that is ready.
  const settle = async () => { for (let i = 0; i < 5; i++) await RealCall.ByName("main.Service.Startup"); };
  const text = (id) => $(id).textContent;
  const visible = (id) => !$(id).hidden && $(id).getClientRects().length > 0;
  const equal = (got, want, what) => {
    if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
  };
  const click = async (id) => {
    if ($(id).disabled || !visible(id)) throw new Error(`${id} can't be clicked`);
    $(id).click();
    await settle();
  };
  const send = async (words) => { $("text").value = words; $("compose").requestSubmit(); await settle(); };
  const answer = async (words, spoken, full = spoken) => { fakes.runs[words].resolve({spoken, full}); await settle(); };
  const finish = async () => { fakes.sound.stop(); await settle(); };
  const say = async (seconds, level) => {
    for (let i = 0; i < seconds * 50; i++) fakes.onBlock?.(new Float32Array(320).map((_, j) => j % 2 ? level : -level));
    await settle();
  };
  const last = (part) => document.querySelector(`#log li:last-child .${part}`).textContent;

  const tests = {
    "typed request, answer and replay": async () => {
      await send("How many tests are there?");
      equal([text("status"), fakes.chimes, $("quiet").disabled, $("stop").disabled], ["Working…", 1, true, false], "working");
      talk.step(fakes.runs["How many tests are there?"].id, "Reading main.go");
      equal(text("status"), "Reading main.go", "step");
      await answer("How many tests are there?", "There are forty tests in this project.", "**40** tests");
      equal([last("you"), last("agent"), fakes.spoken.at(-1)], ["How many tests are there?", "**40** tests", "There are forty tests in this project."], "answer");
      equal([$("quiet").disabled, $("stop").disabled], [false, true], "speaking");
      await click("quiet");
      equal([text("status"), last("agent"), visible("again")], ["", "**40** tests", true], "silenced");
      await click("again");
      equal(Boolean(fakes.sound), true, "speaking again");
      await finish();
      equal([text("status"), visible("again")], ["", false], "finished");
    },
    "stopping the agent": async () => {
      await send("Rewrite everything");
      await click("stop");
      equal([last("agent"), $("stop").disabled, $("send").disabled, fakes.sound], ["Stopped.", true, false, null], "stopped");
    },
    "a failed request": async () => {
      await send("Break something");
      fakes.runs["Break something"].reject(Object.assign(new Error("the runner is offline"), {cause: {code: "offline"}}));
      await settle();
      equal([last("agent"), fakes.spoken.at(-1)], ["the runner is offline", "I lost the connection to that computer."], "failed");
      await finish();
    },
    "a spoken request": async () => {
      await click("listen");
      equal(text("status"), "Listening. The microphone is on.", "listening");
      fakes.heard.push("Run the tests, please.");
      await say(1, 0); await say(1, 0.2);
      equal(text("status"), "Hearing you…", "hearing");
      await say(2, 0);
      equal(last("you"), "Run the tests, please.", "request");
      await answer("Run the tests, please.", "They all pass.");
      await finish();
      equal(text("status"), "Listening. The microphone is on.", "listening again");
      fakes.heard.push(Object.assign(new Error("nothing"), {cause: {code: "no_speech"}}));
      await say(1, 0.2); await say(2, 0);
      equal([text("status"), last("you")], ["Listening. The microphone is on.", "Run the tests, please."], "noise");
      await click("listen");
      equal([text("status"), text("listen")], ["", "Start listening"], "off");
    },
    "no agents and an offline runner": async () => {
      const {runners} = fakes.agents;
      fakes.agents.runners = [{...runners[0], agents: null}];
      await showAgents();
      equal([$("send").disabled, text("agents").startsWith("No agent is set up.")], [true, true], "no agents");
      fakes.agents.runners = [{...runners[0], online: false}];
      await showAgents();
      equal([$("send").disabled, $("agent").selectedOptions[0].textContent], [true, "Elliot on This computer (offline)"], "offline");
      fakes.agents.runners = runners;
      await showAgents();
      equal($("send").disabled, false, "back");
    },
  };

  globalThis.addEventListener("unhandledrejection", (e) => results.push({name: "unhandled error", ok: false, detail: `${e.reason} ${e.reason?.stack}`}));
  globalThis.runUser = async () => {
    for (const [name, run] of Object.entries(tests)) {
      try {
        await run();
        results.push({name, ok: true, detail: ""});
      } catch (error) {
        results.push({name, ok: false, detail: `${error} ${error.stack}`});
      }
      await save(false);
    }
    await save(true);
  };
}
