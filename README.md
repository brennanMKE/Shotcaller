# Shotcaller

Talk to your coding agents. Shotcaller is a desktop app that listens, works out when you have finished speaking, sends your request to an agent on one of your computers, and speaks the answer.

> **Status: prototype.** You can talk to agents on the same computer through a separate runner. Runners on other computers come later. See the [plan](docs/PLAN.md), the [decisions and test results](docs/decisions.md) and the [issues](issues/Issues.md).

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

Needs Go, Claude Code (signed in), and Earshot and Mouthpiece servers on a private network.

1. Create `~/Library/Application Support/Shotcaller/config.json`:

   ```json
   {
     "earshot": {"urls": ["http://127.0.0.1:8090"], "token_file": "/path/to/earshot.token"},
     "mouthpiece": {"urls": ["http://127.0.0.1:8091"], "token_file": "/path/to/mouthpiece.token"}
   }
   ```

   Servers are tried in order. Leave out `token_file` for a server without authentication.
2. Create `runner.json` in the same folder, with the agents on this computer:

   ```json
   {
     "agents": [
       {"name": "Elliot", "cli": "claude", "model": "haiku", "workspace": "/path/to/a/project"}
     ]
   }
   ```

   `cli` is `claude`, `codex` or `opencode` (version 2.6 or later 2.x). An agent can read, change and run things in its workspace, inside Karyatid's sandbox. Add `"access": "chat"` for file tools only: no shell and no web, except that Codex keeps a sandboxed shell. `effort` and `instructions` are optional. Open the app again after a change.
   Conversations are kept in `history.db` in the same folder. Add `"history": {"on": true, "days": 30}` to `config.json` to remove them after 30 days, or `"on": false` to store no more.
3. Build and open the app: `scripts/build-mac.sh && open build/bin/Shotcaller.app`
4. Select **Run check** and allow the microphone, then **Start listening**.

Tests: `go test ./... && node --test frontend/*.test.mjs`. To also ask real agents, add `SHOTCALLER_LIVE_CLIS="claude:haiku codex"`. `SHOTCALLER_LIVE=1` runs the whole loop with real speech servers.

## Packages

The version is in `internal/version/VERSION`. The app, the runner (`shotcaller-runner --version`) and every package take it from there. Packages go to `build/bin`.

**macOS** (Apple Silicon, macOS 13 or later). `scripts/build-mac.sh dmg` signs with the Developer ID certificate in your keychain and makes a disk image. Other Macs open it only if Apple has notarized it:

```sh
xcrun notarytool store-credentials shotcaller-notary   # once; asks for your key
NOTARY_PROFILE=shotcaller-notary scripts/build-mac.sh dmg
```

**Ubuntu 24.04.** `scripts/build-linux.sh` makes a `.deb` with the app and the runner. Install it with `sudo apt install ./shotcaller_*.deb`, which also installs what it needs. On another computer the package can be used for its runner alone.

**Windows 10 or later** (64-bit). `scripts/build-windows.sh` makes an installer, on any system with Go and NSIS. It installs for one person, without an administrator, and adds the WebView2 runtime if it is missing. It is not signed, so Windows warns about an unknown publisher.

> On Windows, Shotcaller uses runners on other computers. Agents do not run on the Windows computer itself, because Karyatid has no sandbox there.

CI builds the Ubuntu and Windows packages, installs them, checks audio and uninstalls them. They are kept as artifacts of each run.

There are no automatic updates. Install a newer version over the old one; settings are kept.

## Compared with Agora

[Agora](https://github.com/Kolonnade/Agora) is a hosted website where people and agents share rooms, and its runners connect to that server. Shotcaller borrows the runner idea, but the runners connect to an app on your desktop, for one person, by voice. It needs no Agora server, PostgreSQL or S3.
