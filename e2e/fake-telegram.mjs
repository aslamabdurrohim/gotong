// A fake Telegram Bot API for the UI tests (the server gets its address in
// GOTONG_TELEGRAM_API). Any token like "123:" + 20+ letters is a bot named
// e2e<123>_bot. Tests drive it with:
//   POST /test/send {token, from, text, replyTo, group}  a message from a Telegram
//        user; with group (a chat ID) it is sent in that group
//   GET  /test/sent?token=…                        what the bot sent
import http from "node:http";

const port = Number(process.argv[2] || 8798);
const queues = new Map(); // token → updates
const sent = new Map(); // token → messages sent by the bot
let updateID = 0, messageID = 1000;

const json = (res, v, code = 200) => {
  res.writeHead(code, { "Content-Type": "application/json" });
  res.end(JSON.stringify(v));
};
const ok = (res, result) => json(res, { ok: true, result });
const list = (m, k) => (m.has(k) ? m.get(k) : m.set(k, []).get(k));

http.createServer((req, res) => {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", async () => {
    const p = body ? JSON.parse(body) : {};
    const url = new URL(req.url, "http://x");
    if (url.pathname === "/test/send") {
      const id = ++messageID;
      list(queues, p.token).push({ update_id: ++updateID, message: {
        message_id: id, date: Math.floor(Date.now() / 1000), text: p.text,
        from: { id: p.from, is_bot: false, first_name: "Aslam", username: "aslam" },
        chat: p.group ? { id: p.group, type: "supergroup", title: "E2E group" } : { id: p.from, type: "private" },
        ...(p.replyTo ? { reply_to_message: { message_id: p.replyTo } } : {}) } });
      return json(res, { id });
    }
    if (url.pathname === "/test/sent") return json(res, list(sent, url.searchParams.get("token")));
    const m = url.pathname.match(/^\/bot(\d+:[A-Za-z0-9_-]{20,})\/(\w+)$/);
    if (!m) return json(res, { ok: false, error_code: 401, description: "Unauthorized" }, 401);
    const [, token, method] = m;
    switch (method) {
      case "getMe":
        return ok(res, { id: Number(token.split(":")[0]), is_bot: true, first_name: "E2E", username: `e2e${token.split(":")[0]}_bot` });
      case "deleteWebhook":
      case "sendChatAction":
      case "answerCallbackQuery":
      case "editMessageText":
        return ok(res, true);
      case "getUpdates": {
        for (let i = 0; i < 20; i++) { // wait up to a second, like a short long poll
          const q = list(queues, token);
          if (q.length) return ok(res, q.splice(0));
          await new Promise((r) => setTimeout(r, 50));
        }
        return ok(res, []);
      }
      case "sendMessage": {
        const msg = { message_id: ++messageID, chat: { id: p.chat_id, type: "private" }, text: p.text,
          reply_to: p.reply_parameters?.message_id || 0, buttons: !!p.reply_markup };
        list(sent, token).push(msg);
        return ok(res, msg);
      }
      default:
        return json(res, { ok: false, error_code: 404, description: "Not Found" }, 404);
    }
  });
}).listen(port, "127.0.0.1");
