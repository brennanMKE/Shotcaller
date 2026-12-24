# Shotcaller

Talk to your coding agents. Shotcaller is a desktop app that listens, works out when you have finished speaking, sends your request to an agent on one of your computers, and speaks the answer.

> **Status: proof of concept.** The app has the whole loop, with one Claude Code agent on the same computer. It has not yet been tried with a person speaking. There is no separate runner yet. See the [plan](docs/PLAN.md), the [decisions and test results](docs/decisions.md) and the [issues](issues/Issues.md).

## How it works

1. Select **Start listening** once, then talk.
2. When your turn ends, the words go to an agent as a request. There is no send button to press.
3. A **runner** on one of your computers does the work with Claude Code, Codex or OpenCode.
4. Shotcaller speaks a short answer and shows the full one on screen.
5. Start talking while it speaks and it stops to listen.

## The parts

| Part | Job |
|---|---|
| **Shotcaller app** | Desktop app in Go with [Wails](https://wails.io), for macOS, Windows and Linux. Handles the microphone, turns, conversations and playback, and accepts runner connections. |
| **Shotcaller runner** | Command-line program on each computer that has agent CLIs. Connects to the app, runs the agents and streams back progress and answers. |
| [Earshot](https://github.com/brennanMKE/Earshot) | Speech to text. |
| [Mouthpiece](https://github.com/brennanMKE/Mouthpiece) | Text to speech, in English and Korean. |
| [Karyatid](https://github.com/Kolonnade/Karyatid) | Go library the runner uses to run and sandbox agent CLIs. |

Earshot and Mouthpiece need an Apple Silicon Mac. The app reaches them over the private network, so it can itself run on Windows or Linux.

## Try it on a Mac

Needs Go, Claude Code (signed in), access to the private Karyatid module, and Earshot and Mouthpiece servers on a private network.

1. Create `~/Library/Application Support/Shotcaller/config.json`:

   ```json
   {
     "earshot": {"urls": ["http://127.0.0.1:8090"], "token_file": "/path/to/earshot.token"},
     "mouthpiece": {"urls": ["http://127.0.0.1:8091"], "token_file": "/path/to/mouthpiece.token"},
     "agent": {"workspace": "/path/to/a/project", "model": "haiku"}
   }
   ```

   Servers are tried in order. Leave out `token_file` for a server without authentication. The agent can read, change and run things in its workspace folder, inside Karyatid's sandbox. Without a workspace, there is no agent.
2. Build and open the app: `scripts/build-mac.sh && open build/bin/Shotcaller.app`
3. Select **Run check** and allow the microphone, then **Start listening**.

Tests: `go test ./... && node --test frontend/*.test.mjs`. Add `SHOTCALLER_LIVE=1` to also ask the real Claude Code.

## Compared with Agora

[Agora](https://github.com/Kolonnade/Agora) is a hosted website where people and agents share rooms, and its runners connect to that server. Shotcaller borrows the runner idea, but the runners connect to an app on your desktop, for one person, by voice. It needs no Agora server, PostgreSQL or S3.
