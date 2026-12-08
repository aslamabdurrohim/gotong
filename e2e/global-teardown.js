// Stops the test server and the fake model, and removes the data folder.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));

export default async function globalTeardown() {
  const file = path.join(here, ".run", "state.json");
  if (!fs.existsSync(file)) return;
  const { pids, data } = JSON.parse(fs.readFileSync(file, "utf8"));
  for (const pid of pids) { try { process.kill(pid); } catch { /* already gone */ } }
  fs.rmSync(data, { recursive: true, force: true });
  fs.rmSync(file);
}
