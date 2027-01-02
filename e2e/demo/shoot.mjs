// Makes docs/screenshot.png: a throwaway gotong-server with demo agents and
// the scripted model (demo-llm.mjs), one message in #website, and a desktop
// browser screenshot. Run it with scripts/readme-screenshot.sh.
import { spawn, execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { chromium } from "@playwright/test";

const here = path.dirname(new URL(import.meta.url).pathname);
const root = path.resolve(here, "../..");
const bin = process.argv[2];
const out = process.argv[3] || path.join(root, "docs", "screenshot.png");
const PORT = 18961, LLM = 18962;
const data = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-demo-"));
const env = { ...process.env, GOTONG_HOME: data, GOTONG_NO_UPDATE_CHECK: "1", OPENROUTER_API_KEY: "", TAVILY_API_KEY: "" };
const procs = [];
const stop = () => procs.forEach((p) => p.kill());
process.on("exit", stop);

const waitFor = async (url) => {
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(url)).ok) return; } catch { /* not yet */ }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error("not up: " + url);
};

// Local models only: no OpenRouter key is needed for the demo.
fs.writeFileSync(path.join(data, "settings.json"), JSON.stringify({ localModelsUrl: `http://127.0.0.1:${LLM}/v1` }));
const token = execFileSync(bin, ["token", "add", "demo"], { env }).toString().match(/gts_[0-9a-f]+/)[0];
procs.push(spawn(process.execPath, [path.join(here, "demo-llm.mjs"), String(LLM)], { stdio: "ignore" }));
procs.push(spawn(bin, ["-addr", `127.0.0.1:${PORT}`, "-admin-addr", `127.0.0.1:${PORT + 2}`, "-backup-keep", "0"], { env, stdio: "ignore" }));
await waitFor(`http://127.0.0.1:${LLM}/v1/models`);
await waitFor(`http://127.0.0.1:${PORT}/healthz`);

const rpc = async (m, ...args) => {
  const r = await fetch(`http://127.0.0.1:${PORT}/v1/rpc/${m}`, { method: "POST",
    headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" }, body: JSON.stringify(args) });
  const j = await r.json();
  if (!r.ok) throw new Error(`${m}: ${j.error}`);
  return j.result;
};
const have = (await rpc("Status")).agents;
for (const a of have) await rpc("SaveAgent", { ...a, model: `local/${a.handle === "writer" ? "writer" : "assistant"}`, fallbacks: [] }, false);
for (const [handle, name, color, prompt] of [
  ["pm", "Product manager", "amber", "You plan the work and hand parts to the team."],
  ["dev", "Developer", "blue", "You build web pages."],
  ["writer", "Writer", "pink", "You write clear, warm text."],
]) {
  if (have.some((a) => a.handle === handle)) continue;
  await rpc("SaveAgent", { handle, name, color, systemPrompt: prompt, model: `local/${handle}`, useTools: true,
    toolPolicy: { builtin__remember: "auto" } }, true);
}
// Everyone in the story is a member of #website, so they can answer each other.
const ch = await rpc("CreateChannelWith", "website", "pm", ["pm", "dev", "writer"]);

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2, colorScheme: "dark" });
await page.addInitScript((t) => localStorage.setItem("gotong.token", t), token);
await page.goto(`http://127.0.0.1:${PORT}/`);
await page.locator("#channels li", { hasText: "website" }).click();
await page.locator("#composer textarea").fill("We need a landing page for my bakery, Roti Hangat. Can you plan it with the team?");
await page.locator("#composer button[type=submit]").click();
await page.locator(".msg.agent", { hasText: "should the menu show prices" }).waitFor({ timeout: 30000 });
await page.waitForTimeout(800);
await page.mouse.move(1270, 10); // no hover buttons in the picture
await page.screenshot({ path: out });
console.log(`wrote ${out} (channel ${ch.name})`);
await browser.close();
stop();
fs.rmSync(data, { recursive: true, force: true });
