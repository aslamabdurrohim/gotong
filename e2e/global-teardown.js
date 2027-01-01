// Stops the test servers and the fakes, and removes their data folders.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));

export default async function globalTeardown() {
  const file = path.join(here, ".run", "state.json");
  if (!fs.existsSync(file)) return;
  const { pids, servers = {} } = JSON.parse(fs.readFileSync(file, "utf8"));
  // SIGKILL: since #158 the server waits for agent work on SIGTERM (up to an
  // hour), and a test that fails can leave an agent waiting for approval.
  for (const pid of pids) { try { process.kill(pid, "SIGKILL"); } catch { /* already gone */ } }
  for (const sv of Object.values(servers)) {
    fs.rmSync(sv.data, { recursive: true, force: true });
    fs.rmSync(sv.codexHome, { recursive: true, force: true });
  }
  fs.rmSync(file);
}
