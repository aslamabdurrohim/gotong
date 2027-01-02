import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test as base, expect } from "@playwright/test";

const here = path.dirname(fileURLToPath(import.meta.url));
// state is the running test's server: its token, data folder, Codex home
// and port (each project has its own server).
export const state = () => {
  const all = JSON.parse(fs.readFileSync(path.join(here, "..", ".run", "state.json"), "utf8"));
  return all.servers[base.info().project.name];
};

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

// openFoot opens "routines" (Scheduled), "skills", "mcp" (Tools), "library"
// (Files) or "usage" from the row at the bottom of the side menu.
export async function openFoot(page, name, testInfo) {
  await openMenu(page, testInfo);
  await press(page.locator(`.side-foot #${name}-btn`), testInfo);
}

// tap on the phone (touch), click on desktop.
export async function press(locator, testInfo) {
  return isPhone(testInfo) ? locator.tap() : locator.click();
}

// msgAction uses one of a message's buttons ("pin", "edit", "save", …): on a
// computer they show when you point at the message, on the phone behind "…".
export async function msgAction(msg, act, testInfo) {
  if (isPhone(testInfo)) await msg.locator(".msg-more").tap();
  else await msg.hover();
  await press(msg.locator(`.msg-actions [data-act="${act}"]`), testInfo);
}

// replyInThread opens a message's thread: under the message you point at on
// a computer, in "…" on the phone. openReactions does the same for the smiley.
export async function replyInThread(msg, testInfo) {
  if (isPhone(testInfo)) return msgAction(msg, "reply", testInfo);
  await msg.hover();
  await msg.locator(".thread-links .reply").click();
}
export async function openReactions(msg, testInfo) {
  if (isPhone(testInfo)) return msgAction(msg, "add-reaction", testInfo);
  await msg.hover();
  await msg.locator('[data-act="react"]').click();
}

export async function send(page, text) {
  const box = page.locator("#composer textarea");
  await box.fill(text);
  await page.locator("#composer button[type=submit]").click();
}

// openSettings opens Settings at one group ("general", "models", "skills",
// "coding", "server"): the phone shows the group list first, a computer the
// list beside a group; both take a tap on the group.
export async function openSettings(page, testInfo, group) {
  await press(page.locator("#settings-btn"), testInfo);
  await press(page.locator(`.set-nav-item[data-group="${group}"]`), testInfo);
  await expect(page.locator(`.set-group[data-group="${group}"]`)).toBeVisible();
}

// settingsGroup moves to another group while Settings is open (on the phone
// through the group list).
export async function settingsGroup(page, testInfo, group) {
  const back = page.locator("#settings-back");
  if (await back.isVisible()) await press(back, testInfo);
  await press(page.locator(`.set-nav-item[data-group="${group}"]`), testInfo);
  await expect(page.locator(`.set-group[data-group="${group}"]`)).toBeVisible();
}

// addMembers adds agents (default: @assistant) in the new-channel dialog,
// for tests about other things that mention them in the new channel.
export async function addMembers(page, ...handles) {
  const box = page.locator("#new-channel-members");
  for (const h of handles.length ? handles : ["assistant"]) {
    if (await box.locator(".member-name", { hasText: new RegExp(`^@${h}$`) }).count()) continue; // the default agent
    await box.locator(".member-add-btn").click();
    await box.getByRole("button", { name: `Add @${h}`, exact: true }).click();
  }
}
