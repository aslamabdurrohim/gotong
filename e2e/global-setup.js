// Builds gotong-server from this checkout and starts one server per project
// (iPhone, desktop), each with a fresh data folder, a dummy OpenRouter key,
// a device token and the fake model. The two projects run at the same time,
// each against its own server; the fakes are shared (their state is kept
// per token or name).
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { PORTS } from "./playwright.config.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "..");
export const FAKE_PORT = 8799; // not 8796: the server's setup page uses its port + 1
export const TELEGRAM_PORT = 8798; // the fake Telegram Bot API
export const OAUTH_APP_PORT = 8794; // fake-oauth-app.mjs: an app with OAuth sign-in and an MCP server

async function waitFor(url, tries = 80) {
  for (let i = 0; i < tries; i++) {
    try { if ((await fetch(url)).ok) return; } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`${url} did not start`);
}

// A run that failed half-way may have left its server running.
function stopLeftovers() {
  const file = path.join(here, ".run", "state.json");
  if (!fs.existsSync(file)) return;
  for (const pid of JSON.parse(fs.readFileSync(file, "utf8")).pids || []) {
    try { process.kill(pid); } catch { /* gone */ }
  }
}

export default async function globalSetup() {
  stopLeftovers();
  try {
    await start();
  } catch (err) {
    stopLeftovers();
    throw err;
  }
}

async function start() {
  const bin = path.join(here, ".run", "gotong-server");
  fs.mkdirSync(path.dirname(bin), { recursive: true });
  if (!process.env.E2E_SKIP_BUILD) {
    execFileSync("bash", ["scripts/build-web.sh"], { cwd: root, stdio: "inherit" });
    execFileSync("go", ["build", "-o", bin, "./cmd/gotong-server"], { cwd: root, stdio: "inherit" });
  }
  const fakeLog = fs.openSync(path.join(here, ".run", "fake-llm.log"), "w");
  const fake = spawn(process.execPath, [path.join(here, "fake-llm.mjs"), String(FAKE_PORT)],
    { stdio: ["ignore", fakeLog, fakeLog] });
  const tg = spawn(process.execPath, [path.join(here, "fake-telegram.mjs"), String(TELEGRAM_PORT)],
    { stdio: ["ignore", fakeLog, fakeLog] });
  const oapp = spawn(process.execPath, [path.join(here, "fake-oauth-app.mjs"), String(OAUTH_APP_PORT)],
    { stdio: ["ignore", fakeLog, fakeLog] });
  const pids = [fake.pid, tg.pid, oapp.pid];
  const servers = {};
  const save = () => fs.writeFileSync(path.join(here, ".run", "state.json"), JSON.stringify({ servers, pids }));
  save();
  await waitFor(`http://127.0.0.1:${FAKE_PORT}/v1/models`);
  await Promise.all(Object.entries(PORTS).map(async ([name, port]) => {
    servers[name] = await startServer(bin, name, port, pids);
    save();
  }));
}

// startServer starts one throwaway server for a project and sets it up.
async function startServer(bin, name, port, pids) {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), `gotong-e2e-${name}-`));
  const codexHome = fs.mkdtempSync(path.join(os.tmpdir(), `gotong-e2e-codex-${name}-`));
  const env = { ...process.env, GOTONG_HOME: data, GOTONG_NO_UPDATE_CHECK: "1", // no GitHub calls in tests
    GOTONG_TELEGRAM_API: `http://127.0.0.1:${TELEGRAM_PORT}`, // bots talk to fake-telegram.mjs
    GOTONG_GITHUB_API: `http://127.0.0.1:${FAKE_PORT}`, // install_skills downloads from fake-llm.mjs
    GOTONG_TAVILY_URL: `http://127.0.0.1:${FAKE_PORT}/tavily`, // web_search uses fake-llm.mjs's fake Tavily
    GOTONG_ANTHROPIC_URL: `http://127.0.0.1:${FAKE_PORT}/anthropic`, // claude/… models use fake-llm.mjs's fake Anthropic
    GOTONG_PROVIDER_URL_OPENAI: `http://127.0.0.1:${FAKE_PORT}/oai/v1`, // the OpenAI provider uses fake-llm.mjs's fake
    GOTONG_MODELSDEV_URL: `http://127.0.0.1:${FAKE_PORT}/modelsdev.json`, // prices from a fake models.dev
    CODEX_HOME: codexHome }; // Gotong writes its Codex profile here, never in the real ~/.codex
  execFileSync(bin, ["set-key"], { env, input: "sk-or-v1-dummy-e2e-key\n" });
  const tokenOut = execFileSync(bin, ["token", "add", "e2e"], { env }).toString();
  const token = tokenOut.match(/gts_[0-9a-f]+/)?.[0];
  if (!token) throw new Error("no device token: " + tokenOut);

  const log = fs.openSync(path.join(here, ".run", `server-${name}.log`), "w");
  const server = spawn(bin, ["-addr", `127.0.0.1:${port}`], { env, stdio: ["ignore", log, log] });
  pids.push(server.pid);
  await waitFor(`http://127.0.0.1:${port}/healthz`);

  // All agents answer through the fake model.
  const rpc = async (m, ...args) => {
    const r = await fetch(`http://127.0.0.1:${port}/v1/rpc/${m}`, {
      method: "POST", headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
      body: JSON.stringify(args) });
    const j = await r.json();
    if (!r.ok) throw new Error(`${m}: ${JSON.stringify(j)}`);
    return j?.result ?? j;
  };
  await rpc("SetLocalModels", `http://127.0.0.1:${FAKE_PORT}/v1`);
  // Helper calls (a watcher's smart filter, chat summaries) go to the fake model too.
  await rpc("SetWebReadModel", "local/fake");
  // A new server has only @assistant; the tests also use a second agent.
  await rpc("SaveAgent", { id: "writer", handle: "writer", name: "Writer", model: "local/fake",
    systemPrompt: "You turn notes into clear, simple English." }, true);
  for (const a of (await rpc("Status")).agents) {
    await rpc("SaveAgent", { ...a, model: "local/fake", fallbacks: [] }, false);
  }
  // An MCP server, for the tool settings in the agent editor.
  const proj = path.join(data, "project");
  fs.mkdirSync(proj);
  await rpc("SaveMCPServer", "gotools", { command: bin, args: ["gotools", "-readonly", proj] }, true);
  return { token, data, codexHome, port };
}
