# Running Gotong on a server

Server mode runs the Gotong core on an always-on machine. Agents, routines
and the webhook keep working when your laptop is closed, and every device
sees the same chats. The desktop app connects to it in **Remote mode**.

Everything goes through **Tailscale**, a private network between your own
devices. The server is never open to the internet.

```
 MacBook (Gotong.app, Remote)  ──┐
 Phone (later)                 ──┼── Tailscale ──► gotong-server (VPS / mini PC / desktop PC)
 Scripts (webhook)             ──┘                 agents · routines · chats (SQLite) · backups
```

## 1. Pick the machine

Any machine works if it stays on and has Tailscale:

| | Good for | Notes |
|---|---|---|
| VPS (Linux) | always on, no power/internet worries at home | smallest plan is enough (the AI runs at OpenRouter) |
| Mini PC at home (Linux) | no monthly fee | keep it on a UPS if power cuts are common |
| Desktop PC you control remotely (Windows or Mac) | reuse hardware | must not sleep; Windows setup is not tested yet |

## 2. Install Tailscale

Install Tailscale on the server and on your Mac, and log in to the same
account on both. On the server, get its Tailscale address:

```bash
tailscale ip -4        # e.g. 100.101.102.103
```

## 3. Build gotong-server (on your Mac)

```bash
cd ~/gotong-src && git pull
scripts/build-server.sh       # makes dist/gotong-server-<os>-<arch>
```

Pick the file for the server: `linux-amd64` (most VPS and mini PCs),
`linux-arm64` (ARM VPS, Raspberry Pi 4/5), `windows-amd64.exe`, or
`darwin-arm64` (Apple Silicon Mac). Copy it to the server, e.g.
`scp dist/gotong-server-linux-amd64 server:gotong-server`.

## 4. First setup on the server

```bash
chmod +x gotong-server
export GOTONG_HOME=/var/lib/gotong      # or pass -data <folder> to every command
./gotong-server set-key                 # paste your OpenRouter key (type it yourself)
./gotong-server set-tavily-key          # optional: free Tavily key for web search (tavily.com)
./gotong-server token add macbook       # prints this device's token once: copy it
./gotong-server info                    # data folder, time zone, key, devices
```

The key is stored in `secrets.json` (mode 600) in the data folder. Only a
hash of each device token is stored, in `devices.json`.

## 5. Move your chats from the Mac (optional)

1. On the Mac, **quit Gotong** (menu-bar icon → Quit Gotong).
2. Copy the data folder to the server:
   `scp -r ~/Library/Application\ Support/gotong server:gotong-desktop-data`
3. On the server: `./gotong-server import ~/gotong-desktop-data`

This copies chats, agents, notes, routines, knowledge files and `mcp.json`.
Check `mcp.json`: its commands and paths must exist on the server. The
OpenRouter key is not copied (step 4). Your Mac keeps its own copy as a
backup.

## 6. Start it at boot

**Linux (systemd).** Uses `deploy/linux/gotong.service` and `deploy/linux/gotong.env`:

```bash
sudo useradd --system --home /var/lib/gotong --create-home gotong
sudo install -m 755 gotong-server /usr/local/bin/
sudo install -m 644 gotong.service /etc/systemd/system/
sudo install -m 600 gotong.env /etc/gotong.env     # set GOTONG_ADDR to <tailscale ip>:8787
sudo -u gotong GOTONG_HOME=/var/lib/gotong gotong-server set-key   # if not done in /var/lib/gotong yet
sudo -u gotong GOTONG_HOME=/var/lib/gotong gotong-server token add macbook
sudo systemctl daemon-reload && sudo systemctl enable --now gotong
journalctl -u gotong -f                            # logs
```

**macOS (launchd).** See the comment at the top of
`deploy/macos/com.gotong.server.plist`. Set the Mac never to sleep
(System Settings → Energy).

**Windows (scheduled task, not tested yet).** Run
`deploy/windows/install-gotong-server.ps1 -Addr <tailscale ip>:8787` as
Administrator, then follow what it prints. Set the PC's time zone to
Jakarta and turn off sleep.

### Time zone

Routine times such as `daily 08:00` use the server's clock. A VPS is
usually on UTC, so `gotong.env` sets `TZ=Asia/Jakarta`. Check with
`gotong-server info`.

## 7. Connect the desktop app

In Gotong → 🔧 Settings → **Connection**: choose **Server**, enter
`http://<tailscale ip>:8787` and the device token, press **Test**, then
**Save and switch**. The badge "server" next to the name shows it's
connected (yellow while reconnecting). Choose **This Mac (local)** to go back.
The token is kept in the Mac's Keychain.

## 8. Use it on your phone

gotong-server also serves the Gotong web app, the same chat as the desktop
app, made for small screens.

1. Install Tailscale on the phone and log in to the same account.
2. Make a token for the phone on the server: `gotong-server token add phone`.
3. **For an app icon, use HTTPS.** Phones only install web apps
   ("Add to Home Screen" as a real app) from HTTPS addresses. Tailscale can
   give the server a free HTTPS address inside your tailnet:
   ```bash
   sudo tailscale serve --bg 8787       # if gotong-server listens on 127.0.0.1:8787
   tailscale serve status               # shows https://<machine>.<tailnet>.ts.net
   ```
   (Enable HTTPS certificates once in the Tailscale admin console → DNS.)
   With `tailscale serve`, gotong-server can keep listening on `127.0.0.1`.
4. On the phone, open that `https://…ts.net` address (or `http://<tailscale ip>:8787`
   to just try it), paste the token and press **Connect**.
5. iPhone: Share → **Add to Home Screen**. Android (Chrome): ⋮ → **Install app**.
   iPhone apps added before Gotong's December 2026 update keep the old
   status-bar setting (blurry header, empty strip at the bottom): delete the
   icon and add it to the Home Screen again, then paste the token.

Settings → **Log out** removes the token from that phone. A lost phone:
`gotong-server token revoke phone`. Push notifications are not there yet.

## 9. Daily use

| Task | Command |
|---|---|
| Add a device | `gotong-server token add phone` |
| Lost a device | `gotong-server token revoke phone` (its open connections close at once) |
| Backups | automatic once a day while running, newest 14 kept in `<data>/backups`; `gotong-server backup` makes one now |
| Restore a backup | stop the server, copy `backups/gotong-<date>.db` over `gotong.db` (delete `gotong.db-wal` and `gotong.db-shm`), start |
| Update | build again (step 3; it also rebuilds the web app), copy the new binary over the old one, restart (`systemctl restart gotong`) |
| Webhook from a script | `curl -X POST http://<tailscale ip>:8787/v1/message -H "Authorization: Bearer <device token>" -d '{"channel":"main","agent":"assistant","text":"hi"}'` |
| Health check | `curl http://<tailscale ip>:8787/healthz` |

## Troubleshooting

- **"Server not reachable" in the app:** is Tailscale on for both machines?
  Does `curl http://<ip>:8787/healthz` work from the Mac? Is the service running?
- **"Refused this device's token":** make a new one with `token add`
  (revoke the old name first) and enter it in Settings.
- **Service restarts at boot:** usually Tailscale is not up yet. It retries
  every few seconds.
- **The server says "warning: … public address":** listen on the Tailscale
  IP, not `0.0.0.0` or a public IP.
