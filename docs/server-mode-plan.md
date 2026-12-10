# Phase 4 plan: server mode

> This is the plan as it was written for Phase 4, kept for history. Since then the desktop app
> became a client only (no Local mode): agents, routines and chats always live on Gotong
> Server. For how things work now, see [features.md](features.md) and [server-setup.md](server-setup.md).

Status: **built in Phase 4** (PRs #7 Phase 4a, #8 Phase 4b, Phase 4c). Setup guide: [server-setup.md](server-setup.md).
Changes from the draft: live events use Server-Sent Events instead of WebSocket (plain HTTP, no extra
library), and in the desktop app the requests go through Go instead of the web page (no web-view
network limits, and the token stays out of the page). Aslam's answers: any host (VPS, mini PC or
desktop PC), Tailscale only, single user, move the existing chats.

## Goal

Run the Gotong core on an always-on machine (a VPS or a home mini PC) so that:
- routines and webhooks work 24/7, even with the laptop closed;
- the Mac app, and later a phone, show the same chats.

The desktop app keeps a **Local** mode that works exactly like today.

## The idea in one picture

```
 Today (Local mode)                      Server mode
 ┌──────────── Gotong.app ───────────┐   ┌── Gotong.app (Remote) ─┐    ┌───── gotong-server ─────┐
 │ UI ── ChatService ── core + SQLite │   │ UI ── ChatService ──────┼──► │ HTTP API + WebSocket     │
 └────────────────────────────────────┘   └─────────────────────────┘    │ core + SQLite + routines │
                                          phone / browser (later) ─────► │ webhook                  │
                                                                         └──────────────────────────┘
```

There's one database, on the server. Apps don't keep their own copy, so
there's nothing to sync and no conflicts.

## What already helps

- The core is already headless (`core/app.Start`), and the smoke test runs it
  with no window.
- `ChatService` (about 30 methods) is already the full list of what the UI can
  do, so it becomes the API list.
- Everything the UI shows live comes as named events (`chat:message`,
  `run:delta`, `run:approval`, …), so they go over a WebSocket unchanged.
- SQLite is pure Go (no cgo), so one static binary cross-compiles for Linux
  amd64 and arm64.
- The webhook already has token auth and the `/v1/message` route.

## Building blocks

### 1. `cmd/gotong-server`
- Starts the same core as the app, with an **event hub** instead of the Wails
  event emitter. The hub sends each event to every connected client.
- Flags/env: `--addr` (default `127.0.0.1:8787`), `GOTONG_HOME` for the data
  folder, `TZ` for routines.
- **Time zone matters:** routine times like `daily 08:00` use the server's
  clock. A VPS is usually on UTC, so the service sets `TZ=Asia/Jakarta`.
- Sub-commands: `gotong-server token add <device>`, `token list`,
  `token revoke <device>`, and `set-key` (stores the OpenRouter key).

### 2. API (`core/api`)
- `POST /v1/rpc/<Method>` with a JSON array of arguments, one per
  `ChatService` method (`Send`, `History`, `SaveAgent`, `ResolveApproval`, …).
  This is a thin layer over the existing methods; we don't design new REST
  resources. A whitelist decides which methods are exposed.
- `GET /v1/events` (WebSocket) sends the same events with the same names.
- The existing `POST /v1/message` webhook moves here, so it's one server and
  one port.
- `GET /healthz` for monitoring.

### 3. Auth and secrets
- Every device gets its own token (`Authorization: Bearer …`). The server
  stores only a hash of it, and a token can be revoked on its own (for
  example, a lost phone).
- On the server, the OpenRouter key lives in a mode-600 file (servers have no
  Keychain): a new `secrets.FileStore`. `OPENROUTER_API_KEY` still overrides it.
- On the Mac, the server token is kept in the Keychain, like the API key now.

### 4. Network: Tailscale first
- Recommended: install Tailscale on the server, the Mac and the phone. The
  server listens only on its Tailscale address, so the internet can't reach it
  at all. `tailscale serve` can add HTTPS without a domain.
- Fallback: a public domain behind Caddy (automatic HTTPS) plus the tokens. It
  takes more work to keep safe, so only use it if Tailscale doesn't fit.

### 5. Desktop app: Remote mode
- `ChatService` talks to a small **backend interface**. *Local* = the core in
  the app (today). *Remote* = an HTTP + WebSocket client.
- Settings gets **Connection**: Local / Remote, server URL, token, and a
  "Test connection" button.
- In Remote mode the app doesn't run its own scheduler or webhook; the server
  does.
- When the connection drops, the app shows "Reconnecting…". After it
  reconnects, it reloads the open channel, because events sent while offline
  are lost.
- Approval cards show on every connected device, and the first answer wins.

### 6. Moving existing chats to the server
- Quit the app, copy `gotong.db` to the server's data folder, then start the
  server. The schema is the same. Agent JSON export/import also still works.

### 7. Deploy and keep running
- One binary plus a **systemd** service (restart on crash, starts at boot).
  An optional Dockerfile for people who prefer it.
- A nightly SQLite backup (`VACUUM INTO` a dated file; keep 14 days).
  Optionally copy it off the machine.
- Updates: build the binary on the Mac for linux, copy it over, then
  `systemctl restart gotong`. The same GitHub-Actions-free workflow as now.

## Order of work (three PRs)

| PR | Content | Done when |
|---|---|---|
| **4a** Server | `gotong-server`, event hub, `/v1/rpc` + `/v1/events`, device tokens, FileStore, healthz | The smoke test passes against a running server (below) |
| **4b** Remote mode | Backend interface in the app, the Connection settings, reconnect | The Mac app in Remote mode passes the manual UI checklist against a server on the Mac |
| **4c** Deploy | systemd unit, backup job, TZ, deploy guide, Tailscale steps | The server runs on the real VPS / mini PC; a routine fires with the laptop closed |

Optional: a "Use this Mac as the server" switch, so the desktop app also
serves the API over Tailscale. It's a cheap way to try the phone before
paying for a server.

## Testing

- **Smoke test, two ways.** Refactor `cmd/gotong-smoke` so the 13 scenarios
  run through the backend interface:
  - `gotong-smoke` = local (today);
  - `gotong-smoke -remote http://127.0.0.1:8787 -token …` = the same scenarios
    against a server.
  New scenarios:
  - a bad token is refused;
  - two clients both see the same reply streaming;
  - an approval answered on client B unblocks the run started on client A;
  - a client that disconnects and reconnects sees the full history.
- **Unit tests:** the RPC whitelist, token hashing/revoke, hub fan-out, and
  WebSocket auth.
- **Manual:** the TESTING.md checklist in Remote mode, plus "close the laptop
  overnight → the morning routine message is there".

## Not in this phase

- Several user accounts with permissions (it's one person with several
  devices).
- Offline editing that syncs later.
- Running agents on the phone itself.
- The mobile app (the next phase, using this API).

## Open questions for Aslam (answered Dec 2)

1. Where will it run? A VPS (which provider/region), or a home mini PC?
2. Tailscale OK, or do you need access from devices without Tailscale (for
   example, webhooks from an outside service)?
3. Will anyone else in your business use it? If so, we may need simple
   per-person accounts sooner.
4. Do you want to move your current chats to the server, or start fresh there?
