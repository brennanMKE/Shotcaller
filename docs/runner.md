# Runners on other computers

A runner lets the app use the agents on another computer. It connects to the app, so only the app's computer needs an open port.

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
