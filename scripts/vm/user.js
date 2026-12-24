// The person in scripts/test-setup-vm.sh. Unlike scripts/ui/user.js it uses the
// real app and the real servers, in a virtual machine.
{
  const began = performance.now();
  const note = (what) => call("Note", `${((performance.now() - began) / 1000).toFixed(1).padStart(6)} s  ${what}`);
  const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const text = (id) => $(id).textContent.trim();
  const seen = (id) => !$(id).hidden && ($(id).checkVisibility?.() ?? $(id).getClientRects().length > 0);
  const until = async (what, test, seconds) => {
    const end = performance.now() + seconds * 1000;
    while (!test()) {
      if (performance.now() > end) throw new Error(`waited ${seconds} s until ${what}`);
      await wait(100);
    }
    await note(what);
  };
  let shown = "";
  const watch = setInterval(() => {
    const now = $("install-text").textContent;
    if (seen("install-going") && now !== shown) note(`  ${shown = now}`);
  }, 5000);
  const runFirstLaunch = async () => {
    await until("setup is offered", () => seen("install-start"), 30);
    await note(text("install-size"));
    $("install-start").click();
    await until("it installs, and the next step is open", () => seen("install-going") && seen("step-agent"), 10);
    await until("a tenth is there", () => $("install-bar").value > $("install-bar").max / 10 && $("install-bar").hasAttribute("value"), 600);
    $("install-stop").click();
    await until("it stopped", () => seen("install-start"), 90);
    await note(`${text("install-start")}: ${text("install-size")}`);
    $("install-start").click();
    await until("it goes on", () => seen("install-going"), 10);
    await until("it ended", () => !installer.now.running, 1800);
    await until("both servers work", () => works.earshot && works.mouthpiece, 15);
    await note(`step 1 says: ${text("step-servers")}`.slice(0, 60));
    const spoken = "Please run all the tests and tell me the result.";
    for (const turn of ["first", "second"]) {
      let from = performance.now();
      const clip = await call("Speak", spoken, "en");
      await note(`${turn} sentence spoken in ${Math.round(performance.now() - from)} ms, ${clip.length} letters of base64`);
      from = performance.now();
      const heard = await call("Transcribe", clip, "");
      await note(`heard in ${Math.round(performance.now() - from)} ms: ${heard.text}`);
      if (!/tests/i.test(heard.text)) throw new Error("it heard something else");
    }
    await until("the languages are there", () => $("language").options.length > 10, 10);
    await note([...$("language").options].map((o) => o.value).join(" "));
    const german = await call("Transcribe", await call("Speak", "Alle Tests sind erfolgreich.", "de"), "");
    await note(`German heard as ${german.language}: ${german.text}`);
    await settings.load();
    go("settings");
    await until("Settings offers to remove them", () => seen("here-remove"), 10);
    $("here-remove").click();
    await until("it asks first", () => $("confirm").open, 5);
    $("confirm-yes").click();
    await until("they are removed", () => seen("here-set") && !works.earshot && !works.mouthpiece, 60);
    await note(`Settings says: ${text("here-status")} ${text("here-text")}`);
  };
  runFirstLaunch().then(() => note("RESULT: PASS"), (error) => note(`install says: ${text("install-problem")}`).then(() => note(`RESULT: FAIL ${describe(error)}`))).finally(() => clearInterval(watch));
}
