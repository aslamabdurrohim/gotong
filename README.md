# Gotong — Phase 0

A personal desktop app where AI agents live in a Slack-like chat.
Go core + Wails v3 shell, models through OpenRouter, tools through MCP.

## What Phase 0 does

- One channel (`# main`) where you and the agents talk.
- `@mention` picks which agents answer. Several mentions answer **one after
  another**, so `@assistant find X, then @writer summarize` works as a pipeline.
  No mention → the default agent answers.
- Answers stream in live. Each answer has a **Stop** button.
- Agents can call tools: one built-in (`current_time`) plus every tool from the
  MCP servers in `mcp.json` (your mark3labs/mcp-go servers work as they are).
- Token count and cost (from OpenRouter's `usage.cost`) per answer.

Not yet: saving chats to disk (all in memory), several channels, approval cards,
keychain. Those are Phase 1.

## Layout

```
core/llm        OpenRouter client: SSE streaming, tool-call assembly, retries, /models
core/tools      Host interface, built-in Go tools, Multi (combines hosts, "server__tool" names)
core/mcphost    MCP client (official go-sdk v1.9.0): stdio + streamable HTTP, mcp.json
core/agent      Agent loop: model ↔ tools, step limit, approval hook
core/service    Headless "kitchen": @mention routing, chat history, events
core/config     Config folder, agents.json, default model
core/app        Wires everything; used by both the CLI and the desktop app
cmd/gotong-cli    Terminal client (test the core without UI)
main.go, chatservice.go, frontend/   Wails v3 desktop shell
```

Events the core emits (the UI listens to these): `chat:message`, `run:start`,
`run:delta`, `run:tool`, `run:end`.

## Setup (macOS or Windows)

Needs **Go 1.26+** (Wails v3 requires it), **Node.js 20+**, and the Wails CLI.
The Wails build files (`build/`, `Taskfile.yml`, `frontend/package.json`,
`vite.config.js`) and `go.sum` are already in the repo.

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 doctor

git clone https://github.com/aslamabdurrohim/gotong.git
cd gotong

export OPENROUTER_API_KEY=sk-or-...          # Windows PowerShell: $env:OPENROUTER_API_KEY="sk-or-..."
go run ./cmd/gotong-cli -models gpt          # check model IDs that support tools
go run ./cmd/gotong-cli                      # test in the terminal first
wails3 dev                                   # desktop app with hot reload
wails3 build                                 # release build in bin/
```

During Phase 0 the key comes from the environment, so start the app from a
terminal (`wails3 dev`, or run the built binary from the terminal).

## CI

`.github/workflows/ci.yml` runs on every push:

- **Setup** – if the Wails build files or `go.sum` are missing, generates them
  with `wails3 init` + `go mod tidy` and commits them to the branch.
- **Core tests + CLI** – gofmt, `go vet`, `go test -race ./core/...`, builds the CLI.
- **Desktop** – `wails3 build` on macOS and Windows. The built app is uploaded as
  a workflow artifact (`gotong-macOS`, `gotong-Windows`). The builds are not
  signed, so macOS and Windows will warn the first time you open them.

## Config files

Folder: macOS `~/Library/Application Support/gotong/`,
Windows `%AppData%\gotong\` (override with `GOTONG_HOME`).

`agents.json` (optional — without it you get `@assistant` and `@writer`):

```json
{
  "default": "assistant",
  "agents": [
    {"handle": "assistant", "name": "Assistant", "useTools": true,
     "model": "openai/gpt-4o-mini",
     "systemPrompt": "You are a helpful assistant. Use tools when they help."},
    {"handle": "writer", "name": "Writer", "useTools": false,
     "systemPrompt": "Rewrite facts from the chat in clear, simple English."}
  ]
}
```

Agents without `model` use `GOTONG_MODEL`, or `openai/gpt-4o-mini`.
**Check the model ID still exists** with `gotong-cli -models` — model lists change.

`mcp.json` (same shape as other MCP apps):

```json
{
  "mcpServers": {
    "proton": {"command": "/Users/you/go/bin/proton-email-mcp", "args": [], "env": {"FOO": "bar"}},
    "remote": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer ..."}}
  }
}
```

Tool names shown to the model are `<server>__<tool>` (e.g. `proton__send_email`).
A server that fails to start is listed in the sidebar with its error; the rest still work.

## Tests

```bash
go test ./core/...
```

## Next: Phase 1

1. SQLite (modernc, pure Go): event log + read views, channels, threads.
2. OpenRouter key in the OS keychain (zalando/go-keyring) + settings screen.
3. Agent editor UI (prompt, model picker filtered to tool-capable models, tool selection).
4. Tool approval cards (auto / ask / deny per tool) — the `Approve` hook already exists.
5. Agent → agent mentions with a hop limit and a per-thread cost cap.
