// Gotong UI tests. Run from this folder: npm ci && npx playwright install webkit chromium && npx playwright test
// global-setup.js builds gotong-server, starts it on a fresh data folder with
// a fake model, and global-teardown.js stops it. Nothing touches a real server.
import { defineConfig, devices } from "@playwright/test";

export const PORT = 8795;

export default defineConfig({
  testDir: "./tests",
  fullyParallel: false,
  workers: 1, // one shared server
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  reporter: [["list"]],
  globalSetup: "./global-setup.js",
  globalTeardown: "./global-teardown.js",
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    // The app follows the system theme; tests use dark (the look most
    // screenshots were checked in). The light theme has its own test.
    colorScheme: "dark",
  },
  projects: [
    { name: "iphone", use: { ...devices["iPhone 13"] } },          // WebKit, 390×664, touch
    { name: "desktop", use: { ...devices["Desktop Chrome"], viewport: { width: 1280, height: 800 } } },
  ],
});
