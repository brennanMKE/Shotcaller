# Building and testing

Needs Go (see `go.mod`) and Node 24 for the frontend tests. On a Mac also the Xcode command line tools. CI's [workflow](../.github/workflows/ci.yml) lists the libraries for Ubuntu.

```sh
scripts/build-mac.sh && open build/bin/Shotcaller.app
```

This signature is only for your own Mac, and macOS may ask again for the microphone and the keychain after each build.

## Tests

| Command | What it does |
|---|---|
| `go test ./...` | Everything in Go, with a stand-in agent CLI |
| `node --test frontend/*.test.mjs` | Turns, sentences, speech and the conversation |
| `scripts/test-ui.sh` | A scripted user in the real web view, with stand-ins for sound, servers and agents |
| `SHOTCALLER_LIVE_CLIS="claude:haiku codex opencode" go test -run 'TestLive$' ./internal/runner` | Asks the real CLIs, which uses your allowance |
| `SHOTCALLER_LIVE=1 go test -run TestLiveLoop .` | The whole loop, with real speech servers |

## Settings files

The app writes these, so you rarely need them. They are in `~/Library/Application Support/Shotcaller` on a Mac, `%AppData%\Shotcaller` on Windows and `~/.config/Shotcaller` on Linux. `--config` names another `config.json`; the other files are kept beside it.

`config.json` has the speech servers and the choices in Settings. Servers are tried in order.

```json
{
  "earshot": {"urls": ["http://127.0.0.1:8090"], "token_file": "/path/to/earshot.token"},
  "mouthpiece": {"urls": ["http://127.0.0.1:8091"], "token_file": "/path/to/mouthpiece.token"},
  "history": {"on": true, "days": 30}
}
```

`runner.json` has the agents on this computer.

```json
{
  "agents": [
    {"name": "Elliot", "cli": "claude", "model": "haiku", "workspace": "/path/to/a/project"}
  ]
}
```

`cli` is `claude`, `codex` or `opencode`. `"access": "chat"` leaves only file tools: no shell and no web, except that Codex keeps a sandboxed shell. `model`, `effort` and `instructions` are optional.

## Packages

The version is in `internal/version/VERSION`. The app, the runner (`shotcaller-runner --version`) and every package take it from there. Packages go to `build/bin`.

**macOS** (Apple Silicon, macOS 13 or later). `scripts/build-mac.sh dmg` signs with the Developer ID certificate in your keychain and makes a disk image. Other Macs open it only if Apple has notarized it:

```sh
NOTARY_KEY=/path/to/AuthKey.p8 NOTARY_KEY_ID=… NOTARY_ISSUER=… scripts/build-mac.sh dmg
```

The key is an App Store Connect API key. `NOTARY_PROFILE` names a keychain profile instead.

The app can install the speech servers only if it carries their programs. A disk image gets the releases that `build/darwin/servers.txt` pins, if it names both; without both it can't be notarized. To try others, make them in clean copies of Earshot and Mouthpiece with `scripts/build-release.sh <folder>`, and give both paths in `EARSHOT_PROGRAM` and `MOUTHPIECE_PROGRAM`. The app's signature covers them.

`scripts/vm` has a version of the app that goes through the first start by itself, for a clean virtual machine: `overlay.mjs` writes a build overlay, and the app then writes what it sees to `/tmp/first-launch.txt`.

**Ubuntu 24.04.** `scripts/build-linux.sh` makes a `.deb` with the app and the runner. Install it with `sudo apt install ./shotcaller_*.deb`, which also installs what it needs. On another computer the package can be used for its runner alone.

**Windows 10 or later** (64-bit). `scripts/build-windows.sh` makes an installer, on any system with Go and NSIS. It installs for one person, without an administrator, and adds the WebView2 runtime if it is missing. It is not signed, so Windows warns about an unknown publisher.

> On Windows, Shotcaller uses runners on other computers. Agents do not run on the Windows computer itself, because Karyatid has no sandbox there.

CI builds the Ubuntu and Windows packages, installs them, checks audio and uninstalls them. They are kept as artifacts of each run.

There are no automatic updates. Install a newer version over the old one; settings are kept.
