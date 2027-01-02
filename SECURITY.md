# Security

Gotong is a personal tool: one person runs it for themselves, on their own
computer or server. This page explains what it protects, what it trusts, and
what you should know before you give agents tools.

## Keeping secrets out of the repo

Run `bash scripts/install-hooks.sh` once after cloning. Before each commit, a
git hook (`scripts/git-hooks/pre-commit`) checks the lines being added for
API keys, tokens and private keys, and refuses files such as `secrets.json`,
`.env` or `*.pem`. It uses built-in patterns, plus
[gitleaks](https://github.com/gitleaks/gitleaks) when it is installed. For a
false alarm: `git commit --no-verify`.

## Reporting a problem

Please report security problems privately with GitHub's **Report a
vulnerability** button (Security tab of this repository), not in a public
issue. Include what you found and how to reproduce it.

## How Gotong Server is protected

- **Devices.** Every request to the API needs a device token
  (`Authorization: Bearer gts_…`). The server stores only a SHA-256 hash of
  each token. A device gets its token by pairing: a one-time 8-character code
  from the setup page, `gotong-server pair` or a paired device (a new install
  also shows one at the end, only in the terminal, never in a log), valid for
  10 minutes. After 10 wrong codes, all open
  codes are cancelled (one wrong code is forgotten after a minute, so only
  many tries in a short time count). Pairing only accepts JSON.
- **Other websites** can't use the API from a browser: the server sends no
  CORS headers, so a page on another site can't read its answers. The web
  app is served by the server itself, and the desktop app sends its
  requests from Go, so neither needs CORS.
- **Sign-in (optional).** Settings → Account sets up a username and
  password for the owner. Then the web app can also sign in with them, and
  risky calls (keys, providers, MCP servers and apps, coding agents,
  projects, Telegram, backups, pairing, removing devices, turning 2FA off)
  need "Confirm it's you" first: the password (and the 2FA code, if it is on)
  again, which then lasts 10 minutes on that device. Accounts are in
  `users.json` (mode 600, not in backups). Passwords are hashed with
  argon2id (64 MiB, 2 passes); they must be 12 to 256 characters, not the
  username and not a common password. 2FA is a TOTP code (RFC 6238: 6 digits,
  30 seconds, one step of clock drift; a code works only once) or one of 10
  backup codes (stored as SHA-256 hashes, each works once). Wrong passwords
  and codes are limited per username and per address: 5 free tries, then a
  wait that doubles up to 15 minutes; an unknown username takes as long as a
  known one. A sign-in makes a session token like a paired device's, shown in
  Devices as "signed in"; it ends after 30 days unused or 90 days in all, and
  changing the password ends the other sessions. In the browser the session
  is an HttpOnly, SameSite=Strict cookie (`Secure` over HTTPS), never in local
  storage; requests with the cookie that change something must come from the
  same origin. Forgot the password? `gotong-server reset-login <username>` on
  the server sets a new one (and turns 2FA off); `reset-login -off` removes
  sign-in. Paired devices keep working without a password.
- **A paired device is the owner.** It can do everything the desktop app can,
  including adding MCP servers. An MCP server is a program the server starts,
  so **a paired device can run programs on the server**. Pair only your own
  devices, and revoke a device you lose (setup page → Devices).
- **The setup page** (keys, pairing, devices, backups) listens only on
  `127.0.0.1`, on its own port, which is never shared through Tailscale. It
  checks the Host and Origin headers and the browser's Sec-Fetch-Site
  header, so other websites (also other ports on the same computer) and DNS
  rebinding cannot use it. `gotong-server setup` prints a sign-in link with a
  one-time code that works once, for 2 minutes; it never contains the admin
  token. Signing in gives the browser a random session cookie for 24 hours
  (kept in memory: after the server restarts, run `gotong-server setup`
  again). Every action on the page is a POST.
- **Pairing links** (`<address>/#pair=ABCD-EFGH`) carry a pairing code, so they
  are as private as the code: anyone who opens one first can connect a device,
  until the code is used or 10 minutes pass. Send one only through a private
  channel (for example a message to yourself). The code is after `#`, so the
  browser never sends it to the server, to proxies or in a Referer header, and a
  link preview in a chat app can't use it. The web app takes it out of the address
  bar (and the history entry) before anything else runs, keeps it only in memory,
  accepts only a well-formed code, and never pairs by itself: the person taps
  Connect and sees which server it is. A device that is already connected ignores
  the link, so a link can't swap its token or move it to another server. The usual
  limits stay: 10 wrong codes drop every open code. **The QR code** in Settings →
  Devices holds the same link, so it is as private as the code: it shows only after
  you press Pair a new device, and goes away when the code expires. The app draws it
  itself (no outside service sees the link); the server only sends its Tailscale
  address with the code.
- **Slow clients.** Request headers must arrive within 10 seconds, a request
  body within 30 seconds (5 minutes for RPC and MCP, which can carry files),
  and a kept-alive connection that sends nothing for 2 minutes is closed.
  The event stream has no time limit.
- **Network.** By default the server listens on `127.0.0.1` and is reached
  from other devices through `tailscale serve` (HTTPS, only inside your
  tailnet). Do not put it on the public internet (for example with Tailscale
  Funnel or an open port) unless you understand the risk: anyone who reaches
  it can try pairing codes and device tokens.
- **Keys** (OpenRouter, Tavily) are kept on the server in `secrets.json`
  (mode 600). A paired device can set them (and a new server's local models
  address), never read them back; these calls are logged with the device name. The desktop app keeps only its own device token, in the system
  keychain. They are never sent to
  devices, never written to logs, not passed to MCP servers, and not put in
  backups. **A paired device can set or replace them** (Settings → OpenRouter
  key, Web search; or the key form when the server waits for a key) but never
  read them: the server only says whether each key is set. Each change is
  written to the server log with the device's name, never with the key. A key
  that comes from an environment variable on the server (`OPENROUTER_API_KEY`,
  `TAVILY_API_KEY`) can only be changed there.
- **The web app** in the browser keeps its device token in local storage. It
  is served with a strict Content-Security-Policy (no inline or outside
  scripts), and all message text is HTML-escaped before it is formatted
  (links are made only for `http`, `https` and `mailto` addresses).
- **A paired device can delete.** Deleting a channel removes its messages,
  threads and files for good (the app asks first). Backups made before still
  have them.

## What agents can do

An agent can only use the tools you give it.

- **Built-in tools that only read** (time, knowledge, web search, reading web
  pages, reading files in a task) run without asking. The page reader only
  opens public internet addresses: it refuses localhost, private networks,
  Tailscale addresses, cloud metadata addresses and IPv6 addresses with a
  zone, also after redirects and DNS lookups.
- **Built-in tools that change things ask first** by default: `run_go`,
  `claude_code`, `codex`, `copilot`, `antigravity`, `grok`, `opencode`, `write_file`, `edit_file`, `delete_file` (coding tasks) and
  `remember` (notes). `run_go` runs code in the task's folder with your
  user's permissions; it gets a short list of environment variables (PATH,
  HOME, Go settings, proxies), not your keys. The "Coding team" template lets
  its coder write and edit files in its task without asking; running code and
  Claude Code still ask. You can change each tool per agent.
- **Saved notes are facts, not instructions.** Agents are told never to act
  only because a note says so. A note can still be wrong, which is one more
  reason `remember` asks first.
- **Agents that can build agents** (on for @assistant only; only you can turn
  it on) can also create and change agents, skills and routines. Each of
  those changes shows you a card every time, and a skill with risky text is
  refused before the card.
- **MCP tools ask first** by default: you see an approval card with the exact
  input and choose Allow once, Always allow, or Deny. "Always allow" is saved
  per agent and per tool. Change it any time in the agent's tool settings.
- **Text from outside can contain instructions** (prompt injection): a web
  page, a file, a webhook message or an MCP tool result may try to make an
  agent do something you did not ask for. This is why MCP tools, and the
  built-in tools that change things, ask first.
- **Links an agent wrote itself ask first.** Opening a link sends its address to
  that website, so a bad page could try to make an agent put your private text in one.
  `read_page` and the web browser open a link without asking only when it came from
  you (messages, files, About me, the agent's instructions, skills and knowledge
  files), a scheduled task, a webhook, a search result, or a page an agent opened. Links in
  agents' own messages don't count. Any other link shows a card with the whole
  address, **Allow once** and **Deny**.
  This makes leaks much harder, not impossible: a bad page can offer many
  links, and the one the agent picks says a little. An agent with **Full access**
  never asks, and tools of other MCP servers follow their own setting.
- Think before you choose "Always allow" for a tool that writes files, sends
  messages, or runs code.
- **`gotong-server gotools`** (go_build, go_test, go_vet, go_mod_tidy, gofmt,
  search_code, read_lines, git_status, git_log)
  compiles and runs the code in its project folder, with your user's
  permissions. If an agent writes that code, the agent can run any program
  through `go_test`. Use it in a folder made for the agents, ideally on a
  machine or user account that holds nothing else important.
- **Claude Code in coding tasks** (Settings → Projects → Claude Code, off by
  default) runs `claude -p` in a task's folder with your user's permissions and
  your Claude subscription. Gotong lets it read and edit files in that
  folder only (`Read(./**)`, `Edit(./**)`), and denies Gotong's data folder
  and folders with keys such as `~/.ssh`, `~/.aws` and `~/.claude`. With
  "Also let it run commands" it can run any shell command, like gotools, and
  then these limits don't hold. An agent writes the job, so text the agent
  read can reach Claude Code too; this is why `claude_code` asks first.
- **Codex in coding tasks** (Settings → Projects → Other coding agents, off by
  default) runs `codex exec` in a task's folder on your ChatGPT plan, with a
  permissions profile Gotong writes (`~/.codex/gotong.config.toml`): Codex's
  commands run in its OS sandbox, can't read Gotong's data folder, folders with
  keys or Codex's sign-in, write only in the task's folder, and have no network;
  web search is off. Gotong refuses to run it when Codex trusts the task's
  folder (a trusted folder's own `.codex/config.toml` could change these
  rules). `codex` asks first, like `claude_code`.
- **Copilot CLI in coding tasks** (off by default) runs `copilot` in a task's
  folder on your Copilot plan. It sees only file tools, edits only in that
  folder, and gets no web, memory, MCP or GitHub MCP tools; Gotong removes
  GitHub tokens from its environment. With "Also let it run commands" its
  commands run in Copilot's OS sandbox (the task's folder and developer tools
  only; network is allowed there). Gotong refuses to run it when Copilot trusts
  the task's folder. `copilot` asks first.
- **Antigravity CLI in coding tasks** (off by default) runs `agy` in a task's
  folder on your Google plan, in `accept-edits` mode: it edits files there and
  nothing else (commands, outside files and web pages need approval, which a
  headless run refuses). Antigravity keeps its rules in your own settings file,
  so Gotong reads it first and refuses settings that would loosen this, and
  refuses a task folder with its own Antigravity hooks, MCP servers or plugins.
  `antigravity` asks first.
- **Grok Build in coding tasks** (off by default) runs `grok` in a task's
  folder in its `strict` sandbox (reads and writes only there; commands get no
  network on Linux, but on macOS Grok Build does not block their network), with
  web and MCP tools off and telemetry off. Gotong refuses a task folder that
  Grok Build trusts or that has its own Grok, Claude or Cursor hook and MCP
  files. `grok` asks first.
- **OpenCode in coding tasks** (off by default) runs `opencode` in a task's
  folder files only: Gotong's rules (loaded above your config) deny everything
  but reading, editing and searching in that folder; the task's own OpenCode
  config and plugins are not loaded. `opencode` asks first.
- **MCP servers over the network** must use `https://`, except on this
  computer (`localhost`, `127.0.0.1`, `::1`). Headers you set for a server
  (tokens) are only sent to that server's own address, never to another host
  it redirects to. Servers saved before this rule are not checked again:
  look at the Tools screen (side menu → Tools) and change any `http://` address that is
  not local.
- **MCP servers' tokens** (a header or environment value whose name has
  auth, token, key, secret, password, cookie, credential or session in it) are
  kept with the keys in the server's `secrets.json`. `mcp.json`
  only holds `${keychain}` in their place, so they are not in backups, exports
  or doctor's copies, and devices never get them back (the form shows
  `••••••••`; typing a new value replaces it). Tokens that were in `mcp.json`
  before #135 are moved at the next start; export files made before that still
  have them.
- **Watchers that run a command** run one program with fixed arguments and no
  shell, in the data folder, with the server's environment minus Gotong's keys;
  output is capped (2 MB). Only the user sets one up: `create_routine` /
  `update_routine` refuse a command watcher. Feed watchers fetch only public
  addresses (redirects are checked too), at most 2 MB. Email watchers use IMAP
  over TLS only, open the folder read-only (EXAMINE, BODY.PEEK) and fetch only
  From, Subject, Date and Message-ID; the password is in the server's secrets
  store (`watch-mail-<user>@<host>`), never in the routine, settings, backups
  or the apps (`HasWatchMailPassword` says only whether one is saved).
- **Allow / Deny from a push notification.** The service worker can't read the
  device token, so each approval push carries a one-time random key (256 bits)
  for that card only. `POST /v1/push/decide` needs no device token: the key
  works once, ends after an hour or when the card is answered anywhere, and can
  only answer its own card (never "Always allow"). Push payloads are encrypted
  for the device (RFC 8291). Cards whose input is too long to show get no Allow
  button.
- **Connected apps (OAuth sign-in to MCP servers).** You sign in on the app's
  own page; Gotong never sees your password. The MCP SDK does the OAuth steps
  with PKCE, a one-time `state` and an issuer check. Gotong registers itself
  with the app (dynamic client registration) as a public client. The sign-in
  page may only send the browser back to this server's own addresses
  (`http://127.0.0.1:<port>`, `http://localhost:<port>`, its Tailscale address),
  at `/v1/oauth/callback`. That page needs no device token: it only finishes a
  sign-in an app of yours started in the last 10 minutes, each `state` works
  once, at most 5 wait at a time, and it shows nothing from the link back on
  the page (strict CSP, no referrer, not cached). The tokens are kept in the
  server's `secrets.json` (`mcp-<server>-oauth`), never in `mcp.json`,
  backups, logs or the apps. A server never opens a sign-in by itself: when a
  token can't be renewed, it says "Sign in again". The sign-in steps (finding
  the sign-in server, registering, tokens) may only reach public addresses,
  unless the MCP server itself is on this computer. **Sign out** forgets the
  token; to remove Gotong's access completely, also remove it in the app's own
  settings. Tools of a connected app ask first, like other MCP tools.
- **Telegram approval cards** show the whole tool input. When it is too long
  for a Telegram message, the card has only Deny: open Gotong to see it all
  and allow it there.
- **Team limits** (Settings → Agent teams) stop agents that keep handing work
  to each other: a maximum number of hand-offs and a maximum cost per message.

## Saved tool results

- A tool result longer than 40,000 characters is saved in `<data>/tool-results`
  (folder mode 700, files 600) so the agent can read it in parts. It can hold
  what a tool returned, such as a web page or an MCP server's answer.
- The agent reads them only with `read_saved_result`, which takes a name of the
  form `tr_` and 12 hex digits: no paths, so it can't read other files. The tool
  is offered only when this reply saved a result or the chat names one.
- Files are removed after 7 days, at most 10 MB each and 200 MB in all (oldest
  first), checked on each save and once a day. They are not in backups or
  exports.

## Backups

- A backup file (`gotong-server export`, or "Move this server" on the setup
  page) contains your chats, agents, settings, and the workspace folders of
  your MCP servers. Keep it private. It does not contain your OpenRouter or
  Tavily keys, your MCP servers' tokens (since #135: type them again in Tools
  after a restore) or your paired devices.
- The daily backups and "Back up now" (Settings → Backups) are copies of the
  database kept on the server, in `<data>/backups`, readable only by the
  server's user. A paired device can make one, see the list and download
  one (it holds all chats, as the device can already read them; no keys or
  devices), but can't restore or delete them. Only files in that list can be
  downloaded.
- **Restore only backup files you made yourself.** A backup includes the MCP
  server settings, which are programs the server will start. Restore checks
  every file path, refuses files outside their workspace, and only puts
  workspaces inside the home folder, never in hidden or system folders
  (`~/.ssh`, `~/.config`, `~/Library`, …).

## Skills

A skill is text an agent follows, so a skill written by someone else can try
to make an agent do harm. Gotong checks every skill for download-and-run
commands (`curl … | sh`), long encoded blobs, hidden Unicode characters,
attempts to override the agent's instructions or to hide things from you,
and mentions of secret files or keys. Hidden characters are removed when a
skill is imported or saved. An imported skill with warnings is given to no
agent until you tick one. The check can't prove a skill is safe: read skills
from others before you use them.

## Update check

Once a day the server asks GitHub's public API for the latest Gotong release
(`api.github.com/repos/aslamabdurrohim/gotong/releases/latest`), so the app can
say when a newer one is out. It sends nothing about you or your data, and it
never installs anything by itself. `GOTONG_NO_UPDATE_CHECK=1` turns it off.

## Files in messages

Files you send are stored in the server's database (and in its backups). The
server decides a file's type from its content, not its name: only PNG, JPEG,
GIF and WebP are shown as pictures, PDFs and text files as files to save;
anything else is refused. Files go to the agent's model provider when the
agent reads that message (OpenRouter reads PDFs with its free reader).
Saving a file always downloads it; it never opens as a page inside the app.
A file you add but never send is deleted after 24 hours.

## Checking dependencies

Before a release, run `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`
and `npm audit --omit=dev` in `frontend`. The v1.0 review (December 2026)
found no known vulnerabilities in either.

## Providers and their keys

Every provider key (Settings → Models → Providers) is checked with its provider
before it is saved, kept in the server's secrets store (`provider-key-<id>`; the
first OpenRouter and Anthropic keep `openrouter-api-key` and `anthropic-api-key`)
and never sent back to an app. `settings.json` holds only the names. Removing a
provider deletes its key. Each key goes only to its own provider.

## Claude models (Anthropic API key)

The Anthropic API key is checked with Anthropic before it is saved, kept in the
server's secrets store (`anthropic-api-key`) and never sent back to an app.
It goes only to `api.anthropic.com` (`x-api-key` header), never in the
environment of programs Gotong starts. Gotong never signs in to a Claude account
and never reads Claude Code's login.

## Local models

Models named `local/…` go to the main address set in Settings → Local models,
and `local@name/…` to the server with that name, without your OpenRouter key.
These addresses are chosen by you (any paired device can change them), so point
them only at model servers you run. Ollama has no password: when it listens on
your network (`OLLAMA_HOST=0.0.0.0`, for a server on another computer), anyone on
that network can use it, so do that only on a network you trust (a home network or
your Tailscale network), never on a public one.

## Spending

Settings → Agent teams has limits per message and an optional monthly limit
that stops all agent replies once the month's runs cost that much.

## Push notifications

The server signs notifications with its own key (`vapid.json`, mode 600)
and encrypts each one for the device (Web Push, RFC 8291/8292). Devices
are listed in `push.json` (mode 600). The server only sends to the
browsers' push services (Apple, Google, Mozilla, Microsoft), so a
subscription can't make it call any other address. A notification holds
the agent's name and the start of its message; the push service only
sees it encrypted.

## Telegram

Each agent can have its own Telegram bot (`core/telegram`). The bot token is
a secret like the OpenRouter key: it is kept in the server's `secrets.json`, checked with Telegram's `getMe` before it is saved, and never sent back
to an app; setting, removing and unlinking are logged with the device name.
Errors never contain the token (it is part of every Bot API URL, so they are
cleaned). The server long-polls Telegram, so it opens no port.

A bot answers one Telegram account: the one that sent the bot's link code
(8 letters, random, valid 30 minutes, used once). Everyone else gets "this is
a private bot" at most once an hour and reaches nothing. Only private chats
are read; groups are ignored. Approve/Deny buttons check the account too.
Bot chats are not end-to-end encrypted: Telegram can read them, so the app
says so. Files from Telegram are limited to 20 MB (the Bot API's limit) and
go through the same checks as files sent in the app.

## Webhook

The webhook is `POST /v1/message` on the server, with a device token. (The
older local webhook with its own `gtk_` token, from when the desktop app ran
its own agents, was removed in #141.) How to use it: [docs/webhook.md](docs/webhook.md).

**Routine trigger links** (`POST /v1/hook/grl_…`) need no device token: the
link's secret token is the key, and it can only start that one routine (at
most once every 10 seconds). Use them instead of giving a device token to a
script. Gotong stores only a hash of the token, so the link is shown once.
What a caller sends is passed to the agent marked as outside data, but it
can still contain prompt injection, which is one more reason MCP tools ask
first. Make a new link or remove it if it leaks.
