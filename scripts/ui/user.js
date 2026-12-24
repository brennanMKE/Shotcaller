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
      equal([last("agent"), fakes.spoken.at(-1)], ["the runner is offline", "That computer isn't connected."], "failed");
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
    "a second request, and removing it": async () => {
      await send("Run the tests"); await send("Then deploy");
      talk.accept(fakes.runs["Then deploy"].id, "queued"); await settle();
      const row = document.querySelector("#log li:last-child");
      equal([last("agent"), row.querySelector(".stop").textContent], ["Waiting for the request before it.", "Remove"], "waiting");
      row.querySelector(".stop").click(); await settle();
      equal([last("agent"), $("stop").disabled], ["Stopped.", false], "removed");
      await send("stop");
      equal([$("stop").disabled, talk.runs.at(-1).text], [true, "Then deploy"], "a typed command");
    },
    "another agent by name, and a choice": async () => {
      await send("Mina, how are you?");
      equal([fakes.runs["how are you?"].agent, last("times")], ["Mina", "Mina on This computer"], "named");
      await answer("how are you?", "I am fine.");
      equal(fakes.spoken.at(-1), "From Mina. I am fine.", "announced");
      await finish();
      const {runners} = fakes.agents;
      fakes.agents.runners = [...runners, {...runners[0], name: "Attic"}];
      await showAgents();
      await send("Mina, which one are you?");
      equal([visible("choice"), $("choices").children.length], [true, 2], "asked");
      $("choices").children[1].click(); await settle();
      equal([visible("choice"), fakes.runs["which one are you?"].runner], [false, "Attic"], "chosen");
      await click("stop");
      fakes.agents.runners = runners;
      await showAgents();
    },
    "talking over an answer with a headset": async () => {
      $("mode").value = "headset"; $("mode").dispatchEvent(new Event("change"));
      await click("listen");
      await send("Tell me a story"); await answer("Tell me a story", "Once upon a time there was a runner.");
      equal(Boolean(fakes.sound), true, "speaking");
      await say(0.4, 0.2);
      equal([fakes.sound, text("status")], [null, "Hearing you…"], "interrupted");
      fakes.heard.push("Make it shorter, please.");
      await say(2, 0);
      equal([last("you"), fakes.sound], ["Make it shorter, please.", null], "asked");
      await click("stop"); await click("listen");
    },
    "holding a button to talk": async () => {
      $("mode").value = "hold"; $("mode").dispatchEvent(new Event("change"));
      const key = async (type) => { document.body.dispatchEvent(new KeyboardEvent(type, {code: "Space", bubbles: true, cancelable: true})); await settle(); };
      equal(text("listen"), "Hold to talk", "ready");
      await key("keydown");
      equal([text("listen"), Boolean(fakes.onBlock)], ["Talk now", true], "held");
      fakes.heard.push("Held request."); await say(1, 0.2); await key("keyup");
      equal([last("you"), fakes.onBlock, text("listen")], ["Held request.", null, "Hold to talk"], "released");
      await click("stop");
      await key("keydown"); await say(0.1, 0.2); await key("keyup");
      equal([last("you"), text("status")], ["Held request.", ""], "too short");
      const down = new PointerEvent("pointerdown", {button: 0, bubbles: true});
      $("listen").setPointerCapture = () => {};
      $("listen").dispatchEvent(down); await settle();
      equal(text("listen"), "Talk now", "pressed");
      $("listen").dispatchEvent(new PointerEvent("pointerup", {bubbles: true})); await settle();
      equal(fakes.onBlock, null, "let go");
      $("mode").value = "speakers"; $("mode").dispatchEvent(new Event("change"));
    },
    "no agents and an offline runner": async () => {
      const {runners} = fakes.agents;
      fakes.agents.runners = [{...runners[0], agents: null}];
      await showAgents();
      equal([$("send").disabled, text("agents").startsWith("No agent is set up.")], [true, true], "no agents");
      fakes.agents.runners = [{...runners[0], online: false}];
      await showAgents();
      equal([$("send").disabled, $("agent").selectedOptions[0].textContent], [true, "Elliot on This computer (claude, offline)"], "offline");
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
