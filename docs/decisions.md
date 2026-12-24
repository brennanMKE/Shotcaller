# Decisions and test results

## Choices, 2026-12-23

- **Wails v3.2.0, not v2.** v3 lets a window allow the microphone on macOS, Windows and Linux. The source of v2.16.0 has no handling for that permission. v3 also has the tray icon the plan needs later.
- **Plain JavaScript, no bundler.** The frontend is embedded as it is, so building needs only Go.
- **Agents run in a separate runner.** The app starts the bundled `shotcaller-runner` and talks to it as it will to runners on other computers ([protocol](protocol.md)). The key is new for each launch and travels over standard input, so it is in no argument list or environment. When the app goes away, so does the runner.
- **Agents are defined only in `runner.json`.** A runner tells the app names, CLIs and models, and takes no changes. For the runner that comes with the app, the settings page edits the file itself, with the runner's own checks, and starts the runner again. An `agent` in an older `config.json` is copied there once.
- **A request is never run twice.** If nobody can say whether it was done, the app says so and a person decides ([protocol](protocol.md#repeats-and-lost-connections)).
- **The pairing text carries the certificate's fingerprint,** so the owner's copy is what proves who the app is. A short spoken code could not do that ([protocol](protocol.md#pairing)).
- **Other computers have their own listener,** with TLS, off until the owner chooses an address. The local runner's listener stays as it was. A key works on one of them only.
- **An answer nobody has seen stays with the runner.** The app confirms it when a person has seen it, so quitting or a crash before that loses nothing. If History is on, the answer is stored there as soon as it arrives.
- **The runner's service belongs to the user,** because agent CLIs keep their sign-in there.
- **No agents on Windows yet,** because Karyatid has no sandbox there. `"allow_unsandboxed": true` in `runner.json` overrides this, and is not recommended.
- **Turn detection comes from Earshot.** `frontend/earshot` is a copy of its modules at one commit, updated with `scripts/update-earshot.sh`. Speech is transcribed at each pause of 0.6 s. The person then has the time chosen in Settings (0.25 s at first) to say more, counted from when the words are written, and then the request is sent. This is the owner's rule; how a sentence looks no longer matters. Without automatic sending, only the button ends a request.
- **A turn with a piece that could not be transcribed is held**, never sent without that piece. **Try again** or simply saying more transcribes it again.
- **Stop listening** sends a sentence that was already complete, and forgets half a one. Holding a button still sends one clip, without looking for pauses.
- **One conversation model.** `frontend/conversation.mjs` holds what is going on and has no browser dependencies. Stopping the voice and stopping the agent are separate actions.
- **Progress is spoken as a kind of work,** such as "I'm reading files", after 45 seconds and then once a minute. Steps contain paths and commands, which sound bad.
- **The main window shows one state and one main control** ([design](design.md)). The colors are those of the icon and follow the system's light or dark setting. Orange is only for what happens now or needs the person.
- **The configured speech servers are asked directly**, at the start, every minute and after a failure, because mDNS does not reach servers on Tailscale. The network is searched only after a person has asked for it once, since the system may then ask them for permission. A look by itself never reads the keychain.
- **The developer window stores nothing.** One list (`frontend/debug.mjs`) decides what reaches it, and no request, answer or step does.
- **The page is tested in the real web view** by a scripted user (`scripts/test-ui.sh`), because Node misses faults that only a browser has.
- **Three ways to use the microphone.** With speakers it is ignored while the app speaks, until echo cancellation is measured (#0001). With a headset, talking stops the answer; a noise, or the app's own words, lets it go on from the sentence that was cut. Or it is open only while a button is held.
- **The runner holds follow-ups** for CLIs that can't take one during a turn (Claude Code and OpenCode), because their own queues can't give one back. Codex adds it to the running turn.
- **A name at the start of a request chooses the agent** for that request only. It may be misheard by a few letters, if a comma or a name ending shows that it is a name. If two agents fit, the person chooses on screen.
- **Tokens go in the system's keychain or a token file,** and the page only learns which. The settings file keeps what this version does not know, is replaced in one step, and is never written over when it is not valid JSON.
- **On macOS the keychain is used through the Security framework** (`keybase/go-keychain`), not through the `security` command as `zalando/go-keyring` does. An item saved by that command can be read by anyone who runs it, and agents can. With an ad hoc signature, macOS asks again after each rebuild. Windows and Linux use `go-keyring`.
- **On Linux a token file is safer than the keychain.** The Secret Service gives an unlocked secret to any program of the user, and Karyatid's sandbox does not close its socket. Agents can't read a token file that the settings name.
- **Conversations are kept in SQLite,** in `history.db` beside the settings, with `modernc.org/sqlite`, which needs no cgo. Requests and answers are stored as text, never audio. Deleted text is overwritten in the file (`secure_delete`), and there is no write-ahead log, which could keep a copy. The agent CLIs keep their own records of sessions, and Shotcaller does not delete those.
- **Search looks through the text itself.** SQLite's full-text search finds whole words, or needs three characters, and neither suits Korean.
- **A conversation belongs to one agent on one runner.** The runner saves the CLI's session under the conversation's id, so using the stored id again after a restart continues the session. A request that was running when the app ended is shown as interrupted.
- **Lasting damage is stopped at the network, not by matching commands** (#0022). A list of dangerous commands is easy to get around, for example with a script, so it would only look safe. On macOS every push or deploy has to pass the sandbox's proxy, which refuses all hosts except the CLI's provider. An agent may be set to ask instead: Karyatid's `Ask` hook holds the connection, and a person clicks in the app. The runner enforces it. **Not covered:** Linux, where bubblewrap doesn't filter hosts; changes and deletions inside the workspace; and what happens on a site once it is allowed. Tried with Claude Code (Haiku) and `curl`: refused without a click, and loaded with one.
- **Speech servers must have private or tailnet addresses.** The client refuses others and does not follow redirects, because requests carry speech and a token. The same rule is in Family Help Desk.
- **The macOS app is for Apple Silicon only.** A universal build is possible, and compiles, but makes the two programs about twice as large (62 MB instead of 30 MB), and no Intel Mac is available to test it. macOS 26 is the last version for Intel Macs, and the speech servers need Apple Silicon anyway.
- **One entitlement: `com.apple.security.device.audio-input`,** for the app. The web view's JIT runs in Apple's own process. The runner has none: hardened runtime does not pass to the agent CLIs it starts, and Seatbelt works without one. Agents cannot send Apple Events to other apps, because the app does not ask for that.
- **No automatic updates yet.** People install a newer version over the old one. An updater needs a public place for releases and one more signing key to protect, which is not worth it before there are users. The app does not check for new versions, and does not say it does.
- **The Windows installer is not signed.** That needs a certificate or signing service that costs money each year, and CI has no secrets. SmartScreen warns until then. Sign before offering it to people who do not know where it came from.
- **Windows installs for one person,** with NSIS, so there is no administrator prompt. The WebView2 bootstrapper is the one inside the Wails module, which `go.sum` pins. It downloads the runtime from Microsoft.
- **The Linux package is a `.deb` for Ubuntu 24.04 only,** the one distribution tested. It has an AppArmor profile, because Ubuntu 24.04 stops other programs from making the user namespaces that WebKit's sandbox and the runner's bubblewrap need.

## Tested on macOS 27 (M4 Pro)

| Test | Result |
|---|---|
| Page in the web view | Secure context at `wails://localhost` |
| `AudioWorklet` | Works: 48 kHz, 960-sample blocks |
| Microphone outside an app bundle | Not available: `navigator.mediaDevices` is missing |
| Microphone in the app bundle | Works. Brennan spoke to the app, and the end of the turn was detected well (their impression, no measurements) |
| Echo cancellation on real speakers | **Not known** |
| Claude Code (Haiku) in the sandbox | 2.9 s for a first answer that read a file, 1.0 s for a follow-up in the same session |
| Codex in the sandbox, through the runner | 7.8 s for a first answer that read a file, 2.3 s for a follow-up |
| OpenCode 2.6.5 in the sandbox, through the runner | 43.5 s for a first answer that read a file, 1.4 s for a follow-up. Needs Karyatid newer than 0.1.0 |
| Typed request, stop, and follow-up in the real page | Works. Playback was left out, because a locked screen suspends the page's timers and sound |
| The loop without a microphone | Works in English and Korean, see below |
| Developer ID signature, hardened runtime | The app and the runner start from a copy taken out of the disk image. The web view loads; behind the locked screen the audio check stops at the same step as it does without the hardened runtime. Karyatid's Seatbelt tests and this repo's runner tests, with fake agents, pass when signed the same way |
| Notarization, another Mac, the microphone in the signed app | Not tested |
| A complete request from a person speaking | Not tested |

### The loop without a microphone

`SHOTCALLER_LIVE=1 go test -run TestLiveLoop -v .` uses a clip from Mouthpiece in place of a person, then real Earshot, Claude Code (Haiku) and Mouthpiece, all on one M4 Pro. Each request made the agent read a file. One run:

| Request | Clip | Text | Answer | Sound |
|---|---|---|---|---|
| English | 2.9 s | 4.1 s (first request after the server started) | 3.4 s | 0.1 s |
| Korean | 8.9 s | 1.1 s | 3.1 s | 0.1 s |

These were measured with the old detector: add the 1.2 s of quiet that ends a turn. The Korean transcript had one wrong word and a repeated sentence; the answer was still right.

With the present one, on 2026-12-24 on the same Mac, clips played in real time to the listener and transcribed by the real Earshot: a 5.6 s English request was ready 1.9 s after the speech ended, and a Korean one 1.6 s. That includes the wait for more. A pause of 1 s inside a request did not end it. The app shows such times under each answer.

## Tested on Windows and Linux

CI runs the app with `--check` on both, with virtual sound devices, and keeps each report. **Decision: capture stays in the web view (plan A) on every platform.** Nothing so far needs native capture in Go.

| | Windows Server 2025, WebView2 | Ubuntu 24.04, WebKitGTK 6.0 |
|---|---|---|
| Microphone | Works, 48 kHz | Works, 44.1 kHz |
| `AudioWorklet` | Works | Works |
| Playback, heard by the microphone | Works | Works |
| Level of the app's own sound, echo cancellation off | -8.8 dB | -15.6 dB |
| Level with it on | -15.3 dB | -15.1 dB: no reduction, although the web view reports it is on |

- The virtual cable feeds sound straight back, so these echo levels only suggest what real speakers do. Do not count on echo cancellation on Linux.
- Not tested: real hardware, permission prompts, and conversations with an agent.
- WebKitGTK keeps sound suspended until a click or until the page is recording. **Start listening** and **Send** are clicks, so normal use is not affected.
- Linux needs GTK 4, WebKitGTK 6.0, and the GStreamer base, good and bad plugins with PulseAudio support. The exact packages are in `.github/workflows/ci.yml`. The runner has no user namespaces, so CI turns WebKit's sandbox off for the bare program. Users should not.
- CI also installs the packages and checks audio with the installed app. On Linux that is with WebKit's sandbox on. Both pass. Installing the WebView2 runtime where it is missing is not tested, because CI's Windows has it.
- Windows needs the WebView2 runtime, and microphone access for desktop apps turned on in its privacy settings.
