// Gotong UI tests. Run from this folder: npm ci && npx playwright install webkit chromium && npx playwright test
// global-setup.js builds gotong-server and starts one per project (iPhone,
// desktop) on a fresh data folder with a fake model, and global-teardown.js
// stops them. The two projects run at the same time, each on its own server.
// Nothing touches a real server.
import { defineConfig, devices } from "@playwright/test";

// Each project's test server. Port + 1 is that server's setup page; 8790-8793
// are signin.spec.js's own servers, 8794/8798/8799 the fakes.
export const PORTS = { iphone: 8795, desktop: 8780 };

export default defineConfig({
  testDir: "./tests",
  fullyParallel: false, // the tests in a file run in order (they build on the server's state)
  workers: 2, // one per project: each has its own server
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  reporter: [["list"]],
  globalSetup: "./global-setup.js",
  globalTeardown: "./global-teardown.js",
  use: {
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    // The app follows the system theme; tests use dark (the look most
    // screenshots were checked in). The light theme has its own test.
    colorScheme: "dark",
  },
  projects: [
    { name: "iphone", use: { ...devices["iPhone 13"], baseURL: `http://127.0.0.1:${PORTS.iphone}` } }, // WebKit, 390×664, touch
    { name: "desktop", use: { ...devices["Desktop Chrome"], viewport: { width: 1280, height: 800 }, baseURL: `http://127.0.0.1:${PORTS.desktop}` } },
  ],
});
