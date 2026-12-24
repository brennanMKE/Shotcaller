# Runner protocol, version 1

A runner connects to the app, sends `hello`, and keeps the connection open. The app sends it requests, called runs. The code is in `internal/protocol`.

## Connecting

- WebSocket at `/v1/runner`, with `Authorization: Bearer <key>`. A missing or wrong key gets HTTP 401.
- A request with an `Origin` header gets 403, so a web page cannot connect.
- `hello` must arrive within 5 seconds.
- If the versions differ, the app closes the connection with code 4001 and the reason. The runner then stops instead of trying again.
- Only one connection per runner name is kept. A new one replaces the old one.

## Messages

Each is one JSON text message with a `type`. Receivers ignore fields they don't know, and close the connection on a message they can't read.

| Type | From | Fields | When |
|---|---|---|---|
| `hello` | runner | `version`, `runner`, `os`, `clis`, `agents`, `runs` | First, once. `runs` are the ids that are unfinished or unconfirmed. |
| `run` | app | `run_id`, `agent`, `conversation`, `text` | A request. The app makes the id. |
| `accepted` | runner | `run_id`, `delivery` | The agent has it: `started`, `queued` or `steered`. |
| `step` | runner | `run_id`, `text` | One short line of progress. May be lost. |
| `finish` | runner | `run_id`, `status`, `spoken`, `full`, `error`, `usage` | Once the run is `completed`, `interrupted` or `failed`. |
| `finish_ack` | app | `run_id` | The app has the result, so the runner can forget it. |
| `interrupt` | app | `run_id` | Stop this run. Runs waiting in the same conversation stop too. |
| `ping` | both | | Every 15 seconds. After 45 seconds without a message the connection counts as lost. |

A `steered` run joined the one before it. It finishes with that run's status and no answer of its own. A `queued` run waits in the runner until the one before it ends, and `interrupt` takes it back without stopping that one.

## Repeats and lost connections

- A `run` with an id the runner already has does nothing, except that a finished run's `finish` is sent again.
- A repeated `finish` is confirmed again and otherwise ignored.
- After connecting again, the runner sends every `accepted` and `finish` that was not confirmed.
- The app compares `hello.runs` with its own open runs. It sends a run again if the runner never accepted it. If the runner had accepted it but no longer has it, the runner restarted, and the app reports the run as failed rather than doing the work twice.
- If a runner stays away for 30 seconds, its open runs fail.

## Limits

A message has at most 1 MiB. In bytes: request 32 KiB, full answer 128 KiB, spoken summary and error 2,000, step 500, names and ids 100. Lists have at most 100 entries. Runners shorten answers that are too long.
