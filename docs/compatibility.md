# Compatibility: what stays the same after v1.0

From v1.0.0 on, Gotong keeps working with its own older data, files and apps.
Think of it like a house: you can add new rooms, but you don't move the walls
that people already lean on. So every format below may **only grow**. Nothing in
it is renamed, removed or changed to mean something else.

If a change needs to break one of these, stop and ask the owner first. Don't find
a way around this list.

## The rules, by format

| Format | Where | Rule |
|---|---|---|
| Database | `core/store/sqlitestore/migrations.go`, the `migrations` list | Migrations **1–23** never change. New ones are only appended. A server refuses a database that is newer than it, and makes a copy of the database before each upgrade (`backups/before-upgrade-*.db`). |
| RPC methods | `core/backend` (every exported method, minus `api.Hidden`) | Only add methods and fields. Don't rename or remove one, and don't change what a field means. A new field must have a safe empty value, because older apps don't send it. |
| Events | `chat:*`, `run:*`, `task:update`, `server:stopping` | Only add event names and fields. |
| `settings.json` | `core/config` (`Settings`) | Only add fields, each with `omitempty` and a safe empty value. `localModelsUrl` stays the first local server (older versions read only it); `localServers` holds all of them. `pdfReader` keeps its values: empty (free reader), `"ocr"`, `"model"` (with `pdfReadModel`). |
| `agents.json` (agent JSON) | `core/config`, `core/agent` | Only add fields. Old files load without them. Since #195 an agent may have `access` (permission level: `"ask"`, `""` = standard, `"full"`). |
| `mcp.json` | `core/mcphost` | Keep the usual `mcpServers` shape that other MCP apps use. Since #135 a secret header or env value is `${keychain}`; the value is in the secrets store (`secrets.json` on the server, the OS keychain for `gotong-cli local`) under `mcp-<server>-header-<name lowercased>` or `mcp-<server>-env-<NAME>`. A server may have `"oauth": true` (sign-in) or `"safeBrowser": true` (the web browser from Connect an app, #162: Gotong checks its tool calls); its sign-in (client and tokens, JSON) is in the secrets store under `mcp-<server>-oauth`. The sign-in return address is `/v1/oauth/callback`. Since #176, `POST /v1/push/decide` answers an approval from a push notification (`{id, token, allow}`). |
| MCP server tools | `core/mcpserver` (`/v1/mcp`) | Only add tools and optional arguments. |
| Model IDs | `core/llm` | `local/<model>`, `local@<name>/<model>`, `claude/<Anthropic model ID>` (the user's Anthropic API key, added after v1.0), `<provider>@<connection>/<model>` (a provider added in Settings → Models → Providers, e.g. `openrouter@work/openai/gpt-5.6`; added after v1.0) and OpenRouter IDs keep their form. Plain OpenRouter IDs and `claude/…` go to the first connection of their provider. |
| Team file | `ExportTeam`, `ImportTeam`, `core/service/teamjson.go` | Since #154 Gotong writes one JSON object: `format` `"gotong-team"`, `version` 2 (3 since #159, which added the agent field `thinking`; 4 since #180, which added `handOff`; 5 since #195, which added `access`; 6 since channel members, which added the channel field `members`), `name`, `about`, `exported`, and the lists `agents` (agent fields + `instructions`), `skills`, `channels`, `routines` (with `prompt`). Import refuses unknown fields, so a new field (also a new agent field) raises `version`; then older Gotong versions say "needs a newer Gotong". `TestTeam_AgentFieldsNeedNewVersion` fails as a reminder. The older Markdown team file (version 1, ```` ```gotong-* ```` blocks) still imports. New Gotong versions read every older team file. Only add fields. |
| `SKILL.md` | `core/service/skills.go` | New versions read every older skill file. |
| Schedules | routines | Older schedule texts keep working. `once YYYY-MM-DD HH:MM` was added in #91. |
| Device storage | the browser's `localStorage` | `gotong.theme` keeps its values: `"light"`, `"dark"`, or missing for System. `gotong.enter`: `"newline"`, or missing for "Enter sends". |
| Pairing link | `frontend/src/pairlink.js`, `api.PairLink` | `<address>/#pair=XXXX-XXXX` keeps its form: the code after `#pair=`, never in the path or the query. Newer apps keep reading it. |
| Setup page | `cmd/gotong-server` | The one-time login link (`login?c=...`, 2 minutes), the 24-hour session, POST-only actions, and `POST /api/login-code` with `X-Admin-Token` keep working. |
| `gotong-server doctor` | `core/doctor` | `-json` findings (`id`, `status` ok/warning/problem, `title`, `detail`, `fix`) and fix IDs only add. `<data>/last-good/` and `<data>/doctor-backups/<time>/` (copied files + `change.json`) keep their layout, so an older repair can still be undone. |

## What is in each list today

Use this as the starting point. When you add something, add it here too.

- **Removed before v1.0 (Aslam's choice, #141):** the `settings.json` fields
  `webhookEnabled` and `webhookPort` and the hidden `Webhook`, `SetWebhook` and
  `RegenerateWebhookToken` methods (the older local webhook). Older files that still
  have the fields load as before; the fields are ignored.
- **Migrations:** 1–23. Number 19 added `channels.read_at` for unread counts; 20 added
  `skill_files` (files that came with an installed skill); 21 added `messages.saved_at`
  (the Saved list, #188); 22 added `timers` (reminders and messages to send later, #189);
  23 added `messages.cost_usd`, `model`, `steps` (filled from their run for older replies) and
  `pause` (a JSON "Paused by" record), and the index `runs_message`.
- **Events:** `chat:agents`, `chat:asks`, `chat:channel`, `chat:message`,
  `chat:notes`, `chat:notice`, `chat:read`, `chat:routines`, `chat:skills`,
  `chat:tools`, `run:approval`, `run:delta`, `run:end`, `run:start`, `run:steer`,
  `run:tool`, `run:cost` (`runId`, `costUsd`: what a working reply has cost so far), `task:update`. `run:tool` (phase `end`) and a reply's tool steps
  (`tools[]` in a message) gained `files`: pictures a tool returned (#163), kept in the
  files table.
- **MCP server tools:** `list_channels`, `list_agents`, `read_messages`,
  `send_message`, `ask_agent`.
- **`settings.json` fields:** `mode`,
  `remoteUrl`, `webReadModel`, `maxHops`, `chainCostCapUsd`, `monthlyCapUsd`,
  `localModelsUrl`, `localServers`, `projects` (each gained `preview` and `previewSetup` in #164), `claudeCode` (with `model`),
  `telegram`, `aboutMe` (added before v1.0).
- **RPC methods:** every exported method of `core/backend.Backend` that is not in
  `api.Hidden`. The key methods the apps use are `Keys`, `SaveOpenRouterKey` and
  `SaveTavilyKey` (set only, never read back), and `SaveLocalModelsURL` (a new
  server's local models address, before it has a key). The older key methods stay hidden
  and stay in the code. `LocalModels` keeps its top-level fields (the first
  server) next to `servers`. Added before v1.0: `ExportChannel`, `MarkRead`,
  `UnreadCounts`, `ListFiles`, `TeamTemplates`, `TelegramStatus`,
  `SetTelegramBot`, `RemoveTelegramBot`, `UnlinkTelegram`, `ListAgentFiles`,
  `GetAgentFile`, `Health` (doctor findings; #133), `AboutMe`, `SetAboutMe`, `AddCatalogApp` (#162; `MCPCatalog` items gained `kind`), `Retry` (#165), `Voice`, `SetVoice`, `VoiceModels`, `Speech`, `SetSpeech`, `SpeechModels`, `SpeakMessage` (#181; `settings.json` gained `speechModel`, `speechVoice`, `speechTelegram`), `Pictures`, `SetPictures`, `PictureModels` (#182; `settings.json` gained `pictureModel`; agent replies can now carry `files`, the pictures `make_picture` made), `WeeklyReview`, `SetWeeklyReview`, `ReviewNow` (#183; `settings.json` gained `weeklyReview`, `lastReview`), team links `#team=1.<base64url deflate-raw team file>` (#184; the app only, no new RPC), `CatchUp` (#186), `Save`, `Saved` (#188; messages gained `savedAt`; migration 21), `TranslateMessage` (#193), `Research` (#194; `run:start` gained `research`), `Goal` (#201; `run:start` gained `goalRound`, `goalRounds`; runs of the goal check have status `goal-check`), `CodingAgents`, `SetCodingAgent` (#196; `settings.json` gained `codingAgents`: provider ID → the same fields as `claudeCode`; built-in tool `builtin__codex`, asks first; #197 added the provider `copilot` and `builtin__copilot`; #198 added `antigravity` and `builtin__antigravity`; `CodingAgents` items gained `noShell`; #199 added `grok`, `builtin__grok` and `shellNote`; #200 added `opencode` and `builtin__opencode`, and model names may have `/ : #`), event `chat:spend-alert` (#192; `settings.json` gained `spendAlertMonth`, `spendAlertLevel`), `QuickPrompts`, `SetQuickPrompts` (#190; `settings.json` gained `quickPrompts`: `name`, `text`), `RemindMe`, `SendLater`, `Timers`, `CancelTimer` (#189; event `chat:timers`; migration 22 `timers`; a reminder is a Needs you item with `agent` "reminder"), messages gained `costUsd`, `model`, `steps` and `pause` (`by`: `steps`, `cost`, `time`, `repeat`, `chain_cost`, `hops`, `monthly`, `goal_budget`, `goal_rounds`; `spent`, `cap`, `cost`, `agent`; migration 23; Gotong's notices can carry a `pause` too) and the event `run:cost`, `OpenRouterUsage` (the usage bars: `monthSpentUsd`, `monthlyCapUsd`, `resetsAt`, `hasKey`, `creditsTotal`, `creditsUsed`, `keyLimit`, `keyUsed`, `error`), `ClaudeStatus` (`hasKey`, `models`, `error`) and `SaveAnthropicKey` (set or, with "", remove; never read back; the key is in the secrets store as `anthropic-api-key`; `Keys` gained `claude`; models `claude/…`), providers: `ProviderCatalog`, `Providers` (`id`, `provider`, `providerName`, `name`, `url`, `hasKey`, `fromEnv`, `models`, `error`, `monthSpentUsd`, `agents`), `AddProvider`, `RenameProvider`, `SetProviderKey`, `RemoveProvider`, `ProviderUsage` (`settings.json` gained `providers`: `id`, `provider`, `name`, `url`; keys in the secrets store as `provider-key-<id>`, the first OpenRouter and Anthropic keep `openrouter-api-key` and `anthropic-api-key`; `Models` items gained `conn`, `connName`; providers `openai`, `gemini`, `xai`, then `deepseek`, `mistral`, `kimi`, `qwen`, `other` (`other` keeps its address in `url`), `SetProviderLimit` (`providers` items gained `monthlyCapUsd`; `Providers` items too; a pause `by` can be `provider_monthly`, with `provider`) (#221: `Models` items gained `priceUnknown`; prices from models.dev, kept in the data folder as `models-dev.json`; tests point providers at fake servers with `GOTONG_PROVIDER_URL_<ID>` and `GOTONG_MODELSDEV_URL`)), `Transcribe` (#169; `settings.json` gained `voiceModel` and `voiceLanguage`), `TelegramGroup`, `LinkTelegramGroup`, `UnlinkTelegramGroup` (#171; `settings.json` gained `telegramGroups`: channel ID → `bot`, `chatId`, `title`), `SetupCheck` (#172), `CheckWatch` (#174; routines gained `watch`: `tool`, `args`, `when`, `include`, `exclude`, and the server's `primed`, `fails`, `lastError`, `lastCheck`, `lastNew`; #175 added `ask` and `lastAsk`; #177 added `then` (`tell`) and the event `watch:tell`; #178 added `source` (`command`, `feed`), `command`, `commandArgs`, `url`; #179 added `source` `email` and `mail` (`host`, `port`, `user`, `folder`; the password is in the secrets store as `watch-mail-<user>@<host>`), RPCs `SetWatchMailPassword`, `HasWatchMailPassword`; `create_routine` / `update_routine` gained `watch`). `ListBackups` gained `db_size` and `backups_size`.
  Channel members: `CreateChannelWith` (name, default agent, members), `ChannelMembers`,
  `AddChannelMember`, `RemoveChannelMember`, `AnswerNotMember` (message ID, add); channels gained
  `members` (the listed agents; the default agent is a member anyway, every agent is in `#main`);
  messages gained `notMember` (`agents`, `by`, `answer`: `added` or `skipped`) on Gotong's "not in
  this channel" notice; migration 24 (`channels.members`, `messages.not_member`); migration 25
  (scheduled tasks' agents join their channels). Changes to members come as `chat:channel-update`.
  The team file's channels gained `members` (a file without it makes all its agents members).
  `run:approval` gained `detail` (#133), `askFirst` (#195) and `madeUpLink` (the link, when the agent wrote it itself).
- **Built-in tool names** (agents' tool settings refer to them): the doctor tools
  `builtin__diagnose` and `builtin__fix_issue` were added in #133; `builtin__install_skills`
  in #134; `builtin__update_about_me` (always asks); `builtin__start_preview` (asks first) and
  `builtin__stop_preview` (#164); `builtin__list_channels`, `builtin__read_channel`,
  `builtin__search_messages`, `builtin__post_to_channel` (asks first) (#166);
  `builtin__recent_activity` (#167). `use_skill` gained an optional `file` argument. Skills (`Skills` RPC, `chat:skills`)
  gained `files` (path and size).
- **Server RPC methods** (`api.ServerMethods`, answered by the API server itself,
  not the backend): `Devices`, `NewPairCode`, `RemoveDevice`. Same rule: only add.
  Sign-in added `Me` (`signIn`, `user`: `id`, `username`, `role`, `twoFactor`,
  `backupCodesLeft`; `device`, `session`), `SetupSignIn`, `ChangePassword`,
  `StartTwoFactor` (`secret`, `uri`), `ConfirmTwoFactor` (returns the backup codes),
  `TurnOffTwoFactor`, `NewBackupCodes`, `ConfirmIdentity`. `Devices` items gained
  `kind` (`"login"` for a sign-in session, empty for a paired device) and `lastUsed`.
  Once sign-in is set up, risky calls answer `confirm_needed: …` until `ConfirmIdentity`.
- **Sign-in:** `GET /v1/login` (`{enabled}`), `POST /v1/login` (JSON `username`,
  `password`, `code`, `device`, `cookie`; answers `need: "code"` when 2FA is on and no
  code came, 429 with `Retry-After` after too many tries), `POST /v1/logout`. The
  session cookie is `gotong_session`. Accounts are in `<data>/users.json`; the tokens
  file gained the device fields `user`, `kind`, `lastUsed`. `gotong-server reset-login`
  keeps its arguments.
- **Setup page:** `POST /api/pair` gained `address` and `link` (the pairing link) next to
  the code. The `NewPairCode` server method gained the same two fields (only when the
  server is shared over Tailscale); apps build the link themselves when they are missing.

## The name "routine"

"Routine" stays the name in every format: code, RPC, API, MCP tools, tool names,
the team file and `settings.json`. Only the app's UI text says "Scheduled" or
"scheduled task". Don't rename it. New UI text says "Scheduled".

## How to add something safely

1. Add, don't change. A new optional field, a new method, a new event or a new
   migration at the end of the list.
2. Give every new field a safe empty value, so an older app or file that doesn't
   have it still works.
3. Add a test that reads the old shape (an old file, an old request) and still
   gets the right result.
4. Add the new name to the lists above in the same pull request.
