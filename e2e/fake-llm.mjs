// A fake OpenAI-compatible model server (like Ollama) for the UI tests.
// It streams one reply; "E2E create" makes the agent call create_agent.
import http from "node:http";

const port = Number(process.argv[2] || 8799);
const send = (res, model, delta, finish) => {
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const chunk = { id: "x", model, choices: [{ delta, finish_reason: finish }],
    usage: { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15, cost: 0.0001 } };
  res.end(`data: ${JSON.stringify(chunk)}\n\ndata: [DONE]\n\n`);
};

http.createServer((req, res) => {
  if (req.method === "GET") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ object: "list", data: [{ id: "fake", object: "model" }] }));
  }
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const r = JSON.parse(body || "{}");
    const last = r.messages?.at(-1) || {};
    const text = String(last.content || "");
    if (last.role === "tool") return send(res, r.model, { content: "Done: " + text.slice(0, 200) }, "stop");
    if (text.includes("E2E create")) {
      const args = { handle: "e2ebot", name: "E2E Bot", instructions: "You are @e2ebot, a test agent for the user.\nJob: answer test messages from the UI tests.\nRules: keep answers to one short line; never call tools.\nAnswer format: plain English.", model: "local/fake" };
      return send(res, r.model, { tool_calls: [{ index: 0, id: "c1", type: "function",
        function: { name: "builtin__create_agent", arguments: JSON.stringify(args) } }] }, "tool_calls");
    }
    if (text.includes("E2E ask")) return send(res, r.model, { content: "@you should I use **blue** or green?" }, "stop");
    return send(res, r.model, { content: "Hello from the fake model." }, "stop");
  });
}).listen(port, "127.0.0.1");
