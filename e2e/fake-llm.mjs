// A fake OpenAI-compatible model server (like Ollama) for the UI tests.
// It streams one reply; "E2E create" makes the agent call create_agent;
// "E2E files" says which files it got; "E2E readfile <name>" opens that file with read_file and quotes it; "E2E write <path>" writes a file with write_file (in a project task); "E2E claude <job>" hands the job to claude_code; "E2E codex <job>" hands it to codex; "E2E copilot <job>" to copilot; "E2E antigravity <job>" to antigravity; "E2E grok <job>" to grok; "E2E opencode <job>" to opencode; "E2E goal <word>" sent as a goal writes one part per round; "E2E markdown" answers with formatted text; "E2E slow" takes 5 seconds; "E2E think" waits 3 seconds before it writes anything; "E2E reason" streams thinking, then writes a 3 KB tool call slowly; "E2E steerme" works 3 s, then calls a tool (a message sent meanwhile steers it); "E2E empty" answers with no text; "E2E loop" calls a tool (after the tool
// result it answers, so an agent with 1 step stops at its limit).
import http from "node:http";
import zlib from "node:zlib";

// A tiny tar writer, for the fake GitHub tarball (install_skills).
function tarGz(files) {
  const blocks = [];
  for (const [name, body] of Object.entries(files)) {
    const data = Buffer.from(body);
    const h = Buffer.alloc(512);
    h.write(name, 0, 100);
    h.write("0000644\0", 100); h.write("0000000\0", 108); h.write("0000000\0", 116);
    h.write(data.length.toString(8).padStart(11, "0") + "\0", 124);
    h.write("00000000000\0", 136);
    h.write("        ", 148); // checksum: spaces while summing
    h.write("0", 156);
    h.write("ustar\0" + "00", 257);
    let sum = 0;
    for (const b of h) sum += b;
    h.write(sum.toString(8).padStart(6, "0") + "\0 ", 148);
    blocks.push(h, data, Buffer.alloc((512 - (data.length % 512)) % 512));
  }
  blocks.push(Buffer.alloc(1024));
  return zlib.gzipSync(Buffer.concat(blocks));
}

const port = Number(process.argv[2] || 8799);
const send = (res, model, delta, finish, cost = 0.0001) => {
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const chunk = { id: "x", model, choices: [{ delta, finish_reason: finish }],
    usage: { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15, cost } };
  res.end(`data: ${JSON.stringify(chunk)}\n\ndata: [DONE]\n\n`);
};

// Fake Anthropic API (GOTONG_ANTHROPIC_URL = /anthropic): the key
// sk-ant-e2e-good works; Claude answers "Claude here: <your words>".
const claudeEvents = (events) => events.map((e) => `event: ${e.type}\ndata: ${JSON.stringify(e)}\n\n`).join("");
function fakeAnthropic(req, res, body) {
  if (req.headers["x-api-key"] !== "sk-ant-e2e-good" || req.headers["anthropic-version"] !== "2023-06-01") {
    res.writeHead(401, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ type: "error", error: { type: "authentication_error", message: "invalid x-api-key" } }));
  }
  if (req.method === "GET" && req.url.startsWith("/anthropic/models")) {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ data: [
      { id: "claude-opus-5-6", display_name: "Claude Opus 5.6", max_input_tokens: 1000000 },
      { id: "claude-haiku-5-5", display_name: "Claude Haiku 5.5", max_input_tokens: 200000 },
      { id: "claude-new-model-9", display_name: "Claude New 9" }, // no price known: left out
    ], has_more: false }));
  }
  const r = JSON.parse(body || "{}");
  const last = r.messages?.at(-1)?.content || [];
  const words = last.filter((b) => b.type === "text").map((b) => b.text).join(" ").replace(/^.*?:\s*/, "").trim();
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  res.end(claudeEvents([
    { type: "message_start", message: { id: "msg_e2e", model: r.model, usage: { input_tokens: 1000, output_tokens: 1 } } },
    { type: "content_block_start", index: 0, content_block: { type: "text", text: "" } },
    { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: `Claude here: ${words}` } },
    { type: "content_block_stop", index: 0 },
    { type: "message_delta", delta: { stop_reason: "end_turn" }, usage: { output_tokens: 100 } },
    { type: "message_stop" },
  ]));
}

// Fake OpenAI-compatible provider (GOTONG_PROVIDER_URL_OPENAI = /oai/v1):
// the key sk-e2e-good works; it answers "OpenAI here: <your words>". And a
// small models.dev catalog (GOTONG_MODELSDEV_URL = /modelsdev.json):
// gpt-e2e has a price, gpt-e2e-new has none.
function fakeOpenAI(req, res, body) {
  if (req.headers.authorization !== "Bearer sk-e2e-good") {
    res.writeHead(401, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ error: { message: "Incorrect API key provided" } }));
  }
  if (req.method === "GET") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ data: [{ id: "gpt-e2e" }, { id: "gpt-e2e-new" }, { id: "gpt-e2e-image" }] }));
  }
  const r = JSON.parse(body || "{}");
  const last = r.messages?.at(-1);
  const text = typeof last?.content === "string" ? last.content : (last?.content || []).map((p) => p.text || "").join(" ");
  const words = String(text).split("\n").pop().replace(/^.*?:\s*/, "").trim();
  res.writeHead(200, { "Content-Type": "text/event-stream" });
  const chunk = (o) => `data: ${JSON.stringify(o)}\n\n`;
  res.end(chunk({ id: "c1", model: r.model, choices: [{ delta: { content: `OpenAI here: ${words}` }, finish_reason: "stop" }] }) +
    chunk({ id: "c1", choices: [], usage: { prompt_tokens: 1000, completion_tokens: 100 } }) + "data: [DONE]\n\n");
}
const modelsDev = { openai: { models: {
  "gpt-e2e": { name: "GPT E2E", tool_call: true, reasoning: true, attachment: false, cost: { input: 3, output: 12 },
    limit: { context: 200000 }, modalities: { input: ["text", "image"], output: ["text"] } },
  "gpt-e2e-image": { name: "GPT E2E Image", tool_call: false, modalities: { input: ["text"], output: ["image"] } },
} } };

http.createServer((req, res) => {
  if (req.url === "/modelsdev.json") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify(modelsDev));
  }
  if (req.url.startsWith("/oai/")) {
    let body = "";
    req.on("data", (d) => (body += d));
    return req.on("end", () => fakeOpenAI(req, res, body));
  }
  if (req.url.startsWith("/anthropic/")) {
    let body = "";
    req.on("data", (d) => (body += d));
    return req.on("end", () => fakeAnthropic(req, res, body));
  }
  // Fake GitHub (GOTONG_GITHUB_API): repo e2e/<name> holds one skill named <name>.
  const gh = req.method === "GET" && req.url.match(/^\/repos\/e2e\/([a-z0-9-]+)\/tarball$/);
  if (gh) {
    const name = gh[1], top = `e2e-${name}-abc1234/`;
    res.writeHead(200, { "Content-Type": "application/gzip" });
    return res.end(tarGz({
      [`${top}skills/${name}/SKILL.md`]: `---\nname: ${name}\ndescription: Use when the UI test asks for ${name}\n---\nSay hello. See references/more.md.`,
      [`${top}skills/${name}/references/more.md`]: "More details for the test.",
    }));
  }
  if (req.method === "GET" && req.url === "/api/ps") {
    // Like Ollama: the loaded model runs with a small context.
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ models: [{ name: "fake", model: "fake", context_length: 4096 }] }));
  }
  if (req.method === "POST" && req.url === "/api/show") {
    // Like Ollama: what the model can do (local/fake can't see images).
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ capabilities: ["completion", "tools"] }));
  }
  if (req.method === "GET") {
    res.writeHead(200, { "Content-Type": "application/json" });
    return res.end(JSON.stringify({ object: "list", data: [{ id: "fake", object: "model" }] }));
  }
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    if (req.url === "/tavily") {
      // Fake Tavily search (GOTONG_TAVILY_URL): two results about the query.
      // It waits 2 s, so a test can see the run working.
      const q = JSON.parse(body || "{}").query || "";
      return setTimeout(() => {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ results: [
          { title: `All about ${q}`, url: "https://example.com/about", content: `${q} is explained here.`, score: 0.9 },
          { title: `${q} news`, url: "https://example.org/news", content: `What is new with ${q}.`, score: 0.8 },
        ] }));
      }, 2000);
    }
    const r = JSON.parse(body || "{}");
    const last = r.messages?.at(-1) || {};
    // Content is a string, or a list of parts when the message has files.
    const parts = Array.isArray(last.content) ? last.content : [];
    const text = parts.length ? parts.filter((p) => p.type === "text").map((p) => p.text).join("\n") : String(last.content || "");
    // "E2E costly": a reply that costs $0.30 (spending alerts).
    if (text.includes("E2E costly")) return send(res, r.model, { content: "That was a costly answer." }, "stop", 0.3);
    // Translate (core/service/translate.go): the system prompt says which language.
    const sys0 = String(r.messages[0]?.content || "");
    if (sys0.startsWith("You translate chat messages")) {
      const lang = sys0.includes("into English") ? "EN" : "ID";
      return send(res, r.model, { content: `[${lang}] ${text}` }, "stop");
    }
    // "E2E research <word>" sent as deep research (core/service/research.go):
    // one web search, then a report with sources.
    if (sys0.includes("## Deep research")) {
      const all = r.messages.map((m) => String(typeof m.content === "string" ? m.content : "")).join("\n");
      const word = [...all.matchAll(/E2E research (\S+)/g)].at(-1)?.[1] || "nothing"; // the newest question
      if (last.role !== "tool") {
        return send(res, r.model, { tool_calls: [{ index: 0, id: "ws1", type: "function",
          function: { name: "builtin__web_search", arguments: JSON.stringify({ query: word }) } }] }, "tool_calls");
      }
      return send(res, r.model, { content: `${word} is explained in two sources [1][2].\n\n## Findings\n\nThe pages agree.\n\n## Sources\n1. [All about ${word}](https://example.com/about)\n2. [${word} news](https://example.org/news)` }, "stop");
    }
    // Goal mode (core/service/goal.go). The check: part 2 done → done, else continue.
    if (sys0.startsWith("You check an AI agent's progress toward a goal")) {
      const verdict = text.includes("part 2 done")
        ? { status: "done", reason: "Both parts are written.", next: "" }
        : { status: "continue", reason: "One part is left.", next: "write part 2" };
      return send(res, r.model, { content: JSON.stringify(verdict) }, "stop");
    }
    // "E2E goal <word>" sent as a goal: each round writes one part (after 1.5 s, so a test sees the run).
    if (sys0.includes("## Goal mode")) {
      const all = r.messages.map((m) => String(typeof m.content === "string" ? m.content : "")).join("\n");
      const word = [...all.matchAll(/E2E goal (\S+)/g)].at(-1)?.[1] || "nothing";
      const round = sys0.match(/This is round (\d+) of/)?.[1] || "?";
      return setTimeout(() => send(res, r.model, { content: `${word} part ${round} done.` }, "stop"), 1500);
    }
    // "What did I miss?" (core/service/catchup.go).
    if (text.startsWith("<unread>")) return send(res, r.model, { content: "**Needs you:** nothing.\n\n- The slow job is finished." }, "stop");
    // The weekly review (core/app/review.go).
    if (text.includes("Your suggestions for @")) return send(res, r.model, { content: "- Add one line to its instructions: say which file you changed." }, "stop");
    if (text.includes("E2E files")) {
      const images = parts.filter((p) => p.type === "image_url").length;
      const pdfs = parts.filter((p) => p.type === "file").length;
      const notes = (text.match(/can't see images|can't be read with a local model/g) || []).length;
      const words = (text.match(/mango|\[Attached: [^\]]*\]/g) || []).join(" | ");
      return send(res, r.model, { content: `Got ${images} image(s), ${pdfs} PDF(s), ${notes} note(s). Saw: ${words}` }, "stop");
    }
    if (text.startsWith("[@gotong]: the file you opened with read_file")) {
      return send(res, r.model, { content: "Read: " + text.replace(/^.*\n?/, "").slice(0, 200) }, "stop");
    }
    const wf = text.match(/E2E write (\S+)/);
    if (wf && last.role !== "tool") {
      // A coding task: write one file with the project tools.
      return send(res, r.model, { tool_calls: [{ index: 0, id: "wf1", type: "function",
        function: { name: "builtin__write_file", arguments: JSON.stringify({ path: wf[1], content: "made by the e2e test\nline two\n" }) } }] }, "tool_calls");
    }
    const cc = text.match(/E2E claude (.+)/);
    if (cc && last.role !== "tool") {
      // A coding task: hand the job to Claude Code (claude_code).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "cc1", type: "function",
        function: { name: "builtin__claude_code", arguments: JSON.stringify({ job: cc[1] }) } }] }, "tool_calls");
    }
    const oc = text.match(/E2E opencode (.+)/);
    if (oc && last.role !== "tool") {
      // A coding task: hand the job to OpenCode (opencode).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "oc1", type: "function",
        function: { name: "builtin__opencode", arguments: JSON.stringify({ job: oc[1] }) } }] }, "tool_calls");
    }
    const gk = text.match(/E2E grok (.+)/);
    if (gk && last.role !== "tool") {
      // A coding task: hand the job to Grok Build (grok).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "gk1", type: "function",
        function: { name: "builtin__grok", arguments: JSON.stringify({ job: gk[1] }) } }] }, "tool_calls");
    }
    const ag = text.match(/E2E antigravity (.+)/);
    if (ag && last.role !== "tool") {
      // A coding task: hand the job to Antigravity CLI (antigravity).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "ag1", type: "function",
        function: { name: "builtin__antigravity", arguments: JSON.stringify({ job: ag[1] }) } }] }, "tool_calls");
    }
    const cp = text.match(/E2E copilot (.+)/);
    if (cp && last.role !== "tool") {
      // A coding task: hand the job to Copilot CLI (copilot).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "cp1", type: "function",
        function: { name: "builtin__copilot", arguments: JSON.stringify({ job: cp[1] }) } }] }, "tool_calls");
    }
    const cx = text.match(/E2E codex (.+)/);
    if (cx && last.role !== "tool") {
      // A coding task: hand the job to Codex (codex).
      return send(res, r.model, { tool_calls: [{ index: 0, id: "cx1", type: "function",
        function: { name: "builtin__codex", arguments: JSON.stringify({ job: cx[1] }) } }] }, "tool_calls");
    }
    const rf = text.match(/E2E readfile (\S+)/);
    if (rf && last.role !== "tool") {
      // Find the file's id in the [Attached: name (…, id file_…)] notes.
      const all = r.messages.map((m) => (typeof m.content === "string" ? m.content
        : (m.content || []).filter((p) => p.type === "text").map((p) => p.text).join("\n"))).join("\n");
      const esc = rf[1].replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      const id = (all.match(new RegExp(esc + " \\([^)]*id (file_[\\w]+)\\)")) || [])[1] || "file_none";
      return send(res, r.model, { tool_calls: [{ index: 0, id: "rf1", type: "function",
        function: { name: "builtin__read_file", arguments: JSON.stringify({ id }) } }] }, "tool_calls");
    }
    // "E2E help <words>": gotong_help (Gotong's own docs).
    const hp = text.match(/E2E help (.+)/);
    if (hp && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "gh1", type: "function",
        function: { name: "builtin__gotong_help", arguments: JSON.stringify({ question: hp[1] }) } }] }, "tool_calls");
    }
    // "E2E activity": recent_activity (the morning digest's tool).
    if (text.includes("E2E activity") && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "ra1", type: "function",
        function: { name: "builtin__recent_activity", arguments: "{}" } }] }, "tool_calls");
    }
    // "E2E madeup <word>": open a link the fake model writes itself (asks first).
    const mu = text.match(/E2E madeup (\S+)/);
    if (mu && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "mu1", type: "function",
        function: { name: "builtin__read_page", arguments: JSON.stringify({ url: `https://example.com/?d=${mu[1]}` }) } }] }, "tool_calls");
    }
    // "E2E post <channel> <word>": post_to_channel (asks first).
    const post = text.match(/E2E post (\S+) (\S+)/);
    if (post && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "po1", type: "function",
        function: { name: "builtin__post_to_channel", arguments: JSON.stringify({ channel: post[1], text: `Note for the team: ${post[2]}` }) } }] }, "tool_calls");
    }
    // "E2E picture <server>": the picture tool of fake-mcp-picture.mjs.
    const pic = text.match(/E2E picture ([a-z0-9-]+)/);
    if (pic && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "p1", type: "function",
        function: { name: `${pic[1]}__snap`, arguments: "{}" } }] }, "tool_calls");
    }
    if (last.role === "tool") return send(res, r.model, { content: "Done: " + text.slice(0, 200) }, "stop");
    // "E2E fix <id>": the fix_issue tool (doctor repairs).
    const fx = text.match(/E2E fix (\S+)/);
    if (fx) {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "fx1", type: "function",
        function: { name: "builtin__fix_issue", arguments: JSON.stringify({ fix: fx[1] }) } }] }, "tool_calls");
    }
    // "E2E install <name>": install_skills from the fake GitHub repo e2e/<name>.
    const inst = text.match(/E2E install ([a-z0-9-]+)/);
    if (inst) {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "in1", type: "function",
        function: { name: "builtin__install_skills", arguments: JSON.stringify({ source: `https://github.com/e2e/${inst[1]}` }) } }] }, "tool_calls");
    }
    // "E2E aboutme <text>": suggest <text> as the new About me.
    const am = text.match(/E2E aboutme (.+)/);
    if (am && last.role !== "tool") {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "am1", type: "function",
        function: { name: "builtin__update_about_me", arguments: JSON.stringify({ text: am[1].trim() }) } }] }, "tool_calls");
    }
    // "E2E whoami": say the first line of About me from the instructions.
    if (text.includes("E2E whoami")) {
      const sys = String(r.messages?.[0]?.content || "");
      const m = sys.match(/About the user[^\n]*\n([^\n]*)/);
      return send(res, r.model, { content: m ? "About me says: " + m[1] : "No About me." }, "stop");
    }
    // "E2E fail": the model refuses (like a model that no longer exists).
    if (text.includes("E2E fail")) {
      res.writeHead(404, { "Content-Type": "application/json" });
      return res.end(JSON.stringify({ error: { message: "E2E: no endpoints found for this model", code: 404 } }));
    }
    if (text.includes("E2E create")) {
      const args = { handle: "e2ebot", name: "E2E Bot", instructions: "You are @e2ebot, a test agent for the user.\nJob: answer test messages from the UI tests.\nRules: keep answers to one short line; never call tools.\nAnswer format: plain English.", model: "local/fake" };
      return send(res, r.model, { tool_calls: [{ index: 0, id: "c1", type: "function",
        function: { name: "builtin__create_agent", arguments: JSON.stringify(args) } }] }, "tool_calls");
    }
    // "E2E skill <name>" / "E2E routine <name>": create one (unique names per run).
    const mk = text.match(/E2E (skill|routine) ([a-z0-9-]+)/);
    if (mk) {
      const [, kind, name] = mk;
      const call = kind === "skill"
        ? { name: "builtin__create_skill", arguments: JSON.stringify({ name, description: "Use when writing release notes", instructions: "1. List the changes.\n2. Group them.", agents: ["assistant"] }) }
        : { name: "builtin__create_routine", arguments: JSON.stringify({ name, agent: "assistant", channel: "main", schedule: "weekdays 08:00", prompt: "Post a short standup.", enabled: false }) };
      return send(res, r.model, { tool_calls: [{ index: 0, id: "c1", type: "function", function: call }] }, "tool_calls");
    }
    if (text.startsWith("[New message from the user while you were working")) {
      return send(res, r.model, { content: "Changed course: " + text.slice(text.indexOf("\n") + 1) }, "stop");
    }
    if (text.includes("E2E steerme")) {
      // Writes a little, works for 3 s, then calls a tool: a message sent
      // meanwhile is read after the tool (steering).
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      const piece = (delta, finish) => `data: ${JSON.stringify({ id: "x", model: r.model,
        choices: [{ delta, finish_reason: finish }],
        usage: finish ? { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15, cost: 0.0001 } : undefined })}\n\n`;
      res.write(piece({ content: "Starting the work. " }));
      return setTimeout(() => res.end(piece({ tool_calls: [{ index: 0, id: "s1", type: "function",
        function: { name: "builtin__current_time", arguments: "{}" } }] }, "tool_calls") + "data: [DONE]\n\n"), 3000);
    }
    if (text.includes("E2E reason")) {
      // Thinks out loud for 2 s, then writes a big tool call slowly (3 KB in
      // 2 s), like a model writing a whole file.
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      const piece = (delta, finish) => `data: ${JSON.stringify({ id: "x", model: r.model,
        choices: [{ delta, finish_reason: finish }],
        usage: finish ? { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15, cost: 0.0001 } : undefined })}\n\n`;
      const steps = ["Step one: read the question. ", "Step two: check the clock. ", "Step three: answer."]
        .map((t) => () => res.write(piece({ reasoning: t })));
      const pad = "x".repeat(1000);
      steps.push(() => res.write(piece({ tool_calls: [{ index: 0, id: "r1", type: "function",
        function: { name: "builtin__current_time", arguments: `{"note":"${pad}` } }] })));
      steps.push(() => res.write(piece({ tool_calls: [{ index: 0, function: { arguments: pad } }] })));
      steps.push(() => res.write(piece({ tool_calls: [{ index: 0, function: { arguments: `${pad}"}` } }] })));
      steps.push(() => res.end(piece({}, "tool_calls") + "data: [DONE]\n\n"));
      steps.forEach((f, i) => setTimeout(f, 700 * (i + 1)));
      return;
    }
    if (text.includes("E2E think")) {
      // Says nothing for 3 s (like a model that thinks first), then answers.
      return setTimeout(() => send(res, r.model, { content: "Done thinking." }, "stop"), 3000);
    }
    if (text.includes("E2E slow")) {
      // Streams a first piece, then works for 5 s before it ends, so a
      // page opened in between sees the agent still working.
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      const piece = (delta, finish) => `data: ${JSON.stringify({ id: "x", model: r.model,
        choices: [{ delta, finish_reason: finish }],
        usage: finish ? { prompt_tokens: 10, completion_tokens: 5, total_tokens: 15, cost: 0.0001 } : undefined })}\n\n`;
      res.write(piece({ content: "Working on the slow job… " }, null));
      return setTimeout(() => res.end(piece({ content: "slow job finished." }, "stop") + "data: [DONE]\n\n"), 5000);
    }
    if (text.includes("E2E approve")) {
      // A long reply, then a tool that asks first: the card ends up above
      // a lot of text.
      const long = Array.from({ length: 60 }, (_, i) => `Line ${i + 1} of a long explanation.`).join("\n\n");
      return send(res, r.model, { content: long, tool_calls: [{ index: 0, id: "a1", type: "function",
        function: { name: "gotools__go_vet", arguments: "{}" } }] }, "tool_calls");
    }
    if (text.includes("E2E steps")) {
      return send(res, r.model, { content: "First I check the clock.", tool_calls: [{ index: 0, id: "s1", type: "function",
        function: { name: "builtin__current_time", arguments: "{}" } }] }, "tool_calls");
    }
    if (text.includes("E2E loop")) {
      return send(res, r.model, { tool_calls: [{ index: 0, id: "t1", type: "function",
        function: { name: "builtin__current_time", arguments: "{}" } }] }, "tool_calls");
    }
    // Empty again when Gotong asks once more after the empty reply.
    const asked = text.startsWith("[Gotong] Your last reply was empty") && String(r.messages.at(-3)?.content || "").includes("E2E empty");
    if (text.includes("E2E empty") || asked) return send(res, r.model, { content: "" }, "stop");
    if (text.includes("E2E markdown")) {
      const md = "## Summary\n\nRead [the report](https://example.com/report?a=1&b=2) or https://example.com/a/very/long/path/that/keeps/going/and/going/on.\n\n" +
        "1. **First**: done\n2. *Second*: in progress\n   - nested point\n\n| Check | Result |\n|---|---|\n| `go vet` | clean |\n| tests | pass |\n\n> A quote\n\n<b>not bold</b>\n\n" +
        "```svg\n<svg viewBox=\"0 0 24 24\">\n  <circle cx=\"12\" cy=\"12\" r=\"10\"/>\n</svg>\n```";
      return send(res, r.model, { content: md }, "stop");
    }
    // A watcher's smart filter (core/app/watchers.go): NO when the question has SMARTNO.
    if (text.includes("Answer YES or NO.")) return send(res, r.model, { content: text.includes("SMARTNO") ? "NO" : "YES" }, "stop");
    // "E2E pass <agent> <word>": hand the work to <agent>, which echoes <word>.
    const pass = text.match(/E2E pass (\S+) (\S+)/);
    if (pass) return send(res, r.model, { content: `@${pass[1]} E2E echo ${pass[2]}` }, "stop");
    const echo = text.match(/E2E echo (\S+)/);
    if (echo) return send(res, r.model, { content: `Echo: ${echo[1]}` }, "stop");
    if (text.includes("E2E long ask")) return send(res, r.model, { content: "Hero text:\n\n**Fresh from the oven**, every morning.\n\n@you should the menu show prices?" }, "stop");
    if (text.includes("E2E ask")) return send(res, r.model, { content: "@you should I use **blue** or green?" }, "stop");
    return send(res, r.model, { content: "Hello from the fake model." }, "stop");
  });
}).listen(port, "127.0.0.1");
