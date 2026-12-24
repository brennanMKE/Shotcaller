# Decisions and test results

## Choices, 2026-12-23

- **Wails v3.2.0, not v2.** v3 lets a window allow the microphone on macOS, Windows and Linux. The source of v2.16.0 has no handling for that permission. v3 also has the tray icon the plan needs later.
- **Plain JavaScript, no bundler.** The frontend is embedded as it is, so building needs only Go.
- **Agents run in a separate runner.** The app starts the bundled `shotcaller-runner` and talks to it as it will to runners on other computers ([protocol](protocol.md)). The key is new for each launch and travels over standard input, so it is in no argument list or environment. When the app goes away, so does the runner.
- **Agents are defined only in `runner.json`.** The app sees names, CLIs and models. An `agent` in an older `config.json` is copied there once.
- **A request is never run twice.** If the runner restarts during a request, the request fails and the person asks again.
- **No agents on Windows yet,** because Karyatid has no sandbox there. `"allow_unsandboxed": true` in `runner.json` overrides this, and is not recommended.
- **Stand-in turn detector.** `frontend/turn.mjs` ends a turn after 1.2 s of quiet, judged by loudness. Earshot's modules replace it (M3).
- **The microphone is ignored while the app works or speaks,** so it cannot answer itself. Interrupting by voice waits for the echo test.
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
| OpenCode 2.6.5 | **Does not work:** Karyatid 0.1.0 refuses its server (#0027) |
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
- Linux needs GTK 4, WebKitGTK 6.0, and the GStreamer base, good and bad plugins with PulseAudio support. The exact packages are in `.github/workflows/ci.yml`. The runner has no user namespaces, so CI turns WebKit's sandbox off for the bare program. Users should not.
- CI also installs the packages and checks audio with the installed app. On Linux that is with WebKit's sandbox on. **Added on 2026-12-23 and not run yet.** Installing the WebView2 runtime where it is missing is not tested, because CI's Windows has it.
- Windows needs the WebView2 runtime, and microphone access for desktop apps turned on in its privacy settings.
