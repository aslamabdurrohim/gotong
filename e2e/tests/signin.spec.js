// Sign-in (owner login): set up a username and password, turn on 2FA, sign
// in from a new browser, and "Confirm it's you" before a risky action.
// These tests start their own throwaway server (sign-in is never turned on
// on the shared test server), on a port of their own per project.
import { execFileSync, spawn } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test, expect } from "@playwright/test";
import { isPhone, openMenu, openSettings, press } from "./helpers.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const bin = path.join(here, "..", ".run", "gotong-server");
const PASSWORD = "correct horse battery staple";

// totp is the RFC 6238 code (SHA-1, 6 digits, 30 s) for a base32 secret,
// `ahead` steps from now.
function totp(secret, ahead = 0) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = "";
  for (const c of secret.replace(/[\s=]/g, "").toUpperCase()) bits += alphabet.indexOf(c).toString(2).padStart(5, "0");
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + ahead));
  const h = crypto.createHmac("sha1", key).update(msg).digest();
  const o = h[h.length - 1] & 15;
  return String((h.readUInt32BE(o) & 0x7fffffff) % 1e6).padStart(6, "0");
}

async function waitFor(url) {
  for (let i = 0; i < 80; i++) {
    try { if ((await fetch(url)).ok) return; } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`${url} did not start`);
}

let server, data, token, base;

test.beforeAll(async ({}, testInfo) => {
  const port = testInfo.project.name === "iphone" ? 8790 : 8792; // +1 is each one's setup page
  base = `http://127.0.0.1:${port}`;
  data = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-signin-"));
  const env = { ...process.env, GOTONG_HOME: data, GOTONG_NO_UPDATE_CHECK: "1",
    CODEX_HOME: path.join(data, "codex") }; // never the real ~/.codex
  execFileSync(bin, ["set-key"], { env, input: "sk-or-v1-dummy-e2e-key\n" });
  token = execFileSync(bin, ["token", "add", "e2e"], { env }).toString().match(/gts_[0-9a-f]+/)?.[0];
  if (!token) throw new Error("no device token");
  const log = fs.openSync(path.join(here, "..", ".run", `server-signin-${testInfo.project.name}.log`), "w");
  server = spawn(bin, ["-addr", `127.0.0.1:${port}`], { env, stdio: ["ignore", log, log] });
  await waitFor(`${base}/healthz`);
});

test.afterAll(async () => {
  server?.kill();
  if (data) fs.rmSync(data, { recursive: true, force: true });
});

test("sign-in: set up, 2FA, sign in from a new browser, confirm it's you", async ({ browser }, testInfo) => {
  test.setTimeout(90_000);
  const opts = { ...testInfo.project.use, baseURL: base };

  // 1. The paired device sets up sign-in in Settings → Account.
  const paired = await browser.newContext(opts);
  await paired.addInitScript((t) => {
    localStorage.setItem("gotong.token", t);
    localStorage.setItem("gotong.setupChecked", "1");
  }, token);
  const page = await paired.newPage();
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo); // on the phone Settings is in the side menu
  await openSettings(page, testInfo, "server");
  const ac = page.locator("#ac-section");
  await expect(ac).toContainText("Sign-in is off");
  await ac.locator("#ac-user").fill("sam");
  await ac.locator("#ac-pass").fill("short");
  await ac.locator("#ac-pass2").fill("short");
  await press(ac.getByRole("button", { name: "Set up sign-in" }), testInfo);
  await expect(page.locator("#ac-msg")).toContainText("12");
  await ac.locator("#ac-pass").fill(PASSWORD);
  await ac.locator("#ac-pass2").fill(PASSWORD);
  await press(ac.getByRole("button", { name: "Set up sign-in" }), testInfo);
  await expect(ac).toContainText("You are @sam");
  await expect(ac).toContainText("owner");

  // 2. Turn on 2FA: password → QR code and key → the first code → backup codes.
  await press(ac.locator("#ac-2fa-on"), testInfo);
  await ac.locator("#ac-2fa-pass").fill(PASSWORD);
  await press(ac.getByRole("button", { name: "Next" }), testInfo);
  await expect(ac.locator(".ac-qr svg")).toBeVisible();
  const secret = (await ac.locator(".ac-secret").textContent()).replace(/\s/g, "");
  await ac.locator("#ac-2fa-code").fill(totp(secret));
  await page.screenshot({ path: testInfo.outputPath("account-2fa-qr.png") });
  await press(ac.getByRole("button", { name: "Check the code" }), testInfo);
  const codes = ac.locator(".ac-codes code");
  await expect(codes).toHaveCount(10);
  const backup = await codes.first().textContent();
  expect(backup).toMatch(/^[a-z2-9]{4}-[a-z2-9]{4}-[a-z2-9]{4}$/);
  await page.screenshot({ path: testInfo.outputPath("account-backup-codes.png") });
  await press(ac.getByRole("button", { name: "I saved them" }), testInfo);
  await expect(ac).toContainText("10 backup codes left");
  await page.screenshot({ path: testInfo.outputPath("account-on.png") });

  // 3. A new browser signs in: username and password, then a backup code
  //    (the app's current code was just used, and a code works only once).
  const fresh = await browser.newContext(opts);
  const p2 = await fresh.newPage();
  await p2.goto("/");
  await expect(p2.locator("#signin-form")).toBeVisible();
  await p2.locator("#signin-user").fill("sam");
  await p2.locator("#signin-pass").fill("wrong password here");
  await press(p2.getByRole("button", { name: "Sign in" }), testInfo);
  await expect(p2.locator("#signin-error")).toContainText(/wrong/i);
  await p2.locator("#signin-pass").fill(PASSWORD);
  await press(p2.getByRole("button", { name: "Sign in" }), testInfo);
  await expect(p2.locator("#signin-code-row")).toBeVisible();
  await p2.screenshot({ path: testInfo.outputPath("signin-code.png") });
  await p2.locator("#signin-code").fill(backup);
  await press(p2.getByRole("button", { name: "Sign in" }), testInfo);
  await expect(p2.locator("#composer textarea")).toBeVisible({ timeout: 15_000 });
  // The session is a cookie, never in local storage.
  expect(await p2.evaluate(() => localStorage.getItem("gotong.token"))).not.toMatch(/^gts_/);
  expect((await fresh.cookies()).find((c) => c.name === "gotong_session")?.httpOnly).toBe(true);

  // 4. A risky action asks "Confirm it's you" first.
  await expect(p2.locator("#chat-title")).toContainText("main");
  await openMenu(p2, testInfo);
  await openSettings(p2, testInfo, "server");
  await expect(p2.locator("#dv-list .dv-kind").first()).toContainText("signed in");
  await press(p2.locator("#dv-pair"), testInfo);
  const cf = p2.locator("#confirm-modal");
  await expect(cf).toBeVisible();
  await expect(p2.locator("#cf-code-row")).toBeVisible();
  await p2.screenshot({ path: testInfo.outputPath("confirm-it.png") });
  await p2.locator("#cf-pass").fill(PASSWORD);
  await p2.locator("#cf-code").fill(totp(secret, 1)); // the next step: the current one was used
  await press(cf.getByRole("button", { name: "Confirm" }), testInfo);
  await expect(cf).toBeHidden();
  await expect(p2.locator(".dv-pin")).toBeVisible();

  // 5. Log out ends the session: the sign-in form is back.
  if (isPhone(testInfo)) await p2.locator(".dv-logout").tap();
  else await p2.locator(".dv-logout").click();
  await expect(p2.locator("#signin-form")).toBeVisible({ timeout: 15_000 });
  expect((await fresh.cookies()).find((c) => c.name === "gotong_session")).toBeFalsy();

  await paired.close();
  await fresh.close();
});
