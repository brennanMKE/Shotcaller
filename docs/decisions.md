# Decisions and test results

## Choices, 2026-12-23

- **Wails v3.2.0, not v2.** v3 lets a window allow the microphone on macOS, Windows and Linux. The source of v2.16.0 has no handling for that permission. v3 also has the tray icon the plan needs later.
- **Plain JavaScript, no bundler.** The frontend is embedded as it is, so building needs only Go.
- **One agent inside the app, for now.** The proof of concept runs Claude Code through Karyatid in the app itself. The runner (M1) replaces this. Until then an agent works only on macOS and Linux, because Karyatid has no sandbox on Windows.
- **Stand-in turn detector.** `frontend/turn.mjs` ends a turn after 1.2 s of quiet, judged by loudness. Earshot's modules replace it (M3).
- **The microphone is ignored while the app works or speaks,** so it cannot answer itself. Interrupting by voice waits for the echo test.
- **Speech servers must have private or tailnet addresses.** The client refuses others and does not follow redirects, because requests carry speech and a token. The same rule is in Family Help Desk.

## Tested on macOS 27 (M4 Pro)

| Test | Result |
|---|---|
| Page in the web view | Secure context at `wails://localhost` |
| `AudioWorklet` | Works: 48 kHz, 960-sample blocks |
| Microphone outside an app bundle | Not available: `navigator.mediaDevices` is missing |
| Microphone in the app bundle | **Not known.** The check waits at the microphone. The screen was locked, so nobody could answer a permission prompt |
| Echo cancellation on real speakers | **Not known** |
| Claude Code (Haiku) in the sandbox | 2.9 s for a first answer that read a file, 1.0 s for a follow-up in the same session |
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
