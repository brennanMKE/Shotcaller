# Shotcaller: plan

This was written before any code. [decisions.md](decisions.md) records what has been chosen and tested since. Items marked **Decided** come from the owner's request. Everything else is a proposal to confirm or change.

## Goal

One person speaks a request, an agent on one of their computers does it, and they hear the result, without touching the keyboard.

**Decided**

- Use Earshot with end-of-turn detection to listen, and Mouthpiece to speak.
- Runners on other computers connect to this desktop app, much as Agora's runners connect to its website.
- The app runs on multiple platforms, built with Wails and Go.

**Not in the first version**

- Several people, shared rooms, or a hosted server.
- A wake word, or listening when the app is closed.
- Telling speakers apart, or capturing call audio.
- Mobile.
- Connecting to an Agora server.

## Architecture

```
 desktop app (Wails)                                 each computer with agent CLIs
 ┌─────────────────────────────────────┐            ┌────────────────────────────┐
 │ microphone → segments → end of turn │            │ shotcaller-runner          │
 │ conversation, runs, playback        │◀─ connect ─│   Karyatid                 │
 │ runner listener                     │── run ────▶│   claude / codex / opencode│
 │                                     │◀─ steps, ──│   workspace                │
 └───────┬───────────────────┬─────────┘   answer   └────────────────────────────┘
         │ WAV segments      │ sentences
         ▼                   ▼
   Earshot (Mac)       Mouthpiece (Mac)
   POST /v1/transcribe POST /v1/speak
```

Go holds the state, tokens and network connections. The web frontend holds the display. The app calls Earshot and Mouthpiece from Go, so their tokens never reach the frontend.

## One turn

1. **Listen.** Audio is split into segments at pauses, and each is transcribed while listening continues.
2. **End the turn.** After enough silence, and once every segment is transcribed, the joined text becomes a request.
3. **Route.** It goes to the selected agent, or to one named at the start ("Elliot, run the tests"). If the name is unclear, ask rather than guess.
4. **Run.** The runner sends the text to the agent's live session and streams short progress steps.
5. **Speak.** The app speaks a short answer one sentence at a time and shows the full answer.
6. **Listen again.** Follow-ups continue the same session.

### States

`idle` → `listening` → `hearing` → `finishing turn` → `working` → `speaking` → `listening`

Listening continues during `working` and `speaking`. Keep two actions separate:

- **Speaking over the answer** stops playback at once. It does not stop the agent.
- **Stopping the agent** takes a clear request ("stop", or the button), handled by the app without asking a model.

If a person adds something while the agent works, Karyatid either steers it into the running turn or queues it as the next one, depending on the CLI.

### What is spoken

Agent answers contain code, paths, tables and Markdown that sound bad aloud. Ask the agent for two parts: a spoken summary of one to three plain sentences, and the full answer for the screen. If the summary is missing, speak a cleaned-up first paragraph.

Mouthpiece takes plain text in `en` or `ko`, up to 2,000 characters by default. Send a sentence at a time so sound starts sooner, and choose the language from the text. For long work, speak a brief acknowledgment, then only important progress. The app should state that the voice is computer-generated, as Mouthpiece asks.

## Listening

End-of-turn detection belongs to Earshot. Shotcaller has a copy in `frontend/earshot` (see `decisions.md`), and its own microphone capture. It is specified in `issues/0001.md` to `0006.md` in the Earshot repository:

| Issue | Provides |
|---|---|
| 0001 | Segmenter: splits audio at pauses |
| 0002 | Microphone capture with an `AudioWorklet` |
| 0003 | Ordered transcription queue |
| 0004 | Turn controller: `onSpeechStart`, `onPartial`, `onTurn` |
| 0005 | Hands-free mode in Earshot's own page, a working example |
| 0006 | Tuning with real speech, and client documentation |

These are browser JavaScript modules, which suits a Wails frontend. The queue accepts a `transcribe` function, so the app can pass one that calls Go. `onSpeechStart` is the signal to stop playback.

The proposed waits are 1.2 s of silence when the text looks finished and 2.5 s when it does not. Earshot took about 1.9 s for a clip of roughly 5.6 s on an M2, so expect around 2.5 s from the end of a short request to its text, before the agent starts.

### Main risk: the microphone inside Wails

Wails uses each platform's own web view, and they may differ in microphone access, `AudioWorklet` support and echo cancellation. Linux (WebKitGTK) is the most doubtful. **Test this before building on it.**

- **Plan A:** capture in the frontend with Earshot's modules.
- **Plan B:** capture in Go with a native audio library such as `malgo` (miniaudio). This makes behavior the same everywhere, but needs a Go version of the segmenter and turn controller, a C toolchain for each platform, and separate echo cancellation.

Echo cancellation matters either way: without it, the app hears its own voice and interrupts itself. The first version can offer a headset mode, and a mode that ignores the microphone while speaking.

## Runners

The runner makes an outgoing connection to the app and keeps it open, so a runner's computer needs no open port.

This differs from Agora in one important way: Agora's server is always on, and a desktop app is not. Runners must reconnect quietly after the app sleeps, quits or changes network, and work in progress must survive a dropped connection.

### Proposal: a small protocol of our own

Use a WebSocket with versioned JSON messages, and build the runner on Karyatid's `runtime`, `confine`, `redact`, `detect` and `usage` packages.

The alternative is to imitate Agora's runner API so that `kolo runner` works unchanged. That API also carries rooms, tasks, pipelines, schedules and Agora's MCP tools, none of which Shotcaller has, so it would mean building much of Agora. Take its ideas, not its interface.

| Direction | Message | Content |
|---|---|---|
| runner → app | `hello` | Protocol version, runner name, OS, CLIs found, agents offered, unfinished runs |
| app → runner | `run` | Run id, agent, conversation id, text |
| runner → app | `accepted` | Run id: started, queued or steered |
| runner → app | `step` | Run id, one short redacted line, such as "Running go test" |
| runner → app | `finish` | Run id, status, spoken summary, full answer, usage |
| app → runner | `interrupt` | Run id |
| both | `ping` | Keeps the connection alive and detects loss |

- Make messages safe to repeat by run id: a reconnect must not run a request twice.
- The runner keeps a finished result until the app confirms it.
- Keep one live CLI process per agent and conversation, as Karyatid supports, so follow-ups avoid a cold start.

### Agents

An agent is a name, a CLI, a model, a workspace folder, an access level and instructions. Define agents in the **runner's** configuration on its own computer. The app can then choose among them but cannot give itself more access to that computer.

## Security

Speech that is misheard, or spoken by someone else in the room, can become a command on another computer.

- **Pairing:** the app shows a one-time code, and the runner exchanges it for a key of its own. The app stores only a hash, and can remove a runner.
- **Network:** listen on loopback by default. Listening on a private network is a setting. Never send runner traffic unencrypted over an open network: use TLS with a certificate pinned at pairing, or a private network that encrypts, such as Tailscale.
- **Browsers:** check the `Origin` header on the runner listener, so a web page cannot connect to it.
- **Confinement:** run agents in Karyatid's sandbox with workspace access by default. If no sandbox is available, refuse to run unless the owner has chosen otherwise in the runner's configuration.
- **Confirmation:** require a click for actions such as pushing, deploying or deleting. A spoken "yes" is not enough. How to detect these actions reliably is an open question; the sandbox is the real limit.
- **Privacy:** never write audio to disk. Never log transcripts, answers or tokens. Keep tokens in the system keychain where there is one. Show clearly when the microphone is on.
- Agent CLIs send requests to their own providers. Speech stays on the private network, but the text of a request does not.

## Platforms

| | App | Runner |
|---|---|---|
| macOS | First. Needs the microphone usage text in `Info.plist`, signing and notarization. | First. Karyatid uses Seatbelt. |
| Linux | After the microphone test. | Karyatid uses bubblewrap: file rules only, no network host filtering. |
| Windows | After the microphone test. | Later. Karyatid has no sandbox there and its code has not been run on Windows. |

The app uses Wails v3, for the reasons in [decisions.md](decisions.md).

## Suggested layout

```
main.go, app.go       Wails entry point and the methods the frontend calls
frontend/             web UI; Earshot's listening modules, copied at a pinned version
cmd/shotcaller-runner/  the runner
internal/speech/      Earshot and Mouthpiece clients, with failover between servers
internal/config/      settings file
internal/local/       starts the runner that comes with the app
internal/hub/         runner connections, runs
internal/pairing/     one-time codes, keys and the app's certificate
internal/listener/    where runners on other computers connect
internal/service/     the runner as a login service
internal/protocol/    messages shared by the app and the runner
internal/runner/      the runner: settings, connection, runs
internal/agent/       one conversation with an agent CLI, on Karyatid
internal/store/       conversations and settings (SQLite)
```

For both speech servers, try the next one on a 503 or no answer, and not on other errors. Agora's `internal/earshot` client is a useful reference, but Go does not allow importing it from another module.

## Order of work

0. **Test the risky parts.** In a bare Wails app on macOS, Windows and Linux: open the microphone, run an `AudioWorklet`, play sound, and check whether the microphone hears it. Choose Plan A or B and record the results in `docs/decisions.md`.
1. **Runner without voice.** Typed request → app → runner on the same computer → answer on screen. Use Karyatid's fake runtime in tests.
2. **Speak.** Add Mouthpiece, spoken summaries and stopping playback.
3. **Listen.** Add Earshot's modules and complete the loop: talk, run, hear the answer. Needs Earshot 0001-0004.
4. **Other computers.** Add pairing, encryption, reconnecting, and several runners and agents.
5. **Daily use.** Add interruption, confirmations, conversation history, settings and a tray icon.
6. **Release.** Package for each platform.

Steps 1 and 2 do not depend on Earshot, so both projects can move at once. Both speech servers have a `--fake-engine` option for development without models.

## Questions for the owner

1. Should the first version talk to one selected agent, or choose by name from the start? *Suggested: one selected agent.*
2. Is listening continuous until stopped, or should there also be a push-to-talk key? *Suggested: both, since push-to-talk works in noisy rooms.*
3. Should agents be defined on the runner, as proposed, or in the app?
4. Is Linux required for the app's first release, given the microphone risk?
5. Should Shotcaller later connect to Agora rooms as well as its own runners?
6. Will the repository be public, and under which license?
