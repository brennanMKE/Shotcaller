# Shotcaller

![A green headset with an orange arrow, between the sound of a voice and an answer](docs/images/banner.png)

Talk to your agents. Shotcaller is a desktop app that listens, works out when you have finished speaking, sends your request to an agent on one of your computers, and speaks the answer.

![A conversation in Shotcaller: a request, the full answer, and a request in Korean](docs/images/talk.png)

*Example content.*

> **Status: early.** [Download](https://github.com/brennanMKE/Shotcaller/releases) it for macOS, Windows or Ubuntu, or [build it yourself](docs/building.md). The [issues](issues/Issues.md) say what is missing.

## How it works

1. Select **Start listening** once, then talk. Or hold a button while you talk.
2. When you stop, your words are written and go to an agent as a request a quarter second later. You can make that longer, or send with the button.
3. A **runner** on one of your computers does the work with Claude Code, Codex or OpenCode.
4. Shotcaller speaks a short answer and shows the full one on screen. The voice is computer-generated.

## The parts

| Part | Job |
|---|---|
| **Shotcaller app** | Desktop app in Go with [Wails](https://wails.io), for macOS, Windows and Linux. Handles the microphone, turns, conversations and playback, and accepts runner connections. |
| **Shotcaller runner** | Command-line program on each computer that has agent CLIs. Connects to the app, runs the agents and streams back progress and answers. |
| [Earshot](https://github.com/brennanMKE/Earshot) | Speech to text. |
| [Mouthpiece](https://github.com/brennanMKE/Mouthpiece) | Text to speech, in English and Korean. |
| [Karyatid](https://github.com/Kolonnade/Karyatid) | Go library the runner uses to run and sandbox agent CLIs. |

Earshot and Mouthpiece need an Apple Silicon Mac. The app reaches them over the private network, so it can itself run on Windows or Linux.

## What you need

- A Mac with macOS 13 or later and Apple Silicon, a PC with Windows 10 or later, or Ubuntu 24.04, for the app.
- For the voice, a Mac with Apple Silicon and macOS 14 or later, with 8 GB of memory or more. It can be the same Mac, and the app can install the two servers there. Shotcaller 0.1.0 is made for [Earshot 0.2.0](https://github.com/brennanMKE/Earshot/releases/tag/v0.2.0) and [Mouthpiece 0.2.0](https://github.com/brennanMKE/Mouthpiece/releases/tag/v0.2.0). It reaches them only at private or Tailscale addresses.
- Claude Code, Codex or OpenCode 2.6 or later, signed in, on the computer where agents work. On Windows that has to be [another computer](docs/runner.md).

## Your first conversation

1. Open Shotcaller. It shows only what is still missing.
2. **Voice:** on a Mac with Apple Silicon and macOS 14 or later, select **Set up on this Mac**. It downloads about 1.9 GB, once, and says how long that takes. It installs [Earshot](https://github.com/brennanMKE/Earshot) and [Mouthpiece](https://github.com/brennanMKE/Mouthpiece), makes their tokens and connects them. You need no Terminal and no other tools. This has been tested on macOS 26 and 27, not yet on 14 or 15.
   If another Mac of yours has them already, open **Use another Mac that has them**. On Windows and Linux this is the only way. See [Servers on another Mac](#servers-on-another-mac).
3. **Agent:** give it a name that is easy to say, and choose the folder it works in. It can change files and run commands in that folder. You can do this while the voice installs.
4. **Microphone:** select **Allow the microphone**, and agree when the system asks.
5. Select **Say hello to it**, then **Start listening**, and ask something.

### Servers on another Mac

Select **Look on this network**, then **Use** beside one Earshot and one Mouthpiece that you know. Or type their addresses, for example over Tailscale, which this does not search. If a server needs a token, whoever runs it makes one for you. Both should say "Works".

Without the app, `scripts/discover.sh config.json` in a copy of this repository writes the addresses it finds to a settings file. Check them, because anyone on the network can announce a server.

## Things you can say

| Say | What happens |
|---|---|
| "Elliot, run the tests" | The request goes to Elliot, whichever agent is selected |
| "Elliot" | Elliot is selected |
| "Stop", "Cancel", "멈춰", "그만해" | The agent stops |
| "Be quiet", "조용히 해" | The voice stops, and the agent goes on |
| "Say that again", "다시 말해 줘" | You hear the last answer again |

These count only as a whole turn: "Stop the server" is a request like any other. You can add to a request while the agent works on it.

The line above the big button says what the app does now, and whether your speech servers answer. Orange means that something happens now, or that it needs you.

Closing the window leaves Shotcaller in the menu bar or tray. Its icon has a filled middle while the microphone is on.

## More

- [Agents on other computers](docs/runner.md)
- [Privacy and security](docs/privacy.md)
- [When something doesn't work](docs/troubleshooting.md)
- [Building and testing](docs/building.md), and [checks that need a person](docs/checks-by-a-person.md)
- [Decisions and test results](docs/decisions.md), the [plan](docs/PLAN.md) and the [protocol](docs/protocol.md)

## Compared with Agora

[Agora](https://github.com/Kolonnade/Agora) is a hosted website where people and agents share rooms, and its runners connect to that server. Shotcaller borrows the runner idea, but the runners connect to an app on your desktop, for one person, by voice. It needs no Agora server, PostgreSQL or S3.
