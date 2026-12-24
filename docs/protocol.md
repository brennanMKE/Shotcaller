# Runner protocol, version 1

A runner connects to the app, sends `hello`, and keeps the connection open. The app sends it requests, called runs. The code is in `internal/protocol`.

## Connecting

There are two listeners:

| | Local runner | Runners on other computers |
|---|---|---|
| Address | `127.0.0.1`, a new port for each launch | Off until the owner chooses one address, or explicitly every interface. Port 47800 by default |
| Encryption | None: it does not leave the computer | TLS 1.3 with the app's own certificate. Plain HTTP gets 400 |
| Key | New for each launch, over standard input | From [pairing](#pairing) |

The runner compares the certificate with the fingerprint from pairing on every connection, before it sends its key. It refuses an unencrypted address that is not loopback.

- WebSocket at `/v1/runner`, with `Authorization: Bearer <key>`. A missing or wrong key gets HTTP 401.
- A request with an `Origin` header gets 403, so a web page cannot connect.
- `hello` must arrive within 5 seconds.
- If the versions differ, the app closes the connection with code 4001 and the reason. The runner then stops instead of trying again.
- The key says which runner it is. A name in `hello` is only a label for the local runner and is ignored for others, so a runner can't take over another's requests.
- Only one connection per runner is kept. A new one replaces the old one.

## Pairing

A runner on another computer gets its key by pairing:

1. The app shows a pairing text: `shotcaller://<host>:<port>/pair#<code>.<fingerprint>`. The code has 130 random bits. The fingerprint is the SHA-256 of the app's certificate, in base64url.
2. The owner copies it to the runner's computer, where the runner reads it from standard input.
3. The runner opens TLS to the address and compares the certificate with the fingerprint. Only if they match does it send the code: `POST /v1/pair` with `{"version", "code", "name", "computer", "os", "build"}`.
4. The app answers `{"key", "name"}`. It keeps only the SHA-256 of the key. The runner keeps the key in a file that only its user can read.

**Why the fingerprint is in the text.** The certificate is made by the app itself, so no authority vouches for it, and a runner that trusted the first certificate it saw would trust anyone between the two computers. The owner's copy is the one channel such a person does not control. With the fingerprint in it, they can neither pose as the app nor learn the code. The text is long, but it is meant to be pasted, for example over SSH.

What the text allows: anyone who reads it can pair a runner of their own, until it is used or expires. The app then shows a runner that the owner does not know, and the owner's own attempt fails. Such a runner gets nothing until a request is sent to one of its agents, and it can be removed.

- A code works once, for 5 minutes, and a new one replaces the one before. After 5 wrong codes from one address, that address is refused until the next code. Others are not, so a stranger can't stop the owner from pairing.
- A runner is told only that a code did not work, not why.
- The app chooses the final name, so that no two runners have the same one.
- Removing a runner deletes its key's hash and closes its connection. Its open requests fail.
- The key for the local runner works only on the loopback listener, and a paired runner's only on the other one.

## Messages

Each is one JSON text message with a `type`. Receivers ignore fields they don't know, and close the connection on a message they can't read.

| Type | From | Fields | When |
|---|---|---|---|
| `hello` | runner | `version`, `runner`, `computer`, `build`, `os`, `clis`, `agents`, `runs` | First, once. `runs` are the ids that are unfinished or unconfirmed. |
| `run` | app | `run_id`, `agent`, `conversation`, `text` | A request. The app makes the id. |
| `accepted` | runner | `run_id`, `delivery` | The agent has it: `started`, `queued` or `steered`. |
| `step` | runner | `run_id`, `text` | One short line of progress. May be lost. |
| `finish` | runner | `run_id`, `status`, `spoken`, `full`, `error`, `reason`, `usage` | Once the run is `completed`, `interrupted` or `failed`. `reason` is explained below. |
| `finish_ack` | app | `run_id` | A person has the result, or does not need it, so the runner can forget it. It can come days after `finish`. |
| `interrupt` | app | `run_id` | Stop this run. Others waiting in the same conversation go on. The app also sends it after `hello` for each id that it does not know. |
| `approval` | runner | `run_id`, `approval_id`, `host` | The agent wants to reach a host that is not on its list. Only for agents with `"network": "ask"`. |
| `decision` | app | `run_id`, `approval_id`, `allow` | A person clicked. It holds for that host until the run ends. |
| `ping` | both | | Every 15 seconds. After 45 seconds without a message the connection counts as lost. |

A `steered` run joined the one before it. It finishes with that run's status and no answer of its own. A `queued` run waits in the runner until the one before it ends, and `interrupt` takes it back without stopping that one.

The runner enforces approvals: it refuses after 2 minutes without a decision, when the connection is lost, and when the run ends or is interrupted. The app shows the agent's name from its own record of the run. A run can ask about 20 hosts at most.

## Repeats and lost connections

The runner notes every run on disk when it takes it and again just before the agent gets it, and keeps each result there until the app confirms it. It never writes the text of a request to disk. With this, a run never executes twice:

- A `run` with an id the runner already has does nothing, except that its `accepted` or `finish` is sent again. An id that is over gets a `finish` with reason `unknown`.
- After connecting again, the runner lists its open runs in `hello.runs` and sends every `accepted` and `finish` that was not confirmed.
- A repeated `finish` is confirmed again and otherwise ignored.
- The app sends a run again only if the runner does not list it, never accepted it, and someone is still waiting for it; or if the runner says `not_started`.

`reason` says more about a `failed` run. An older app that ignores the reasons shows an ordinary failure, so they need no new protocol version.

| `reason` | Meaning |
|---|---|
| `unknown` | The runner stopped or restarted during the run, or no longer has the answer. The work may be done, partly done or not begun. The app never sends it again: a person decides |
| `not_started` | The runner or the agent's program stopped before the agent got the run, for example while it was `queued`. It is safe to send again. The app does so, at most twice, if someone is still waiting; the confirmation makes the runner forget the id first |

The app comes to the same conclusion by itself if the runner had accepted a run and no longer lists it.

**When the app is away.** A run goes on without the app. After 30 seconds without the runner, the app stops waiting and lists the request apart, with its state. It keeps a list of these requests (ids, names and times, no text) for the next launch. It confirms such an answer only when a person has seen it, so quitting before that loses nothing.

**Late answers.** The app marks an answer as late if it comes more than 5 minutes after the request, by the clock on the wall. The page then shows and announces it, and does not read it aloud.

**Connecting again.** The runner waits between a quarter of a second and 10 seconds, growing and varied. When it notices that its computer has slept, it replaces the connection at once.

**One runner per folder.** On macOS and Linux a lock keeps a second runner from using the same key and taking the same runs.

## Limits

A message has at most 1 MiB. In bytes: request 32 KiB, full answer 128 KiB, spoken summary and error 2,000, step 500, names and ids 100. Lists have at most 100 entries. Runners shorten answers that are too long.

A runner keeps at most 100 open runs, and results for 7 days and up to 10 MiB together. Beyond that the oldest results go first. It remembers the ids of the last 1,000 finished runs for 30 days.
