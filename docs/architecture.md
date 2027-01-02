# Gotong architecture

How Gotong is built: the tech stack, the parts, and how they talk to each other.
For what Gotong does, see the [README](../README.md) and [features.md](features.md).
For running a server, see [server-setup.md](server-setup.md).

## The idea in one picture

Gotong is one Go server that holds everything (agents, chats, routines, tools, data)
and several thin apps that show it. The code calls the core the "kitchen" and the apps
"dining rooms": every app orders from the same kitchen, so they all show the same chats.

```mermaid
flowchart LR
    subgraph Devices
        Web["Web app<br/>(phone / browser)"]
        Desk["Desktop app<br/>(Wails)"]
        CLI["gotong-cli"]
    end

    subgraph Server["gotong-server (one Go binary)"]
        API["core/api<br/>RPC + Server-Sent Events"]
        Admin["Setup page<br/>127.0.0.1 only"]
        Backend["core/backend<br/>the UI's API"]
        Service["core/service<br/>channels, routing, chains,<br/>routines, files, knowledge"]
        Agent["core/agent<br/>agent loop"]
        Tools["core/tools<br/>built-in, web, MCP"]
        Store[("SQLite<br/>gotong.db")]
        Hub["core/hub<br/>event fan-out"]
        Push["core/push<br/>Web Push"]
    end

    OR["OpenRouter"]
    Local["Local models<br/>(Ollama, LM Studio)"]
    MCP["MCP servers<br/>(stdio / HTTP)"]
    Tavily["Tavily + public web"]

    Web -- "HTTP over Tailscale" --> API
    Desk -- "HTTP from Go" --> API
    API --> Backend --> Service
    Service --> Agent --> Tools
    Service --> Store
    Service -- events --> Hub -- SSE --> API
    Service --> Push -- notifications --> Web
    Agent --> OR
    Agent --> Local
    Tools --> MCP
    Tools --> Tavily
```

`gotong-cli` pairs with the server like a device. Only `gotong-cli local` runs the core
in its own process, for testing.

## Tech stack

Versions are from `go.mod`, `frontend/package.json` and `e2e/package.json`.

| Part | What is used |
|---|---|
| Language (server, core, desktop shell) | Go 1.26 (toolchain go1.26.12) |
| Desktop app | [Wails v3](https://v3.wails.io) `v3.1.0`, with the OS web view |
| Frontend | Plain JavaScript (no UI framework), built with Vite `^8.2.4`; `@wailsio/runtime` `3.1.0` for the desktop build; `qrcode-generator` `2.0.4` (MIT, no dependencies) draws pairing QR codes |
| Web app extras | Service worker (`sw.js`) and web manifest, so it works from a phone's Home Screen |
| Database | SQLite through `modernc.org/sqlite` `v1.64.0` (pure Go, no cgo), with FTS5 full-text search; WAL, one writer connection and a few read-only ones, so a slow read never holds up a write |
| MCP client | Official Go SDK `github.com/modelcontextprotocol/go-sdk` `v1.9.0` (stdio and streamable HTTP) |
| Models | OpenRouter (OpenAI-style chat completions with SSE streaming); local OpenAI-compatible servers such as Ollama and LM Studio |
| Web search | Tavily (optional key), plus a built-in page fetcher that turns HTML into Markdown |
| Secrets | On the server, a `secrets.json` file readable only by the server's user (keys, MCP server tokens, Telegram bot tokens). The desktop app keeps its device token in the OS keychain through `github.com/zalando/go-keyring` `v0.2.8` |
| Notifications | Web Push (RFC 8030, 8291, 8292), written with the Go standard library only |
| Network access | Tailscale (`tailscale serve` for HTTPS); the server is not meant to be open to the internet |
| Background service | launchd on macOS, systemd on Linux (set up by `install.sh`) |
| Build tools | Wails CLI (`wails3`), Task (`Taskfile.yml`), shell scripts in `scripts/` |
| Tests | Go tests (`go test -race`), Playwright `1.65.2` UI tests (WebKit and Chromium), a real-model smoke test (`cmd/gotong-smoke`) |

There are no other direct Go dependencies: HTTP, the event stream, the API and push
encryption use the standard library.

## Programs in this repo

| Program | Entry point | What it is |
|---|---|---|
| `gotong-server` | `cmd/gotong-server/main.go` | The always-on server: core, HTTP API, embedded web app, setup page, daily backups. Also has sub-commands (`setup`, `pair`, `token`, `backup`, `export`, `restore`, `gotools`, …). |
| Desktop app | `main.go`, `chatservice.go`, `frontend/` | A Wails window and menu-bar icon. It is a client only: it pairs with a server and forwards calls and events. |
| Web app | `frontend/` built with `--mode web` | The same UI, served by `gotong-server` for phones and browsers. |
| `gotong-cli` | `cmd/gotong-cli/` | A terminal client: it pairs with a server like a device (`gotong-cli pair`), chats, and sends one message from scripts (`gotong-cli send`). `gotong-cli local` starts the core in-process instead, for testing models, agents and MCP tools. |
| `gotong-smoke` | `cmd/gotong-smoke/` | End-to-end checks against the real core and real OpenRouter calls, in a throwaway data folder. |

`gotong-server gotools <folder>` is also a small MCP server (stdio) that lets agents run
fixed `go build`, `go test`, `go vet`, `go mod tidy` and `gofmt` commands in one folder.

## How the core is put together

`core/app.Start` wires everything in this order: config folder → OpenRouter key →
the starting agents (`agents.json`, or the defaults) → LLM client → tools (built-in,
then MCP servers from `mcp.json` with their tokens from the secrets store) → SQLite →
agent runner → service → settings, then the routine scheduler and the agents'
Telegram bots. Each step is a small function in `core/app/app.go`. The server
and `gotong-cli local` both call it, so they behave the same.

| Package | Job |
|---|---|
| `core/config`, `core/secrets` | Find the data folder (`GOTONG_HOME`, or the OS config folder), load `settings.json`, `agents.json`, `mcp.json`, and keep keys. |
| `core/llm` | OpenRouter client: streaming, tool calls, retries, idle timeout, model list with prices. Model IDs that start with `local/` or `local@<name>/` go to a local server instead. |
| `core/tools` | One `Host` interface for every tool, wherever it lives ("like a USB hub"). Tool names are `server__tool`. |
| `core/mcphost` | Starts and connects to MCP servers from `mcp.json` and exposes their tools as a `Host`. |
| `core/web` | `web_search` (Tavily) and `read_page`. The fetcher refuses localhost, private networks and Tailscale addresses. |
| `core/agent` | The agent loop and the agent definition (handle, model, prompt, limits, tool policies, skills). Fits each request to the model's context window. |
| `core/toolresults` | Saves tool results too long to send to a model; the agent reads them in parts. |
| `core/service` | The headless core: channels, DMs, threads, @mention routing, hand-offs between agents, approvals, @you asks, routines, files, knowledge, skills, summaries, live events. |
| `core/schedule` | Parses routine schedules such as `every 30m`, `weekdays 08:00` or `once 2026-12-24 09:00` (in the machine's time zone). |
| `core/store` | The storage interface, with `sqlitestore` (the real one) and an in-memory store for tests. `storetest` holds the cases both must pass, so they behave the same. |
| `core/backend` | Everything the UI can ask for, as plain Go methods. Also backups and the daily update check. |
| `core/api` | The server's HTTP API, device tokens, pairing codes, and a Go client for it. |
| `core/hub` | Sends each core event to every connected client. |
| `core/push` | Encrypts and signs Web Push messages. |
| `core/webhook` | The handlers for `POST /v1/message` (a script posts a message and wakes an agent) and routine trigger links. |
| `core/webui` | Embeds the built web app into `gotong-server`, with a strict Content Security Policy. |
| `core/project` | Coding tasks, git side: checks a project folder, makes a worktree and branch per task, reads its changes, keep (commit), undo, sync with the base branch, merge, push. |
| `core/codetools` | Safe code tools for one folder: search, read lines, write, edit, delete, list, fixed `go` commands. Used by the built-in project tools and by `gotools`. |
| `core/codeagent` | Hands a coding job to Claude Code (`claude -p`) in a task's worktree, with fixed tools, no project settings or MCP servers, and a time limit. |
| `core/mcpserver` | Gotong as an MCP server at `/v1/mcp` (device token): list channels and agents, read and send messages, `ask_agent`. |
| `core/telegram` | One Telegram bot per agent (long polling); the Telegram chat is the agent's DM. |
| `core/skillsource` | Finds skills (`SKILL.md` folders) in a public GitHub repo's tarball, in memory, for `install_skills`. |
| `core/agentfiles` | Lists and reads files in agents' folders for the Files page (read only). |
| `core/doctor` | Checks a server's data folder and offers a fixed list of repairs (`gotong-server doctor`, and the `diagnose` and `fix_issue` tools). |

## How the apps talk to the server

The API is small on purpose (`core/api/api.go`):

| Route | What it does |
|---|---|
| `POST /v1/rpc/<Method>` | Calls one exported method of `core/backend.Backend` with a JSON array of arguments. Lifecycle and key-setting methods are hidden. |
| `GET /v1/events` | Server-Sent Events: the same live events the UI listens to (`chat:message`, `run:delta`, `run:tool`, `run:approval`, …). |
| `POST /v1/pair` | Swaps a one-time pairing code (10 minutes) for a device token. |
| `POST /v1/message` | The webhook: post a message to a channel and wake an agent ([webhook.md](webhook.md)). |
| `POST /v1/hook/<token>` | Starts one routine from its trigger link. |
| `GET /healthz` | Health check, no auth. |

Every `/v1` call needs `Authorization: Bearer <device token>`. The server keeps only
a hash of each token (`devices.json`).

The frontend has two small runtime files with the same shape, picked at build time by
a Vite alias:

- `runtime-web.js` (web app): calls `/v1/rpc/...` with `fetch`, listens on
  `/v1/events`, and keeps the device token in the browser.
- `runtime-wails.js` (desktop app): calls Go through the Wails bridge. `ChatService`
  in `chatservice.go` then calls the server from Go (`RemoteCall`) and re-emits the
  server's events to the window. The device token stays in the OS keychain and never
  reaches the page.

The UI itself is plain JavaScript in `frontend/src`. `main.js` only starts the app;
each part of the screen has its own ES module (`sidebar.js`, `channels.js`, `runs.js`,
`agenteditor.js`, `settings.js`, `mcp.js`, `skills.js`, …). `core.js` holds what every
part shares: the `go` object (one line per RPC method), `on` for events, `$` and
`state`.

The setup page (keys, pairing, devices) runs on a second port that listens on
127.0.0.1 only and needs an admin token, so it can't be reached through Tailscale.

Fast streamed text is grouped (`core/service/batcher.go`) so the UI gets about 25
updates a second, not one per token. A client that falls more than 512 events behind is
dropped and reconnects (`core/hub`).

## What happens when you send a message

1. The app calls `Send` over RPC. The service saves your message and emits
   `chat:message`.
2. The service picks who answers (`route` in `core/service/service.go`): the
   @mentioned agents in order, the DM's agent, or the channel's default agent.
   In a channel only its members answer (`core/service/members.go`): a mention of another
   agent posts a "not in this channel" notice with Add to channel instead.
3. For each agent, the service builds the context: its instructions and notes, the
   newest messages in full, and a short summary of older ones (written in the
   background by the helper model, the one set in Settings → Web).
4. The agent loop (`core/agent`) calls the model, streams text out as `run:delta`,
   runs the tools the model asks for, feeds the results back, and repeats until a final
   answer or a limit (steps, cost, time, repeated calls). Before each call it fits the
   messages to the model's context window (`core/agent/contextfit.go`; sizes come from
   the model lists in `core/app/contextfit.go`), and retries once, smaller, when the
   provider says the request is too long. A tool result over 40,000 characters is saved
   (`core/toolresults`) and the model gets a preview and `read_saved_result`.
5. Tool calls follow the agent's tool policy: `auto`, `ask` or `deny`. Built-in tools
   default to `auto`, except `run_go`, `claude_code`, `write_file`, `edit_file`,
   `delete_file` and `remember`, which default to `ask`; other tools (MCP) default to `ask`, which shows an approval card
   (`run:approval`) and waits for you. A call that opens a web link also asks when the
   agent wrote the link itself (`agent.SeenLinks`), except with Full access.
6. If the reply @mentions another agent in a channel, the service hands the work over,
   within the chain limits (hops and cost). An @you mention records an open ask.
7. The final reply is saved and usage and cost go into the `runs` table. Devices with
   notifications on get a push for new replies and new @you asks, unless an open window
   is already showing that channel.

A message you send while an agent is working in the same place is passed to that agent
before its next step ("steering").

## How the AI agents fit in

An agent is data, not code: a JSON record (`core/agent.Agent`) with a handle, name,
instructions, model (and fallbacks), limits, tool policies, skills and a color. Agents
are stored in the `agents` table as JSON, so new fields need no migration.

Agents get tools from three places:

- **Built-in tools** (`builtin__…`): `current_time`, memory (`remember`,
  `forget_note`), `search_knowledge`, `use_skill`, and `web_search` / `read_page` when
  web search is set up.
- **Builder tools**, only for agents with "Can build agents" (on for `@assistant`):
  `list_models`, `list_agents`, `list_tools`, `create_agent`, `update_agent`, the
  same for skills and routines, `install_skills` (from a GitHub repo), and `diagnose` /
  `fix_issue` (the doctor). Each create, change or repair asks you every time.
- **MCP servers** from `mcp.json`, through `core/mcphost`.

Other pieces around the agents:

- **Knowledge files** are split into chunks and searched with FTS5
  (`document_chunks`).
- **Skills** are named instruction sets an agent loads on demand with `use_skill`.
  Risky text is caught by a scan (`ScanSkill`).
- **Routines** run an agent on a schedule (checked every 30 seconds) or from a trigger
  link.
- **Team packages** (`core/service/team.go`) export and import agents, skills,
  channels and routines as one Markdown file. Imports are careful: routines arrive
  paused and MCP tools that ran without asking become "ask first".

## Data storage

Everything lives in one data folder (`GOTONG_HOME`). For the server, `install.sh` uses
`~/Library/Application Support/Gotong Server` on macOS and `/var/lib/gotong` on Linux.

| File | What it holds |
|---|---|
| `gotong.db` | SQLite: channels (and their project), messages (with FTS5 search, reactions, pins), agents, runs (usage, cost, status, steps), notes and their history, routines, knowledge documents and chunks, skills, asks, summaries, coding tasks, and files sent in chat (stored as BLOBs, so backups include them). |
| `settings.json` | Limits, web search, helper model, local model servers, projects, Claude Code. |
| `mcp.json` | MCP servers, in the same `mcpServers` shape as other MCP apps. |
| `secrets.json` | Keys and tokens (OpenRouter, Tavily, MCP servers, Telegram bots), mode 600. |
| `devices.json` | Paired devices (token hashes only). |
| `vapid.json` | The server's Web Push key. |
| `backups/` | Daily database copies (14 kept by default) and copies made before an upgrade. |
| `tool-results/` | Tool results too long to send to a model whole (`tr_<id>.txt`, mode 600). Removed after 7 days, at most 200 MB in all; not in backups or exports. |
| `worktrees/` | One git worktree per open coding task (`worktrees/<project>/<branch>`); removed when the task is merged, pushed or closed. |

The schema is a list of numbered migrations in `core/store/sqlitestore/migrations.go`
(20 today). The database's `user_version` says how many ran; old entries are never
edited, new ones are appended.

`gotong-server export` writes one `.tar.gz` (database, MCP list, settings, agents'
workspaces) to move a server; it leaves out keys and paired devices.

## Build, release and deploy

- **Web app:** `scripts/build-web.sh` builds `frontend/` with `--mode web` into
  `core/webui/ui/dist`, which `gotong-server` embeds.
- **Server:** `scripts/build-server.sh` builds the web app, then static binaries
  (`CGO_ENABLED=0`) for linux/amd64, linux/arm64, darwin/arm64 and darwin/amd64 into
  `dist/`, with the version set by `-ldflags`.
- **Release:** `scripts/release.sh <version>` makes the release files (binaries,
  `SHA256SUMS`, `install.sh`), published as GitHub releases.
- **Install and update:** `install.sh` downloads the binary, checks its checksum,
  installs it as a launchd (macOS) or systemd (Linux) service, and can share it in the
  tailnet with `tailscale serve`. Running it again updates. The server checks GitHub
  once a day and tells the app when a new release is out; it never updates itself.
- **Desktop app:** `wails3 package` (macOS `.app`), `wails3 dev` for hot reload. The
  `build/` folder has Wails' per-platform files for macOS, Windows and Linux
  (the Android and iOS samples were removed in Dec 2026: phones use the web app). Only macOS
  is used every day; the README lists Windows as written but not tested on real
  machines. On the iPhone (and Android), the web app on the Home Screen is used.
- **Docker:** `build/docker/Dockerfile.cross` is Wails' image for building the desktop
  app for Windows or Linux from another system (`wails3 task setup:docker`). The server
  doesn't use Docker; the documented way to run it is `install.sh`. (Wails' own
  "server mode" files and tasks were removed in Dec 2026: they were not `gotong-server`.)
- **CI:** no GitHub Actions for builds or tests, on purpose; the only workflow is
  CodeQL code scanning (free for a public repo). Checks run on a real machine before
  each merge (`scripts/server-check.sh`, unit tests, UI tests, `govulncheck`,
  `npm audit`), and a pre-commit hook (`scripts/git-hooks/pre-commit`) stops commits
  that contain keys or tokens.

For the full list of checks and manual checklists, see [TESTING.md](TESTING.md).
