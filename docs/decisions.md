# Decisions and test results

## Choices, 2026-12-23

- **Wails v3.2.0, not v2.** v3 lets a window allow the microphone on macOS, Windows and Linux. The source of v2.16.0 has no handling for that permission. v3 also has the tray icon the plan needs later.
- **Plain JavaScript, no bundler.** The frontend is embedded as it is, so building needs only Go.
- **Agents run in a separate runner.** The app starts the bundled `shotcaller-runner` and talks to it as it will to runners on other computers ([protocol](protocol.md)). The key is new for each launch and travels over standard input, so it is in no argument list or environment. When the app goes away, so does the runner.
- **Agents are defined only in `runner.json`.** A runner tells the app names, CLIs and models, and takes no changes. For the runner that comes with the app, the settings page edits the file itself, with the runner's own checks, and starts the runner again. An `agent` in an older `config.json` is copied there once.
- **A request is never run twice.** If the runner restarts during a request, the request fails and the person asks again.
- **No agents on Windows yet,** because Karyatid has no sandbox there. `"allow_unsandboxed": true` in `runner.json` overrides this, and is not recommended.
- **Stand-in turn detector.** `frontend/turn.mjs` ends a turn after 1.2 s of quiet, judged by loudness. Earshot's modules replace it (M3).
- **One conversation model.** `frontend/conversation.mjs` holds what is going on and has no browser dependencies. Stopping the voice and stopping the agent are separate actions.
- **Progress is spoken as a kind of work,** such as "I'm reading files", after 45 seconds and then once a minute. Steps contain paths and commands, which sound bad.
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
- **Speech servers must have private or tailnet addresses.** The client refuses others and does not follow redirects, because requests carry speech and a token. The same rule is in Family Help Desk.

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
| A complete request from a person speaking | Not tested |

### The loop without a microphone

`SHOTCALLER_LIVE=1 go test -run TestLiveLoop -v .` uses a clip from Mouthpiece in place of a person, then real Earshot, Claude Code (Haiku) and Mouthpiece, all on one M4 Pro. Each request made the agent read a file. One run:

| Request | Clip | Text | Answer | Sound |
|---|---|---|---|---|
| English | 2.9 s | 4.1 s (first request after the server started) | 3.4 s | 0.1 s |
| Korean | 8.9 s | 1.1 s | 3.1 s | 0.1 s |

Add the 1.2 s of quiet that ends a turn. The Korean transcript had one wrong word and a repeated sentence; the answer was still right. The app shows the same times under each answer.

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
- Linux needs GTK 4, WebKitGTK 6.0, and the GStreamer base, good and bad plugins with PulseAudio support. The exact packages are in `.github/workflows/ci.yml`. The runner has no user namespaces, so CI turns WebKit's sandbox off. Users should not.
- Windows needs the WebView2 runtime, and microphone access for desktop apps turned on in its privacy settings.
