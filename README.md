# Gotong

A personal workspace where AI agents live in a Slack-like chat. You make
agents (each with its own instructions, model and tools), talk to them in
channels, DMs and threads, and they can pass work to each other.

Go core + Wails v3 desktop app (macOS, Windows), models through OpenRouter,
tools through MCP. The same core also runs as `gotong-server` on an always-on
machine, with a phone web app.

Docs: [Testing guide](docs/TESTING.md) · [Run Gotong on a server](docs/server-setup.md) ·
[Server-mode design](docs/server-mode-plan.md)

## What it does

- **Chat like Slack:** channels, one DM per agent, threads. `@mention` picks who
  answers; several mentions answer one after another. Replies stream live, with a
  Stop button, token count and cost.
- **Agents:** an editor for instructions, model (picker with prices), temperature,
  step limit, fallback models, and per-tool rules: *run without asking*, *ask me
  first* (approval card), or *never*.
- **Agents that build agents:** not sure how to write instructions or which model to pick?
  Ask @assistant (or press **Help me write this** in the agent editor). It asks a few
  questions, looks up live models with prices, and proposes the agent on a card: **Create**,
  **Open in editor** or **Deny**. Only agents with **Can build agents** (on for @assistant
  by default) can do this; you approve every change, new agents' MCP tools always ask first,
  and an agent can't change itself or give that right to others.
- **Phone notifications:** in the web app, Settings → Notifications turns on push
  notifications when an agent needs you (@you), and optionally when a reply is ready
  (iPhone: from the app added to the Home Screen). No notification comes for the
  conversation you have open on screen (on any device: phone, browser or desktop app).
- **Memory history:** every note an agent (or you) adds or removes is kept in the agent's
  History, newest first, with Undo.
- **Team files:** Agents → Export team writes your agents, skills, channels and routines as
  one Markdown file (no chats, notes, keys or devices). Import team shows what it will add
  or update first; imported routines are paused, MCP tools ask before running, and skills
  with warnings go to no agent.
- **Talk to a working agent:** a message you send while an agent is working in the same
  channel or thread (without @mentioning another agent) goes to that agent, which reads it
  before its next step and can change course.
- **Agents working together:** in a channel, an agent that mentions another hands over the work,
  with limits (3 hand-offs, $0.25 per chain). A DM stays one-to-one: an @mention there is a
  link to that agent's DM, not a call. An agent that @assistant just created or changed is not
  started by @assistant's own reply; you start it with a task. An optional **monthly limit** stops all
  agent replies once the month's cost reaches it (Settings → Agent teams).
- **Models:** any OpenRouter model, or **local models** from an OpenAI-compatible server
  such as Ollama or LM Studio (Settings → Local models; listed as `local/<model>`, free).
- **Tools:** built-in `current_time`, `remember` / `forget_note` (agent memory),
  `search_knowledge` and `use_skill`, plus tools from MCP servers. Add, edit, turn off,
  restart and remove MCP servers in the **Tools** screen (saved to `mcp.json`, applied
  without restarting).
- **Web:** `read_page` opens public web pages (long pages are read by a cheap model that
  answers the agent's question); with a free [Tavily](https://tavily.com) key agents also get
  `web_search` (Settings → Web search; on a server, its setup page). Local,
  private and Tailscale addresses are refused; at most 5 searches and 5 pages per reply.
- **Skills:** reusable instructions with a "when to use it" description, given to chosen
  agents. Agents see only the descriptions and load a skill when a task matches.
  Import or copy them as `SKILL.md`. Skills are checked for signs of harm (download-and-run
  commands, encoded blobs, hidden characters, attempts to override instructions, secret
  files); an imported skill with warnings goes to no agent until you choose.
- **Knowledge files:** give an agent text, Markdown, CSV or JSON files; it searches them.
- **Routines:** run an agent on a schedule (`weekdays 08:00`, `every 30m`, …). A routine
  can also get a secret **trigger link** (`POST …/v1/hook/<token>`) so a script, cron job
  or phone shortcut starts it; what it sends reaches the agent as data. A routine whose
  previous run is still going skips the next one (with a notice), so runs never pile up.
- **Webhook:** scripts can post a message and wake an agent.
- **Usage view** (cost today, last 7 and 30 days, per agent and model), **search** across all chats,
  **export/import** of agents.
- **Gotong Server:** keeps agents and routines running 24/7 on a Mac or Linux
  machine, installed with `bash install.sh` as a background service. Keys are set
  on its local setup page; devices join with a one-time pairing code. Private
  access through Tailscale, daily backups. See [docs/server-setup.md](docs/server-setup.md).
- **Clients:** the desktop app (macOS, Windows) and the web app (phones, browsers) only
  show what the server has. On first start the desktop app asks for the server's address
  and a pairing code; its device token is kept in the OS keychain.

Chats are saved in SQLite on the server. Keys (OpenRouter, Tavily) stay on the server, in
a file only its owner can read.

## Layout

```
core/llm          OpenRouter client: SSE streaming, tool calls, retries, idle timeout, models
core/tools        tool hosts, built-in tools, "server__tool" names
core/web          web_search (Tavily) and read_page: safe fetcher, HTML → markdown
core/mcphost      MCP client (official go-sdk): stdio + streamable HTTP, mcp.json
core/agent        agent loop: model ↔ tools, step limit, tool rules, approvals
core/service      the chat "kitchen": routing, threads, chains, routines, knowledge, events
core/store        storage interface; sqlitestore (SQLite + FTS5) and an in-memory store
core/app          wires everything (config, keychain, database, MCP, scheduler, webhook)
core/backend      the UI's API, shared by the desktop app and the server
core/api, hub     the server's HTTP API (RPC + Server-Sent Events), device tokens
core/webui        the phone/browser web app, embedded in gotong-server
cmd/gotong-server the server; cmd/gotong-cli terminal client; cmd/gotong-smoke end-to-end tests
main.go, chatservice.go, frontend/   the Wails desktop app, a client of gotong-server (frontend also builds for the web)
install.sh        installs Gotong Server (macOS launchd / Linux systemd); scripts/ build, release and check scripts
```

## Build and run

Needs **Go 1.26+**, **Node.js 20+** and the Wails CLI (`go install
github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`). On a Mac,
`~/Downloads/install-gotong.command` does all of this and installs
`~/Applications/Gotong.app`.

```bash
wails3 package                    # desktop app → bin/gotong.app
wails3 dev                        # desktop app with hot reload
scripts/build-server.sh           # gotong-server for Linux, macOS → dist/
scripts/release.sh v0.7.0         # release files (binaries, SHA256SUMS, install.sh)
go run ./cmd/gotong-cli           # chat in the terminal
```

On first start the app asks for your OpenRouter key.

## Config folder

macOS `~/Library/Application Support/gotong/`, Windows `%AppData%\gotong\`,
Linux `~/.config/gotong/` (override with `GOTONG_HOME`). It holds `gotong.db`
(chats, agents, routines, knowledge), `settings.json`, and optionally:

`mcp.json` (same shape as other MCP apps):

```json
{
  "mcpServers": {
    "proton": {"command": "/Users/you/go/bin/proton-email-mcp", "args": [], "env": {"FOO": "bar"}},
    "remote": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer ..."}}
  }
}
```

You can also manage it in the app (sidebar → Tools). Tool names shown to the model are
`<server>__<tool>` (e.g. `proton__send_email`); the app shows them as "Send email" under
"Proton". A server that fails to start is shown with its error; the rest still work.

`agents.json` only seeds the first start (afterwards agents live in the database
and are edited in the app). Agents without a model use `GOTONG_MODEL`, or
`openai/gpt-4o-mini`.

## Tests

See [docs/TESTING.md](docs/TESTING.md): unit tests (`go test -race ./core/... ./cmd/...`),
the end-to-end smoke test (`go run ./cmd/gotong-smoke`, real OpenRouter calls,
under $0.01), `scripts/server-check.sh`, and manual checklists. No GitHub
Actions: everything runs on a real machine.

## Security

See [SECURITY.md](SECURITY.md): what a paired device can do, how agents' tools
are approved, what backups contain, and how to report a problem privately.

## License

Apache License 2.0: see [LICENSE](LICENSE) and [NOTICE](NOTICE).
