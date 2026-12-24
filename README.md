# Shotcaller

Talk to your coding agents. Shotcaller is a desktop app that listens, works out when you have finished speaking, sends your request to an agent on one of your computers, and speaks the answer.

> **Status: concept.** There is no code yet. [PLAN.md](PLAN.md) has the design, the open questions and the order of work.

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

## Compared with Agora

[Agora](https://github.com/Kolonnade/Agora) is a hosted website where people and agents share rooms, and its runners connect to that server. Shotcaller borrows the runner idea, but the runners connect to an app on your desktop, for one person, by voice. It needs no Agora server, PostgreSQL or S3.
