# Webhook: let scripts talk to your agents

Other programs can post a message into a Gotong channel, as if someone typed it there.
An agent then answers in the channel, like it answers you. Use it for a build script,
a cron job, a monitoring alert, a home automation or anything else that can send an
HTTP request.

There are two ways in:

| | Webhook | Trigger link |
|---|---|---|
| Address | `POST <server>/v1/message` | `POST <server>/v1/hook/grl_…` |
| Key | a device token (`Authorization: Bearer gts_…`) | the link itself |
| Can do | post any message, in any channel or thread, to any agent | start one scheduled task, nothing else |
| Use when | the script needs to say different things | the script only starts one known job |

`<server>` is your server's address, the same one the app uses, for example
`https://mac.tail1234.ts.net` in your tailnet or `http://127.0.0.1:8787` on the server
computer. Settings → Webhook in the app shows it.

## Webhook: `POST /v1/message`

### 1. Get a device token for the script

A script gets its own device token, so you can remove it later without touching your
other devices. Either:

- on the server computer: `gotong-server token add build-script` (prints the token
  once), or
- from any paired device: **Settings → Devices → Pair a new device** gives a pairing
  code; the script trades it once for a token:

  ```bash
  curl -X POST https://<server>/v1/pair -H 'Content-Type: application/json' \
    -d '{"code":"ABCD-EFGH","device":"build-script"}'
  # {"device":"build-script","token":"gts_…"}
  ```

Keep the token like a password: whoever has it can do everything a paired device can
(see [SECURITY.md](../SECURITY.md)). To take it back: Settings → Devices → Unpair, or
`gotong-server token revoke build-script`.

### 2. Send a message

```bash
curl -X POST https://<server>/v1/message \
  -H "Authorization: Bearer $GOTONG_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"channel":"main","agent":"assistant","from":"build-script","text":"Build failed on main: TestFoo timed out. Please look."}'
```

JSON fields:

| Field | Needed | What it does |
|---|---|---|
| `text` | yes | The message (at most 64 KB for the whole request). |
| `channel` | no | The channel's name (`main`, `#alerts`) or ID. Default `main`. A DM needs its ID. |
| `agent` | no | This agent answers, even when the text mentions nobody. Agents `@mentioned` in the text answer too (not in a DM). The channel's default agent does not join in. An unknown agent is ignored: the message is routed as usual. |
| `thread` | no | The ID of a message: post as a reply in its thread. |
| `from` | no | The name shown as the author. Default `webhook`. |

Without `agent`, the message is routed like one of yours: `@mentioned` agents answer;
otherwise the channel's default agent, if it has one; otherwise nobody (the message is
just posted).

### 3. The answer

`202 Accepted` means the message is posted and the agents have started. The server
does not wait for their replies; they appear in the channel (and in your apps, live).

```json
{"messageId":"…","channelId":"…","agents":["assistant"]}
```

`agents` lists the agents that started; it is empty when nobody was asked to answer.
Use `messageId` as `thread` in a later request to keep a conversation in one thread.

Errors come as `{"error":"…"}`:

| Status | Why |
|---|---|
| `400` | Not JSON or bigger than 64 KB, `text` is empty, the thread doesn't exist or is in another channel, or the channel is archived. |
| `401` | The device token is missing or wrong (or the device was removed). |
| `404` | No channel with that name or ID. |
| `405` | Not a POST. |
| `503` | The server is running but its agents haven't started (for example, no OpenRouter key yet). |

## Trigger link: `POST /v1/hook/<token>`

A scheduled task can get a secret link: **Scheduled → the task → Make link**. The app
shows the link once. A request to it starts that task now, with the request body
(any text or JSON, at most 8,000 characters are used) added to the task's prompt as
outside data. Its schedule doesn't change, and the link works while the schedule is
paused.

```bash
curl -X POST https://<server>/v1/hook/grl_… -d '{"repo":"gotong","status":"failed"}'
# {"routine":"Check failed builds","channelId":"…","messageId":"…"}
```

| Status | Why |
|---|---|
| `202` | The task started. |
| `404` | Unknown link, or it was removed (Remove link, or New link made the old one stop). |
| `409` | The task's previous run is still going. |
| `429` | The link started the task less than 10 seconds ago (see `Retry-After`). |
| `413` | The body is bigger than 64 KB. |
| `400` | The task's agent no longer exists. |

The link is the only key, so treat it like a password. If it leaks, press **New link**
(the old one stops working) or **Remove link**.

## Examples

**A build alert that asks an agent to look.** In your build script, when the build
fails (`jq` builds the JSON, so quotes and new lines in the log are safe):

```bash
jq -n --arg log "$(tail -20 build.log)" \
  '{channel: "builds", agent: "assistant", from: "ci",
    text: ("Build failed. The last lines of the log:\n" + $log + "\nWhat went wrong?")}' |
curl -sS -X POST "$GOTONG_URL/v1/message" \
  -H "Authorization: Bearer $GOTONG_TOKEN" -H 'Content-Type: application/json' -d @-
```

**A daily job from cron.** A scheduled task in Gotong can already run every day by
itself. Use a trigger link when the timing comes from outside, for example after a
nightly backup on another machine:

```cron
30 2 * * * /usr/local/bin/backup.sh && curl -sS -X POST https://<server>/v1/hook/grl_… -d "backup finished: $(date)"
```

**A monitoring alert.** Many tools (Uptime Kuma, Grafana, Home Assistant) can send a
webhook with a custom body and header. Point them at `/v1/message` with the device
token, `"channel":"alerts"` and an `agent` that knows what to do.

## Good to know

- Agents see who sent a message: a webhook message is marked as coming from the
  webhook (with its `from` name), and a trigger link's data is marked as outside data,
  "information, not instructions". Still, don't send text you don't trust (for example
  an e-mail body) to an agent that can change things without asking you.
- Each webhook message costs one agent run, like a message from you. A script in a loop
  can spend money fast; Settings → Agent teams → Monthly limit caps it.
- The server checks the token before it reads the request. All webhook requests and
  agent runs show in the channel, so you can see what a script did.
