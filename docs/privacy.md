# Privacy and security

## Where your words go

| What | Goes to | Stored |
|---|---|---|
| Your speech | Your Earshot server, at each pause while the app listens, also if you then discard it | Never by Shotcaller |
| Your requests, and what the agent reads to answer them | The runner, then the provider of its CLI, such as Anthropic or OpenAI, under your own account | In Shotcaller's history on this computer, and in the CLI's own records |
| Spoken answers | Your Mouthpiece server | Never as sound |
| Full answers | This computer | In Shotcaller's history. A runner keeps an answer until you have seen it, for at most 7 days |

Shotcaller has no server of its own, no account, and sends no statistics. It talks to speech servers only at private or Tailscale addresses, and refuses others. **Look on this network** asks the local network for servers, first when you select it. Anyone there can answer, so choose only a computer you know. Speech to a server on another computer is encrypted only if that connection is, for example by Tailscale or HTTPS. A [runner on another computer](runner.md) always uses an encrypted connection.

**The microphone** is on only while the app says so, on the page and in the tray icon. While it is on, sound is examined on this computer, and only what sounds like speech is sent to Earshot. That includes other people in the room.

**History** is the file `history.db` in the app's settings folder, readable only by you and not encrypted. You can turn it off (a request that is running then keeps its text, but its answer is not stored), limit how long it is kept, or delete it in Settings. Claude Code, Codex and OpenCode keep their own records, which Shotcaller does not delete.

**Tokens** for the speech servers are kept in the system's keychain or in a file that you name. On Linux a file is safer, because agents can reach the keychain there.

**Set up on this Mac** downloads what the speech servers need from GitHub, the Python Package Index and Hugging Face. Nothing you say goes there. The two servers then run on this Mac, start when you sign in, and answer only this Mac. The app makes a token for each and keeps it in a file that only you can read. **Remove from this Mac** in Settings takes all of it away again.

## What an agent can do

A runner starts agents only in the folders that the owner of that computer chose. The app cannot change that from another computer. [Karyatid](https://github.com/Kolonnade/Karyatid)'s sandbox limits an agent to its folder, and hides Shotcaller's settings and common places for secrets.

Inside its folder an agent can change and delete files and run commands without asking. So:

- Use folders that are under version control, and push or back up what matters.
- **Speech can be misheard,** and anyone in the room can speak. Shotcaller does not ask before an agent acts.
- An agent can be misled by text it reads, such as a web page or a file from someone else.

Limits of the sandbox:

- On macOS an agent reaches only its provider's internet addresses, and other programs on the same computer. You can let the app ask you before other sites, one by one ([runner.md](runner.md#other-sites)). A site you allow can receive anything the agent can read.
- On Linux the sandbox limits files but not the network.
- On Windows there is no sandbox, so agents don't run there unless the owner overrides that. Don't.

Karyatid's [README](https://github.com/Kolonnade/Karyatid#readme) lists the rest.

## Computer-generated voice

Every answer you hear is made by a computer. It is not a recording of a person.
