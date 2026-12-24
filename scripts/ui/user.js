// The scripted user. Nothing here waits for a timer, because a locked screen
// stops them.
{
  const results = [];
  const stalls = []; // what the page waited for, whenever Go had to ask
  let now = ""; // what is being done, in case it never ends
  const save = (complete) => RealCall.ByName("main.Service.SaveCheck", JSON.stringify({complete, now, results, stalls}), complete);
  // Lets the page finish everything that is ready.
  let asked = 0, waitingFor = "";
  const settle = async () => {
    for (let i = 0; i < 5; i++) {
      waitingFor = `call ${++asked} since ${new Date().toISOString()}`;
      await RealCall.ByName("main.Service.Startup");
      waitingFor = "";
    }
  };
  // Go asks a page that takes too long what it waits for.
  Events.On("probe", () => {
    stalls.push(`${now}: waits for ${waitingFor || "something else"}; now ${new Date().toISOString()}, ${document.visibilityState}`);
    save(false);
  });
  const text = (id) => $(id).textContent;
  const arrived = {...document.documentElement.dataset}; // before the page has asked for its settings
  // Moves the page's clock on by a second, for clicks that have to wait.
  let ahead = 0;
  const clock = performance.now.bind(performance);
  performance.now = () => clock() + ahead;
  const later = () => { ahead += 1000; };
  const visible = (id) => !$(id).hidden && ($(id).checkVisibility?.() ?? $(id).getClientRects().length > 0);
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
  const last = (part) => document.querySelector(`#log > li:last-child .${part}`).textContent;

  const choose = async (id, value) => { $(id).value = value; $(id).dispatchEvent(new Event("change")); await settle(); };
  const tick = async (id) => { $(id).click(); await settle(); };
  const accept = async () => { $("confirm-yes").click(); await settle(); };
  const calls = (name) => fakes.calls.filter((c) => c[0] === name).at(-1)?.slice(1);

  // The state, details and buttons of each server.
  const rowsOf = (name) => [...document.querySelectorAll(`#${name}-list li`)].map((li) => [[...li.querySelectorAll(".chip")].map((c) => c.textContent).join(" "), li.querySelector("p").textContent, ...[...li.querySelectorAll("button")].map((b) => b.textContent)]);

  const tests = {
    "the first start": async () => {
      equal([visible("guide"), document.querySelectorAll("#log > li").length, last("agent")], [true, 2, "Stopped."], "the last conversation");
      equal(document.querySelector("#log strong").textContent, "old", "formatted");
      equal([arrived.theme, arrived.mode], ["plum", "dark"], "the page came with the colors of the settings file");
      const steps = () => [...document.querySelectorAll("#steps li")].map((li) => li.hasAttribute("data-done"));
      equal([steps(), text("guide-intro")], [[false, true, false], "Say what you want, and hear the answer. Two things are missing:"], "guide");
      equal(["install-start", "guide-find", "allow", "dock", "agent", "hello"].map(visible), [true, false, false, false, false, false], "only what is missing");
      equal(text("install-size"), "Downloads 1.9 GB, once.", "the size");

      const installing = (p) => { Object.assign(fakes.progress, p); installer.draw(structuredClone(fakes.progress)); return settle(); };
      await click("install-start");
      equal([visible("install-start"), visible("install-going"), visible("allow"), text("install-text")], [false, true, true, "Preparing…"], "installs, and the next step is open");
      await installing({done: 4e8, total: 1.9e9, seconds: 200});
      equal([text("install-text"), $("install-bar").value], ["400 MB of 1.9 GB. Ready in about 3 minutes.", 4e8], "how far it is");
      await click("install-stop");
      equal(fakes.calls.at(-1), ["StopInstall"], "stop");
      fakes.plan = {bytes: 1.5e9};
      await installing({state: "stopped"});
      equal([text("install-start"), text("install-size"), visible("allow")], ["Continue", "Downloads 1.5 GB, once.", false], "stopped");
      await click("install-start");
      await installing({state: "failed", code: "disk_full", problem: "x"});
      equal([text("install-problem").startsWith("There is not enough free space"), visible("install-start")], [true, true], "no space");
      await click("install-start");
      fakes.health = {}; fakes.settings.setup_done = false;
      await installing({state: "done", problem: "", code: "", seconds: 0});
      equal([steps(), visible("allow"), visible("install")], [[true, true, false], true, false], "installed");

      fakes.health = {"http://127.0.0.1:2": "unreachable"}; await settings.look(); await settle();
      document.querySelector("#elsewhere summary").click(); await settle();
      fakes.network.mouthpiece = [{name: "Studio Mac", url: "https://studio.example/m", token: false, version: "", unable: false, open: false}];
      await click("guide-find");
      equal([visible("settings"), visible("guide-back"), fakes.settings.discovery], [true, true, true], "looks on the network");
      [...document.querySelectorAll("#mouthpiece-list button")].at(-1).click(); await settle();
      equal(text("guide-back").includes("Next: Allow the microphone"), true, "the next step");
      document.querySelector("#guide-back button").click(); await settle();
      equal([visible("talk"), steps()[0]], [true, true], "servers work");
      await click("allow");
      equal([steps()[2], text("listen"), fakes.onBlock], [true, "Start listening", null], "microphone allowed");
      equal(["dock", "agent", "hello"].map(visible), [true, true, true], "now everything can be used");
      await click("setup-done");
      equal([visible("guide"), fakes.settings.setup_done], [false, true], "closed");
      await click("new");
      equal([document.querySelectorAll("#log > li").length, calls("New")], [0, ["local", "Elliot"]], "new conversation");
      fakes.network.mouthpiece = []; fakes.settings.mouthpiece.urls = ["http://127.0.0.1:2"]; fakes.settings.discovery = false; fakes.calls = []; fakes.health = {};
      await settings.load(); await settings.look();
    },
    "the speech servers on this Mac": async () => {
      document.querySelector("[data-view=settings]").click(); await settle();
      equal([visible("here-set"), visible("here-remove"), text("here-text").endsWith("Downloads 1.5 GB, once.")], [true, false, true], "can be installed");
      await click("here-set");
      installer.draw({...fakes.progress, state: "running", done: 0, total: 5e8, seconds: -1, servers: []});
      equal([visible("here-set"), visible("here-stop"), text("here-status")], [false, true, "Less than 1 MB of 500 MB. Working out how long it takes…"], "installs");
      fakes.plan = {bytes: 0, installed: true};
      installer.draw({...fakes.progress, state: "done"}); await settle();
      equal([visible("here-remove"), visible("here-set"), text("here-status")], [true, false, "Both speech servers run on this Mac."], "installed");
      $("here-remove").click(); await settle(); await accept();
      equal([calls("RemoveServers"), visible("here-set"), text("here-status")], [[], true, "Removed."], "removed");
      fakes.calls = []; document.querySelector("[data-view=talk]").click(); await settle();
    },
    "settings": async () => {
      document.querySelector("[data-view=settings]").click(); await settle();
      equal([visible("talk"), visible("settings"), $("mode").value, text("shortcut-name")], [false, true, "speakers", "Control+Space"], "view");
      await choose("voice", "male"); await choose("wait", "2000");
      equal([fakes.settings.voice, fakes.settings.wait_ms], ["male", 2000], "saved");
      await choose("wait", "250");
      equal([...$("language").options].map((o) => o.textContent), ["Any language", "Arabic (العربية)", "English", "German (Deutsch)", "Korean (한국어)"], "the languages of both servers");
      await choose("language", "de");
      equal([fakes.settings.language, $("language").value], ["de", "de"], "a language");
      await choose("language", "");
      await tick("progress");
      equal([fakes.settings.progress, talk.options.progress], [false, false], "progress");
      await tick("progress");
      await tick("shortcut");
      equal([$("shortcut").checked, fakes.settings.shortcut, text("settings-status")], [false, false, "another app has that shortcut"], "a refused shortcut");
      await tick("notify");
      equal(fakes.settings.notify, true, "notify");
      fakes.broken.SaveSettings = "the disk is full";
      await choose("voice", "female");
      equal([$("voice").value, text("settings-status")], ["male", "the disk is full"], "not saved");
      fakes.broken = {};

      $("mouthpiece-address").value = "http://typed.test";
      await click("earshot-change");
      $("earshot-address").value = " http://a.test:1 "; $("earshot-token").value = "secret";
      $("earshot").requestSubmit(); await settle();
      equal([fakes.settings.earshot.urls, $("earshot-token").value, visible("earshot-token")], [["http://a.test:1", "http://127.0.0.1:1"], "", false], "server");
      equal(calls("SaveSettings"), [{earshot: {urls: ["http://a.test:1", "http://127.0.0.1:1"], token: "secret"}}], "token sent once");
      equal([text("mouthpiece-saved"), $("mouthpiece-address").value, visible("mouthpiece-token")], ["No token is saved.", "http://typed.test", true], "the other server");
      $("mouthpiece").requestSubmit(); await settle();
      const at = (id) => { document.querySelector(`#settings-index [data-open=${id}]`).click(); return document.activeElement.id; };
      equal([at("about-section"), at("servers")], ["about-section", "servers"], "the index");
    },
    "colors": async () => {
      const root = document.documentElement;
      const colors = () => [root.dataset.theme, root.dataset.mode, getComputedStyle(document.body).backgroundColor, getComputedStyle(root).colorScheme];
      const theme = (name) => document.querySelector(`#themes [value=${name}]`);
      equal([document.activeElement.id, colors().slice(0, 2), theme("green").checked], ["servers", ["green", "system"], true], "the default, as the settings say");
      equal([...document.querySelectorAll("#themes label")].map((l) => [l.textContent.trim(), l.querySelector(".sample").dataset.theme]),
        [["Green", "green"], ["Gray", "gray"], ["Blue", "blue"], ["Plum", "plum"], ["Contrast", "contrast"]], "each has a name and a sample");
      await choose("appearance", "light");
      equal([colors(), fakes.settings.appearance], [["green", "light", "rgb(241, 232, 214)", "light"], "light"], "light");
      theme("blue").click(); await settle();
      equal([colors(), fakes.settings.theme, theme("blue").checked, theme("green").checked, calls("SaveSettings")], [["blue", "light", "rgb(232, 238, 246)", "light"], "blue", true, false, [{theme: "blue"}]], "blue at once, and saved");
      equal(getComputedStyle(document.querySelector(".sample[data-theme=plum]")).backgroundColor, "rgb(246, 236, 240)", "a sample keeps its own colors");
      await choose("appearance", "dark");
      equal(colors(), ["blue", "dark", "rgb(15, 22, 34)", "dark"], "dark");
      fakes.broken.SaveSettings = "the disk is full";
      theme("plum").click(); await settle();
      equal([colors().slice(0, 3), theme("blue").checked, text("settings-status")], [["blue", "dark", "rgb(15, 22, 34)"], true, "the disk is full"], "not saved, so the saved colors are back");
      fakes.broken = {};
      fakes.settings.theme = "neon"; await settings.load(); await settle();
      equal([colors()[2], [...document.getElementsByName("theme")].some((t) => t.checked)], ["rgb(20, 26, 19)", false], "a theme that is not known shows the default colors");
      theme("green").click(); await choose("appearance", "system");
      equal([colors().slice(0, 2), fakes.settings.theme, text("settings-status")], [["green", "system"], "green", ""], "back");
    },
    "each server's state": async () => {
      const words = [["works", "Works"], ["unreachable", "Not reachable"], ["needs_token", "Needs a token"], ["token_refused", "Token refused"], ["unable", "Can't transcribe now"], ["other", "Another kind of server"]];
      for (const [state, want] of words) {
        fakes.health["http://a.test:1"] = state;
        await settings.look(); await settle();
        equal(rowsOf("earshot")[0][0], want, state);
      }
      equal(rowsOf("earshot")[1], ["Works", "http://127.0.0.1:1 · version 1.0 · in use", "Remove"], "the next one is used");
      fakes.health = {}; await settings.look(); await settle();
      equal(rowsOf("earshot").slice(0, 2).map((r) => r.slice(2)), [["Remove"], ["Use first", "Remove"]], "both work");
      document.querySelectorAll("#earshot-list li")[1].querySelectorAll("button")[1].click(); await settle();
      equal(fakes.settings.earshot.urls, ["http://a.test:1"], "removed");
    },
    "servers on the network": async () => {
      equal(fakes.calls.some((c) => c[0] === "Servers" && c[1]), false, "no search before a click");
      equal([visible("find-hint"), $("discovery").checked], [true, false], "it says what may come");
      const found = fakes.network.earshot;
      fakes.network.earshot = [];
      await click("find");
      equal([text("find-status").startsWith("Nothing was found"), text("find"), $("find").disabled, fakes.settings.discovery, visible("find-hint")], [true, "Look again", false, true, false], "nothing");
      fakes.network.earshot = found;
      document.querySelector("nav [data-view=talk]").click(); await settle();
      document.querySelector("nav [data-view=settings]").click(); await settle();
      equal([text("find-status"), fakes.settings.earshot.urls], ["Found 2 servers. Use only a computer that you know.", ["http://a.test:1"]], "looks again when Settings opens, and uses nothing by itself");
      const details = [["Found", "http://studio.local:8090 · version 1.2 (0123456789ab) · needs a token · not encrypted", "Use"], ["Found Can't transcribe now", "https://attic.example.ts.net/earshot", "Use"]];
      equal(rowsOf("earshot").slice(1), details, "details");
      await settings.look(); await settle();
      equal(rowsOf("earshot").slice(1), details, "still there after a look without a search");
      const use = async (i) => { document.querySelectorAll("#earshot-list li")[i].querySelector("button").click(); await settle(); };
      await use(1);
      equal(["It will get your Earshot token.", "not encrypted"].map((part) => text("confirm-text").includes(part)), [true, true], "asks before a token goes there");
      $("confirm-no").click(); await settle();
      equal(fakes.settings.earshot.urls, ["http://a.test:1"], "not used");
      await use(1); await accept();
      equal([fakes.settings.earshot.urls, rowsOf("earshot").length, rowsOf("earshot")[0][1].includes("also found on this network")], [["http://studio.local:8090", "http://a.test:1"], 3, true], "used");
      await click("earshot-remove");
      equal([visible("earshot-token"), visible("earshot-token-help"), text("earshot-token-command").endsWith(`Earshot/bin/earshot" token create "Shotcaller"`), fakes.settings.earshot.token_in], [true, true, true, ""], "no token, and how to get one");
      await use(2);
      equal([$("confirm").open, fakes.settings.earshot.urls[0]], [false, "https://attic.example.ts.net/earshot"], "encrypted and without a token, there is nothing to ask");
      await tick("discovery");
      equal(fakes.settings.discovery, false, "off");
    },
    "agents on this computer": async () => {
      await click("add-agent");
      $("agent-name").value = "Bo"; $("agent-workspace").value = "/x"; $("agent-cli").value = "codex";
      $("agent-form").requestSubmit(); await settle();
      equal([visible("agent-form"), fakes.local.agents.at(-1).name, fakes.local.agents.at(-1).cli], [false, "Bo", "codex"], "added");
      const remove = [...document.querySelectorAll("#local-agents button")].at(-1);
      remove.click(); await settle();
      $("confirm-no").click(); await settle();
      equal(fakes.local.agents.length, 2, "kept");
      remove.click(); await settle(); await accept();
      equal([fakes.local.agents.length, $("local-agents").children.length], [1, 1], "removed");
    },
    "history": async () => {
      document.querySelector("[data-view=history]").click(); await settle();
      equal($("conversations").children.length, 1, "listed");
      $("search").value = "nowhere"; $("search").dispatchEvent(new Event("input")); await settle();
      equal([$("conversations").children.length, text("history-status")], [0, "Nothing found."], "searched");
      $("search").value = ""; $("search").dispatchEvent(new Event("input")); await settle();
      document.querySelector("#conversations button").click(); await settle();
      equal([visible("talk"), last("you"), calls("Continue")], [true, "And another", ["c1"]], "opened");
      document.querySelector("[data-view=history]").click(); await settle();
      [...document.querySelectorAll("#conversations button")].at(-1).click(); await settle(); await accept();
      equal([$("conversations").children.length, fakes.conversations.length], [0, 0], "deleted");
      document.querySelector("nav [data-view=talk]").click(); await settle();
      equal(document.querySelectorAll("#log > li").length, 0, "gone from the screen");
    },
    "other computers": async () => {
      document.querySelector("[data-view=settings]").click(); await settle();
      equal([$("runners").children.length, $("pair").disabled, $("listener").value], [1, true, ""], "closed");
      await choose("listener", "every"); $("confirm-no").click(); await settle();
      equal([$("listener").value, fakes.listener.listening], ["", false], "every address refused");
      await choose("listener", "100.64.0.5");
      equal([fakes.listener.address, $("pair").disabled, text("listener-status")], ["100.64.0.5", false, "Paired computers can connect."], "open");
      await click("pair");
      equal([visible("pairing"), $("pairing-code").value], [true, "shotcaller://100.64.0.5:47800/pair#code"], "code");
      runners.paired({state: "paired", runner: {name: "Den"}}); await settle();
      equal([visible("pairing"), $("pairing-code").value, text("runners-status")], [false, "", "Den is paired."], "paired");
      document.querySelector("#runners button").click(); await settle(); await accept();
      equal($("runners").children.length, 0, "removed");
      document.querySelector("nav [data-view=talk]").click(); await settle();
    },
    "requests that outlived a connection": async () => {
      await send("Take long");
      const {id} = fakes.runs["Take long"];
      fakes.waiting = [{id, runner: "r1", runnerName: "Attic", agent: "Elliot", asked: "2026-12-24T01:00:00Z", state: "away"}];
      fakes.runs["Take long"].reject(Object.assign(new Error("lost"), {cause: {code: "away"}})); await settle(); await finish();
      equal(last("agent"), "The connection was lost. The answer will appear above when it is back.", "away");
      equal([visible("waiting"), fakes.sound, $("stop").disabled], [true, null, false], "waits");
      fakes.waiting = [{...fakes.waiting[0], state: "answered", answer: {spoken: "Done.", full: "It is **done**."}}];
      await showWaiting(); await settle();
      equal([text("state"), fakes.state.needs], ["Speaking", true], "needs a person");
      equal([document.querySelector("#waiting strong").textContent, fakes.spoken.at(-1)], ["done", "An earlier answer is ready on the screen."], "answered");
      await finish();
      document.querySelector("#waiting button").click(); await settle();
      equal(fakes.waiting.length, 1, "a click just after Stop became Dismiss");
      later();
      document.querySelector("#waiting button").click(); await settle();
      equal([visible("waiting"), fakes.waiting, $("stop").disabled], [false, [], true], "dismissed");
      fakes.chimes = 0;
    },
    "an agent asks for a site": async () => {
      fakes.approvals = [{id: "a1", agent: "Elliot", runnerName: "Attic", host: "github.com"}];
      await showApprovals(); await settle();
      equal([visible("approvals"), document.querySelector("#approvals strong").textContent, fakes.spoken.at(-1)],
        [true, "github.com", "I need your permission on the screen."], "asked");
      await finish();
      equal([text("state"), text("status"), fakes.state.needs], ["Needs you", "Elliot waits for your permission.", true], "said in the dock");
      document.querySelector("[data-view=settings]").click(); await settle();
      await click("needs");
      equal([visible("talk"), visible("needs")], [true, false], "back from Settings");
      await send("Yes, allow it.");
      equal([visible("approvals"), fakes.approvals.length], [true, 1], "words don't allow it");
      // However long the conversation is and whatever the agent does, the button stays where it is.
      const {runs} = talk;
      talk.show({runner: "local", agent: "Elliot"}, Array.from({length: 30}, (_, i) => ({id: `old${i}`, request: `Request ${i}`, status: "completed", spoken: "Yes.", full: "Yes.\n\nIt is."}))); await settle();
      const place = () => { const {top, bottom} = $("approvals-list").getBoundingClientRect(); return [top, bottom]; };
      const before = place();
      equal([before[0] > 0 && before[1] < innerHeight, document.documentElement.scrollHeight <= innerHeight], [true, true], "in view with a long conversation");
      talk.set({runs}); talk.step(fakes.runs["Yes, allow it."].id, "Reading a file with a name that is much longer than the window is wide, and goes on"); await settle();
      equal(place(), before, "a step does not move it");
      fakes.runs["Yes, allow it."].resolve({spoken: "Fine.", full: "Fine."}); await settle(); await finish();
      const allow = async () => { [...document.querySelectorAll("#approvals button")].find((b) => b.textContent.startsWith("Allow")).click(); await settle(); };
      const decided = () => fakes.calls.filter((c) => c[0] === "Decide");
      const running = performance.now, stopped = running();
      performance.now = () => stopped + ahead; // however slow this computer is
      fakes.approvals = [{id: "a0", agent: "Elliot", runnerName: "Attic", host: "first.example"}, ...fakes.approvals];
      await showApprovals(); await settle(); await finish(); await allow();
      equal(decided(), [], "a click just after the list moved");
      later(); await allow(); await allow();
      equal(decided(), [["Decide", "a0", true]], "a double click");
      later(); await allow();
      performance.now = running;
      equal([fakes.calls.filter((c) => c[0] === "Decide").at(-1), visible("approvals")], [["Decide", "a1", true], false], "allowed");
      fakes.chimes = 0;
    },
    "the tray": async () => {
      equal(fakes.state, {phase: "idle", micOn: false, speaking: false, working: false, needs: false}, "idle");
      actions.microphone(); await settle();
      equal(fakes.state.micOn, true, "on");
      actions.microphone(); await settle();
      equal(fakes.state.micOn, false, "off");
      talk.set({microphone: "on"}); talk.set({microphone: "off"}); await settle();
      equal(fakes.state.micOn, false, "the last state wins");
    },
    "typed request, answer and replay": async () => {
      await send("How many tests are there?");
      equal([text("state"), text("status"), fakes.chimes, visible("quiet"), visible("stop")], ["Working", "", 1, false, true], "working");
      talk.step(fakes.runs["How many tests are there?"].id, "Reading main.go");
      equal(text("status"), "Reading main.go", "step");
      await answer("How many tests are there?", "There are forty tests in this project.", "**40** tests");
      equal([last("you"), last("agent"), fakes.spoken.at(-1)], ["How many tests are there?", "40 tests", "There are forty tests in this project."], "answer");
      equal([text("state"), visible("quiet"), visible("stop")], ["Speaking", true, false], "speaking");
      await click("quiet");
      equal([text("state"), last("agent"), visible("again")], ["Not listening", "40 tests", true], "silenced");
      await click("again");
      equal(Boolean(fakes.sound), true, "speaking again");
      dispatchEvent(new KeyboardEvent("keydown", {key: "Escape"})); await settle();
      equal([fakes.sound, visible("again")], [null, true], "the Escape key");
      await click("again"); await finish();
      equal([text("state"), text("status"), visible("again")], ["Not listening", "Ready. The speech servers answer.", false], "finished");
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
      equal(text("state"), "Listening", "listening");
      fakes.heard.push("Run the tests, please.");
      await say(1, 0); await say(1, 0.2);
      equal([text("state"), text("status")], ["Hearing you", ""], "hearing");
      await say(0.7, 0); await say(0.1, 0);
      equal([text("status"), text("partial"), visible("done")], ["Go on, or wait…", "Run the tests, please. …", true], "a pause");
      await say(0.2, 0);
      equal([last("you"), visible("partial")], ["Run the tests, please.", false], "request");
      await answer("Run the tests, please.", "They all pass.");
      await finish();
      equal(text("state"), "Listening", "listening again");
      fakes.heard.push(Object.assign(new Error("nothing"), {cause: {code: "no_speech"}}));
      await say(1, 0.2); await say(2, 0);
      equal([text("state"), last("you")], ["Listening", "Run the tests, please."], "noise");
      await say(1, 0.2); await click("discard");
      equal([text("state"), visible("done")], ["Listening", false], "discarded");
      fakes.heard.push(Object.assign(new Error("Earshot refused it"), {cause: {code: "unauthorized"}}), "Sent by hand.");
      await say(1, 0.2); await click("done");
      equal([text("state"), text("unheard-text"), visible("unheard"), visible("fix")], ["Needs you", "Earshot refused it", true, false], "not transcribed");
      await click("retry");
      equal([last("you"), visible("attention")], ["Sent by hand.", false], "tried again");
      await click("stop");
      await click("listen");
      equal([text("state"), text("listen")], ["Not listening", "Start listening"], "off");
    },
    "sending with the button": async () => {
      await tick("automatic");
      equal([fakes.settings.automatic, $("wait").disabled], [false, true], "off");
      await click("listen");
      fakes.heard.push("First half,", "second half.");
      await say(1, 0); await say(1, 0.2); await say(5, 0);
      equal([text("status"), text("listen"), visible("done"), text("partial")], ["Go on, or press Stop and send.", "Stop and send", false, "First half, …"], "waits for the button");
      await say(1, 0.2); await click("listen");
      equal([last("you"), text("listen"), fakes.onBlock], ["First half, second half.", "Start listening", null], "sent");
      await click("stop");
      await tick("automatic");
    },
    "a speech server that does not answer": async () => {
      for (const url of fakes.settings.earshot.urls) fakes.health[url] = "unreachable";
      await settings.look(false, true); await settle();
      equal([text("state"), text("status"), visible("fix"), $("send").disabled], ["Not ready", "Earshot is not reachable, so it can't hear you. You can type.", true, false], "Earshot");
      fakes.health = Object.fromEntries(fakes.settings.mouthpiece.urls.map((url) => [url, "unreachable"]));
      await settings.look(false, true); await settle();
      equal([text("state"), text("status")], ["Not listening", "Mouthpiece is not reachable, so answers are only shown."], "Mouthpiece");
      fakes.health = {};
      await settings.look(false, true); await settle();
      equal([text("status"), visible("fix")], ["Ready. The speech servers answer.", false], "both answer");
    },
    "the developer window": async () => {
      const sent = [];
      Events.On("dev", ({data}) => sent.push(data));
      Events.On("dev-checking", ({data}) => sent.push({kind: "check", data}));
      const until = async (what, ready) => {
        for (let i = 0; !ready(); i++) {
          if (i === 4000) throw new Error(`no ${what}: ${JSON.stringify(sent).slice(-500)}`);
          await settle();
        }
      };
      await send("A private question"); await answer("A private question", "A private answer."); await finish();
      equal([devOpen, sent], [false, []], "nothing is sent while it is closed");
      document.querySelector("nav [data-view=settings]").click(); await settle();
      await click("developer");
      await until("developer window", () => devOpen); // the real window has loaded and says so
      document.querySelector("nav [data-view=talk]").click(); await settle();
      await send("A private question"); talk.step(fakes.runs["A private question"].id, "Reading private.txt"); await answer("A private question", "A private answer."); await finish();
      await until("times", () => sent.some((e) => e.kind === "times" && e.sound !== undefined));
      equal([sent.some((e) => e.what === "asked"), sent.some((e) => e.what === "done"), sent.some((e) => e.server === "mouthpiece")], [true, true, true], "the request is there");
      equal(/private/i.test(JSON.stringify(sent)), false, "and its words are not");
      await RealCall.ByName("main.Service.CloseDeveloper");
      await until("end", () => !devOpen);
    },
    "a second request, and removing it": async () => {
      await send("Run the tests"); await send("Then deploy");
      talk.accept(fakes.runs["Then deploy"].id, "queued"); await settle();
      const row = document.querySelector("#log > li:last-child");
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
      fakes.agents.runners = [...runners, {...runners[0], id: "r1", name: "Attic"}];
      await showAgents();
      await send("Mina, which one are you?");
      equal([visible("choice"), $("choices").children.length], [true, 2], "asked");
      $("choices").children[1].click(); await settle();
      equal([visible("choice"), fakes.runs["which one are you?"].runner], [false, "r1"], "chosen");
      await click("stop");
      fakes.agents.runners = runners;
      await showAgents();
    },
    "talking over an answer with a headset": async () => {
      await choose("mode", "headset");
      await click("listen");
      await send("Tell me a story"); await answer("Tell me a story", "Once upon a time there was a runner.");
      equal(Boolean(fakes.sound), true, "speaking");
      await say(0.4, 0.2);
      equal([fakes.sound, text("state")], [null, "Hearing you"], "interrupted");
      fakes.heard.push("Make it shorter, please.");
      await say(1, 0); await say(0.3, 0);
      equal([last("you"), fakes.sound], ["Make it shorter, please.", null], "asked");
      await click("stop"); await click("listen");
    },
    "holding a button to talk": async () => {
      await choose("mode", "hold");
      const key = async (type) => { document.body.dispatchEvent(new KeyboardEvent(type, {code: "Space", bubbles: true, cancelable: true})); await settle(); };
      equal(text("listen"), "Hold to talk", "ready");
      await key("keydown");
      equal([text("listen"), Boolean(fakes.onBlock)], ["Talk now", true], "held");
      fakes.heard.push("Held request."); await say(1, 0.2); await key("keyup");
      equal([last("you"), fakes.onBlock, text("listen")], ["Held request.", null, "Hold to talk"], "released");
      await click("stop");
      await key("keydown"); await say(0.1, 0.2); await key("keyup");
      equal([last("you"), text("status")], ["Held request.", "Hold the button or the space bar."], "too short");
      const down = new PointerEvent("pointerdown", {button: 0, bubbles: true});
      $("listen").setPointerCapture = () => {};
      $("listen").dispatchEvent(down); await settle();
      equal(text("listen"), "Talk now", "pressed");
      $("listen").dispatchEvent(new PointerEvent("pointerup", {bubbles: true})); await settle();
      equal(fakes.onBlock, null, "let go");
      actions.talk(); await settle(); dispatchEvent(new Event("blur"));
      fakes.heard.push("From another app."); await say(1, 0.2); actions.talk(); await settle();
      equal(last("you"), "From another app.", "the shortcut");
      await click("stop");
      actions.talk(); await settle(); await key("keyup");
      equal(Boolean(fakes.onBlock), true, "a key does not end the shortcut's recording");
      fakes.onLost(); await settle();
      equal([text("listen"), text("status").startsWith("The microphone stopped."), pressed], ["Hold to talk", true, false], "unplugged");
      $("listen").click(); await settle();
      equal(text("listen"), "Talk now", "without a pointer");
      $("listen").click(); await settle();
      await choose("mode", "speakers");
    },
    "allowing the microphone while it is in use": async () => {
      await click("listen");
      $("allow").click(); await settle();
      equal([text("listen"), Boolean(fakes.onBlock)], ["Stop listening", true], "still on");
      await click("listen");
      equal([text("listen"), fakes.onBlock], ["Start listening", null], "off");
    },
    "an agent that is gone": async () => {
      const {runners} = fakes.agents;
      await choose("agent", JSON.stringify(["local", "Mina"]));
      fakes.agents.runners = [{...runners[0], agents: runners[0].agents.filter((a) => a.name !== "Mina")}]; await showAgents();
      equal([$("agent").selectedOptions[0].textContent, $("send").disabled, chosen().agent], ["Mina (no longer set up)", true, "Mina"], "not another one");
      fakes.agents.runners = runners; await showAgents();
      await choose("agent", JSON.stringify(["local", "Elliot"]));
    },
    "an agent whose computer connects later": async () => {
      const {runners} = fakes.agents;
      const attic = {...runners[0], id: "r1", name: "Attic"};
      restore({runner: "Attic", agent: "Mina", items: [{id: "x1", request: "Shall I?", status: "completed", spoken: "Yes.", full: "Yes."}]});
      equal([$("agent").selectedOptions[0].textContent, $("send").disabled, chosen().agent], ["Mina (not connected)", true, "Mina"], "waits for it");
      fakes.agents.runners = [...runners, attic]; await showAgents();
      equal([$("agent").value, talk.runs.at(-1).to.runner, $("send").disabled], [JSON.stringify(["r1", "Mina"]), "r1", false], "connected");
      talk.remove(["x1"]);
      await choose("agent", JSON.stringify(["local", "Elliot"]));
      fakes.agents.runners = runners; await showAgents();
      equal(chosen().agent, "Elliot", "back");
    },
    "no agents and an offline runner": async () => {
      const {runners} = fakes.agents;
      fakes.agents.runners = [{...runners[0], agents: null}];
      await showAgents();
      equal([$("send").disabled, visible("guide"), visible("dock"), document.querySelector("#step-agent .todo").hidden], [true, true, false, false], "no agents: the guide comes back");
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
      now = name;
      await save(false);
      try {
        await run();
        results.push({name, ok: true, detail: ""});
      } catch (error) {
        results.push({name, ok: false, detail: `${error} ${error.stack}`});
      }
    }
    now = "quitting";
    await save(true);
  };
}
