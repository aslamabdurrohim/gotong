# Gotong features

Everything Gotong does, in more detail than the [README](../README.md).

## Chat

- **Like Slack:** channels, one DM per agent, threads. `@mention` picks who
  answers; several mentions answer one after another. Replies stream live, with a
  Stop button, token count and cost. While an agent works and has written nothing yet
  (also after a tool), it shows "Thinking…", with the model's thinking streaming under it when
  the model sends it, and "Writing <tool> · 3.2 KB" while the model writes a big tool call (a
  whole file, say). The thinking is not kept.
- **Thinking (per agent):** the agent editor's Thinking setting (Off, Low, Medium, High) asks
  a model that can think (the model list says "thinks": Claude, Gemini 2.5, GPT-5 …) to think
  before each answer. Better plans and code, but slower, and the thinking is paid as output
  tokens.
- **Hand-offs (pipelines):** the agent editor's **When done, hand off to** picks the agent
  that continues. In a channel, when the agent finishes a reply that mentions no agent and
  doesn't ask you, the next agent goes on in the same thread, after a note ("@writer hands
  off to @reviewer."). Chains like writer → reviewer → assistant run by themselves; the
  hop and cost limits (Settings → Usage) still apply, so a loop stops. Not in direct
  messages. Team files (version 4) keep it.
- **Formatted replies:** agents' Markdown shows as links, headings, numbered and bullet
  lists, tables, quotes, bold, italics and code. Long bare links are shortened; on the
  desktop app links open in your browser. Every message shows its time (`14:05`,
  `Yesterday 14:05`, `10 Dec, 14:05`; the full date on hover). Code blocks have a **Copy** button.
- **Edit and delete your own messages** (pencil and bin next to them). Agents that
  already answered are not asked again; from then on they read the new text. A deleted
  message that started a thread stays as "This message was deleted", so the thread
  keeps its start. Agents' replies can't be edited.
- **Files in messages:** the paperclip, paste or drag sends images (PNG, JPEG, GIF, WebP),
  PDFs and text files, up to 10 MB each and 10 per message. Images show in the chat (tap
  for a big view); other files are chips you can save. Agents get them: images go to
  models that can see images (others are told they can't; for local models Gotong asks
  Ollama, and the model picker says "sees images", for example `gemma3`), PDFs go as they are to models
  that read PDFs themselves (Claude, Gemini, GPT-4o …: they also see pictures and layout;
  paid as input tokens), for other OpenRouter models, Settings → PDF reader
  chooses: the free text reader (default; it finds no text in a PDF made of pictures), OCR
  ($2 per 1,000 pages), or a model that reads PDFs, which writes out the text once, local models can't read PDFs, text files go in as text (30,000 characters).
  Only the files of the newest 3 messages with files are sent again; older ones show by
  name and id, and the agent opens one again with `read_file` (only files sent in the
  same channel). Files are kept in the database, so backups have them.
- **Talk to a working agent:** a message you send while an agent is working in the same
  channel or thread (without @mentioning another agent) goes to that agent, which reads it
  before its next step and can change course. Once it reads it, your message moves into the
  agent's reply at that point of the work (after the tool it was running), so the chat shows
  the work in order; it stays there after a reload.
- **Channel members:** as in Slack, agents are members of channels, and only members
  answer there. Add them with **+ Add member** when you make a channel; the default agent is
  always one. The **⋯** button → **Members** lists them, with Remove and **+ Add member**. Every agent is in `#main`, and a DM is
  with its one agent. Mentioning an agent that is not in the channel posts your message, but
  that agent doesn't answer: a card says it is not in the channel, with **Add to channel** (it
  joins and answers your message) and **Don't add**. When an agent passes work to one that is
  not in the channel, the same card asks you. The @ list marks agents that are not in the
  channel. An agent only hears about the other members of the channel. Channels from before
  this start with their default agent, every agent that has replied there, and the agents of
  their scheduled tasks. A scheduled task's agent joins the task's channel when you save the
  task, and linking a Telegram group joins the bot's agent to the channel. In a linked Telegram
  group, a mention of an agent that is not in the channel gets the notice as text (add it in
  the app). Team files keep each channel's members; an older team file makes all of its agents
  members of its channels. In `gotong-cli`, `/add` and `/skip` answer the notice.
- **Agents working together:** in a channel, an agent that mentions another hands over the
  work, with limits (3 hand-offs, $0.25 per chain; Settings → Usage). A DM stays
  one-to-one: an @mention there is a link to that agent's DM, not a call. A line joins the
  icons of an agent and the one that takes over right after it, in that agent's color, so you
  can follow the work. Mentions have their agent's color too.
- **Long chats stay cheap:** agents get the newest messages in full (about 6k tokens) and a
  short summary of everything before, written by the helper model (Settings → Web) and
  updated in the background after replies. The summaries' cost shows in the usage view
  as `gotong`.
- **Long tool results:** a tool result longer than 40,000 characters (a big web page, a
  long MCP answer) is saved to a file on the server. The agent sees the first 2,000
  characters and reads the rest in parts with `read_saved_result` when it needs it.
  Saved results are removed after 7 days (at most 10 MB each and 200 MB in all, oldest
  first) and are not in backups.
- **Fits the model:** before each model call, Gotong checks the model's context window
  (the provider's own number, else models.dev; for local models, the size the model is
  loaded with) and, when the chat is too long, leaves out older tool results and then the
  oldest messages, with a note. If the provider still says "too long", it shrinks once
  more and tries again; after that the reply says to start a new thread or pick a model
  with a bigger context window. When no size is known, only that retry is used.
- **@you:** agents mention @you when they need a decision, information or an action from
  you. The question is in a yellow card with an **Answer** button (it opens the thread), and is
  listed under "Needs you". After you answer, it looks like any other reply.
- **Message buttons:** pin, save, remind me, translate, listen, retry, and edit and delete for
  your own messages. On a computer they show when you point at a message; on a phone they are
  in the "…" menu of the message, with **Add a reaction** and **Reply in thread**.
- **Reactions and pins:** the smiley on any message (on a phone in the "…" menu) adds a reaction (👍 👎 ❤️ 😂 🎉 👀 ✅ 🙏;
  tap it again to remove it). An agent sees your reactions on its own replies as feedback.
  The pin marks a message as important: the **Pinned** button in the channel header lists
  them (Show, Unpin), and agents in that channel get the newest 10 pinned messages with
  their instructions.
- **Archive or delete a channel:** the **⋯** button in a channel's header. Archived
  channels leave the menu and become read-only (no new messages, edits or scheduled tasks);
  their messages stay and search still finds them. Settings → Archived channels lists
  them, with Open, Unarchive and Delete. Delete removes the channel with its messages,
  threads and files for good, after you confirm (backups made before keep them).
  `#main` and DMs can't be archived or deleted; a channel that a scheduled task posts in, or
  where an agent is still working, can't either.
- **Export to Markdown:** the **⋯** button in any channel or DM (archived ones too) →
  **Export to Markdown** saves `<channel>-<YYYY-MM-DD>.md` on your device: every message,
  oldest first, with thread replies quoted under their first message, file names and
  sizes (not the files), reactions, and (pinned), (edited) and deleted marks. Times are in
  the server's time zone. A channel with more than 8 MB of text can't be exported at once yet.
- **Notices** above the messages (errors, "#x was deleted", a new release) have a close
  button and go away when you open another channel; plain notices hide by themselves.
- **Search** across all chats, and a **usage view** (cost today, last 7 and 30 days, per
  agent and model). An optional **monthly limit** stops all agent replies once the month's
  cost reaches it.
- **Usage bars** (Settings → Models, under OpenRouter): this month in Gotong against the
  monthly limit ("23% used", "Resets in 12 days"), the OpenRouter account's credits, and the
  key's own limit when it has one. The bar turns yellow at 80% and red at 100%.
- **Cost of each reply:** a working agent shows what its reply has cost so far, and every
  finished reply shows its cost (tap it for the steps and the model; a local model shows
  "$0 · local").
- **Paused by:** when a limit stops the work, a card says which one (step, cost or time
  limit of one reply, the same tool call again and again, the cost limit of one message,
  the hand-off limit, the monthly limit, a goal's budget or rounds) with its numbers, and
  offers the next step: **Continue** (or ask the next agent to go on) and **Change limits**.

## The side menu

**Needs you** comes first (only when an agent waits for you), then Channels, then **Agents**
(tap one to chat with it; an agent that is working says so; the button on the heading opens
the agent editor), then Saved and Reminders when you have any. At the bottom is one
row: **Scheduled**, **Skills**, **Tools**, **Files** and **Usage**. Each opens its own window, where you
see, add and change things. The magnifier at the top searches all your messages. On a phone
the menu slides out from ☰.

**Settings** is split into groups. On a computer the groups are listed on the left; on a phone
Settings opens on the list (tap a group, ‹ to go back). Where each section is:

| Group | Sections |
|---|---|
| General | Appearance, About me, Quick prompts, Notifications |
| Models | OpenRouter key, Claude Code, Codex and the other coding agents, Local models |
| Usage | Agent teams (hand-offs, cost per message, monthly limit) |
| Agents | Projects, Web search, PDF reader, Voice notes, Spoken replies, Pictures, Weekly review |
| Server | Setup check, Server, Account, Devices, Webhook, Backups, Archived channels, Version |

So "Settings → Web search" is in Agents.

**Language:** Settings → General → Appearance: Same as this device, English or Bahasa Indonesia. It is saved
on each device, so your phone and computer can differ. It changes the app's own words (buttons, labels,
hints); messages, agent replies and errors from the server stay as they were written. Links in the app (like the Setup check's Open) go to the right group.

**Files** (at the bottom of the side menu): every file sent in your channels and DMs, newest
first, by you or by agents. Search by file name, pick one channel, open a picture, save any
file, or tap **Show** to open the message it came with. Files of deleted messages are gone.

**Agent files** (the second tab on the Files page): files your agents wrote in their work
folders: MCP folders from `mcp.json`, your projects, and open coding tasks. They are grouped
by folder, newest first, with a name search. Open text and pictures in the app, open a PDF
in a new browser tab, or save any file (up to 10 MB). You can't change files here. Hidden
files (names that start with a dot), `node_modules` and links are not shown.

**Appearance:** Settings → Appearance: System (follows the computer's or phone's light or
dark mode), Light or Dark. Also what the Enter key does when you write: **Sends** (default;
Shift+Enter is a new line) or **New line** (tap Send, or Ctrl+Enter / ⌘+Enter). Both choices are
saved on each device.

**Unread counts:** a channel or DM shows how many agent messages (thread replies too) came
since you last opened it. The server keeps the read state, so reading a channel on the
phone clears the number on the desktop too. After an upgrade every channel starts as read.

## Agents

- **Editor:** instructions, model (searchable picker with prices), temperature, limits
  for one reply (steps, cost, time, repeated tool calls; a new agent starts with a $0.50
  cost limit), backup models, and per-tool rules: *run without asking*, *ask me first*
  (approval card), or *never*.
- **Agents that build agents:** not sure how to write instructions or which model to pick?
  Ask @assistant (or press **Help me write this** in the agent editor). It asks a few
  questions, looks up live models with prices, and proposes the agent on a card: **Create**,
  **Open in editor** or **Deny**. Only agents with **Can build agents** (on for @assistant
  by default) can do this. You approve every change, new agents' MCP tools always ask
  first, a call with a wrong model or tool name goes back to the agent with suggestions
  before you see a card, and an agent can't change itself or give that right to others.
  An agent that @assistant just created or changed is not started by @assistant's own
  reply; you start it with a task.
- **Skills and scheduled tasks from an agent:** the same agents can also write skills
  (`create_skill`, `update_skill`) and scheduled tasks (`create_routine`, `update_routine`), and
  look them up (`list_skills`, `list_routines`). Every create or change shows you a card
  first (old → new for changes); there is no "Always allow". A wrong schedule, agent or
  channel goes back to the agent, and a skill with risky text (hidden commands, "ignore
  previous instructions", secret files) is refused before you see it.
- **Activity:** Agents → an agent → **Activity** (or tap an agent in the usage view) shows
  its last 7 days: replies, cost, failed runs with the reason, replies that stopped at a
  limit, and each run's model, steps, time and tokens, with **Open** to jump to the reply.
- **About me:** Settings → About me holds one text about you (name, work, family, what you
  like, your language; at most 4,000 characters). Every agent reads it, so you don't tell each
  one the same things; turn it off for one agent with **Reads About me** in the agent editor.
  An agent can suggest a change with `update_about_me`: a card shows the old and the new text,
  and it asks every time.
- **Memory:** agents save short notes with `remember` and remove them with `forget_note`.
  Every change is kept in the agent's History, newest first, with Undo.
- **Knowledge files:** give an agent text, Markdown, CSV or JSON files; it searches them.
- **Team files:** Agents → Export team writes your agents, skills, channels and scheduled tasks as
  one JSON file (no chats, notes, keys or devices). The file is checked when it is made and
  when it is read: a mistake (a typo in a field name, text where a number goes, a bad schedule)
  is refused with where it is, like `agents[0].model`. Older Markdown team files still import. Import team shows what it will add
  or update first; imported scheduled tasks are paused, MCP tools ask before running, and skills
  with warnings go to no agent.

- **Share a team by link:** Agents → Export team → **Copy link** packs the team file into a
  link (the team is in the part after `#`, which browsers never send to a server). Whoever
  opens it in their Gotong, or pastes it into Import team, sees what will be added before
  pressing Import. Teams too big for a link (about 60 KB) are sent as a file instead.
- **Everyday ready-made teams** (Agents → Import team → "Ready-made team…"; the description
  shows under the list). Each brings one agent on a cheap model (`openai/gpt-4o-mini`, with a
  fallback) and its own channel; scheduled tasks come paused:
  - **Personal assistant** (`@pa`, `#today`): your to-do list in its notes, a daily brief at 07:00.
  - **Researcher** (`@researcher`, `#research`): searches the web and answers with sources (needs
    a web search key).
  - **Writer** (`@drafter`, `#drafts`): emails and messages in your language and style, one draft
    and a shorter one.
  - **Money tracker** (`@money`, `#money`): "coffee 25k" goes into a log (one note per day, one per
    past week); a summary on Sunday at 20:00.
- **Ready-made teams:** Agents → Import team → "Ready-made team…" → **Coding team**: `@planner`
  (spec and plan, reads the code, never changes files), `@coder` (builds the plan in the
  coding task, runs checks), `@code-reviewer` (checks the diff against the plan), four skills
  (`write-spec`, `make-plan`, `build-from-plan`, `review-checklist`) and a `#coding` channel.
  Link `#coding` to a project, write what you want, then reply `@coder build the plan` and
  `@coder`'s summary tells you to reply `@code-reviewer review`. The agents never start each
  other, so you control the cost; each has its own limits. Check shows what will be added.

## Models

- Any [OpenRouter](https://openrouter.ai) model that supports tools.
- **Providers** (Settings → Models → Providers): the places your agents get models
  from, each with your own name and API key. **+ Add provider** lists the providers
  Gotong supports: OpenRouter, Anthropic (Claude), OpenAI, Google Gemini, xAI (Grok),
  DeepSeek, Mistral, Kimi (Moonshot AI), Qwen (Alibaba Cloud), and **Other**: any
  server with an OpenAI-compatible API, where you also give its address.
  Pick one, give it a name
  (for example "OpenRouter Work") and paste its key; Gotong checks the key with the
  provider and keeps it on the server, never showing it again. **You can add the same
  provider more than once** ("OpenRouter Work" and "OpenRouter Private"), and the
  spending of each is counted apart: each row shows its models, what it spent this
  month and which agents use it. Rename, Monthly limit, Replace key and Remove are on
  each row. A provider's **own monthly limit** stops the agents on it once it has
  spent that much this month (a "Paused by" card says so); the team's monthly limit
  in Settings → Usage still counts for everything.
  Removing one asks first and names the agents that use it.
- **Picking a model:** in the agent editor (and every other model field) you pick the
  provider first, then its model, so the list stays short. Typing searches every
  provider. A model ID names its provider when it is not the first of its kind:
  `openrouter@<name>/openai/gpt-5.6`, `anthropic@<name>/claude-opus-5-6`. The first
  OpenRouter and Anthropic keep the older IDs (`openai/gpt-5.6`, `claude/…`), so a
  server set up before providers existed keeps working without changes. If you
  remove the first one, those IDs use the next one of the same provider.
- **Prices for OpenAI, Gemini, xAI, DeepSeek, Mistral, Kimi and Qwen** come from [models.dev](https://models.dev), an
  open database of models (OpenCode uses it too): these providers list their models
  but not their prices. The server asks models.dev at most once a day and keeps the
  last copy (`models-dev.json` in its data folder). Which models exist comes from the
  provider itself; models models.dev knows can't chat or use tools (pictures, speech,
  embeddings) are left out. **A model without a known price is hidden** in the model
  list, because its cost can't be counted; the **No price** chip shows them (their
  replies then show no cost). A provider whose models all lack a price (often Other)
  shows them all. PDFs go to OpenAI models that read them; the other providers'
  models get a note instead.
- **Claude models with your own Anthropic API key:** add Anthropic (Claude) as a
  provider with a key from the Claude Console (`sk-ant-…`). Gotong talks to Anthropic
  directly: streaming, tools, pictures, PDFs, thinking (the agent's Thinking setting)
  and prompt caching. The cost is counted from the token counts with Gotong's own
  price list, in the cost limits and the monthly limit. Only models with a known price
  are listed. If a model fails before it writes anything, the agent's backup models
  are tried (for every provider). A Claude subscription (Pro, Max) can't be used:
  Anthropic allows it only in its own apps and Claude Code (the agents can still hand
  coding jobs to Claude Code, Settings → Agents).
- **Local models** from an OpenAI-compatible server such as Ollama or LM Studio
  (Settings → Local models; listed as `local/<model>`, no API cost). Add more servers,
  for example another computer on your network, with a short name: their models are
  `local@<name>/<model>` (up to 8 servers). With Ollama,
  Settings shows each running model's context and warns when it is under 16,000
  tokens (Ollama's default on most Macs is 4,096, and it drops the start of a longer
  conversation without telling): start Ollama with `OLLAMA_CONTEXT_LENGTH=16384`.
  Tested with Ollama and `qwen3:4b` on a MacBook Air (M5, 24 GB): answers and tool
  calls work. A reply with no text gets one more try, then a visible notice.
- **No OpenRouter key needed** when you only use local models: set the local
  models address in the app when a new server asks for its key, on the server's
  setup page, or with `gotong-server set-local-models <url>`, and the agents start. Give them `local/…` models. Without a key, chat
  summaries and long-page reading use the agent's own local model when the helper
  model (Settings → Web) is a cloud model.

## Tools

- Built-in: `current_time`, `remember` / `forget_note`, `update_about_me` (always asks),
  `search_knowledge`, `use_skill`,
  `read_file` (open a file sent earlier in the channel; at most 5 per reply),
  `read_page`, and `web_search` (with a key).
- **Message mode:** the mode menu in the message box (main box and thread; it takes one
  button's room, so the text box stays wide on phones) picks **Normal message**, **Deep
  research** or **Goal**. The mode goes back to normal after each send; the × in the note
  above the text box turns it off too.
- **Deep research:** the Deep research mode makes your next message a research question. The agent that answers (the one you `@mention`
  first, the DM's agent, or the channel's default agent) plans sub-questions, searches the
  web up to 15 times, reads up to 12 pages (instead of 5 and 5), and writes a long report:
  a short answer, sections, what is uncertain, and a numbered Sources list it cites as [1],
  [2]. It may take at least 30 steps; its own cost and time limits still apply. You see each
  search and page while it works, with **Deep research** next to the agent's name, and can
  stop it. Needs a web search key (Settings → Web search) and an agent that can use tools
  and `web_search`. Text only (no files).
- **Goal mode:** the Goal mode makes your next message a goal that the agent works on in
  rounds (the agent that answers is picked as for any message). Before you send, set
  **Rounds** (2 to 20, default 5) and **Max $** (the budget, $0.05 to $20, default $1).
  After each reply, the helper model (Settings → Web search's reading model) checks it
  against the goal: **done** (it stops and says so), **blocked** (it stops and says what
  the agent needs from you) or **continue** (a note "Goal: round 2 of 5. Next: …" and the
  agent goes again, told the round and what is left). It also stops when the agent asks
  `@you` something, when you stop the reply, when a message you send while it works
  comes too late for that reply (it answers you first), when a reply fails, or when the rounds or the budget run out (the checks' cost counts too; the
  monthly limit still applies; the per-message cost limit doesn't, the goal's budget
  replaces it). The working reply shows **Goal · round 1 of 5** next to the agent's name.
  While a goal runs, only its agent works: `@mentions` in its replies start no one. A goal
  lives in the server's memory: if the server restarts, send it again. Text only (no files).
- **Mentions in the message box:** while you type, an `@agent` (and `@you`) is shown in the
  mention colour, like in sent messages. Other `@words` stay plain.
- **Voice notes:** the mic button next to Send (main box and thread) records you, up to
  5 minutes. The server turns it into text with an OpenRouter speech-to-text model, and the
  text goes into the message box so you can fix it before you send. Settings → Voice notes
  picks the model (OpenRouter's list; default `openai/whisper-large-v3`) and the language
  (Any, English, Bahasa Indonesia). Needs an OpenRouter key on the server, and a secure page
  (the app over https, or on the server's own computer). The recording itself is not kept.
- **Weekly review:** Settings → Weekly review. Every Monday at 09:00 (or when Gotong next
  runs that week), the reading model from Web search looks at each agent that worked in the
  last 7 days: failed replies, limits hit, tools that failed, cost, the start of its replies
  (not what was said in DMs). It posts up to 3 suggestions per agent in #main, from "Weekly
  review". It only suggests; edit the agent or ask @assistant to make a change. **Review the
  last 7 days now** runs it any time. Off by default; its cost is in Usage.
- **Pictures:** Settings → Pictures picks an OpenRouter image model (off by default). Then
  agents have a **make_picture** tool: they describe the picture (and its shape, like 16:9),
  and the picture is sent with their reply, like a file you attach. To change a picture or
  keep its style, the agent gives the id of a picture sent in the channel. At most 4 per
  reply; each one's cost is in Usage with the agent's reply.
- **Spoken replies:** Settings → Spoken replies picks an OpenRouter speech model (text to
  speech; off by default) and one of its voices. Agents' replies then have a **Listen**
  button: the server reads the reply aloud (without code blocks and Markdown marks, at most
  4,000 characters) and the app plays it; the last 10 are kept in memory, so listening
  again is free. **Also send each reply in Telegram as a voice message** adds a voice
  message under each reply in an agent's Telegram chat. The speech cost is paid to
  OpenRouter and is not in Gotong's Usage.
- **Saved items:** the bookmark button on a message (**Save for later**) puts it in **Saved**
  in the side menu, newest first, with who wrote it and where. Tap one to go to the message
  (or its thread). Press the button again to take it off. Only you see the list; agents
  don't. Deleting a message takes it off too.
- **Remind me about this:** the clock button on a message: in 1 hour, in 3 hours, tomorrow at
  9:00, or a time you pick. At that time a **Reminder** appears in Needs you (and as a push
  notification); tapping it opens the message.
- **Send later:** write a message, press the clock button next to Send and pick when. Gotong
  sends it then, as if you sent it at that time (an agent it mentions answers then). Text
  only for now (no files).
- Both wait under **Reminders and later** in the side menu, soonest first; × cancels one. A
  time that passes while Gotong is closed fires once when it is back.
- **Quick prompts:** Settings → Quick prompts keeps your own prompts, each with a short name.
  Type `/` at the start of the message box to list them (keep typing to narrow), pick one,
  and its text goes into the box to change or send.
- **Ask about Gotong:** agents have a `gotong_help` tool that searches these docs (built into
  the server). Ask `@assistant` "how do I …?" about Gotong and it answers from them.
- **Spending alerts:** with a monthly limit set (Settings → Usage), Gotong tells you
  once each when the month's cost reaches 50%, 80% and 100% of it: a notice in the app and
  a push notification (with "When an agent needs me" on). It starts again each month.
- **Translate:** the translate button on a message shows it in English or Bahasa Indonesia
  under the message, only for you (the reading model from Web search; its cost is in Usage).
  **Hide** removes it. The message itself doesn't change.
- **What did I miss?** When agents' replies wait unread, the side menu shows **What did I
  miss?** with the number. It opens a short summary of the unread replies in all channels
  and DMs (written by the reading model from Web search; things that need you come first),
  with a button per channel to open it, and **Mark all as read**. Nothing is marked read
  until you open a channel or press that button. Its cost is in Usage.
- **Watchers:** Scheduled → a task → **When something new appears**: pick a tool of a
  connected app (an MCP server, like `github__list_issues`), its arguments (JSON), and
  whether new items or any change wakes the agent; words to include or leave out are
  optional. At each run (its schedule says how often) the server calls the tool without a
  model, so a check costs nothing; the agent wakes only when there is something new, and
  gets just the new items (at most 20, as outside data). The first check only remembers
  what is there. **Check now** shows what the tool finds and how many would wake the agent.
  A JSON answer is read as a list (by `id`, `number`, `url` …); other answers line by line.
  **Ask a cheap model first** (optional smart filter): a yes/no question, like "Is any of
  these a real bug report?", that the helper model (Settings → Web search's reading model)
  answers about the new items; no keeps the agent asleep. It runs only when there are new
  items, its cost shows in Usage, and when it can't answer the agent is woken anyway.
  **Check** can also be **an RSS or Atom feed** (new posts, GitHub releases: a public
  address only) or **a command on the server** (a program with fixed arguments, no shell,
  run in the data folder without Gotong's keys; its output lines or JSON list are watched;
  only you can set one up, agents can't), or **new mail in a mailbox** (IMAP over TLS:
  only the sender, subject and date of the last 14 days' mail, read-only, nothing marked as
  read; the password is kept in the server's secrets store and never shown again; for
  Gmail use an app password).
  **Then → just tell me**: no agent and no cost (a prompt is optional); the new items are
  posted in the channel by the watcher and sent as a notification.
  Three failed checks in a row pause the watcher with a notice. Agents can make one with
  `create_routine` / `update_routine` (`watch`), after an approval card. Watchers are not in
  team files.
- **Morning digest:** Scheduled → **+ Morning digest (ready-made)** fills in a task for
  @assistant (daily 07:30 in #main; change anything before saving). It uses the
  `recent_activity` tool: the replies agents finished, failed or stopped (and why),
  questions waiting for you, open coding tasks, and the cost of the last 24 hours (up to
  7 days). Other agents' DMs show only that something happened there.
- **Channel tools for agents:** `list_channels`, `read_channel` (newest messages of a
  channel or thread), `search_messages` (all channels) and `post_to_channel` (asks first;
  it posts as the agent and starts no agent, even with an @mention). Other agents' DMs stay
  private: an agent sees only its own DM with you.
- **Try again with another model:** the ↻ button on an agent's reply opens a model
  picker; the agent answers once more with that model, below a short note. The new answer
  sees the conversation as it was before the old reply, and the agent keeps its own model.
- **Pictures from tools:** when an MCP tool returns a picture (a browser screenshot), it
  shows under the tool's card (tap to open it). If the agent's model can see pictures, the
  model gets it too, after the tool results; older pictures are left out of later steps to
  save money. PNG, JPEG, WebP and GIF, at most 3 per call and 4 MB each.
- **MCP servers:** add, edit, turn off, restart and remove them in the **Tools** screen
  (saved to `mcp.json`, applied without a restart). Tool names shown to the model are
  `<server>__<tool>`; the app shows them as readable names grouped by server.
  Tokens in headers or environment values (Authorization, `GITHUB_TOKEN`, …) are kept in
  the server's `secrets.json`, not in `mcp.json`; the form shows
  `••••••••` and keeps the saved token unless you type a new one.
- **Connect an app (one tap):** Tools → **+ Connect an app** lists apps with an official
  MCP server and OAuth sign-in: Notion, Todoist, Calendly, Airtable, Canva, Miro, Linear,
  Jira and Confluence, ClickUp and monday.com. Tap one and sign in on the app's own page
  (a tab opens; in the desktop app, your browser; in the iPhone Home Screen app, Gotong's own
  window, and the last page's **Back to Gotong** button returns to Tools). Gotong registers itself with the app,
  keeps the sign-in token on the server (`secrets.json`), renews it by itself, and shows
  **Sign in again** when the app no longer accepts it. **Sign out** forgets it. Any other
  remote server with OAuth works too: + Add MCP server, its URL, and "Sign in with OAuth".
  Gmail and Google Calendar need your own Google Cloud client first, so they aren't in the
  list yet.
- **Web browser (one tap):** the first item in **+ Connect an app**. It adds Microsoft's
  Playwright MCP server (pinned version) so agents can open, read and click through web
  pages. It runs headless with a fresh empty profile each time (no logins), using a
  Chrome-like browser already on the server (Chrome, Brave, Edge or Chromium), and needs
  Node.js 20+. Gotong checks every call: only public `http(s)` addresses (not this
  computer, the home network or the tailnet), no files saved by name, no uploads, no
  Playwright code. Only @assistant gets it; reading pages runs at once, clicking and typing
  ask first. This is a check on what the agent asks for, not a wall: a public page can
  still redirect or call a local address from its own scripts.
- **Web:** `read_page` opens public web pages (long pages are read by a cheap model that
  answers the agent's question). With a free [Tavily](https://tavily.com) key agents also
  get `web_search`. Local, private and Tailscale addresses are refused; at most 5 searches
  and 5 pages per reply.
- **Links an agent wrote itself:** `read_page` and the web browser open links from you, your
  scheduled tasks, search results and pages they read at once. For a link the agent made up, a card
  shows the whole address with **Allow once** and **Deny**, because opening a link also sends
  its text to that website. After you allow a link, it doesn't ask for that link again until the server
  restarts. Agents with **Full access** don't ask. Tip for scheduled tasks: put the links the
  agent needs in the task's text, so it doesn't wait for you.
- **`gotong-server gotools <folder>`:** a built-in MCP server so agents can build and test
  Go code (fixed commands only, no shell, one folder), `gofmt -w` with explicit paths,
  `search_code` to find text in the project's files (with `**` for any folders),
  `git_status` and `git_log` (with `fetch`, to see what was merged on `origin/main`), and
  `read_lines` to read part of a file with line numbers (up to 400 lines; hidden files and links
  out of the folder are refused). `gotools -readonly <folder>` is for
  reviewers: no `go_mod_tidy`, and `gofmt` only lists files.
- **Permission levels:** an agent that can use tools has one simple choice in the agent
  editor, above its tool list. **Ask first:** every tool asks you before it runs (the card
  has no "Always allow"). **Standard** (the default): safe tools run; tools that change
  files, run code or use your apps ask first, and you can change single tools in the list.
  **Full access:** every tool runs without asking, also links the agent wrote itself; changes to agents, skills and scheduled
  tasks, and About me, still ask. The level never gives an agent a tool you turned off.
  Only you can choose Full access: a team file or link can't (it uses Standard and says
  so), and an agent that builds agents can only set another agent to Ask first.
- **Tool settings per agent:** the agent editor has one closed section per group (Built-in,
  then each MCP server) with a count ("3 of 12 on"). Open one to pick the tools this agent
  gets: a tool that is off is not offered to the agent at all (saved as `deny`); a tool
  that is on runs without asking or asks first. Each section has **Use all** and **Set
  all to…**; per server, "New tools from this server" (Run without asking, Ask me first,
  Don't use) is for tools the server adds later. Tools from MCP servers ask first by
  default, and so do the built-in tools that change things or run code (`run_go`,
  `claude_code`, `write_file`, `edit_file`, `delete_file`, `remember`).
- **Each agent picks its servers:** a new agent starts with the built-in tools and no MCP
  server. A newly added MCP server (or connected app) goes to @assistant only; tick it in
  another agent's editor to give it to that agent (a coding agent doesn't need Notion).
- **Tools load when needed:** every step of a reply sends the tool list, so big groups
  (each MCP server's tools, the agent-builder tools) wait. The agent sees their names and
  calls `load_tools` with a group when it needs it; small groups are sent right away. Turn
  on **Send all tools on every step** in the agent editor for a model that can't do this.
- **Prompt cache:** Anthropic models get OpenRouter's prompt cache, so later steps of a
  reply pay less for the same instructions and tools. The server log has one line per
  model call with the size of the instructions, tools and chat, and the cached tokens.
- **Skills:** reusable instructions with a "when to use it" description, given to chosen
  agents. Agents see only the descriptions and load a skill when a task matches. Import or
  copy them as `SKILL.md`. Skills are checked for signs of harm (download-and-run commands,
  encoded blobs, hidden characters, attempts to override instructions, secret files); an
  imported skill with warnings goes to no agent until you choose.
- **Install skills from GitHub:** ask @assistant, for example "install the skills from
  github.com/obra/superpowers". It downloads the public repo once (`install_skills`) and finds every
  folder with a `SKILL.md`; a card lists each skill, the agents that get it (default: the
  agent that installs), the skills it replaces and any warnings. **Install** saves exactly
  that download. Text files next to a `SKILL.md` (references, templates, scripts) come along:
  the agent reads one with `use_skill` and its path, and Gotong never runs them. Installing
  again updates skills with the same name; the agents that used them keep them. Binary files
  and files over 200 KB are left out (the card says which). A team file keeps skills'
  instructions but not their files.

## Automation

- **Scheduled tasks** (sidebar → Scheduled; called routines in the code): run an agent at set
  times (`weekdays 08:00`, `every 30m`, …) or **once** (`once 2026-12-24 09:00`, for a
  reminder; afterwards it shows "done"). A time that has passed is refused. A task
  whose previous run is still going skips the next one (with a notice).
- Agents with **Can build agents** can create and change scheduled tasks too; you approve each
  one on a card (see Agents).
- **Trigger links:** a scheduled task can get a secret link (`POST …/v1/hook/<token>`) so a script,
  cron job or phone shortcut starts it; what it sends reaches the agent as data.
- **Webhook:** scripts with a device token can post a message and wake an agent. How to
  use it and trigger links, with examples: [webhook.md](webhook.md).

## Telegram

Each agent can have its own Telegram bot, so you can chat with it from Telegram.

1. In Telegram, open **@BotFather**, send `/newbot`, and copy the token it gives.
2. In Gotong: Agents → the agent → **Telegram**: paste the token. Use a new bot for
   each agent.
3. Tap **Open in Telegram** and Start (or send the code shown) to link your account.
   Only that account can use the bot.

Your chat with the bot is the agent's direct message in Gotong: messages show in both.
Telegram's **Reply** continues a thread. Photos and files up to 20 MB are sent to the
agent. A **voice note** is turned into text with the model from Settings → Voice notes;
the bot answers "🎤 Heard: …" so you see the words, and the agent gets them as a message. `/stop` stops the agent. The bot also sends you its **Needs you** questions from
channels, **Allow / Deny** buttons when it asks before using a tool, and the results of
its **scheduled tasks**. Bot chats are not end-to-end encrypted.

Telegram shows at most 4,096 characters in one message, so a longer reply (a Needs you
question too) comes as several messages. Agents whose replies can reach Telegram are told
this, so they keep replies short or put the main point first.

**Telegram groups (one per channel):** channel settings → **Telegram group** → pick an
agent's bot (one already linked to you) → **Get a code**. Add that bot to a Telegram group,
make it an admin (so it sees every message, not only commands), and send `/link CODE`
there. Your messages in the group go to the channel (a mention of a bot, like
`@sam_bot`, becomes that agent's `@sam`); Reply continues a thread; voice notes, photos
and files work too; `/stop` stops the agents working in the channel. The agents' replies
in the channel come back to the group, sent by that bot with the agent's `@handle` on
top. Only your Telegram account (the one linked to the bot) is heard; other people in
the group are ignored. Needs-you questions and Allow / Deny buttons still go to each
agent's own bot chat. When Telegram turns the group into a supergroup, the link follows.

## Server and devices

- **Setup check** (Settings → Setup check → **Check now**): one list of what works and
  what doesn't, problems first: the OpenRouter key (refused? credit under $1?), each
  agent's model (gone from OpenRouter, can't use tools, an old fallback), local model
  servers (not answering, no models, small context), MCP servers, Telegram bots, and
  doctor's checks (settings files, database, disk, backups). **Open** goes where you fix
  it (the key setting, the agent editor, Tools). A new device runs it once by itself and
  shows a notice when something must be fixed; after that, only the health notice.

- **Gotong Server** runs agents, scheduled tasks, tools and chats in the background on a Mac or
  Linux machine (launchd / systemd), with daily backups (the newest 14 are kept).
  **Settings → Backups → Back up now** makes one at once from any device (it stays on the
  server; at most one a minute) and lists the newest, each with **Download** to save a
  copy on your phone or computer. Keys are set on its local setup page or from a
  paired device (Settings → OpenRouter key, Web search), which can never read them back;
  devices join with a one-time pairing code or a pairing link that fills it in
  (`<address>/#pair=…`; you still tap Connect) or a QR code of that link (drawn by the
  app in Settings → Devices), made on the setup page, by
  `gotong-server pair`, or by a device that
  is already paired (**Settings → Devices**, which also lists devices, unpairs them and logs this browser out); access is private through
  Tailscale. **Settings → Account** can set up sign-in: a username and password
  (and a 2FA code from an authenticator app, with 10 backup codes). Then a browser can
  sign in with them instead of a pairing code, and risky changes ask "Confirm it's you"
  first. See [server-setup.md](server-setup.md).
- **Doctor:** `gotong-server doctor` checks the data folder, config files, key,
  database, disk, backups and the running server, even when it won't start.
  `-fix` offers known repairs (put back the last config that worked, move a broken
  file aside, turn off an MCP server whose program is missing, move a broken
  `devices.json` aside, and, with the server stopped, put back the newest database
  backup that passes the quick check) and asks first; every repair backs up the files it changes, `-undo`
  puts them back, and a repair that stops the server from starting is put back
  by itself.
- **Diagnose in the app:** agents with **Can build agents** (normally @assistant) have
  `diagnose` (the same checks, plus MCP servers that failed, which it can turn off; never a key) and
  `fix_issue` (one of doctor's named repairs, or `undo`). A repair always shows a
  card that says what it changes (**Repair** / **Deny**, never "Always"), and backs
  up first. A failed reply has a **Diagnose** button that opens @assistant's DM with
  the error ready to send; when the server finds a problem in itself, the app shows
  a notice to tap. On Telegram, a failed reply has a Diagnose button too.
- **Safe updates:** before a new version changes the database, it copies it to
  `backups/before-upgrade-…db` (the newest 3 kept), so an update can be undone; an
  older server refuses a newer database. Settings → Version shows the server's version
  and the latest release, and the app says once when a newer one is out. It also shows
  the server's address and its data folder.
- **Clients:** the web app (phones, browsers; add it to the Home Screen) and the desktop
  app (macOS, Windows) only show what the server has. Every client sees the same chats.
- **Coding tasks:** Settings → Projects adds a git folder on the server; a channel linked to
  it (channel menu → Project) turns each message into a task with its own git worktree and
  branch. Agents use project tools there (read, search, write, edit, `run_go`, `task_diff`,
  `sync_with_base`), and the task card shows the diff with **Keep**, **Undo**, **Ask for
  changes**, then **Merge into main** or **Push branch**. See
  [server-setup.md](server-setup.md#projects-and-tasks-recommended).
- **Test your own page (preview):** a project can have a **Preview command** (like
  `npx vite --port {port}`) and a **Preview setup** (like `npm ci`, run once in a new task's
  folder). In a task, an agent calls `start_preview` (asks first: it runs the project's
  code); Gotong picks a free port, starts the command in the task's folder without a shell
  and without the server's keys, and waits until the page answers. The web browser may then
  open that local address (only while it runs): the agent clicks through the page and takes
  screenshots. A preview stops after 30 minutes or with `stop_preview`; at most 3 run at
  once. The agent needs the browser's tools ticked in its editor (new servers are on only
  for @assistant).
- **Claude Code in tasks:** with Settings → Agents → Claude Code turned on, an agent in
  a task can hand a coding job to Claude Code (`claude_code`), which runs `claude -p` in
  the task's folder on the server's Claude subscription; its changes join the task's
  diff. See [server-setup.md](server-setup.md#claude-code-in-tasks-optional).
- **Codex in tasks:** Settings → Agents → Codex works the same way
  with OpenAI's Codex CLI (`codex exec`) on your ChatGPT plan, through the `codex` tool (asks
  first). Its commands always run in Codex's own sandbox: no network, writes only in the
  task's folder, and Gotong's data folder, your keys and Codex's sign-in can't be read. See
  [server-setup.md](server-setup.md#codex-in-tasks-optional).
- **Copilot CLI in tasks:** the same with GitHub Copilot CLI on your Copilot plan, through
  the `copilot` tool (asks first). It sees only file tools (view, create, edit, grep, glob),
  edits only in the task's folder and never reaches the web. With **Also let it run
  commands** it gets the shell too, in Copilot's OS sandbox. See
  [server-setup.md](server-setup.md#copilot-cli-in-tasks-optional).
- **Antigravity CLI in tasks:** the same with Google's Antigravity CLI (`agy`, which replaced
  Gemini CLI for personal Google plans), through the `antigravity` tool (asks first). It only
  reads and edits files in the task's folder and runs no commands. Gotong checks Antigravity's
  own settings first and refuses settings that would let it reach past the folder. See
  [server-setup.md](server-setup.md#antigravity-cli-in-tasks-optional).
- **Grok Build in tasks:** the same with xAI's Grok Build (`grok`, which took over the
  Cursor CLI), through the `grok` tool (asks first). It runs in Grok Build's strict
  sandbox (only the task's folder), with web and MCP tools off and its telemetry off.
  Commands are your choice. See
  [server-setup.md](server-setup.md#grok-build-in-tasks-optional).
- **OpenCode in tasks:** the same with the OpenCode CLI (`opencode`), on whatever model
  accounts you signed in to there, through the `opencode` tool (asks first). OpenCode has
  no sandbox on a local machine, so it only reads and edits files in the task's folder
  and runs no commands. See
  [server-setup.md](server-setup.md#opencode-in-tasks-optional).
- **Terminal:** `gotong-cli` pairs with the server like a device, then chats (live
  answers, tool approvals), sends one message from a script and prints the answers
  (`gotong-cli send`), and lists channels, agents and history. See
  [server-setup.md](server-setup.md#gotong-in-the-terminal).
- **MCP server:** other AI apps (Claude Desktop, Claude Code, Cursor…) can use Gotong at
  `/v1/mcp` with a device token: list channels and agents, read and send messages, and
  `ask_agent` (give an agent a task and wait for its answer). See
  [server-setup.md](server-setup.md#use-gotong-from-other-ai-apps-mcp).
- **Phone notifications:** in the web app, Settings → Notifications turns on push
  notifications when an agent needs you (@you), and optionally when a reply is ready
  (iPhone: from the app added to the Home Screen). No notification comes for the
  conversation you have open on screen on any device. A tool approval card comes as a
  notification too, with **Allow** and **Deny** buttons (when its input is short enough to
  show; otherwise only Deny); after an answer anywhere it is quietly replaced with the
  result. Browsers that show no notification buttons (iPhone) open Gotong on a tap.
- **Moving a server:** `gotong-server export` makes one backup file with your chats and
  the agents' work folders; `install.sh --restore <file>` loads it on a new machine.
