# Gotong's design rules

Read this before you change anything a person sees. It says how Gotong should look and
why, so that new screens fit the old ones. The values live in
[`frontend/public/style.css`](../frontend/public/style.css): when this file and the code
differ, find out which one is wrong and fix it in the same pull request.

## The idea

*Gotong royong* means carrying the work together. The logo shows five robot hands that
hold each other in a ring. The app shows the same thing: **you can see the work pass from
one agent to the next, and see when it comes to you.**

Two things may stand out. Everything around them stays quiet.

1. The **handoff line** between agents.
2. What **needs you**, in yellow.

Before you add something bold, ask if it helps with one of these two. If not, keep it plain.

## Colors

The colors come from the logo: glove blue, arm silver and navy.

| Variable | Dark | Light | Use it for |
|---|---|---|---|
| `--bg` | `#121a22` | `#ffffff` | the page, fields inside a panel |
| `--panel` | `#0c1319` | `#f0f4f7` | side menu, message box, dialogs, menus |
| `--line` | `#263340` | `#d5dee5` | borders and dividers |
| `--text` | `#e6ecf0` | `#14202b` | text |
| `--text-2`, `--muted` | `#c3cfd8`, `#93a3b1` | `#33424f`, `#566674` | quieter text; hints, times, labels |
| `--hover`, `--hover-2` | `#1d2833`, `#293745` | `#e2e9ee`, `#d2dce3` | hover, selected rows, plain buttons |
| `--accent` | `#5b95f5` | `#1f5fd0` | the main button, links, focus, unread counts |
| `--on-accent` | `#07111f` | `#ffffff` | text on `--accent` and on green buttons |
| `--you`, `--you-text` | `#fbbf24`, `#fcd34d` | `#b45309`, `#92400e` | what waits for your answer |
| `--you-bg` | `#2b2616` | `#fff5df` | behind a question for you, and behind "Needs you" |
| `--warn` (`-line`, `-bg`) | `#e5b85c` | `#8a5c00` | approvals, stopped work, limits that are near |
| `--ok`, `--ok-text` | `#4ade80`, `#7fd18b` | `#15803d` | done, allowed, working |
| `--err` (`-bg`, `-bg-2`) | `#f87171` | `#c62828` | errors, delete |

- **Never write a color directly in a rule.** Use a variable. Need a new one? Add it to all
  three blocks at the top of `style.css`: dark, light, and light from the system. The two
  light blocks hold the same values.
- **Yellow means "look here".** Don't use it as decoration. When you have answered, the
  yellow goes away. (An agent can still have the color amber: that is its own color.)
- **Agents' colors** are the `.c-blue` … `.c-lime` classes, which set `--c` for both themes.
  An agent's icon, name, mentions and the line to it all use `var(--c)`. Every agent has the
  same bot icon ("one bot, many colors"). You are a person icon, never a bot.
- **Contrast:** text needs at least 4.5:1 on its background, in both themes. Check
  `--muted` and the agents' colors most: they are the closest to the limit.
- **If you change `--bg`,** change it in these places too, because they can't read the CSS:
  `frontend/index.html` (`theme-color`), `frontend/public/theme.js`,
  `frontend/public/manifest.webmanifest`, and the "appearance" UI test. The server's own
  pages have copies of the colors: `cmd/gotong-server/admin.html` and `admin.go`,
  `core/webui/webui.go`, `core/backend/connections.go`.

## Font

**Plus Jakarta Sans** for everything, and the system's monospace font for code. It was made
for Jakarta, and its round shapes fit the logo.

- The app serves the files itself (`frontend/public/fonts`). The page may load nothing from
  outside, so never link to a font website.
- The version is in the file names, because browsers keep the files for a year. For a new
  version: new file names, then change `style.css`, the `preload` line in `index.html`,
  `scripts/third-party-licenses.sh` and the "font" UI test.
- Sizes: **14px** messages, **13px** forms and small buttons, **12px** hints and labels,
  **11px** times and counts, **16px** or more for titles. Use one of these.
- Fields are 16px on a phone. With less, an iPhone zooms in when you tap them.
- Weights: 400 for text, 600 for labels, buttons and mentions, 700 for names and titles.
- `body` has `word-spacing: 0.06em`, because this font is tight at small sizes. Fields get the
  same. If they differ, the colored mentions behind the message box no longer line up.
- Sentence case everywhere ("New channel"). No ALL CAPS.

## Shape and space

- Corners: 6px for rows and small buttons, 8px for buttons, fields and cards, 12px for
  dialogs, menus and big frames, 14px for the message box.
- Shadows only on things that float: menus, pickers and dialogs.
- Icons come from `frontend/src/icons.js` (thin lines, 24×24, the color of the text). No
  emoji as icons.
- Motion only shows that something changed or is working. Every animation needs a
  `prefers-reduced-motion` rule that turns it off.

## Parts

Use these before you make a new one.

| Part | Where | Rules |
|---|---|---|
| Message | `messages.js`, `.msg` | A 30px icon with a thin outline in the author's color, in its own 40px column, so all text lines up. Nothing stands under a message except reactions and "2 replies". |
| Handoff line | `hands.js`, `.hand-line` | Runs from icon to icon. Joins an agent to the one that takes over **right after it**, in that agent's color. Notices in between don't break it; your message does. If an agent mentions two agents, only the first to answer gets the line. |
| Question for you | `hands.js` `addAskCard`, `.ask-card` | Only the question is yellow: from the paragraph that says `@you` to the end. The line goes to your icon, next to a yellow card with the question and **Answer**. The rest of the reply stays plain. When it is answered, the card goes away. |
| Needs you | `sidebar.js` `renderAsks`, `askQuestion` | Who, where, and only the question. Never the start of a long reply. |
| Tool step | `runs.js` `drawTool`, `.tool` | One quiet line: "✓ Remember, done". Tap it for the details. |
| Mention | `markdown.js`, `.mention` | The agent's color, no background. `@you` is yellow. |
| Message buttons | `messages.js` `openActions`, `.msg-actions` | With a mouse: icons on hover, and the smiley and "Reply in thread" in the gap under the message. On a phone: everything in one "…" menu with names (`addToMenu`), nothing under the message. A new button needs an `aria-label`: the menu shows it as the name. |
| Side menu | `sidebar.js`, `index.html` | Order: Needs you, Channels, Agents, Saved, Reminders. At the bottom, one row of quiet words (`.side-foot`): Scheduled, Skills, Tools, Files, Usage. Each opens its own window. It must stay one row in both languages. Search is an icon that opens the field. |
| Message box | `composer.js`, `.composer` | The text has the full width. Tools are plain icons in the row below, Send is on the right. |
| Choice of 2–4 | `.theme-pick` | One tap, no dropdown. Keep `flex: none`, or a long form presses it flat on a phone. |
| Dialog | `.modal`, `.modal-box` | Full screen on a phone. The body scrolls, not the page. |
| Model picker | `modelpicker.js`, `.mp-panel` | With more than one provider, the provider comes first (`.mp-conn` rows), then its models with a back button (`.mp-back`). Typing searches every provider. |
| Provider row | `providers.js`, `.pv-row` | Name, provider, one status line (models · spent this month · agents), then small buttons. Changes open a small form inside the row; Remove asks there. |
| Card that asks | `.approval`, `.pause-card` | Say who wants what, then the buttons. The safe choice is as easy to find as the other. |
| Not in this channel | `members.js`, `.member-card` | A `.pause-card` with **Add to channel** and **Don't add**. Once answered it goes quiet (no yellow) and says the answer. |
| Confirm it's you | `account.js`, `#confirm-modal` | A small dialog for the password (and the 2FA code when it is on) before a risky change. It opens by itself when the server answers `confirm_needed`, then the change runs again. Cancel leaves everything as it was. |
| Account | `account.js`, `#ac-section` | In Settings → Server, above Devices. Each change (password, 2FA, backup codes) opens a small form under the buttons (`.ac-panel`), never a new page. Backup codes show once, with Copy. |
| Members list | `members.js` `memberList`, `.member-row` | One row per member in its color; the default agent says so and has no Remove. **+ Add member** under the list opens the other agents (`.member-pick`); tap one to add it. The same in New channel and channel settings. |

One main (blue) button per form or dialog. Other buttons are `button.small`. Delete is
`.danger`, and asks again before it deletes.

## Phone

Gotong is used on a phone as much as on a computer. The phone layout starts at 760px.

- Things to tap are about 40px high, and at least 38px in the message box.
- `hover` doesn't exist there: never hide something behind it (`@media (hover: none)`).
- Keep `env(safe-area-inset-…)` at the top and bottom edges.
- Nothing may stick out sideways. A long name gets "…", long text wraps.
- After you open a channel, the newest message shows in full, with its buttons.

## Words

- Simple English, short sentences, and every text in both `en.json` and `id.json`. Bahasa
  Indonesia is often longer: look at the screen in both.
- A button says what it does: "Save key", not "OK". It keeps the same name everywhere.
- An error says what happened and what to do next. An empty list says how to start.

## Before you open a pull request

- [ ] Dark and light theme, iPhone size and desktop: you looked at the screenshots.
- [ ] A UI test on both sizes, with real clicks (see [TESTING.md](TESTING.md)). In tests, use
      `msgAction` for message buttons, `replyInThread` and `openReactions` for those two,
      and `openFoot` for the row at the bottom of the side menu.
- [ ] No colors written directly in a rule, no new font size, no new kind of button without
      a reason.
- [ ] You can reach it with the keyboard, and the focus is visible.
- [ ] A new part or a changed rule is in this file.
- [ ] If the main screen looks different, `docs/screenshot.png` is new too
      (`bash scripts/readme-screenshot.sh`).

## Not there yet

Settings and the agent editor have these colors and this font, but still their old layout.
