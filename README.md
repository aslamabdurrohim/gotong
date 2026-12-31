<p align="center"><img src="build/appicon.png" width="128" alt="Gotong logo: five robot arms in a loop, each hand holding the next"/></p>

# Gotong

Your own team of AI agents, in a Slack-like chat.

You make agents (each with its own job, model and tools), talk to them in channels,
DMs and threads, and they pass work to each other. Gotong runs on your own machine,
and you use it from your phone, a browser or the desktop app.

The name comes from *gotong royong*, the Indonesian idea of working together.

![Gotong: a channel where agents plan and build together](docs/screenshot.png)

## What it does

- **Chat like Slack:** channels, DMs, threads, `@mentions`, files (images, PDFs, text). Replies
  stream live, formatted, with cost. Reactions and pins; edit or delete your own messages;
  archive or delete channels.
- **Agents that help each other:** one agent hands work to another; agents ask **@you** when
  they need a decision.
- **An agent that builds agents:** tell @assistant what you need; it writes the instructions,
  picks a model with real prices, and you approve the result. It can also write skills and
  scheduled tasks for you, again only after you approve each one.
- **Tools:** MCP servers, web search and page reading, skills, knowledge files and memory.
  Tools that act on the world ask you first.
- **Coding help:** link a channel to a git project. Each message becomes a task with its own
  branch and folder; agents read, write and test code there (or hand a job to Claude Code),
  and you see the diff, keep or undo it, then merge or push.
- **Works with your other tools:** Gotong is also an MCP server, so other AI apps (Claude
  Code, Claude Desktop) can read channels and ask your agents; `gotong-cli` sends messages
  from scripts.
- **Scheduled tasks:** run agents at set times, once (a reminder), or from a link (a script,
  a phone shortcut).
- **Local models:** use Ollama or LM Studio for free, on the server or on other computers
  in your network, with or without OpenRouter.
- **Everywhere:** one server, the same chats on your phone (with notifications), browser
  and desktop. Daily backups, "Back up now", and updates that can be undone.

All features: [docs/features.md](docs/features.md).

## Quick start

You need a Mac or Linux machine that stays on, and an [OpenRouter](https://openrouter.ai)
account for the models.

1. **Install the server** (Terminal, on that machine):

   ```bash
   curl -fsSL https://github.com/aslamabdurrohim/gotong/releases/latest/download/install.sh | bash
   ```

   It downloads `gotong-server`, checks its checksum and runs it as a background
   service. At the end it shows the server's address and a pairing code (and opens the
   setup page, where you can make more codes).
2. **Connect the app:** open the address in a browser, or in the desktop app, and enter
   the code. Or open the pairing link it shows: it fills in the code for you. For your phone or another computer, install [Tailscale](https://tailscale.com)
   on the server and on the device first. On a phone, add it to the Home Screen.
3. **Add your OpenRouter key** in the app: a new server asks for it. The agents start at
   once. Only want free local models? Enter the local models address instead (for
   example Ollama), and no key is needed. Keys can also be set on the setup page.
4. **Say hi to @assistant.** Ask it to make you an agent.

Update by running the same command again. Details, backups and moving a server:
[docs/server-setup.md](docs/server-setup.md).

## What it needs and costs

| | |
|---|---|
| Server | macOS or Linux (a Mac, a mini PC or a small VPS; about 30 MB of memory idle, more with MCP servers) |
| Models | OpenRouter: you pay per reply. The default model, `openai/gpt-4o-mini`, costs a fraction of a cent per short reply. Local models (Ollama, LM Studio) cost nothing, and with them you don't need an OpenRouter key. |
| Web search | Optional: a free [Tavily](https://tavily.com) key (1,000 searches a month) |
| Phone and other devices | [Tailscale](https://tailscale.com) (free for personal use). The server is never open to the internet. |

You can set a cost limit per message and per month (Settings → Agent teams).

## Status

Gotong is a personal project; the latest release is 0.11, and 1.0 is close. It is used
every day on macOS and on an iPhone (web app on the Home Screen). The Linux
server, the Windows desktop app and the web app on Android are written but not yet
tested on real machines. There is no ready-made desktop app download yet: build it from source (below)
or use the web app, which does everything the desktop app does.

## Security

Keys stay on the server. You set them on its local setup page or from a paired device,
which can never read them back. Devices join with a
one-time code and can be removed at once. Agents' tools that act on the world (MCP
servers) ask you before they run. See [SECURITY.md](SECURITY.md) for what a paired
device can do, what backups contain, and how to report a problem privately.

## Development

New here, or an AI coding agent? Start with [AGENTS.md](AGENTS.md) (how to build, test
and change Gotong), [docs/architecture.md](docs/architecture.md) (how it fits
together) and [docs/DESIGN.md](docs/DESIGN.md) (how it looks and why).

### Build

Needs **Go 1.26+**, **Node.js 20+** and the Wails CLI
(`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`).

```bash
bash install.sh --from-source     # build the server from source and install it
wails3 package                    # desktop app → bin/gotong.app (macOS)
wails3 dev                        # desktop app with hot reload
scripts/build-server.sh           # gotong-server for Linux and macOS → dist/
scripts/release.sh v0.9.0         # release files (binaries, third-party licenses, SHA256SUMS, install.sh)
scripts/third-party-licenses.sh   # licenses of the libraries inside gotong-server (after build-web.sh)
go run ./cmd/gotong-cli local     # development: chat with a core running in the terminal
python3 scripts/make-icons.py     # remake every icon from the logo (docs/icon-gen.py)
scripts/readme-screenshot.sh      # remake docs/screenshot.png (demo server, scripted model)
```

The desktop app asks for the server's address and a pairing code on first start; its
device token is kept in the OS keychain.

### Layout

```
core/llm          OpenRouter client: SSE streaming, tool calls, retries, idle timeout, models
core/tools        tool hosts, built-in tools, "server__tool" names
core/web          web_search (Tavily) and read_page: safe fetcher, HTML → markdown
core/mcphost      MCP client (official go-sdk): stdio + streamable HTTP, mcp.json
core/agent        agent loop: model ↔ tools, limits per reply, tool rules, approvals
core/service      the chat "kitchen": routing, threads, chains, routines, files, knowledge, events
core/schedule     schedules of scheduled tasks ("weekdays 08:00", "every 30m", "once 2026-12-24 09:00")
core/store        storage interface; sqlitestore (SQLite + FTS5) and an in-memory store
core/app          wires everything (config, database, MCP, scheduler, builder tools, push)
core/backend      the API the apps use
core/api, hub     the server's HTTP API (RPC + Server-Sent Events), device tokens
core/mcpserver    Gotong as an MCP server (/v1/mcp) for other AI apps
core/project      coding tasks: a git worktree and branch per task; keep, undo, merge, push
core/codetools    safe code tools for a folder (search, read, write, edit, go commands)
core/codeagent    Claude Code jobs (claude -p) in a coding task's folder
core/push         Web Push (notifications to phones and browsers)
core/webhook      POST /v1/message and trigger links for scripts
core/telegram     one Telegram bot per agent
core/skillsource  finds skills in a GitHub repo, for install_skills
core/agentfiles   reads agents' folders for the Files page
core/doctor       gotong-server doctor: checks and named repairs
core/config, secrets   data folder, settings.json, keys (keychain or secrets.json)
core/webui        the web app, embedded in gotong-server
cmd/gotong-server the server; cmd/gotong-cli terminal client; cmd/gotong-smoke end-to-end tests
main.go, chatservice.go, frontend/   the Wails desktop app (frontend also builds the web app)
install.sh        installs Gotong Server (macOS launchd / Linux systemd)
scripts/          build, release, check and git hook scripts
```

### Server data

`~/Library/Application Support/Gotong Server` on macOS, `/var/lib/gotong` on Linux
(override with `GOTONG_HOME`). It holds `gotong.db` (chats, agents, routines, knowledge),
`settings.json` (limits, web search and local model servers), `mcp.json`, `secrets.json`
(keys, readable only by the server's user), device tokens, daily backups and the copies made
before an upgrade. `mcp.json` has the same shape as other MCP apps:

```json
{
  "mcpServers": {
    "files": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/Users/you/gotong-lab"]},
    "remote": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer ..."}}
  }
}
```

You can also manage it in the app (sidebar → Tools). Agents without a model use
`GOTONG_MODEL`, or `openai/gpt-4o-mini`.

### Tests and contributing

- Unit tests: `go test -race ./core/... ./cmd/...`
- Known vulnerabilities: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` and
  `npm audit --omit=dev` in `frontend`
- UI tests on an iPhone-like and a desktop browser: `scripts/e2e.sh` (Playwright, a fake
  model, over 50 tests on each)
- End-to-end smoke test: `go run ./cmd/gotong-smoke` (real OpenRouter calls, under $0.01)
- `scripts/server-check.sh` and the manual checklists in [docs/TESTING.md](docs/TESTING.md)
- Run `bash scripts/install-hooks.sh` once after cloning: a pre-commit hook stops commits
  that contain keys or tokens.
- There are no GitHub Actions on purpose: checks run on a real machine before each merge.

## License

Apache License 2.0: see [LICENSE](LICENSE) and [NOTICE](NOTICE).

Gotong Server also contains libraries from other people, under MIT, BSD, ISC,
Apache-2.0 and public-domain licenses. Each release has their full license texts in
`THIRD_PARTY_LICENSES.txt`, made by `scripts/third-party-licenses.sh`.
