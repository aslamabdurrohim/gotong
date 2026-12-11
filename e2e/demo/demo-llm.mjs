// A scripted model for the README screenshot (scripts/readme-screenshot.sh).
// Each demo agent uses the model "local/<handle>", so the request says who is
// talking; the answers tell one small story in #website. No real model.
import http from "node:http";

const port = Number(process.argv[2] || 18962);
const send = (res, model, delta, finish) => {
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const chunk = { id: "x", model, choices: [{ delta, finish_reason: finish }],
    usage: { prompt_tokens: 900, completion_tokens: 120, total_tokens: 1020, cost: 0.0004 } };
  res.end(`data: ${JSON.stringify(chunk)}\n\ndata: [DONE]\n\n`);
};
const say = (res, model, text) => send(res, model, { content: text }, "stop");

const PM = `Here's the plan for the **Roti Hangat** landing page:
1. Hero: today's fresh bread and an Order on WhatsApp button
2. Menu: 8 breads with prices
3. Opening hours and a map

@dev please build the first version, mobile first.`;
const DEV = "Done: `index.html` and `style.css` with the hero, menu and hours. It loads in 0.4 s on a phone.\n\n@writer can you polish the hero text?";
const WRITER = `Hero text:

**Fresh from the oven, every morning.**
Warm bread from our kitchen in Bandung, baked at 5 a.m. and ready when you are.

@you should the menu show prices, or only the order page?`;

http.createServer((req, res) => {
  if (req.method === "GET" && req.url === "/api/ps") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ models: [] }));
  }
  if (req.method === "POST" && req.url === "/api/show") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ capabilities: ["completion", "tools"] }));
  }
  if (req.method === "GET") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ object: "list", data: ["pm", "dev", "writer", "assistant"].map((id) => ({ id, object: "model" })) }));
  }
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const r = JSON.parse(body || "{}");
    const last = r.messages?.at(-1) || {};
    const who = String(r.model || "").replace(/^.*\//, "");
    if (who === "pm") return say(res, r.model, PM);
    if (who === "dev") {
      if (last.role !== "tool") {
        return send(res, r.model, { tool_calls: [{ index: 0, id: "r1", type: "function",
          function: { name: "builtin__remember", arguments: JSON.stringify({ note: "Roti Hangat site: index.html + style.css, mobile first." }) } }] }, "tool_calls");
      }
      return say(res, r.model, DEV);
    }
    if (who === "writer") return say(res, r.model, WRITER);
    return say(res, r.model, "Hello! Ask me anything.");
  });
}).listen(port, "127.0.0.1");
