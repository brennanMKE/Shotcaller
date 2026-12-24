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

- A code works once, for 5 minutes, and a new one replaces the one before. After 5 wrong codes the open code stops working.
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
| `finish` | runner | `run_id`, `status`, `spoken`, `full`, `error`, `usage` | Once the run is `completed`, `interrupted` or `failed`. |
| `finish_ack` | app | `run_id` | The app has the result, so the runner can forget it. |
| `interrupt` | app | `run_id` | Stop this run. Runs waiting in the same conversation stop too. |
| `ping` | both | | Every 15 seconds. After 45 seconds without a message the connection counts as lost. |

A `steered` run joined the one before it. It finishes with that run's status and no answer of its own.

## Repeats and lost connections

- A `run` with an id the runner already has does nothing, except that a finished run's `finish` is sent again.
- A repeated `finish` is confirmed again and otherwise ignored.
- After connecting again, the runner sends every `accepted` and `finish` that was not confirmed.
- The app compares `hello.runs` with its own open runs. It sends a run again if the runner never accepted it. If the runner had accepted it but no longer has it, the runner restarted, and the app reports the run as failed rather than doing the work twice.
- If a runner stays away for 30 seconds, its open runs fail.

## Limits

A message has at most 1 MiB. In bytes: request 32 KiB, full answer 128 KiB, spoken summary and error 2,000, step 500, names and ids 100. Lists have at most 100 entries. Runners shorten answers that are too long.
