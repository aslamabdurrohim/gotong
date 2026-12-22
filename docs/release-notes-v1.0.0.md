# Release notes for v1.0.0 (DRAFT)

> **This is a draft.** v1.0.0 is not tagged yet. The owner tags it after the weeks of
> real use and checks on a real iPhone. Before the release: update this list with any
> later pull requests, check every line against the app, then paste the part below the
> line into the GitHub release (`scripts/release.sh`). Pull request numbers are here to
> help that check; they can be removed from the final text.

---

What's new since v0.11.0:

This is the first stable version. From now on, Gotong keeps working with its own older
data, files and apps: see `docs/compatibility.md`.

**Chat**

- **Files in messages:** send pictures, PDFs and text files with the paperclip, paste or
  drag. Agents read them, and can open a file from an older message again (#75, #93).
- **Edit and delete** your own messages (#77).
- **Reactions and pins:** react to an agent's reply (the agent sees it as feedback) and
  pin up to 50 messages per channel; agents know what is pinned (#92, #98, #105).
- **Unread counts** in the side menu; reading on one device clears them on the others (#115).
- **Archive and delete channels**, with archived channels in Settings (#82, #84).
- **Export a channel or DM to Markdown** (#108).
- **Notices** that close by themselves, a Copy button on code boxes, a model picker, light
  mode (System, Light or Dark), a new logo and many design fixes (#76, #83, #85, #102, #103, #118).

**Agents**

- **Agents can make skills and scheduled tasks** for you, after you approve them (#86).
- **One-time scheduled tasks** (`once YYYY-MM-DD HH:MM`). The app now says "Scheduled"
  instead of "Routines"; files and the API still say `routine` (#91).
- **Agent activity:** what each agent did today, in 7 days, and its last 50 runs (#92).
- **More reliable agent teams** and the ready-made **Coding team** (#80, #117).
- **Lower cost:** tools load only when an agent needs them, and the prompt cache is used
  where the model supports it (#114).

**Coding tasks**

- **Coding tasks:** an agent works in its own copy of your project (a git worktree), you
  see the changes as a diff, then Keep, Merge or Push (#97, #110, #111).
- **Claude Code hand-off:** an agent can give a job to Claude Code (`claude -p`) in the
  task's folder. It is off until you turn it on in Settings → Projects → Claude Code (#100, #101, #106).

**Files**

- **Files page:** every file sent in your channels and DMs, with search (#116).
- **Agent files tab:** the files your agents wrote in their work folders and coding
  tasks. Open text and pictures, open a PDF in a new tab, or save a file. Read only.

**Models**

- **Several local model servers** (#87). Local models that can see pictures get them (#94).
- **A server with only local models** uses a local model for summaries too, and no longer
  needs an OpenRouter key (#99).
- **Set keys from the apps:** the OpenRouter and Tavily keys can be set from Settings on
  any paired device (#104).

**Telegram**

- **One Telegram bot per agent:** chat with an agent from Telegram, reply in threads, send
  photos, and answer approvals with buttons (#119).

**Server and apps**

- **Gotong as an MCP server** (`/v1/mcp`), so other apps like Claude Code can read and send
  messages and ask an agent (#95). `gotong-cli` pairs like any other device (#96).
- **Safer updates:** the server copies the database before it changes it, and checks for
  a new version once a day (#79).
- **Back up now** and **Download a backup** in Settings, with database and backup sizes
  (#82, #90, #113).
- Desktop app: header buttons and the normal Save window for files (#109, #112).
- **Settings → Devices:** see your paired devices, remove one, and pair a new device from
  any paired one. A server on another computer needs its setup page only for the first
  device (#130).
- The Linux installer shares the server in your tailnet by itself (#129).
- **`gotong-server doctor`** finds what is wrong with a server (config files, key,
  database, disk, backups) and offers repairs. It asks first, backs up first, can
  undo, and puts a repair back by itself if the server then fails to start (#132).
- **Diagnose:** @assistant can run the same checks (`diagnose`) and make a repair
  after you approve a card (`fix_issue`). A failed reply has a Diagnose button (in
  Telegram too), and the app shows a notice when the server finds a problem (#133).
- **Install skills from GitHub:** ask @assistant to install skills from a repo like
  github.com/obra/superpowers. A card lists what comes; the skills' reference files come
  along and agents read them with `use_skill` (#134).
- **MCP tokens out of `mcp.json`:** tokens in MCP servers' headers and environment
  values move from `mcp.json` to the server's secrets file (`secrets.json`) at the
  next start. They are no longer in backups or exports, and the app shows `••••••••`.
  After restoring on a new machine, type them again in Tools (#135).
- A new server starts with `@assistant` only (no `@writer`); add more agents yourself or
  ask `@assistant` to build them. Existing servers keep their agents (#131).
- **Everyday teams:** four new ready-made teams in Import team: Personal assistant (to-dos and a
  daily brief), Researcher (web answers with sources), Writer (emails and messages) and Money
  tracker (a spending log with a weekly summary). Their scheduled tasks come paused (#146).
- **Team files are JSON:** Export team saves a `.json` file with a list of agents, skills,
  channels and scheduled tasks. Gotong checks the file when it makes it and when it reads it;
  a mistake is refused with where it is, like `agents[0].model`. Older Markdown team files
  still import (#154).
- **"Thinking…"** shows while an agent works and has not written anything yet, also
  after each tool, so you can see it is still busy (#155).
- **PDFs are read by the agent's model** when it can read PDFs itself (Claude, Gemini,
  GPT-4o …), so scanned PDFs and resumes made of pictures work. For other models,
  Settings → PDF reader picks the free text reader (default), OCR, or a model that reads
  PDFs and writes out the text (#156).
- **Enter key:** Settings → Appearance picks what Enter does on this device: send the
  message, or start a new line (then Ctrl+Enter or ⌘+Enter sends) (#157).
- **Restarts and updates wait for the agents:** a stopping server first finishes the agent
  replies in progress (at most 60 minutes), starts no new ones, and the app says so.
  A second Ctrl+C stops at once (#158).
- **See the agent think:** while an agent works, its model's thinking streams under
  "Thinking…", and "Writing <tool> · 3.2 KB" shows while it writes a big tool call. A new
  per-agent **Thinking** setting (Off/Low/Medium/High) makes models that can think (Claude,
  Gemini 2.5, GPT-5 …) think first; it costs output tokens (#159).
- **Messages to a working agent show in order:** once the agent reads your message, it
  moves into the agent's reply at that point of the work (#160).
- **About me:** Settings → About me is one text about you that every agent reads (turn it
  off per agent). An agent can suggest a change; a card shows the old and new text (#145).
- **Connect first, key later:** a new install ends with the server's address and a
  pairing code. Connect the app, and it asks for the OpenRouter key, or a local models
  address for a server with only local models. The setup page lists "Connect a device"
  first (#142).
- **Pairing links:** every pairing code also comes as a link
  (`<address>/#pair=ABCD-EFGH`). Open it on the new device and tap Connect; the
  desktop app takes a pasted link. The code never reaches a server log, leaves the
  address bar at once, and a device that is already connected ignores it.
- **Pairing QR code:** Settings → Devices → Pair a new device shows a QR code of the
  link. Scan it with the phone's camera. The app draws it; the server only sends its
  Tailscale address, so the desktop app on the server computer shows a link that works on
  a phone.
- **Connect an app:** Tools → + Connect an app connects Notion, Todoist, Calendly,
  Airtable, Canva, Miro, Linear, Jira and Confluence, ClickUp or monday.com with one tap:
  you sign in on the app's own page, and Gotong keeps and renews the sign-in on the server.
  Any other MCP server with OAuth sign-in works too ("Sign in with OAuth").
- **Pick tools per agent:** the agent editor shows tools in closed sections (Built-in and
  each MCP server) with a count; tick only the tools an agent needs. New agents start
  without MCP servers, and a newly added server goes to @assistant only.
- **Cleaner code:** leftovers of removed features are gone (the iOS and Android build
  files, Docker files for the server, `gotong-server import`), and big code files are
  split into smaller ones that are easier to read (#137, #138, #139).

**Security**

- A security review of the whole app, and fixes for what it found (#81, #120).
- The code is checked by CodeQL on GitHub (#121).

**Before you update, please read**

- **Your database is upgraded.** The server makes a copy first, in `backups/before-upgrade-*.db`
  in the data folder, and keeps the newest 3. An older server can't open the upgraded
  database: to go back, use that copy.
- **More tools ask you first.** By default, `run_go`, `claude_code`, `write_file`,
  `edit_file`, `delete_file` and `remember` now wait for your Allow. You can change this
  per agent in the agent editor. The Coding team's coder still edits files in its coding
  task without asking (#120).
- **The setup page login changed:** `gotong-server setup` now gives a link that works once,
  for 2 minutes. Run it again for a new link (#120).
- **Network MCP servers** must use `https`, unless they run on the same computer. MCP
  servers you saved before are not checked again (#120).
- **Telegram:** when an approval's details are long, the Telegram card only offers Deny.
  Open Gotong to see the details and allow it there (#120).
- **The older local webhook is gone** (port 47821, a `gtk_` token, only on when
  `webhookEnabled` was set in `settings.json`). Scripts use `POST /v1/message` on the
  server with a device token instead (Settings → Webhook shows the address) (#141).
- **`gotong-server import` is gone.** It moved chats from the old desktop app that kept
  its own data. If you still need that, run it with v0.11 before you update (#137).
- **On the iPhone,** remove and add the Home Screen app again if the old icon stays.

Install or update (macOS or Linux):

```
curl -fsSL https://github.com/aslamabdurrohim/gotong/releases/download/v1.0.0/install.sh | bash
```

Then open the setup page it shows, add your OpenRouter key (or a local models address) and pair your devices. See `docs/server-setup.md`.

Files: `gotong-server` for macOS and Linux (Intel and ARM), `install.sh`, `SHA256SUMS`.
