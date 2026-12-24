# When something doesn't work

**Settings > About > Open the developer window > Run check** tests the microphone, sound and both servers, and says which failed.

## Microphone

- **"Could not use the microphone":** allow it for Shotcaller in the system's settings. On a Mac: System Settings > Privacy & Security > Microphone. Then open Shotcaller again.
- **It hears nothing:** choose the microphone in Settings, and look at its level in the system's sound settings.
- **It sends before you have finished:** choose a longer time under **Send after** in Settings, or turn off **Send by itself when I stop speaking** and send with the button.
- **It reacts to the room:** choose **Only while I hold a button**.

## It answers itself

Choose **Always on, with speakers**, which ignores the microphone while the app speaks. **With a headset** is only for headphones, because speakers would be heard.

## Speech servers

The main window says when a speech server does not answer. **Settings > Speech servers** says why, beside each one.

- **It can't be reached:** open `http://<address>/ui/` in a browser on the same computer. Check that the server runs, and that it listens on an address this computer can reach, not only on `127.0.0.1` of the other one.
- **The token is refused:** each server has tokens of its own. Paste it again without spaces.
- **Look on this network finds nothing:** the server must be on the same local network and announce itself, which older versions don't do and a server that listens only on `127.0.0.1` can't. Type the address over Tailscale. On a Mac, Shotcaller needs System Settings → Privacy & Security → Local Network. A firewall can also keep the answers away.
- **The address is refused:** only private and Tailscale addresses are allowed.

## Set up on this Mac

It can be stopped, and the app can be closed: the next try goes on where it was.

- **It isn't offered:** it needs a Mac with Apple Silicon and macOS 14 or later, and the released app. Use the servers on another Mac instead.
- **It says there is no internet, or not enough space:** correct that and try again. It needs about 1.9 GB for the download, and more to unpack it.
- **It says that another program uses the port:** something else already answers at port 8090 or 8091, for example an Earshot that you started yourself. Stop that one, or use it: type its address in Settings.
- **To start over:** Settings > Speech servers > **On this Mac** > **Remove from this Mac**, then set it up again.

## Settings

- **The settings file has a mistake:** what is wrong gets its default, and the rest still counts. If the file is not JSON at all, for example because a comma is missing, nothing in it counts and nothing can be saved: correct it, or move it away. Otherwise the first save keeps the old file as `config.json.bak`.

## Agents

- **It shows "Talk to your agents" and no other controls:** something is missing. Do the step that is open.
- **A server needs a token:** its owner makes one on the Mac that runs it. **How do I get a token?** beside the server in Settings has the command. Older servers don't have it; see the deployment notes of Earshot and Mouthpiece.
- **The CLI is not installed or not signed in:** run `claude`, `codex` or `opencode` once in a terminal and sign in. Shotcaller uses that sign-in.
- **"This computer has no sandbox":** on Ubuntu, install `bubblewrap`. On Windows, use [a runner on another computer](runner.md).
- **A runner is offline:** see [Agents on other computers](runner.md).
- **The first answer is slow:** the CLI starts with the first request. OpenCode can take most of a minute.

## The window is gone

Closing it leaves the app running. Choose **Show Shotcaller** in the menu bar or tray, or open the app again. On a Linux desktop without a tray, closing the window ends the app.
