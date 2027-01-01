# Installing Gotong Server

Gotong is split in two:

- **Gotong Server** runs the agents, routines, tools and your chats. It runs in
  the background on one always-on machine: a Mac or a Linux computer (a VPS, a
  mini PC, a desktop). Windows is not supported as a server.
- **Clients** (the desktop app, the phone app, a browser) only talk to the
  server. Every client sees the same chats.

Other devices reach the server through **Tailscale**, a private network between
your own devices. The server is never open to the internet.

```
 Phone (web app) ─┐
 Laptop (client) ─┼── Tailscale (HTTPS) ──► Gotong Server (Mac or Linux, background service)
 Browser         ─┘                          agents · routines · chats · keys · backups
```

## 1. Install

On the server machine, in Terminal:

```bash
curl -fsSL https://github.com/aslamabdurrohim/gotong/releases/latest/download/install.sh | bash
```

(or `bash install.sh` from a checkout of the repository; it is also attached to
each release.) It:

1. downloads the right `gotong-server` for this machine from the latest GitHub
   release and checks its SHA-256 checksum (`--version v0.7.0` picks a release;
   `--from-source` builds it instead, which needs git, Go and Node.js);
2. installs it as a background service: **launchd** on macOS (starts at login,
   restarts if it stops, keeps the Mac awake while on power), **systemd** on
   Linux (starts at boot; asks for `sudo`);
3. shares it in your tailnet over HTTPS (`tailscale serve`) when Tailscale is
   running;
4. on a new install, shows the server's address, a pairing code and its pairing link (in a terminal
   only; `--no-pair` turns it off), so you can connect the app right away. The app
   then asks for the OpenRouter key (see step 3 below);
5. opens the setup page.

Where things go:

| | macOS | Linux |
|---|---|---|
| Command | `~/.gotong/bin/gotong-server` | `/usr/local/bin/gotong-server` |
| Data (chats, keys, devices, backups) | `~/Library/Application Support/Gotong Server` | `/var/lib/gotong` |
| Log | `<data>/server.log` | `journalctl -u gotong` |
| Addresses | API `127.0.0.1:8787`, setup page `127.0.0.1:8788` | same |

Run `bash install.sh` again to **update**, `bash install.sh status` to check it,
and `bash install.sh uninstall` to remove it (your data folder is kept).

**A stop or an update waits for the agents.** When the server is stopped (an update,
`launchctl bootout`, `systemctl stop`, Ctrl+C), it first finishes the agent replies in
progress, also the ones waiting their turn in the same chat, and the agents they pass work
to. Meanwhile the app keeps working: you can watch the replies or press Stop. New messages
are saved but start no agent (a notice says so), and scheduled tasks catch up after the
restart. It waits at most 60 minutes (`-stop-wait`), then stops the replies; they keep what
they wrote. A second stop signal (Ctrl+C again) stops them at once. The service files give
it time for this (launchd `ExitTimeOut`, systemd `TimeoutStopSec` and `KillMode=mixed`, so
MCP servers and Claude Code jobs are not stopped before the server); run `bash install.sh`
once to get them.

**Updates are safe to undo.** When a new version needs to change the database, it
first copies it to `<data>/backups/before-upgrade-<old>-to-<new>-<time>.db` (the
newest 3 are kept); if the copy can't be made (a full disk), it doesn't start and
changes nothing. To go back: stop the server, put the old `gotong-server` back,
and copy that file over `<data>/gotong.db`. An older server refuses a database made
by a newer one, with a message, instead of running on it.

**Is there a new version?** Settings → Version shows this server's version (and its
address and data folder) and the
latest release; the app also says so once when a newer release is out. The server
asks GitHub for the latest release once a day. Start it with
`GOTONG_NO_UPDATE_CHECK=1` to turn that off.

## 2. Setup page: keys

```bash
gotong-server setup
```

opens the setup page on this computer (on a Linux server without a screen, use
an SSH tunnel: `ssh -L 8788:127.0.0.1:8788 <server>`, then run
`gotong-server setup -print` there and open the link on your computer).

- **OpenRouter key** (needed): paste it and press Save. The agents start at once.
  Or skip this page: a new server's app asks for the key itself.
- **Tavily key** (optional, web search): free plan, 1,000 searches a month.

You can also set or replace both keys from a paired device: when a new server has
no key yet, the app asks for it (or for a local models address) right after pairing;
later, **Settings → Models → Providers** and **Settings → Web search**. A device can
never see a key, only whether it is set. The setup page listens on this computer only, on its own port that
is never shared over Tailscale, and needs the sign-in link from
`gotong-server setup`. The link works once, for 2 minutes; run the command again
for a new one. After signing in, the page stays open for 24 hours, or until the
server restarts.

## 3. Connect your devices

1. Install Tailscale on the device and log in with the same account.
2. Use the code the installer showed, or press **New pairing code** on the setup page (or run `gotong-server pair`). Once one
   device is paired, it can make codes for the next ones: **Settings → Devices → Pair a
   new device**, so a server on another computer needs its setup page only once.
   The code works once, for 10 minutes.
3. On the device, open the server's address (shown on the setup page, e.g.
   `https://mac.tail1234.ts.net`) and enter the code. Or open the **pairing link**
   (`https://mac.tail1234.ts.net/#pair=ABCD-EFGH`, shown next to every code with a
   Copy button): it fills in the code, and you tap Connect. In the desktop app, paste
   the link into the address or code field and it fills in both. Keep the link as
   private as the code.
   **QR code:** on a device that is already paired (for example the desktop app on the
   server computer), Settings → Devices → Pair a new device also shows a QR code of the
   link: scan it with the phone's camera, then tap Connect. It shows only when the server
   is shared over Tailscale, because a phone can't open `127.0.0.1`.
4. Phone: Share → **Add to Home Screen** (iPhone) or ⋮ → **Install app**
   (Android) to use it like an app.

The setup page lists your devices. **Remove** signs a device out at once (for
example a lost phone).

The "Share over Tailscale" button (or `tailscale serve --bg 8787`) needs HTTPS
certificates turned on once in the Tailscale admin console → DNS.

### Sign in with a password (optional)

In the app, **Settings → Account → Set up sign-in** makes you a username and
password. Then:

- A browser can open the server's address and sign in with them (no pairing
  code needed). Its session shows in Settings → Devices as "signed in" and
  ends after 30 days unused.
- Risky changes (keys, providers, tools, backups, pairing) ask **Confirm it's
  you**: your password again, good for 10 minutes on that device.
- Turn on **2FA** there too: scan the QR code with an authenticator app, and
  keep the 10 backup codes somewhere safe.

Paired devices keep working without a password.

Forgot the password or lost your phone? On the server:

```sh
gotong-server reset-login <username>   # asks for a new password, turns 2FA off
gotong-server reset-login -off         # removes sign-in
```

Both sign out every signed-in browser.

## Time zone

Times of scheduled tasks such as `daily 08:00` use the server's time zone, which the
installer takes from the machine (check with `gotong-server info`).

## Daily use

| Task | How |
|---|---|
| Set or replace a key | setup page (`gotong-server setup`), or a paired device: Settings → Models → Providers / Web search |
| Add a device | setup page → New pairing code, `gotong-server pair [name]`, or a paired device: Settings → Devices → Pair a new device |
| Lost a device | setup page → Remove, `gotong-server token revoke <name>`, or another paired device: Settings → Devices → Unpair |
| Backups | automatic once a day, newest 14 kept in `<data>/backups`. Make one now from any device (Settings → Backups → Back up now) or on the server (`gotong-server backup`). They stay on the server |
| Restore a backup | `bash install.sh uninstall`, copy `backups/gotong-<date>.db` over `gotong.db` (delete `gotong.db-wal` and `gotong.db-shm`), `bash install.sh` |
| Update | `bash install.sh` |
| Webhook from a script (guide: [webhook.md](webhook.md)) | `curl -X POST http://127.0.0.1:8787/v1/message -H "Authorization: Bearer <device token>" -d '{"channel":"main","agent":"assistant","text":"hi"}'` |
| Start one scheduled task from a script | Scheduled → the task → Make link, then `curl -X POST <link> -d 'any text or JSON'` (no device token; the link only starts that task) |
| Add a provider (OpenRouter, Anthropic, OpenAI, Gemini, xAI, DeepSeek, Mistral, Kimi, Qwen, or Other with its address), or a second key of one | Settings → Models → Providers → **+ Add provider**: pick it, give it a name (like "OpenRouter Work"), paste its key, **Check and save**. Each one's spending is counted apart. Rename, Replace key and Remove are on its row |
| Use local models | Settings → Local models, e.g. `http://127.0.0.1:11434/v1` for Ollama on the server machine (models `local/…`). Add a server on another computer in your network with **Add a server**, a short name and its address (models `local@name/…`; on that computer, let Ollama listen on the network: `OLLAMA_HOST=0.0.0.0`). Give Ollama a context of at least 16,000 tokens (`OLLAMA_CONTEXT_LENGTH=16384`); Settings warns when it is smaller |
| Local models only, no OpenRouter key | the app's "OpenRouter key needed" screen → Or only local models, setup page → Local models, or `gotong-server set-local-models http://127.0.0.1:11434/v1` and restart. Then give each agent a `local/…` model |
| Limit monthly spending | Settings → Agent teams → Monthly limit |
| Connect an app (Notion, Todoist, …) | side menu → Tools → + Connect an app → tap the app → sign in on its page. The page sends your browser back to `<server address>/v1/oauth/callback`, so sign in from a device that can open the server's address (the desktop app on the server, or a phone in your tailnet) |
| Let agents use a web browser | side menu → Tools → + Connect an app → Web browser → Add. Needs Node.js 20+ and Chrome, Brave, Edge or Chromium on the server (Linux: `sudo apt install chromium`). Headless, no logins, public addresses only |
| Let agents test a project's web page | Settings → Projects → Edit → Preview command (like `npx vite --port {port}`; `{port}` is a free port), and Preview setup (like `npm ci`). Then tick the browser's tools for the coding agent in its editor. In a task the agent calls `start_preview` (you allow it) |
| Health check | `curl http://127.0.0.1:8787/healthz` |

## Gotong in the terminal

`gotong-cli` joins the server like a phone does:

```
go build -o gotong-cli ./cmd/gotong-cli       # or: go run ./cmd/gotong-cli …
gotong-cli pair https://mac.tail1234.ts.net ABCD-EFGH   # a code from the setup page
gotong-cli                       # chat in #main (-c @assistant: its DM)
gotong-cli send -c main "@assistant write release notes"   # print the answers, then exit
git log -5 | gotong-cli send -c @writer -quiet -         # the text from stdin
gotong-cli channels | agents | history | status | forget
```

The token is saved in your user's config folder (`gotong/cli.json`, only you can
read it). In a chat: `/c <channel or @agent>`, `/history`, `/allow` / `/always` /
`/deny` when an agent's tool waits for you, Ctrl+C stops a running agent.

## Use Gotong from other AI apps (MCP)

Gotong Server is also an MCP server, so Claude Desktop, Claude Code, Cursor and
other MCP apps can use your Gotong team. It is at `/v1/mcp` on the server's
address and uses a device token like the apps.

1. On the server, make a token for the app (shown only once):
   `gotong-server token add claude-code`
2. Add the server in the app. For Claude Code:

   ```
   claude mcp add --transport http gotong https://mac.tail1234.ts.net/v1/mcp \
     --header "Authorization: Bearer <the token>"
   ```

   Other apps: "Streamable HTTP" server, the same address and header.

Tools:

| Tool | What it does |
|---|---|
| `list_channels`, `list_agents` | what is there |
| `read_messages` | the newest messages of a channel or thread (`channel`, `thread_id`, `limit`) |
| `send_message` | post in a channel or thread; @mention an agent to make it answer there (does not wait) |
| `ask_agent` | give an agent a task and wait for its answer (`agent`, `text`; by default in its direct messages; waits up to `wait_seconds`, default 120, at most 600) |

Messages from the app show in Gotong as `mcp <token name>`. Remove the token
(`gotong-server token revoke claude-code`) to stop it.

## Move the server to another machine

1. On the old server, make one backup file:
   ```sh
   gotong-server export -o gotong-backup.tar.gz
   ```
   (or **Download backup** on the setup page). It holds the chats, agents, skills,
   knowledge, routines, MCP servers, settings, and the folders your MCP servers work
   in (for example `~/gotong-lab`), so the agents can carry on with their files.
   `-include <folder>` adds another folder; `-no-workspaces` leaves them out.
   **Not** in it: the keys and the paired devices. Keep the file private.
2. Copy the file to the new machine and install from it:
   ```sh
   bash install.sh --restore gotong-backup.tar.gz
   ```
   The workspaces go to the same place under the new home folder, and the MCP
   servers' paths are changed to match.
3. Follow the checklist it prints: set the keys (`gotong-server setup`), pair your
   devices again (the address is new), and fix MCP servers that need something this
   machine doesn't have (for example `npx`, or a program built on a Mac that must be
   rebuilt on Linux; an agent can do that with `go_build`).

To load a backup into a server that is already installed: `bash install.sh restore <file>`
(it stops the server, restores, and starts it again). Data and folders that are
already there are only replaced with `--force`, and are kept aside first.

## Agents that write and build code

### Projects and tasks (recommended)

1. **Settings → Projects → Add a project:** a name, the git folder on the server
   (the top of the repository) and the base branch (empty: the folder's current
   branch, like `main`).
2. Make a channel for it, then **channel menu (⋯) → Project**.
3. Each message you send there starts a **task**: a thread whose agents work in
   their own git worktree, on a new branch `gotong/<task>`, in
   `<data folder>/worktrees/`. Two tasks never change the same files, and your
   own folder is not touched.
4. In the thread, agents use built-in tools that only work in that task's folder:
   `list_files`, `read_lines`, `search_code`, `write_file`, `edit_file`,
   `delete_file`, `run_go` (build, test, vet, fmt, mod tidy), `task_diff` and
   `sync_with_base` (merge the newest base branch into the task). These tools only
   appear in project threads.
5. The **task card** above the thread's reply box shows what changed (files, +/−
   lines, the diff). **Keep** commits it on the task's branch, **Undo** throws it
   away, **Ask for changes** puts you in the reply box. Then **Merge into main**
   (in the project folder: it must be on the base branch with no uncommitted
   changes) or **Push branch** (to `origin`, to open a pull request; the server needs
   push access). **Close task** throws the branch away. Merging or pushing removes
   the task's folder.

Gotong commits as "Gotong" and runs no git hooks for Keep and Merge. A project with
open tasks, or one a channel uses, can't be removed.

### Claude Code in tasks (optional)

Agents in a task can hand a whole coding job to Claude Code with the `claude_code`
tool. Gotong runs `claude -p` in the task's own folder and gives the agent Claude
Code's report and the list of changed files; the changes join the task's diff, and
you still choose Keep or Undo.

1. Install Claude Code on the server machine and sign in once in a terminal there
   (`claude`, then `/login`), as the same user that runs gotong-server. It uses that
   Claude subscription: Gotong removes `ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN`
   from its environment, so it never bills an API key by mistake.
2. **Settings → Agents → Claude Code:** tick **Let agents use Claude Code** and Save.
   Gotong checks that `claude --version` runs. If the server can't find it (a
   launchd service has a short PATH), enter the full path from `which claude`.
3. Optional: **Also let it run commands** lets Claude Code run shell commands
   (builds, tests, git) in the task's folder. Off, it only reads and edits files there.
   Web search and fetching pages are always off. **Time limit per job:** 1–60 minutes
   (default 20); at the limit Claude Code is stopped and its edits so far stay.
4. **Model** (optional): `opus`, `sonnet` or a full model name, passed as `--model`.
   Empty uses Claude Code's own default. If jobs stop at once with "requires usage
   credits", your plan's default model needs extra credits: set a model here.

Claude Code runs with only your own `~/.claude` settings and no MCP servers
(`--setting-sources user --strict-mcp-config`). The task's folder is written by
agents, so its `.claude/settings.json` (hooks) and `.mcp.json` are never used.

At most two Claude Code jobs run at once on a server. The tool is offered only in
project threads and only while it is turned on; like other tools, you can set it to
ask or never per agent.

### Codex in tasks (optional)

OpenAI's Codex CLI can take the same coding jobs as Claude Code, with the `codex`
tool, on your ChatGPT plan (Plus, Pro, Business…).

1. Install Codex on the server machine (`npm i -g @openai/codex`) and run `codex` once
   in a terminal there, as the same user that runs gotong-server; choose **Sign in with
   ChatGPT**. Gotong removes `OPENAI_API_KEY` and `CODEX_API_KEY` from its environment,
   so it uses that sign-in, not an API key.
2. **Settings → Agents → Codex:** tick **Let agents use Codex**
   and Save. Gotong checks that `codex --version` runs; if the server can't find it,
   enter the full path from `which codex`. **Model** (optional, like `gpt-5-codex`) is
   passed as `-m`; empty uses Codex's own default. **Time limit per job:** 1–60 minutes.

Gotong runs `codex exec -p gotong --ephemeral --ignore-rules --web-search disabled
--json -` in the task's folder, with the job on standard input. Before each job it
writes `gotong.config.toml` in Codex's folder (`~/.codex`, or `$CODEX_HOME`): a
permissions profile that lets Codex's commands read the disk except Gotong's data
folder, folders with keys (`~/.ssh`, `~/.aws`, `~/.claude`, …) and Codex's own sign-in
and history, write only in the task's folder, and reach no network. Don't edit that
file: Gotong writes it again before every job.

Codex uses a folder's own `.codex/config.toml` only for projects you marked as
trusted. Agents can write that file in a task, so Gotong refuses to run Codex when
your `~/.codex/config.toml` trusts the task's folder or a folder above it (like
Gotong's data folder): remove that `trust_level` line and try again.

### Copilot CLI in tasks (optional)

GitHub Copilot CLI can take the same coding jobs with the `copilot` tool, on your
Copilot plan.

1. Install it on the server machine (`npm i -g @github/copilot`), run `copilot` once in
   a terminal there as the same user that runs gotong-server, and type `/login`
   (Copilot can also use the GitHub CLI's sign-in). Gotong removes
   `COPILOT_GITHUB_TOKEN`, `GH_TOKEN` and `GITHUB_TOKEN` from its environment, so it
   uses that sign-in and its commands get no GitHub token.
2. **Settings → Agents → Copilot CLI:** tick **Let agents use
   Copilot CLI** and Save (Gotong checks `copilot --version`; use the full path from
   `which copilot` if needed). **Model** is passed as `--model` (`auto` lets Copilot pick).

Gotong pipes the job to `copilot` in the task's folder with `--output-format json`,
`--available-tools=view,create,edit,grep,glob` (no web, memory, sub-agents or MCP
tools), `--allow-tool=write`, `--deny-tool=url`, `--deny-tool=memory`,
`--deny-tool=shell`, `--disable-builtin-mcps`, `--disallow-temp-dir`,
`--no-ask-user` and `--no-auto-update`. Copilot keeps file access to the working
folder. **Also let it run commands** adds the shell tools with `--allow-tool=shell
--sandbox`: commands then run in Copilot's OS sandbox, which sees only the task's
folder and developer tools (macOS 15 or later; on Linux it needs `bwrap`). That
sandbox allows network by default.

Copilot uses a folder's own settings, hooks and agents only for folders you trusted.
Agents can write those files in a task, so Gotong refuses to run Copilot when
`~/.copilot/config.json` lists the task's folder (or a folder above it) in
`trustedFolders`.

### Antigravity CLI in tasks (optional)

Google's Antigravity CLI (`agy`) replaced Gemini CLI for personal Google plans (free,
Google AI Pro and Ultra) in June 2026. Gotong hands it coding jobs with the
`antigravity` tool.

1. Install it on the server machine (see antigravity.google) and run `agy` once in a
   terminal there as the same user that runs gotong-server; sign in with your Google
   account. Gotong removes `GEMINI_API_KEY`, `GOOGLE_API_KEY` and `AGY_ADC_AUTH` from
   its environment, so it uses that sign-in, not an API key.
2. **Settings → Agents → Antigravity CLI:** tick **Let agents
   use Antigravity CLI** and Save (Gotong checks `agy --version`). **Model** is passed as
   `--model` (a name from `agy models`).

Gotong runs `agy --mode accept-edits --sandbox --output-format json --prompt=<job>` in
the task's folder. Edits in the folder go ahead; commands, files outside the folder
and web pages would need approval, and a headless run refuses those. So Antigravity
only reads and edits files there: the agent runs the checks itself afterwards.

Antigravity keeps most of its safety settings in your own
`~/.gemini/antigravity-cli/settings.json`, so Gotong reads it before each job and
refuses to run when it would loosen these rules: `allowNonWorkspaceAccess` on,
`toolPermission` set to `always-proceed`, an allow rule such as `read_file(*)`,
`command(*)` or `unsandboxed(…)`, or the task's folder (or a folder above it) in
`trustedWorkspaces`. Gotong also refuses when the task's folder has its own
Antigravity hooks, MCP servers or plugins (`.agents/hooks.json`, `mcp_config.json`,
`plugins.json`, `.gemini/settings.json`), because agents can write those files.
Rules and skills (`AGENTS.md`, `.agents/rules`) are only instructions and are fine.

### Grok Build in tasks (optional)

Grok Build (`grok`) is xAI's coding agent; it took over the Cursor CLI in December
2026. Gotong hands it coding jobs with the `grok` tool. Its source is public, so
the rules below were checked against it (but not run against a real account).

1. Install it on the server machine and run `grok login` once in a terminal there,
   as the same user that runs gotong-server (`grok login --device-auth` without a
   browser). Gotong removes `XAI_API_KEY` from its environment, so it uses that
   sign-in, not an API key.
2. **Settings → Agents → Grok Build:** tick **Let agents use
   Grok Build** and Save (Gotong checks `grok --version`). **Model** is passed as
   `--model`. Tick **Also let it run commands** if it should run builds and tests.

Gotong runs it in the task's folder with:

- `--sandbox strict`: the program and its commands can read only the task's folder,
  system paths and `~/.grok`, and write only the task's folder, `~/.grok/sessions`
  and temp folders. Commands get no network **on Linux only**; on macOS Grok Build
  does not block their network.
- `--permission-mode bypassPermissions`, so nothing waits for a click inside that
  sandbox.
- Web, image and video tools removed and MCP tools denied; without "run commands",
  the terminal tool is removed too.
- `GROK_TELEMETRY_ENABLED=false` and `GROK_TELEMETRY_TRACE_UPLOAD=false`. Coding-data
  sharing for training is an account setting: check it with `/privacy` in `grok`.

Gotong refuses to run when Grok Build trusts the task's folder or a folder above it
(`~/.grok/trusted_folders.toml`), when folder trust is turned off in
`~/.grok/config.toml`, or when the task's folder has its own `.grok/config.toml`,
`.grok/hooks`, `.grok/plugins`, `.claude/settings.json`, `.mcp.json` or
`.cursor/hooks.json`, because agents can write those and they make Grok Build run
programs. `AGENTS.md` and skills are only instructions and are fine.

### OpenCode in tasks (optional)

OpenCode (`opencode`) is an open-source coding agent that works with many model
providers. Gotong hands it coding jobs with the `opencode` tool. The rules below were
checked against OpenCode's source (but not run against a real account).

1. Install it on the server machine and run `opencode auth login` once in a terminal
   there, as the same user that runs gotong-server.
2. **Settings → Agents → OpenCode:** tick **Let agents use
   OpenCode** and Save (Gotong checks `opencode --version`). **Model** is
   `provider/model`, as `opencode models` lists it (for example
   `anthropic/claude-sonnet-5-5`).

OpenCode has no sandbox of its own on a local machine, so Gotong runs it **files
only**: `opencode run --standalone --format json --agent build` in the task's
folder, with:

- `OPENCODE_CONFIG_CONTENT`, which loads above your own and the project's config
  files: deny everything, then allow reading, editing and searching. Files outside the
  task's folder, commands, web and MCP tools stay denied (OpenCode's last matching
  rule wins, and the same rules go on the build agent). A headless run rejects
  anything that would ask.
- `--standalone`: a private OpenCode server for the job, so these rules apply even
  when OpenCode's background service is running.
- `OPENCODE_DISABLE_PROJECT_CONFIG=1`: the task's own `opencode.json` and plugins
  are not loaded. Gotong also refuses a task folder that has them.

MCP servers in your own OpenCode config still start, but their tools are denied.

### The older way: MCP servers on one folder

To let agents work on a project folder (like a small software team), add two
MCP servers in Tools, both limited to that folder:

| Name | Command | Arguments |
|---|---|---|
| files | `npx` | `-y`, `@modelcontextprotocol/server-filesystem@2.4.1`, `<folder>` |
| gotools | `~/.gotong/lib/gotong-server` on macOS, `/usr/local/bin/gotong-server` on Linux (full path) | `gotools`, `<folder>` |

`gotools` gives agents `go_build`, `go_test`, `go_vet`, `go_mod_tidy`,
`gofmt`, `git_status`, `git_log` (recent commits; `fetch=true` fetches origin first), `search_code` (find text in the files, with path patterns
and `**` for any folders, like `grep -rn`) and `read_lines` (read lines
from..to of a file, with line numbers, up to 400 at a time): fixed
commands only (no shell), in that folder, 3 minutes at most.
Set file writes to *Ask* for the agents that should not change code.

For reviewers, add a second server `gotools-ro` with the arguments
`gotools`, `-readonly`, `<folder>`: it has no `go_mod_tidy`, and `gofmt` only
lists files, so a reviewer can check the code but never change it. Give
reviewers `gotools-ro` and untick `gotools` for them.

A server you add goes to @assistant only. Give it to another agent in that
agent's editor: Tools → open the server's section → tick the tools (or **Use
all**). New tools that a server adds later ask first; to let a trusted agent
use them right away, set "New tools from this server" in its section.

**On a Mac, don't put the folder in Desktop, Documents or Downloads.** macOS
asks before a background program may open those folders, and that question
waits on the Mac's screen, so the agent's tool call just hangs until it times
out. Use a folder such as `~/gotong-lab/<project>`.

## Troubleshooting

**In the app:** tap **Diagnose** under a failed reply, or the "Something is wrong"
notice, and send the message to @assistant. It runs the same checks and can make
the same repairs (you approve each one on a card).

**On the server: start with `gotong-server doctor`.** It checks the data folder, `settings.json`,
`mcp.json`, the other files, the OpenRouter key (never shown), the database, free
disk space, the backups and whether the server runs, and says what is wrong in
plain words. It works even when the server won't start. On Linux run it as
`sudo gotong-server doctor` (the server's own user).

- `gotong-server doctor -fix` offers each repair it knows and asks y/N first:
  put back the last `settings.json`, `mcp.json` or `agents.json` that worked (a copy is saved
  after every good start in `<data>/last-good/`), move a broken file aside, make
  the data folder private, turn off an MCP server whose program is missing
  (`"disabled": true` in `mcp.json`), move a broken `devices.json` aside (devices pair
  again), and put back the newest database backup that passes the quick check. The
  database repair is offered only when the server is stopped (it keeps the database
  open); the broken database is kept in `doctor-backups/`.
- **Every repair backs up first:** the files it changes are copied to
  `<data>/doctor-backups/<time>/` with a note of what was done.
  `gotong-server doctor -undo` puts back the last repair; run it again to undo the undo.
- **A repair that breaks the start is put back by itself:** if the server fails to
  start right after a repair, it puts the backed-up files back, says so in its
  log and tries again.

- **"Server not reachable" on a device:** is Tailscale on for both? Does
  `bash install.sh status` on the server say it is running?
- **"The server is waiting for its OpenRouter key":** enter the key in the form
  the app shows, or open the setup page and save it there. To use only local
  models, enter the local models address on the same screen (or on the setup page).
- **"That pairing code is wrong or has expired":** make a new one. After 10
  wrong tries all open codes are dropped.
- **An MCP server says `executable file not found in $PATH`:** the server
  looks for programs in the PATH it was installed with. Run `bash install.sh`
  again from a terminal where the program (for example `npx`) works, or use
  the program's full path.
- **An agent's file tool hangs, then "Tool timed out":** on a Mac, the folder
  is probably in Desktop, Documents or Downloads (see above).
- **"… is from a newer Gotong (database version …)":** this server is older than
  the database. Update gotong-server, or restore a backup made by this version.
- **"back up the database before upgrading it":** the copy before an upgrade
  failed, usually a full disk. Nothing was changed: free some space and start again.
- **"Something else is already using port 8787":** another Gotong server (for
  example an old test one) is running. Stop it, or install with `--port`.

## For developers: making a release

On the Mac: `scripts/release.sh v0.7.0` builds `gotong-server` for macOS and
Linux (Intel and ARM), `SHA256SUMS` and `install.sh` into `dist/release-v0.7.0`;
then `gh release create v0.7.0 dist/release-v0.7.0/*`.
