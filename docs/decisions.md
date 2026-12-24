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
| Microphone in the app bundle | **Not known.** The check did not finish; the screen was locked, so nobody could answer a permission prompt |
| Echo cancellation | **Not known** |
| Claude Code (Haiku) in the sandbox | 2.9 s for a first answer that read a file, 1.0 s for a follow-up in the same session |
| Earshot with real speech | Not tested from this app |
| A complete spoken request and answer | Not tested |

## Windows and Linux

The app compiles for both (Linux with the `purego` tag). It has not been run on either. To record results there, start it with `--check report.json`.
