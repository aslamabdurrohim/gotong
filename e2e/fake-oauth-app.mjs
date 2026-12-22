// A fake app with OAuth sign-in and an MCP server, for the "Connect an app"
// UI tests (like Notion or Todoist, but local). Its sign-in page approves at
// once and sends the browser back to Gotong. The MCP server answers only with
// a token from the sign-in, and has one tool: hello.
import crypto from "node:crypto";
import http from "node:http";

const port = Number(process.argv[2] || 8794);
const base = `http://127.0.0.1:${port}`;
const clients = new Map(); // client id → redirect URIs
const codes = new Map(); // code → PKCE challenge
const access = new Set(), refresh = new Set();
let n = 0;

const json = (res, code, v, headers = {}) => {
  res.writeHead(code, { "Content-Type": "application/json", ...headers });
  res.end(JSON.stringify(v));
};
const body = (req) => new Promise((ok) => { let b = ""; req.on("data", (c) => { b += c; }); req.on("end", () => ok(b)); });

http.createServer(async (req, res) => {
  const u = new URL(req.url, base);
  if (u.pathname === "/.well-known/oauth-protected-resource/mcp") {
    return json(res, 200, { resource: `${base}/mcp`, authorization_servers: [base] });
  }
  if (u.pathname === "/.well-known/oauth-authorization-server") {
    return json(res, 200, { issuer: base, authorization_endpoint: `${base}/authorize`, token_endpoint: `${base}/token`,
      registration_endpoint: `${base}/register`, code_challenge_methods_supported: ["S256"],
      response_types_supported: ["code"], grant_types_supported: ["authorization_code", "refresh_token"] });
  }
  if (u.pathname === "/register" && req.method === "POST") {
    const m = JSON.parse((await body(req)) || "{}");
    const id = `client-${++n}`;
    clients.set(id, m.redirect_uris || []);
    return json(res, 201, { client_id: id, redirect_uris: m.redirect_uris });
  }
  if (u.pathname === "/authorize") {
    const q = u.searchParams;
    const uris = clients.get(q.get("client_id")) || [];
    if (uris[0] !== q.get("redirect_uri") || q.get("code_challenge_method") !== "S256") {
      res.writeHead(400);
      return res.end("bad client or redirect");
    }
    const code = `code-${++n}`;
    codes.set(code, q.get("code_challenge"));
    const back = new URL(q.get("redirect_uri"));
    back.searchParams.set("code", code);
    back.searchParams.set("state", q.get("state"));
    res.writeHead(302, { Location: back.toString() });
    return res.end();
  }
  if (u.pathname === "/token" && req.method === "POST") {
    const f = new URLSearchParams(await body(req));
    if (f.get("grant_type") === "authorization_code") {
      const challenge = codes.get(f.get("code"));
      codes.delete(f.get("code"));
      const sum = crypto.createHash("sha256").update(f.get("code_verifier") || "").digest("base64url");
      if (!challenge || sum !== challenge) return json(res, 400, { error: "invalid_grant" });
    } else if (f.get("grant_type") === "refresh_token") {
      if (!refresh.delete(f.get("refresh_token"))) return json(res, 400, { error: "invalid_grant" });
    } else {
      return json(res, 400, { error: "unsupported_grant_type" });
    }
    const at = `access-${++n}`, rt = `refresh-${n}`;
    access.add(at);
    refresh.add(rt);
    return json(res, 200, { access_token: at, refresh_token: rt, token_type: "Bearer", expires_in: 3600 });
  }
  if (u.pathname === "/mcp") {
    const tok = (req.headers.authorization || "").replace(/^Bearer /, "");
    if (!access.has(tok)) {
      res.writeHead(401, { "WWW-Authenticate": `Bearer resource_metadata="${base}/.well-known/oauth-protected-resource/mcp"` });
      return res.end("sign in first");
    }
    if (req.method !== "POST") {
      res.writeHead(req.method === "DELETE" ? 200 : 405);
      return res.end();
    }
    const msg = JSON.parse((await body(req)) || "{}");
    if (msg.id === undefined) { // a notification
      res.writeHead(202);
      return res.end();
    }
    const reply = (result) => json(res, 200, { jsonrpc: "2.0", id: msg.id, result });
    switch (msg.method) {
      case "initialize":
        return reply({ protocolVersion: msg.params?.protocolVersion || "2025-06-18",
          capabilities: { tools: {} }, serverInfo: { name: "fake-app", version: "1" } });
      case "tools/list":
        return reply({ tools: [{ name: "hello", description: "Says hello.", inputSchema: { type: "object", properties: {} } }] });
      case "tools/call":
        return reply({ content: [{ type: "text", text: "hello from the fake app" }] });
      default:
        return json(res, 200, { jsonrpc: "2.0", id: msg.id, error: { code: -32601, message: "no such method" } });
    }
  }
  res.writeHead(404);
  res.end();
}).listen(port, "127.0.0.1");
