# Runners on other computers

A runner lets the app use the agents on another computer. It connects to the app, so only the app's computer needs an open port. macOS and Linux only: there is no sandbox for agents on Windows.

> Tested between two virtual machines, macOS 26 and Ubuntu 24.04, in both directions: pairing, `install`, requests, a lost connection, a restart of each computer, and removal. A stand-in took the place of the agent CLI, and a relay carried the encrypted connection, because the two machines could not reach each other directly. A firewall between two real computers is not tested yet.

## Quick start

1. In the app, choose the address where runners can connect. See [Let runners connect](#let-runners-connect).
2. On the other computer, install at least one agent CLI (Claude Code, Codex or OpenCode) and sign in to it as the user who will run the runner. On Linux, install `bubblewrap` too.
3. Put the runner there. On Ubuntu, the app's `.deb` includes it (Intel and AMD only), with the permission that Ubuntu 24.04 needs for the sandbox. A runner that you build yourself there has no such permission: `doctor` then reports a problem with the sandbox. With Go: `go build -o ~/.local/bin/shotcaller-runner ./cmd/shotcaller-runner` in a copy of this repository. On a Mac you can instead copy it out of `Shotcaller.app/Contents/MacOS/`. Keep it in a place that stays.
4. In the app, make a pairing text. It works once, for 5 minutes. On the other computer, run `shotcaller-runner pair --name mini`, and paste it. Do not put it in the command itself.
5. Name the agents in the file that `pair` prints. See [Agents](#agents).
6. `shotcaller-runner doctor`, and then `shotcaller-runner install`.

Now `shotcaller-runner status` should say that it is connected, and the app shows the agents.

## Commands

| Command | What it does |
|---|---|
| `pair [--name <name>]` | Exchanges the pairing text for a key. The name is what the app shows; the computer's name is the default |
| `run` | Runs in this terminal until Control-C. Good for a first try |
| `status` | Shows the pairing, the connection, the service and the agents |
| `doctor` | Checks the pairing, the app's address and certificate, the key, the sandbox, and each agent's folder and CLI |
| `install` | Starts it now and at every login: a LaunchAgent on macOS, a systemd user service on Linux. Run it again after moving the program or changing `PATH` |
| `restart` | Starts it again. Needed after a change to `runner.json` or a new version of the program. It stops what the agents are doing |
| `remove` | Removes the service, and keeps the pairing and settings |
| `address <host:port>` | Follows the app to a new address or port, without pairing again. Agents work on |

The service runs as you, not as root, because agent CLIs keep their sign-in with the user. On macOS it needs you to be signed in on the screen. On Linux, `loginctl enable-linger` starts it at boot.

`install` saves the present `PATH` for the agents, so run it in a terminal where `git`, compilers and other tools they need can be found.

## Agents

Agents are defined on the computer where they run, in `runner.json`. The app can only choose among them. It can't change them or give them more access.

```json
{
  "agents": [
    {"name": "Elliot", "cli": "claude", "model": "haiku", "workspace": "/path/to/a/project"},
    {"name": "Mina", "cli": "codex", "workspace": "/path/to/notes", "access": "chat", "instructions": "Answer briefly."}
  ]
}
```

| Field | Meaning |
|---|---|
| `name` | What you call it. Needed |
| `workspace` | The folder it works in. Needed |
| `cli` | `claude` (default), `codex` or `opencode` |
| `access` | `workspace` (default) or `chat` |
| `network` | Leave it out to refuse every site except the CLI's own provider. `ask` shows a question in the app for each other site. macOS only: see below |
| `model`, `effort`, `instructions` | Optional |

| Access | Allows |
|---|---|
| `workspace` | Read, change and run things in the workspace, and use the web, inside the operating system's sandbox |
| `chat` | File tools in the workspace only: no shell and no web. Codex keeps a sandboxed shell |

The sandbox is Seatbelt on macOS and bubblewrap on Linux, where it limits files but not which hosts an agent can reach. Without a sandbox, agents do not start. `"allow_unsandboxed": true` overrides that, and is not recommended: a misheard sentence could then change anything that you can.

### Other sites

On macOS an agent's programs reach only its CLI's provider, so a misheard request can't push code or deploy anything. With `"network": "ask"`, the app asks before each other site, such as `github.com`. Only a click allows it, for that site and that request. Without a click within 2 minutes, or without the app, the answer is no.

This does not replace the sandbox, and it has limits:

- **On Linux nothing filters sites.** An agent with `workspace` access can push or deploy with whatever credentials it can read. Use `chat` access if that matters.
- Allowing a site allows everything there: reading, pushing and deleting. It covers whatever computer the name leads to, also on your own network.
- When the request ends, connections to that site are closed, also those of programs the agent left running. What was already sent can't be taken back.
- Nothing asks before the agent changes or deletes files in its own workspace. Use version control.
- The CLI's own web search and page reading run at the provider for some CLIs, and are not filtered.
- Git over SSH does not work, because only web connections can be allowed. Use HTTPS.

An agent without work for 30 minutes is ended, along with programs it left running. The next request goes on with the same conversation.

Anyone who can speak to the app can make these agents act, so choose workspaces with that in mind.

## Let runners connect

The app listens for other computers only after you choose an address in it. The usual port is 47800.

| Address | Use it when |
|---|---|
| **Tailnet** (`100.x.y.z`) | Both computers are on [Tailscale](https://tailscale.com). The best choice: the address stays the same, works away from home, and only your own devices can reach it |
| **Private** (`192.168.x.y`, `10.x.y.z`) | Both computers are always on the same network. Give the app's computer a fixed address in the router, because runners connect to the address they were paired with |
| **Loopback** (`127.0.0.1`) | You bring the port over yourself, for example with `ssh -R 47800:127.0.0.1:47800 other-computer`. Then change the address on the runner to `127.0.0.1:47800` |
| **Every interface** | You need several of these at once. The port is then open on every network the computer joins, including public Wi-Fi |

Traffic is encrypted, and a runner needs a key, on every one of them. Do not forward the port from the internet: Tailscale does the same job without exposing it.

### Firewalls on the app's computer

- **macOS** may ask whether Shotcaller may accept incoming connections. Allow it. If you chose otherwise earlier, change it in System Settings → Network → Firewall → Options.
- **Windows** asks on first use. Allow private networks only. If a tailnet connection is still refused, Tailscale's interface may count as public: allow TCP port 47800 from `100.64.0.0/10`.
- **Linux** does not ask. With `ufw`: `sudo ufw allow in on tailscale0 to any port 47800 proto tcp`.
- With **Tailscale access rules**, allow the runner's computer to reach TCP port 47800 on the app's computer.

## Files

They are in `~/Library/Application Support/shotcaller-runner` on macOS and `~/.config/shotcaller-runner` on Linux. `--dir <folder>` chooses another. Agents can't read this folder.

| File | Content |
|---|---|
| `pairing.json` | The app's address and fingerprint, and the key. Only you may read it. Never copy it to another computer: pair that one instead |
| `runner.json` | The agents |
| `runner.log`, `runner.log.old` | When it connected and what went wrong, at most 1 MB each. No requests, answers or keys |
| `status.json` | For the `status` command |
| `state/` | Session ids, and answers that the app has not confirmed: for at most 7 days and 10 MiB |

## When something is wrong

Start with `shotcaller-runner doctor`.

- **The app can't be reached.** Is it open, and does its computer have the address it listens on? Check the firewall. If the address changed, use `address`.
- **The certificate is not the app's.** Another program may answer at that address. If the app's settings folder was deleted, it has a new certificate: pair again.
- **The app refused the key.** The runner was removed in the app. Pair again; the service notices by itself.
- **The app and the runner do not work together.** One of them is too old. The message says which to update. After updating the runner's program, run `restart`. On a Mac, delete the old file before you copy the new one there: macOS can refuse a signed program that was overwritten. If you updated the app, the runner tries again within 10 minutes.
- **A request is marked as unknown.** The runner stopped while the agent worked. Look at what was done before you ask again.

To stop using a computer, remove its runner in the app, which ends its key at once. Then run `shotcaller-runner remove` there and delete the folder above.
