import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test as base, expect } from "@playwright/test";

const here = path.dirname(fileURLToPath(import.meta.url));
export const state = () => JSON.parse(fs.readFileSync(path.join(here, "..", ".run", "state.json"), "utf8"));

// `page` is logged in (device token in localStorage before the app loads).
export const test = base.extend({
  page: async ({ page }, use) => {
    const { token } = state();
    await page.addInitScript((t) => {
      localStorage.setItem("gotong.token", t);
      // Like a device that already ran its first setup check: tests see only
      // the health notice (the setup check tests remove this).
      if (!sessionStorage.getItem("e2e.firstRun")) localStorage.setItem("gotong.setupChecked", "1");
    }, token);
    await use(page);
  },
});
export { expect };

export const isPhone = (testInfo) => testInfo.project.name === "iphone";

// On the phone the sidebar is a slide-out menu: open it first.
export async function openMenu(page, testInfo) {
  if (isPhone(testInfo)) {
    const body = page.locator("body");
    if (/nav-open/.test((await body.getAttribute("class")) || "")) return; // already open
    await page.locator("#nav-btn").tap();
    // A tap right after a dialog closes is sometimes lost: try once more.
    if (!(await body.evaluate((b) => new Promise((ok) => setTimeout(() => ok(b.classList.contains("nav-open")), 1500))))) {
      await page.locator("#nav-btn").tap();
    }
    await expect(body).toHaveClass(/nav-open/);
  }
}

// tap on the phone (touch), click on desktop.
export async function press(locator, testInfo) {
  return isPhone(testInfo) ? locator.tap() : locator.click();
}

export async function send(page, text) {
  const box = page.locator("#composer textarea");
  await box.fill(text);
  await page.locator("#composer button[type=submit]").click();
}
