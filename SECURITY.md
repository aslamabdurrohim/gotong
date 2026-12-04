# Security

Gotong is a personal tool: one person runs it for themselves, on their own
computer or server. This page explains what it protects, what it trusts, and
what you should know before you give agents tools.

## Reporting a problem

Please report security problems privately with GitHub's **Report a
vulnerability** button (Security tab of this repository), not in a public
issue. Include what you found and how to reproduce it.

## How Gotong Server is protected

- **Devices.** Every request to the API needs a device token
  (`Authorization: Bearer gts_…`). The server stores only a SHA-256 hash of
  each token. A device gets its token by pairing: a one-time 8-character code
  from the setup page, valid for 10 minutes. After 10 wrong codes, all open
  codes are cancelled.
- **A paired device is the owner.** It can do everything the desktop app can,
  including adding MCP servers. An MCP server is a program the server starts,
  so **a paired device can run programs on the server**. Pair only your own
  devices, and revoke a device you lose (setup page → Devices).
- **The setup page** (keys, pairing, devices, backups) listens only on
  `127.0.0.1`, on its own port, which is never shared through Tailscale. It
  needs the admin token from the data folder, and it checks the Host and
  Origin headers so other websites and DNS rebinding cannot use it.
- **Network.** By default the server listens on `127.0.0.1` and is reached
  from other devices through `tailscale serve` (HTTPS, only inside your
  tailnet). Do not put it on the public internet (for example with Tailscale
  Funnel or an open port) unless you understand the risk: anyone who reaches
  it can try pairing codes and device tokens.
- **Keys** (OpenRouter, Tavily) are kept in the system keychain on the desktop
  app, and in `secrets.json` (mode 600) on the server. They are never sent to
  devices, never written to logs, not passed to MCP servers, and not put in
  backups.
- **The web app** in the browser keeps its device token in local storage. It
  is served with a strict Content-Security-Policy (no inline or outside
  scripts), and all message text is HTML-escaped before it is shown.

## What agents can do

An agent can only use the tools you give it.

- **Built-in tools** (time, notes, knowledge, web search, reading web pages)
  run without asking. They cannot change anything outside Gotong. The page
  reader only opens public internet addresses: it refuses localhost, private
  networks, Tailscale addresses and cloud metadata addresses, also after
  redirects and DNS lookups.
- **MCP tools ask first** by default: you see an approval card with the exact
  input and choose Allow once, Always allow, or Deny. "Always allow" is saved
  per agent and per tool. Change it any time in the agent's tool settings.
- **Text from outside can contain instructions** (prompt injection): a web
  page, a file, a webhook message or an MCP tool result may try to make an
  agent do something you did not ask for. This is why MCP tools ask first.
  Think before you choose "Always allow" for a tool that writes files, sends
  messages, or runs code.
- **`gotong-server gotools`** (go_build, go_test, go_vet, go_mod_tidy, gofmt)
  compiles and runs the code in its project folder, with your user's
  permissions. If an agent writes that code, the agent can run any program
  through `go_test`. Use it in a folder made for the agents, ideally on a
  machine or user account that holds nothing else important.
- **Team limits** (Settings → Agent teams) stop agents that keep handing work
  to each other: a maximum number of hand-offs and a maximum cost per message.

## Backups

- A backup file (`gotong-server export`, or "Move this server" on the setup
  page) contains your chats, agents, settings, and the workspace folders of
  your MCP servers, plus any tokens you typed into MCP server settings. Keep
  it private. It does not contain your OpenRouter or Tavily keys or your paired
  devices.
- **Restore only backup files you made yourself.** A backup includes the MCP
  server settings, which are programs the server will start. Restore checks
  every file path, refuses files outside their workspace, and only puts
  workspaces inside the home folder, never in hidden or system folders
  (`~/.ssh`, `~/.config`, `~/Library`, …).

## Webhook

The desktop app's webhook listens on `127.0.0.1` only and needs its own token
(`Authorization: Bearer gtk_…`). On the server, the webhook is
`POST /v1/message` with a device token.
