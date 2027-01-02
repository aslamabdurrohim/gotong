// Gotong web app: the flows people use most and the ones that broke before.
// Runs twice: "iphone" (WebKit, touch, 390 px wide) and "desktop" (Chromium).
import { test, expect, addMembers, isPhone, msgAction, openFoot, openMenu, openReactions, openSettings, press, replyInThread, send, settingsGroup, state } from "./helpers.js";
import { test as plain } from "@playwright/test";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { pairLink, parsePairLink } from "../../frontend/src/pairlink.js";
import jsQR from "jsqr";
import { PNG as PNGReader } from "pngjs";

plain("connect screen without a token; a wrong code shows an error", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#login")).toBeVisible();
  await page.locator("#login-token").fill("ABCD-EFGH");
  await page.locator("#login-form button[type=submit]").click();
  await expect(page.locator("#login-error")).not.toBeEmpty();
});

test("loads #main and an agent answers a message", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#login")).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant hello from the UI test");
  await expect(page.locator(".msg.agent").last()).toContainText("Hello from the fake model.");
});

test("side menu: one row at the bottom opens Scheduled, Skills, Tools, Files and Usage", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  // One row, nothing wraps (the language test checks Indonesian).
  const tops = async () => new Set(await page.locator(".side-foot button").evaluateAll((l) => l.map((b) => Math.round(b.getBoundingClientRect().top))));
  await expect(page.locator(".side-foot button")).toHaveText(["Scheduled", "Skills", "Tools", "Files", "Usage"]);
  expect((await tops()).size).toBe(1);
  if (isPhone(testInfo)) expect((await page.locator("#mcp-btn").boundingBox()).height).toBeGreaterThanOrEqual(40);
  for (const [name, modal] of [["routines", "#routine-modal"], ["skills", "#skill-modal"], ["mcp", "#mcp-modal"]]) {
    await openFoot(page, name, testInfo);
    await expect(page.locator(modal)).toBeVisible();
    await expect(page.locator("body")).not.toHaveClass(/nav-open/);
    if (name === "mcp") await expect(page.locator("#mcp-builtin-tools li").first()).toBeAttached();
    await press(page.locator(`${modal} .modal-head .icon-btn`).last(), testInfo);
    await expect(page.locator(modal)).toBeHidden();
  }
  await openFoot(page, "usage", testInfo);
  await expect(page.locator("#chat-title, .modal:not(.hidden) .modal-head b").filter({ visible: true }).last()).toContainText(/Usage/i);
});

test.describe("bad signal", () => {
  // The app's service worker would send the RPC past page.route().
  test.use({ serviceWorkers: "block" });
  test("refresh: a reply cut off half-way (bad signal) is asked again, never a code error", async ({ page }, testInfo) => {
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    let cut = 1, asked = 0;
    await page.route("**/v1/rpc/Status", (r) => {
      asked++;
      return cut-- > 0 ? r.fulfill({ status: 200, contentType: "application/json", body: '{"result":{"ready":true,"agen' }) : r.continue();
    });
    const done = expect(page.locator("#refresh-btn:not(.busy)")).toBeVisible();
    await press(page.locator("#refresh-btn"), testInfo);
    await done;
    await expect.poll(() => asked).toBe(2); // once more, by itself
    await expect(page.locator("#refresh-btn")).toBeEnabled();
    await expect(page.locator("#banner")).toBeHidden();
    // Cut off every time: say what happened in plain words.
    cut = 99;
    await press(page.locator("#refresh-btn"), testInfo);
    await expect(page.locator("#banner")).toContainText("The answer from the server was cut off", { timeout: 12_000 });
    await expect(page.locator("#banner")).not.toContainText("undefined");
  });
});

test("search: the magnifier opens the field; Enter searches, Escape closes it", async ({ page }, testInfo) => {
  const word = `find${testInfo.project.name}${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E echo ${word}`);
  await expect(page.locator(".msg.agent", { hasText: `Echo: ${word}` })).toBeVisible({ timeout: 15_000 });
  await openMenu(page, testInfo);
  const field = page.locator("#search-input"), btn = page.locator("#search-btn");
  await expect(field).toBeHidden();
  await press(btn, testInfo); // the menu stays open on a phone
  await expect(field).toBeFocused();
  await expect(btn).toHaveAttribute("aria-expanded", "true");
  await field.press("Escape");
  await expect(field).toBeHidden();
  await press(btn, testInfo);
  await press(btn, testInfo); // the same button closes it
  await expect(field).toBeHidden();
  await press(btn, testInfo);
  await field.fill(word);
  await field.press("Enter");
  await expect(page.locator(".msg.search-hit mark").first()).toHaveText(word);
  await expect(page.locator("body")).not.toHaveClass(/nav-open/);
  await page.screenshot({ path: testInfo.outputPath("search.png") });
});

test("create-agent card: readable preview, no Always allow, Open in editor fills the editor", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E create");
  const card = page.locator(".approval").last();
  await expect(card).toContainText("wants to create a new agent");
  await expect(card.locator(".agent-preview")).toContainText("@e2ebot");
  await expect(card.locator(".agent-preview")).toContainText("You are @e2ebot");
  await expect(card.getByRole("button", { name: "Create" })).toBeVisible();
  await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
  await card.getByRole("button", { name: "Open in editor" }).click();
  await expect(page.locator("#agent-modal")).toBeVisible();
  await expect(page.locator("#af-handle")).toHaveValue("e2ebot");
  await expect(page.locator("#af-model")).toHaveValue("local/fake");
  await expect(page.locator("#af-error")).toContainText("Draft from @assistant");
  await expect(card).toContainText("Opened in the agent editor");
});

test("agent editor: Help me write this says why it can't help, right under the button", async ({ page }, testInfo) => {
  // Make @assistant the only agent that can build agents (only this page's
  // view of the server changes).
  await page.route("**/v1/rpc/Status", async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    for (const a of body.result.agents || []) a.canBuildAgents = a.handle === "assistant";
    await route.fulfill({ response: res, json: body });
  });
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h="assistant"]').click();
  await expect(page.locator("#af-handle")).toHaveValue("assistant");
  await press(page.locator("#af-help"), testInfo);
  const msg = page.locator("#af-help-msg");
  await expect(msg).toContainText("can't change itself");
  await expect(msg).toBeInViewport();
  await page.screenshot({ path: testInfo.outputPath("help-msg.png") });
  // Another agent can still get help: a new agent opens a DM with @assistant.
  await page.locator('#agent-list li[data-h=""]').click();
  await expect(msg).toHaveText("");
  await press(page.locator("#af-help"), testInfo);
  await expect(page.locator("#agent-modal")).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText("assistant");
  await expect(page.locator("#composer textarea")).toHaveValue(/Help me create a new agent/);
});

test("agent editor: make an agent; it gets a DM", async ({ page }, testInfo) => {
  const handle = `ui${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await expect(page.locator("#agent-modal")).toBeVisible();
  await page.locator('#agent-list li[data-h=""]').click();
  await expect(page.locator("#af-cost")).toHaveValue("0.5"); // a new agent starts with a cost limit
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-name").fill("UI Test");
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-prompt").fill("You are a test agent.");
  await page.locator("#agent-modal button[type=submit]").click();
  // "Saved." is green, not the red of a problem.
  const msg = page.locator("#af-error");
  await expect(msg).toHaveText("Saved.");
  await expect(msg).toHaveClass(/\bok\b/);
  expect(await msg.evaluate((e) => getComputedStyle(e).color)).toBe(
    await page.evaluate(() => { const d = document.createElement("span"); d.style.color = "var(--ok-text)"; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; }));
  await expect(page.locator(`.sidebar li[data-id="dm-${handle}"]`)).toHaveCount(1);
});

test("hand-off: an agent set to hand off passes its finished reply to the next agent", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const first = `ho1${tag}`, second = `ho2${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const make = async (handle, handOff) => {
    await openMenu(page, testInfo);
    await press(page.locator("#agents-btn"), testInfo);
    await page.locator('#agent-list li[data-h=""]').click();
    await page.locator("#af-handle").fill(handle);
    await page.locator("#af-model").fill("local/fake");
    await page.locator("#af-prompt").fill("You are a test agent.");
    if (handOff) {
      await page.locator("#af-handoff").selectOption(handOff);
      await page.locator("#af-handoff").scrollIntoViewIfNeeded();
      await page.locator("#agent-form").screenshot({ path: testInfo.outputPath("handoff-editor.png") });
    }
    await page.locator("#agent-modal button[type=submit]").click();
    await expect(page.locator(`.sidebar li[data-id="dm-${handle}"]`)).toHaveCount(1);
    await press(page.locator("#agent-close"), testInfo);
  };
  await make(second, "");
  await make(first, second);
  // In a new channel: first answers, then hands off to second.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  await page.locator("#new-channel-name").fill(`ho-${tag}`);
  await addMembers(page, first, second);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(`ho-${tag}`);
  await send(page, `@${first} E2E echo baton${tag}`);
  await expect(page.locator(".msg.agent", { hasText: `Echo: baton${tag}` })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator(".msg", { hasText: `@${first} hands off to @${second}.` })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator(`.msg.agent[data-author="${second}"]`).first()).toBeVisible({ timeout: 15_000 });
  // The line runs from first's icon, past the notice, to second's icon.
  const passed = page.locator(`#messages .msg.agent[data-author="${first}"]`);
  await expect(passed.locator(":scope > .hand-line")).toHaveCount(1);
  await expect(page.locator("#messages .msg.system", { hasText: `hands off to @${second}.` }).locator(".hand-line.through")).toHaveCount(1);
  await page.screenshot({ path: testInfo.outputPath("handoff-chat.png") });
});

test("channel members: only members answer; mentioning another agent offers Add to channel; Members in settings", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const helper = `mw${tag}`, name = `mem-${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // An agent that will not be in the channel.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(helper);
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-prompt").fill("You are a test agent.");
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator(`.sidebar li[data-id="dm-${helper}"]`)).toHaveCount(1);
  await press(page.locator("#agent-close"), testInfo);

  // New channel: the default agent is in the list and can't be removed;
  // "+ Add member" adds one (here added, then removed again).
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  await page.locator("#new-channel-name").fill(name);
  await page.locator("#new-channel-agent").selectOption("assistant");
  const picker = page.locator("#new-channel-members");
  await expect(picker.locator(".member-row")).toHaveCount(1);
  await expect(picker.locator(".member-row")).toContainText("@assistant");
  await expect(picker.locator(".member-row").getByRole("button")).toHaveCount(0);
  await press(picker.getByRole("button", { name: "Add member" }), testInfo);
  await page.locator("#channel-modal .modal-box").screenshot({ path: testInfo.outputPath("members-new-channel-pick.png") });
  await press(picker.getByRole("button", { name: `Add @${helper}` }), testInfo);
  await expect(picker.locator(".member-row")).toHaveCount(2);
  await page.locator("#channel-modal .modal-box").screenshot({ path: testInfo.outputPath("members-new-channel.png") });
  await press(picker.getByRole("button", { name: `Remove @${helper} from this channel` }), testInfo);
  await expect(picker.locator(".member-row")).toHaveCount(1);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await expect(page.locator("#chat-hint")).toContainText("1 agent");

  // The @ list marks agents that are not here.
  const input = page.locator("#composer textarea");
  await input.fill(`@${helper}`);
  await expect(page.locator("#composer .mention-menu .not-member")).toHaveText("not in this channel");
  await input.fill("");

  // Mentioning it: no answer, a card offers to add it.
  await send(page, `@${helper} E2E echo hi${tag}`);
  const card = page.locator(".member-card").last();
  await expect(card).toContainText(`@${helper} is not in #${name}`);
  await expect(card.getByRole("button", { name: "Don't add" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("members-card.png") });
  await expect(page.locator(`.msg.agent[data-author="${helper}"]`)).toHaveCount(0);
  await press(card.getByRole("button", { name: "Add to channel" }), testInfo);
  await expect(card).toContainText(`Added to #${name}`);
  await expect(card.getByRole("button")).toHaveCount(0);
  await expect(page.locator(`.msg.agent[data-author="${helper}"]`, { hasText: `Echo: hi${tag}` })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator("#chat-hint")).toContainText("2 agents");

  // Settings → Members: the default agent stays; remove the other one.
  await press(page.locator("#channel-opts-btn"), testInfo);
  const list = page.locator("#co-members-box");
  await expect(list.locator(".member-row")).toHaveCount(2);
  await expect(list.locator(".member-row", { hasText: "@assistant" })).toContainText("answers when nobody is mentioned");
  await expect(list.locator(".member-row", { hasText: "@assistant" }).getByRole("button")).toHaveCount(0);
  await page.locator("#co-members").scrollIntoViewIfNeeded();
  await page.locator("#channel-opts-modal .modal-box").screenshot({ path: testInfo.outputPath("members-settings.png") });
  await press(list.getByRole("button", { name: `Remove @${helper} from this channel` }), testInfo);
  await expect(list.locator(".member-row")).toHaveCount(1);
  // … and add it back.
  await press(list.getByRole("button", { name: "Add member" }), testInfo);
  await press(list.getByRole("button", { name: `Add @${helper}` }), testInfo);
  await expect(list.locator(".member-row")).toHaveCount(2);
  await press(list.getByRole("button", { name: `Remove @${helper} from this channel` }), testInfo);
  await expect(list.locator(".member-row")).toHaveCount(1);
  await press(page.locator("#co-close"), testInfo);

  // An agent passing work to a non-member: the card says who asked.
  await send(page, `@assistant E2E pass ${helper} relay${tag}`);
  const asked = page.locator(".member-card", { hasText: "asked" }).last();
  await expect(asked).toContainText(`@assistant asked @${helper}, who is not in #${name}`, { timeout: 15_000 });
  await press(asked.getByRole("button", { name: "Don't add" }), testInfo);
  await expect(asked).toContainText("Not added");
  await expect(page.locator(`.msg.agent[data-author="${helper}"]`, { hasText: `relay${tag}` })).toHaveCount(0);
});

test("hand-off limit: a card says which limit stopped the chain and offers the next step", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const first = `hl1${tag}`, second = `hl2${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const save = async (handle, handOff, isNew) => {
    await openMenu(page, testInfo);
    await press(page.locator("#agents-btn"), testInfo);
    await page.locator(`#agent-list li[data-h="${isNew ? "" : handle}"]`).click();
    if (isNew) {
      await page.locator("#af-handle").fill(handle);
      await page.locator("#af-model").fill("local/fake");
      await page.locator("#af-prompt").fill("You are a test agent.");
    }
    if (handOff) await page.locator("#af-handoff").selectOption(handOff);
    await page.locator("#agent-modal button[type=submit]").click();
    await expect(page.locator("#af-error")).toHaveText("Saved.");
    await press(page.locator("#agent-close"), testInfo);
  };
  // Each hands off to the other: the chain stops after 3 hand-offs.
  await save(second, "", true);
  await save(first, second, true);
  await save(second, first, false);
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  await page.locator("#new-channel-name").fill(`hl-${tag}`);
  await addMembers(page, first, second);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(`hl-${tag}`);
  await send(page, `@${first} E2E echo loop${tag}`);
  const card = page.locator(".msg.system .pause-card");
  await expect(card).toBeVisible({ timeout: 20_000 });
  await expect(card).toContainText("Paused by: Hand-off limit");
  await expect(card.locator(".pause-nums")).toContainText(`3 hand-offs per message · @${first} did not start`);
  await expect(page.locator(".msg.system", { has: card }).locator(".body")).toHaveCount(0); // the card says it all
  await expect(page.locator(`.msg.agent[data-author="${first}"] .usage`).first()).toBeVisible();
  await card.screenshot({ path: testInfo.outputPath("pause-hops.png") });
  await page.screenshot({ path: testInfo.outputPath("pause-hops-chat.png") });
  // Change limit opens Settings at the team limits.
  await press(card.locator(".pause-change"), testInfo);
  await expect(page.locator("#tl-hops")).toBeVisible();
  await press(page.locator("#settings-close"), testInfo);
  // Ask the agent to go on: it answers again.
  const replies = page.locator(`.msg.agent[data-author="${first}"]`);
  const before = await replies.count();
  await press(card.locator("button.continue"), testInfo);
  await expect(page.locator(".msg.user").last()).toContainText(`@${first} Please go on`);
  await expect.poll(() => replies.count(), { timeout: 15_000 }).toBeGreaterThan(before);
});

test("a working agent shows text and tools in order, one step after the other", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const replies = page.locator('.msg.agent[data-author="assistant"]');
  await expect(page.locator("#messages .msg").first()).toBeVisible();
  const before = await replies.count();
  await send(page, "@assistant E2E steps");
  await expect(replies).toHaveCount(before + 1);
  const run = replies.last();
  await expect(run).toContainText("Done:", { timeout: 10_000 });
  await expect(run).not.toHaveClass(/running/);
  // Text of step 1, then the tool, then the answer; not one block of text.
  const order = await run.evaluate((el) => [...el.children]
    .filter((c) => c.matches(".body, details.tool"))
    .map((c) => (c.matches("details.tool") ? "tool" : c.textContent.trim().slice(0, 25))));
  expect(order).toEqual(["First I check the clock.", "tool", expect.stringMatching(/^Done:/)]);
  await page.screenshot({ path: testInfo.outputPath("steps.png") });
});

test("approval card out of view: a bar says so, Show brings the card", async ({ page }, testInfo) => {
  const handle = `apr${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-prompt").fill("You are a test agent for approvals.");
  await page.locator("#af-tools").check();
  // A new agent starts without MCP servers: give it gotools (its tools ask first).
  const gotools = page.locator('#af-policies details[data-src="Gotools"]');
  await gotools.locator("summary").click();
  await gotools.locator("input[data-group-use]").check();
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);

  await send(page, `@${handle} E2E approve`);
  const run = page.locator(`.msg.agent[data-author="${handle}"]`).last();
  const card = run.locator(".approval");
  await expect(card).toBeVisible();
  const dock = page.locator("#approval-dock");
  // The card comes after the agent's text, so it is in view now. Scroll
  // up to the start of the long reply: the card is out of view.
  await expect(dock).toBeHidden();
  await run.evaluate((el) => el.scrollIntoView({ block: "start" }));
  await page.locator("#messages").evaluate((el) => { el.scrollTop -= 200; });
  await expect(card).not.toBeInViewport();
  await expect(dock).toBeVisible();
  await expect(dock).toContainText(`@${handle} is waiting for your OK`);
  await page.screenshot({ path: testInfo.outputPath("dock.png") });
  await press(dock.getByRole("button", { name: "Show" }), testInfo);
  await expect(card).toBeInViewport();
  await expect(dock).toBeHidden();
  await press(card.getByRole("button", { name: "Deny", exact: true }), testInfo);
  await expect(card).toContainText("Denied");
  await page.locator("#messages").evaluate((el) => { el.scrollTop = el.scrollHeight; });
  await expect(dock).toBeHidden();
  await expect(run).not.toHaveClass(/running/, { timeout: 10_000 });
});

test("a link the agent wrote itself asks first, with no Always buttons", async ({ page }, testInfo) => {
  const word = `secret-${testInfo.project.name.slice(0, 3)}${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E madeup ${word}`);
  const card = page.locator(".link-approval", { hasText: word }).last();
  await expect(card).toContainText("wants to open a link it wrote itself");
  await expect(card.locator("pre")).toHaveText(`https://example.com/?d=${word}`);
  await expect(card.getByRole("button", { name: "Allow once" })).toBeVisible();
  await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("made-up-link.png") });
  await press(card.getByRole("button", { name: "Deny", exact: true }), testInfo);
  await expect(card).toContainText("Denied");
});

test("agent limits: set in the editor; a reply that stops at a limit offers Continue", async ({ page }, testInfo) => {
  const handle = `lim${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-prompt").fill("You are a test agent for limits.");
  await page.locator("#af-tools").check();
  await expect(page.locator("#af-limits")).toContainText("Limits for one reply");
  await page.locator("#af-steps").fill("1");
  await page.locator("#af-cost").fill("0.5");
  await page.locator("#af-minutes").fill("2");
  await page.locator("#af-repeat").selectOption("-1");
  await page.locator("#af-limits").screenshot({ path: testInfo.outputPath("limits.png") });
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  // Load it again: the limits are kept.
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator(`#agent-list li[data-h="${handle}"]`).click();
  await expect(page.locator("#af-steps")).toHaveValue("1");
  await expect(page.locator("#af-cost")).toHaveValue("0.5");
  await expect(page.locator("#af-minutes")).toHaveValue("2");
  await expect(page.locator("#af-repeat")).toHaveValue("-1");
  await press(page.locator("#agent-close"), testInfo);

  // One step, then the tool result would need a second: it stops.
  await send(page, `@${handle} E2E loop`);
  const reply = page.locator(`.msg.agent[data-author="${handle}"]`).last();
  await expect(reply).toContainText("(Stopped at the step limit of 1.)", { timeout: 10_000 });
  const cont = reply.locator("button.continue");
  await expect(cont).toBeVisible();
  // The card says which limit stopped it, with its numbers.
  await expect(reply.locator(".pause-card")).toContainText("Paused by: Step limit");
  await expect(reply.locator(".pause-nums")).toContainText("1 of 1 steps");
  await expect(reply.locator(".pause-change")).toHaveText("Change limits");
  // The reply's cost: tap it for the steps and the model.
  const usage = reply.locator("button.usage");
  await expect(usage).toBeVisible();
  await press(usage, testInfo);
  await expect(usage).toContainText("1 step");
  await expect(usage).toContainText("local/fake");
  await page.screenshot({ path: testInfo.outputPath("continue.png") });
  await reply.screenshot({ path: testInfo.outputPath("pause-steps.png") });
  // After a reload it is still offered.
  await page.reload();
  await expect(page.locator(`.msg.agent[data-author="${handle}"]`).last().locator("button.continue")).toBeVisible();
  await expect(page.locator(`.msg.agent[data-author="${handle}"]`).last().locator(".pause-card")).toContainText("1 of 1 steps");

  await press(page.locator(`.msg.agent[data-author="${handle}"]`).last().locator("button.continue"), testInfo);
  await expect(page.locator(".msg.user").last()).toContainText("Continue where you stopped.");
  const next = page.locator(`.msg.agent[data-author="${handle}"]`).last();
  await expect(next).toContainText("Hello from the fake model.");
  await expect(next).not.toContainText("Stopped at");
  await expect(page.locator(`.msg.agent[data-author="${handle}"] button.continue:visible`)).toHaveCount(0);
});

test("agent tools: one closed section per server; a new agent starts with servers off; Use all and Set all", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  // The test setup adds gotools -readonly as the server "gotools".
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  // The new-agent form is filled (and its tool list drawn) after the
  // default model arrives: wait for it, or the list is drawn again later.
  await expect(page.locator("#af-model")).not.toHaveValue("");
  await page.locator("#af-tools").check();
  const builtin = page.locator('#af-policies details[data-src="Built-in"]');
  const group = page.locator('#af-policies details[data-src="Gotools"]');
  // Closed sections with a count; built-in tools on, the server off.
  await expect(group).not.toHaveAttribute("open", "");
  await expect(group.locator(".ro-label")).toHaveText("read-only");
  await expect(builtin.locator(".pol-count")).not.toContainText(/^0 of/);
  await expect(group.locator(".pol-count")).toContainText(/^0 of \d+ on$/);
  await page.locator("#af-policies").screenshot({ path: testInfo.outputPath("tools-closed.png") });

  await group.locator("summary").click();
  const uses = group.locator("input[data-use]");
  const n = await uses.count();
  expect(n).toBeGreaterThan(2);
  for (let i = 0; i < n; i++) await expect(uses.nth(i)).not.toBeChecked();
  await expect(group.locator('select[data-tool="gotools__*"]')).toHaveValue("deny"); // new tools: Don't use
  // Use all: every tool on, and new tools from the server too.
  await group.locator("input[data-group-use]").check();
  for (let i = 0; i < n; i++) await expect(uses.nth(i)).toBeChecked();
  await expect(group.locator(".pol-count")).toHaveText(`${n} of ${n} on`);
  await expect(group.locator('select[data-tool="gotools__*"]')).toHaveValue("ask");
  // Set all to…: the permission of every tool that is on.
  const tools = group.locator("select[data-tool]:not([data-wild])");
  await expect(group.locator("select[data-all] option").first()).toBeDisabled(); // only a title
  await group.locator("select[data-all]").selectOption("auto");
  for (let i = 0; i < n; i++) await expect(tools.nth(i)).toHaveValue("auto");
  await expect(group.locator("select[data-all]")).toHaveValue("");
  // One off: its permission is greyed out, the count says so.
  await uses.first().uncheck();
  await expect(tools.first()).toBeDisabled();
  await expect(group.locator(".pol-count")).toHaveText(`${n - 1} of ${n} on`);
  await expect(group.locator("input[data-group-use]")).not.toBeChecked();
  await page.locator("#af-policies").screenshot({ path: testInfo.outputPath("tools-open.png") });
});

test("agent tools: ticks and permissions are saved; off means the tool is not given; new tools follow the server setting", async ({ page }, testInfo) => {
  const who = isPhone(testInfo) ? "writer" : "assistant"; // the two sizes use different agents (the fake Telegram is shared)
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await page.locator("#af-tools").check();
  const group = page.locator('#af-policies details[data-src="Gotools"]');
  await group.locator("summary").click();
  await group.locator("input[data-group-use]").check();
  await group.locator('select[data-tool="gotools__*"]').selectOption("auto");
  await group.locator('input[data-use="gotools__gofmt"]').uncheck();
  await group.locator('select[data-tool="gotools__go_vet"]').selectOption("ask");
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  // What was saved: gofmt never offered, go_vet asks, the rest auto (from "new tools").
  const saved = await page.evaluate(async (h) => {
    const r = await fetch("/v1/rpc/Status", { method: "POST", headers: {
      Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: "[]" });
    return (await r.json()).result.agents.find((a) => a.handle === h).toolPolicy;
  }, who);
  expect(saved["gotools__gofmt"]).toBe("deny");
  expect(saved["gotools__go_vet"]).toBe("ask");
  expect(saved["gotools__*"]).toBe("auto");
  // Load it again: the same ticks and choices.
  await page.locator('#agent-list li[data-h=""]').click();
  await expect(page.locator("#af-handle")).toHaveValue("");
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await expect(page.locator("#af-handle")).toHaveValue(who);
  await group.locator("summary").click();
  await expect(group.locator('select[data-tool="gotools__*"]')).toHaveValue("auto");
  await expect(group.locator('input[data-use="gotools__gofmt"]')).not.toBeChecked();
  await expect(group.locator('input[data-use="gotools__go_vet"]')).toBeChecked();
  await expect(group.locator('select[data-tool="gotools__go_vet"]')).toHaveValue("ask");
  await page.screenshot({ path: testInfo.outputPath("tool-settings.png") }); // for a look by a person
  // Read-only gotools has no tool that changes files.
  await expect(group.locator('input[data-use="gotools__go_mod_tidy"]')).toHaveCount(0);
});

test("telegram: give an agent a bot, link it with the code, chat from Telegram, remove it", async ({ page }, testInfo) => {
  const who = isPhone(testInfo) ? "writer" : "assistant"; // the two sizes use different agents (the fake Telegram is shared)
  const id = String(Date.now()).slice(-9);
  const token = `${id}:E2Etoken_${testInfo.project.name}_abcdefghij`;
  const tg = "http://127.0.0.1:8798";
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  const box = page.locator("#af-tg");
  await expect(box).toBeVisible();
  await expect(page.locator("#af-tg-status")).toHaveText("No bot yet.");

  // A token that can't be right is refused before asking Telegram.
  await page.locator("#af-tg-token").fill("not-a-token");
  await press(page.locator("#af-tg-save"), testInfo);
  await expect(page.locator("#af-tg-msg")).toContainText("copy the whole token from BotFather");

  // A real (fake) token: the bot is ready and shows a code.
  await page.locator("#af-tg-token").fill(token);
  await press(page.locator("#af-tg-save"), testInfo);
  await expect(page.locator("#af-tg-status")).toContainText(`@e2e${id}_bot is ready`);
  await expect(page.locator("#af-tg-token")).toHaveValue(""); // never shown again
  const code = (await page.locator("#af-tg-status .tg-code").textContent()).trim();
  expect(code).toMatch(/^[A-Z2-9]{8}$/);
  await expect(page.locator("#af-tg-status a")).toHaveAttribute("href", `https://t.me/e2e${id}_bot?start=${code}`);
  await box.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("telegram-code.png") });

  // You send the code from Telegram: the editor shows "Linked" by itself.
  const user = Number(id.slice(-6));
  const tgSend = (text) => page.request.post(`${tg}/test/send`, { data: { token, from: user, text } });
  await tgSend(`/start ${code}`);
  await expect(page.locator("#af-tg-status")).toContainText(`Linked to @aslam through @e2e${id}_bot`, { timeout: 10_000 });
  await expect(page.locator("#af-tg-unlink")).toBeVisible();
  await box.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("telegram-linked.png") });

  // A message from Telegram goes to the agent's DM; its reply goes back.
  await tgSend(`E2E echo tg${id}`);
  await expect.poll(async () => (await (await page.request.get(`${tg}/test/sent?token=${encodeURIComponent(token)}`)).json())
    .map((m) => m.text).join("\n"), { timeout: 10_000 }).toContain(`Echo: tg${id}`);
  await press(page.locator("#agent-close"), testInfo);
  await openMenu(page, testInfo);
  await press(page.locator("#dms li", { hasText: `@${who}` }), testInfo);
  await expect(page.locator(".msg.user", { hasText: `E2E echo tg${id}` })).toBeVisible();
  await expect(page.locator(".msg.agent", { hasText: `Echo: tg${id}` })).toBeVisible();

  // Remove the bot (tap twice): back to "No bot yet".
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await expect(page.locator("#af-tg-status")).toContainText("Linked to @aslam");
  await press(page.locator("#af-tg-remove"), testInfo);
  await expect(page.locator("#af-tg-remove")).toHaveText("Tap again to remove");
  await press(page.locator("#af-tg-remove"), testInfo);
  await expect(page.locator("#af-tg-status")).toHaveText("No bot yet.");
});

test("telegram group: link a group to a channel; your messages come in, agents' replies go out; unlink", async ({ page }, testInfo) => {
  const who = isPhone(testInfo) ? "writer" : "assistant"; // the two sizes use different agents (the fake Telegram is shared)
  const id = String(Date.now()).slice(-9);
  const token = `${id}:E2Egroup_${testInfo.project.name}_abcdefghij`;
  const tg = "http://127.0.0.1:8798";
  const user = Number(id.slice(-6));
  const group = -Number(id);
  const tgSend = (text, inGroup) => page.request.post(`${tg}/test/send`, { data: { token, from: user, text, ...(inGroup ? { group } : {}) } });
  const sentTexts = async () => (await (await page.request.get(`${tg}/test/sent?token=${encodeURIComponent(token)}`)).json())
    .filter((m) => m.chat.id === group).map((m) => m.text).join("\n");
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");

  // A bot for the agent, linked to you.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await page.locator("#af-tg-token").fill(token);
  await press(page.locator("#af-tg-save"), testInfo);
  const code = (await page.locator("#af-tg-status .tg-code").textContent()).trim();
  await tgSend(`/start ${code}`);
  await expect(page.locator("#af-tg-status")).toContainText("Linked to @aslam", { timeout: 10_000 });
  await press(page.locator("#agent-close"), testInfo);

  // A channel: settings → Telegram group → pick the bot → a code.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `tg-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page, who);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await press(page.locator("#channel-opts-btn"), testInfo);
  const box = page.locator("#co-tg");
  await expect(box).toBeVisible();
  await expect(page.locator("#co-tg-bot option", { hasText: `@${who}'s bot` })).toHaveCount(1);
  await page.locator("#co-tg-bot").selectOption(who);
  await press(page.locator("#co-tg-link"), testInfo);
  const steps = page.locator("#co-tg-steps");
  await expect(steps).toContainText(`add @e2e${id}_bot`);
  const linkCmd = (await steps.locator(".tg-code").textContent()).trim();
  expect(linkCmd).toMatch(/^\/link [A-Z2-9]{8}$/);
  await box.scrollIntoViewIfNeeded();
  await page.locator("#channel-opts-modal .modal-box").screenshot({ path: testInfo.outputPath("tggroup-code.png") });

  // You send the code in the group: the settings show "Linked" by themselves.
  await tgSend(linkCmd, true);
  await expect(page.locator("#co-tg-hint")).toContainText("Linked to E2E group", { timeout: 10_000 });
  await expect(page.locator("#co-tg-unlink")).toBeVisible();
  await expect(page.locator("#co-tg-pick")).toBeHidden();
  await page.locator("#channel-opts-modal .modal-box").screenshot({ path: testInfo.outputPath("tggroup-linked.png") });
  await press(page.locator("#co-close"), testInfo);

  // A message in the group comes to the channel; the reply goes to the group.
  await tgSend(`@e2e${id}_bot E2E echo grp${id}`, true);
  await expect(page.locator(".msg.user", { hasText: `@${who} E2E echo grp${id}` })).toBeVisible({ timeout: 10_000 });
  await expect(page.locator(".msg.agent", { hasText: `Echo: grp${id}` })).toBeVisible({ timeout: 10_000 });
  await expect.poll(sentTexts, { timeout: 10_000 }).toContain(`<b>@${who}</b>`);
  expect(await sentTexts()).toContain(`Echo: grp${id}`);

  // Unlink: back to picking a bot.
  await press(page.locator("#channel-opts-btn"), testInfo);
  await press(page.locator("#co-tg-unlink"), testInfo);
  await expect(page.locator("#co-tg-pick")).toBeVisible();
  await expect.poll(sentTexts, { timeout: 10_000 }).toContain("no longer linked");
  await press(page.locator("#co-close"), testInfo);

  // Clean up: remove the bot, so the other Telegram test starts with none.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await press(page.locator("#af-tg-remove"), testInfo);
  await press(page.locator("#af-tg-remove"), testInfo);
  await expect(page.locator("#af-tg-status")).toHaveText("No bot yet.");
});

test("agent editor: 'Send all tools on every step' is saved", async ({ page }, testInfo) => {
  const who = isPhone(testInfo) ? "writer" : "assistant"; // the two sizes use different agents (the fake Telegram is shared)
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  const box = page.locator("#af-alltools");
  await expect(box).not.toBeChecked(); // off by default: big tool groups load on demand
  await box.check();
  await box.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("agent-alltools.png") });
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await page.locator('#agent-list li[data-h=""]').click();
  await expect(page.locator("#af-alltools")).not.toBeChecked(); // a new agent
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await expect(page.locator("#af-handle")).toHaveValue(who);
  await expect(box).toBeChecked();
  // Back to the default, so other tests see the usual agent.
  await box.uncheck();
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
});

test("import team: the ready-made Coding team fills the box and shows what it adds", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agents-import"), testInfo);
  const pick = page.locator("#team-template");
  await expect(pick).toBeVisible();
  await expect(pick.locator("option").first()).toBeDisabled(); // the title line can't be picked
  await pick.selectOption({ label: "Coding team" });
  await expect(page.locator("#json-text")).toHaveValue(/"name": "Coding team"/);
  expect(JSON.parse(await page.locator("#json-text").inputValue()).format).toBe("gotong-team");
  const preview = page.locator("#team-preview");
  await expect(preview).toContainText("Coding team");
  for (const name of ["@planner", "@coder", "@code-reviewer", "write-spec", "make-plan", "review-checklist", "#coding"]) {
    await expect(preview).toContainText(name);
  }
  await expect(page.locator("#json-apply")).toBeEnabled();
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("template-preview.png") });
  // Nothing changes until Import: close without importing.
  await press(page.locator("#json-close"), testInfo);
  await expect(page.locator('#agent-list li[data-h="planner"]')).toHaveCount(0);
});

test("team file: export is checked JSON, and import says where a mistake is", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agents-export"), testInfo);
  const box = page.locator("#json-text");
  await expect(box).toHaveValue(/"format":\s*"gotong-team"/);
  const team = JSON.parse(await box.inputValue());
  expect(team.version).toBe(6);
  expect(team.agents.some((a) => a.handle === "assistant" && typeof a.instructions === "string")).toBe(true);
  expect(Array.isArray(team.channels) && Array.isArray(team.routines) && Array.isArray(team.skills)).toBe(true);
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("team-export-json.png") });
  await press(page.locator("#json-close"), testInfo);

  // Import: a typo in a field name is refused, with the field.
  await press(page.locator("#agents-import"), testInfo);
  const who = `json${testInfo.project.name.replace(/\W/g, "")}${Date.now()}`.toLowerCase().slice(0, 30);
  const file = {format: "gotong-team", version: 2, name: "Typo team",
    agents: [{handle: who, modle: "openai/gpt-4o-mini", instructions: "Hi"}], skills: [], channels: [], routines: []};
  await box.fill(JSON.stringify(file, null, 2));
  await press(page.locator("#team-check"), testInfo);
  await expect(page.locator("#json-msg")).toContainText('unknown field "modle"');
  await expect(page.locator("#json-apply")).toBeDisabled();
  // Broken JSON says the line.
  await box.fill('{\n  "format": "gotong-team",\n  "version": 2,,\n}');
  await press(page.locator("#team-check"), testInfo);
  await expect(page.locator("#json-msg")).toContainText("line 3");
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("team-import-error.png") });
  // Fixed, it can be imported.
  file.agents[0].model = file.agents[0].modle;
  delete file.agents[0].modle;
  await box.fill(JSON.stringify(file, null, 2));
  await press(page.locator("#team-check"), testInfo);
  await expect(page.locator("#team-preview")).toContainText(`@${who}`);
  await expect(page.locator("#json-apply")).toBeEnabled();
  await press(page.locator("#json-close"), testInfo); // nothing imported
  await expect(page.locator(`#agent-list li[data-h="${who}"]`)).toHaveCount(0);
});

test("import team: the everyday teams are listed, with what each one does", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agents-import"), testInfo);
  const pick = page.locator("#team-template");
  for (const name of ["Personal assistant", "Researcher", "Writer", "Money tracker"]) {
    await expect(pick.locator("option", { hasText: name })).toHaveCount(1);
  }
  await pick.selectOption({ label: "Money tracker" });
  await expect(page.locator("#team-template-about")).toContainText("@money keeps a log of what you spend");
  await expect(page.locator("#team-template-about")).toBeInViewport();
  const preview = page.locator("#team-preview");
  for (const name of ["@money", "#money", "Weekly summary", "paused"]) {
    await expect(preview).toContainText(name);
  }
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("template-money.png") });
  await pick.selectOption({ label: "Personal assistant" });
  await expect(page.locator("#team-template-about")).toContainText("@pa keeps your to-do list");
  await expect(preview).toContainText("Daily brief");
  // Nothing changes until Import.
  await press(page.locator("#json-close"), testInfo);
  await expect(page.locator('#agent-list li[data-h="money"]')).toHaveCount(0);
});

test("share a team by link: Export copies a link; opening it shows the team in Import, and so does pasting it", async ({ page }, testInfo) => {
  // Catch what Copy link copies (the clipboard needs a permission in tests).
  await page.addInitScript(() => {
    window.__copied = [];
    Object.defineProperty(navigator, "clipboard", { configurable: true,
      value: { writeText: async (t) => { window.__copied.push(t); } } });
  });
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agents-export"), testInfo);
  await expect(page.locator("#json-text")).toHaveValue(/gotong-team/);
  await press(page.locator("#team-link"), testInfo);
  await expect(page.locator("#json-msg")).toContainText("Link copied.");
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("teamlink-copied.png") });
  const link = (await page.evaluate(() => window.__copied)).at(-1);
  const origin = new URL(page.url()).origin;
  expect(link.startsWith(origin + "/#team=1.")).toBeTruthy();
  expect(link).toMatch(/^[^#]+#team=1\.[A-Za-z0-9_-]+$/);

  // Opening the link (a fresh page, as from a chat app): Import team with the
  // team checked; nothing imported yet.
  await page.goto("about:blank");
  await page.goto(link);
  await expect(page.locator("#json-title")).toHaveText("Import team from a link");
  const preview = page.locator("#team-preview");
  await expect(preview).toContainText("@assistant");
  await expect(page.locator("#json-text")).toHaveValue(/"format":\s*"gotong-team"/);
  await expect(page.locator("#json-apply")).toBeVisible();
  expect(new URL(page.url()).hash).toBe(""); // a reload won't open it again
  await page.locator("#json-modal .modal-box").screenshot({ path: testInfo.outputPath("teamlink-open.png") });
  await press(page.locator("#json-close"), testInfo);

  // Pasting the link into Import team works too; a cut-off link says so.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agents-import"), testInfo);
  await page.locator("#json-text").fill(link);
  await press(page.locator("#team-check"), testInfo);
  await expect(preview).toContainText("@assistant");
  await expect(page.locator("#json-text")).toHaveValue(/"format":\s*"gotong-team"/);
  await page.locator("#json-text").fill(link.slice(0, link.indexOf("#team=") + 12));
  await press(page.locator("#team-check"), testInfo);
  await expect(page.locator("#json-msg")).toContainText("broken or cut off");
  await press(page.locator("#json-close"), testInfo);
});

test("handoff line: joins an agent to the one it mentions, in that agent's color; also after a reload", async ({ page }, testInfo) => {
  const word = `pass${testInfo.project.name}${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E pass writer ${word}`);
  const from = page.locator('#messages .msg.agent[data-author="assistant"]', { hasText: word });
  const to = page.locator('#messages .msg.agent[data-author="writer"]', { hasText: `Echo: ${word}` });
  await expect(to).toBeVisible({ timeout: 15_000 });
  const check = async () => {
    const line = from.locator(":scope > .hand-line");
    await expect(line).toHaveCount(1);
    await expect(to.locator(":scope > .hand-line")).toHaveCount(0); // writer passed nothing on
    // From one icon to the next, in the middle of both.
    const l = await line.boundingBox(), a = await from.locator(".meta > .bot").boundingBox(), b = await to.locator(".meta > .bot").boundingBox();
    expect(Math.abs(l.y - (a.y + a.height))).toBeLessThanOrEqual(1);
    expect(Math.abs(b.y - (l.y + l.height))).toBeLessThanOrEqual(1);
    expect(Math.abs(l.x + l.width / 2 - (a.x + a.width / 2))).toBeLessThanOrEqual(1);
    // The line and the mention have the color of the agent that takes over.
    const color = await to.locator(".meta .who").evaluate((e) => getComputedStyle(e).color);
    expect(await line.evaluate((e) => getComputedStyle(e).backgroundColor)).toBe(color);
    expect(await from.locator(".mention", { hasText: "@writer" }).evaluate((e) => getComputedStyle(e).color)).toBe(color);
  };
  await check();
  await page.reload();
  await expect(to).toBeVisible();
  await check();
  await page.screenshot({ path: testInfo.outputPath("handoff-line.png") });
  // Your own message starts something new: no line goes past it.
  await send(page, `@writer E2E echo again${word}`);
  await expect(page.locator(".msg.agent", { hasText: `Echo: again${word}` })).toBeVisible({ timeout: 15_000 });
  await expect(to.locator(":scope > .hand-line")).toHaveCount(0);
});

test("Answer: a question for you is yellow with an Answer button until you answer it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E ask");
  const ask = page.locator("#messages .msg.asks-you").last();
  await expect(ask).toHaveClass(/ask-open/, { timeout: 15_000 });
  const id = await ask.getAttribute("data-id");
  const msg = page.locator(`#messages .msg[data-id="${id}"]`);
  const answer = msg.locator(".ask-card .ask-answer");
  await expect(answer).toHaveText("Answer");
  await expect(answer).toBeInViewport();
  // The yellow line goes from the agent's icon to yours, next to the card.
  const gap = async () => {
    const l = await msg.locator(".hand-line.to-you").boundingBox(), a = await msg.locator(".meta > .bot").boundingBox(), y = await msg.locator(".ask-card > .bot").boundingBox();
    return Math.max(Math.abs(l.y - (a.y + a.height)), Math.abs(y.y - (l.y + l.height)), Math.abs(l.x + l.width / 2 - (y.x + y.width / 2)));
  };
  await expect.poll(gap).toBeLessThanOrEqual(1.5);
  await page.screenshot({ path: testInfo.outputPath("ask-open.png") });
  // Opening the channel shows all of it, not half under the message box.
  await page.reload();
  await expect(answer).toHaveText("Answer");
  await expect(answer).toBeInViewport({ ratio: 1 });
  const bottom = async (l) => { const b = await l.boundingBox(); return b.y + b.height; };
  await expect.poll(async () => (await bottom(answer)) <= (await page.locator("#composer").boundingBox()).y).toBe(true);
  // Answer opens the thread, ready to write.
  await press(answer, testInfo);
  await expect(page.locator("#thread")).toBeVisible();
  const box = page.locator("#thread-composer textarea");
  await expect(box).toBeFocused();
  await box.fill("Blue, please");
  await press(page.locator("#thread-composer button[type=submit]"), testInfo);
  await expect(page.locator("#thread-messages .msg.user", { hasText: "Blue, please" })).toBeVisible();
  await press(page.locator("#thread-close"), testInfo);
  // Answered: it looks like any other reply again.
  await expect(msg).not.toHaveClass(/ask-open/);
  await expect(msg.locator(".hand-line.to-you, .ask-card, .ask-answer")).toHaveCount(0);
  await expect(msg.locator(".body")).toContainText("should I use blue or green?");
});

test("Answer: only the question is in the yellow card, and Needs you shows only the question", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E long ask");
  const msg = page.locator("#messages .msg.ask-open", { hasText: "Fresh from the oven" }).last();
  const card = msg.locator(".ask-card");
  await expect(card).toContainText("@you should the menu show prices?", { timeout: 15_000 });
  await expect(card).not.toContainText("Fresh from the oven");
  await page.screenshot({ path: testInfo.outputPath("ask-card.png") });
  // In a long list no message lies over the next one.
  expect(await page.locator("#messages .msg:not(.folded)").evaluateAll((l) => l.filter((e, i) => l[i + 1] && e.getBoundingClientRect().bottom > l[i + 1].getBoundingClientRect().top + 0.5).length)).toBe(0);
  expect(await page.locator("#messages .msg:not(.folded)").evaluateAll((l) => l.filter((e) => e.scrollHeight > e.clientHeight + 20).length)).toBe(0);
  await openMenu(page, testInfo);
  const ask = page.locator("#asks li", { hasText: "Should the menu show prices?" }).last();
  await expect(ask).toBeVisible();
  await expect(ask).not.toContainText("Fresh from the oven");
  await page.locator("#asks-section").screenshot({ path: testInfo.outputPath("needs-you.png") });
  await press(ask.locator(".ask-done"), testInfo); // closed without an answer: the card goes too
  await expect(page.locator("#messages .msg.asks-you", { hasText: "Fresh from the oven" }).last().locator(".ask-card")).toHaveCount(0);
});

test("message menu: one button on a phone, icons on a computer", async ({ page }, testInfo) => {
  const word = `menu${testInfo.project.name}${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E echo ${word}`);
  await expect(page.locator(".msg.agent", { hasText: `Echo: ${word}` })).toBeVisible({ timeout: 15_000 });
  const mine = page.locator("#messages .msg.user", { hasText: word });
  const menu = mine.locator(".msg-actions"), more = mine.locator(".msg-more");
  if (!isPhone(testInfo)) {
    await expect(more).toBeHidden();
    await mine.hover();
    await expect(menu.locator('[data-act="pin"]')).toBeVisible();
    return;
  }
  await expect(menu).toBeHidden();
  await more.tap();
  await expect(menu).toBeVisible();
  await expect(more).toHaveAttribute("aria-expanded", "true");
  const b = await menu.boundingBox(), vp = page.viewportSize();
  expect(b.x).toBeGreaterThanOrEqual(0);
  expect(b.y).toBeGreaterThanOrEqual(0);
  expect(b.x + b.width).toBeLessThanOrEqual(vp.width);
  expect(b.y + b.height).toBeLessThanOrEqual(vp.height);
  for (const act of await menu.locator("button").all()) expect((await act.boundingBox()).height).toBeGreaterThanOrEqual(40);
  await page.screenshot({ path: testInfo.outputPath("message-menu.png") });
  await page.locator("#chat-title").tap(); // a tap elsewhere closes it
  await expect(menu).toBeHidden();
  await more.tap();
  await menu.locator('[data-act="pin"]').tap(); // so does a choice
  await expect(mine.locator(".pinned-mark")).toBeVisible();
  await expect(mine.locator(".msg-actions")).toBeHidden();
});

test("side menu: Needs you comes first, then Channels, Agents and the row at the bottom", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E ask");
  await expect(page.locator("#messages .msg.asks-you").last()).toHaveClass(/ask-open/, { timeout: 15_000 });
  await openMenu(page, testInfo);
  const y = async (sel) => (await page.locator(sel).boundingBox()).y;
  expect(await y("#asks-section")).toBeLessThan(await y("#channels"));
  expect(await y("#channels")).toBeLessThan(await y("#dms"));
  expect(await y("#dms")).toBeLessThan(await y("#routines-btn"));
  // A name sits in the middle of its row.
  const row = await page.locator("#channels li").first().boundingBox(), label = await page.locator("#channels li .nav-label").first().boundingBox();
  expect(Math.abs(row.y + row.height / 2 - (label.y + label.height / 2))).toBeLessThanOrEqual(1.5);
  await page.screenshot({ path: testInfo.outputPath("menu-new.png") });
});

test("side menu: an agent that is working says so", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E slow");
  await expect(page.locator(".msg.agent.running")).toBeVisible();
  const tag = page.locator('#dms li[data-id="dm-assistant"] .working');
  await expect(tag).toHaveText("Working");
  await expect(tag).toHaveCount(0, { timeout: 15_000 });
});

test("message box: the text has the whole width, the tools are below it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const form = await page.locator("#composer").boundingBox();
  const box = page.locator("#composer textarea");
  const b = await box.boundingBox(), sendBtn = await page.locator("#composer button[type=submit]").boundingBox();
  expect(b.width).toBeGreaterThan(form.width * 0.9);
  for (const sel of [".attach-btn", ".mode-pick", ".later-btn", "button[type=submit]"]) {
    const t = await page.locator(`#composer ${sel}`).boundingBox();
    expect(t.y, sel).toBeGreaterThanOrEqual(b.y + b.height - 1);
    expect(t.height, sel).toBeGreaterThanOrEqual(isPhone(testInfo) ? 38 : 34);
  }
  expect(form.x + form.width - (sendBtn.x + sendBtn.width)).toBeLessThanOrEqual(12); // Send is on the right
  // It grows with the text and stays on the screen.
  await box.fill(Array(30).fill("one more line").join("\n"));
  const g = await page.locator("#composer").boundingBox();
  expect(g.height).toBeGreaterThan(form.height + 60);
  expect(g.y + g.height).toBeLessThanOrEqual(page.viewportSize().height);
  await page.screenshot({ path: testInfo.outputPath("composer-long.png") });
  await box.fill("");
});

test("message box: Send with only blank lines clears them and the box shrinks back", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const box = page.locator("#composer textarea");
  const small = (await box.boundingBox()).height;
  const before = await page.locator("#messages .msg").count();
  await box.fill("\n\n\n\n");
  await expect.poll(async () => (await box.boundingBox()).height).toBeGreaterThan(small + 40);
  await page.screenshot({ path: testInfo.outputPath("composer-blank-lines.png") });
  await press(page.locator("#composer button[type=submit]"), testInfo);
  await expect(box).toHaveValue("");
  await expect.poll(async () => (await box.boundingBox()).height).toBeLessThanOrEqual(small + 1);
  expect(await page.locator("#messages .msg").count()).toBe(before); // nothing was sent
  await page.screenshot({ path: testInfo.outputPath("composer-cleared.png") });
});

test("@you asks: Needs you shows plain text, and the DM link opens the agent's DM", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E ask");
  await expect(page.locator(".msg.agent").last()).toContainText("should I use");
  await openMenu(page, testInfo);
  const ask = page.locator("#asks li").last();
  await expect(ask).toContainText("Should I use blue or green?"); // no ** markdown, no @you
  // In a DM, a mention is a link to that agent's DM (PR #48).
  await press(page.locator('.sidebar li[data-id="dm-assistant"]'), testInfo);
  await expect(page.locator("#chat-title")).toContainText("assistant");
  const text = `Ask @writer about it ${Date.now()}`;
  await send(page, text);
  // Wait for the answer: the message list is drawn again when it comes,
  // and a tap during that redraw can land on the old list.
  const mine = page.locator(".msg.user", { hasText: text.slice(-6) });
  await expect(mine).toHaveCount(1);
  await expect(page.locator(".msg").last()).toHaveClass(/agent/);
  await expect(page.locator(".msg").last().locator("button.usage")).toBeVisible(); // the run has ended
  const mention = mine.locator(".mention", { hasText: "@writer" });
  // A late redraw of the list (the reply's last events) can swallow one tap:
  // tap again until the DM opens.
  await expect(async () => {
    await press(mention, testInfo);
    await expect(page.locator("#chat-title")).toContainText("writer", { timeout: 2_000 });
  }).toPass({ timeout: 15_000 });
});

test.describe("message list states", () => {
  // Block service workers so page.route intercepts the fetch calls.
  test.use({ serviceWorkers: "block" });

  test("slow history shows a loading bar then messages", async ({ page }, testInfo) => {
    // Delay all History requests by 1.5s so the loading bar is visible.
    await page.route("**/v1/rpc/History", async (route) => {
      await new Promise((r) => setTimeout(r, 1500));
      await route.continue();
    });
    await page.goto("/");
    // The loading bar should appear while history loads.
    await expect(page.locator("#messages .load-bar")).toBeVisible();
    // Then messages load (the bar goes away).
    await expect(page.locator("#messages .load-bar")).not.toBeVisible();
    // The #main channel always has messages after the loading bar goes.
    await expect(page.locator("#messages .msg").first()).toBeVisible();
  });

  test("a failed history request shows an error and Try again reloads", async ({ page }, testInfo) => {
    // Fail the first History request, then let it through.
    let tried = false;
    await page.route("**/v1/rpc/History", async (route) => {
      if (!tried) {
        tried = true;
        await route.fulfill({ status: 500, body: "server error" });
        return;
      }
      await route.continue();
    });
    await page.goto("/");
    // Error should show.
    await expect(page.locator(".messages-error")).toBeVisible();
    await expect(page.locator(".messages-error")).toContainText("Could not load messages");
    // Click "Try again".
    await page.locator(".messages-error button", { hasText: "Try again" }).click();
    // This time it should load: wait for a message (the bar may go by too fast to see).
    await expect(page.locator("#messages .msg").first()).toBeVisible();
    await expect(page.locator("#messages .load-bar")).toHaveCount(0);
    await expect(page.locator(".messages-error")).toHaveCount(0);
  });
});

test("working agent: shows Thinking… until it writes, then the reply", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E think ${testInfo.project.name}${Date.now()}`);
  const running = page.locator(".msg.agent.running").last();
  await expect(running.locator(".thinking")).toBeVisible();
  await expect(running.locator(".thinking")).toHaveText("Thinking...");
  await running.screenshot({ path: testInfo.outputPath("thinking.png") });
  const done = page.locator(".msg.agent", { hasText: "Done thinking." }).last();
  await expect(done).toBeVisible({ timeout: 15000 });
  await expect(done.locator(".thinking")).toHaveCount(0);
});

test("working agent: the model's thinking and the tool call it writes show live", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // Its own channel: other tests' agents work in #main at the same time.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `reason-${testInfo.project.name}-${Date.now()}`.toLowerCase();
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-agent").selectOption("assistant");
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, "E2E reason");
  const running = page.locator(".msg.agent.running").last();
  const box = running.locator(".thinking-box .reasoning");
  await expect(box).toContainText("Step one: read the question.");
  await expect(box).toContainText("Step three: answer.");
  await running.screenshot({ path: testInfo.outputPath("thinking-live.png") });
  await expect(running.locator(".think-label")).toContainText(/Writing Current time · \d/);
  await running.screenshot({ path: testInfo.outputPath("thinking-writing.png") });
  // The tool card comes, then the answer; the thinking is not kept.
  const done = page.locator(".msg.agent", { hasText: "Done:" }).last();
  await expect(done).toBeVisible({ timeout: 15000 });
  await expect(done.locator(".tool")).toHaveCount(1);
  await expect(done.locator(".thinking-box")).toHaveCount(0);
});

test("agent editor: Thinking is saved", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click(); // a new agent
  await expect(page.locator("#af-thinking")).toHaveValue("");
  const who = `think${testInfo.project.name}${Date.now()}`.toLowerCase().slice(0, 30);
  await page.locator("#af-handle").fill(who);
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-thinking").selectOption("medium");
  await page.locator("#af-thinking").scrollIntoViewIfNeeded();
  await page.locator("#agent-modal .modal-box").screenshot({ path: testInfo.outputPath("thinking-setting.png") });
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await expect(page.locator("#af-thinking")).toHaveValue("medium");
  await page.locator("#af-delete").click();
  await page.locator("#af-delete").click(); // click again to delete
  await expect(page.locator(`#agent-list li[data-h="${who}"]`)).toHaveCount(0);
});

test("steering: a message sent while the agent works shows in its reply, where it read it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `steer-${testInfo.project.name}-${Date.now()}`.toLowerCase();
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-agent").selectOption("assistant");
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, "E2E steerme");
  const running = page.locator(".msg.agent.running").last();
  await expect(running).toContainText("Starting the work.");
  await send(page, "use the blue color");
  await expect(page.locator(".steer-note")).toContainText("Sent to @assistant while it was working");
  // Read after the tool: it moves into the reply, after the tool card.
  const reply = page.locator(".msg.agent", { hasText: "Changed course: use the blue color" });
  await expect(reply).toBeVisible({ timeout: 15000 });
  const step = reply.locator(".steer-step");
  await expect(step).toContainText("use the blue color");
  const order = await reply.evaluate((el) => [...el.querySelectorAll(".tool, .steer-step")].map((x) => x.className.split(" ")[0]));
  expect(order).toEqual(["tool", "steer-step"]);
  await expect(page.locator(".msg.user:not(.folded)", { hasText: "use the blue color" })).toHaveCount(0);
  await reply.screenshot({ path: testInfo.outputPath("steer-in-reply.png") });
  // The same after a reload: once, inside the reply.
  await page.reload();
  await expect(page.locator("#chat-title")).toBeVisible();
  if (!(await page.locator("#chat-title").textContent()).includes(name)) {
    await openMenu(page, testInfo);
    await press(page.locator("#channels li", { hasText: name }), testInfo);
  }
  await expect(page.locator("#chat-title")).toContainText(name);
  await expect(page.locator(".msg.agent .steer-step", { hasText: "use the blue color" })).toHaveCount(1);
  await expect(page.locator(".msg.user:not(.folded)", { hasText: "use the blue color" })).toHaveCount(0);
  await expect(page.locator(".msg.user", { hasText: "E2E steerme" })).toBeVisible();
});

test("unread counts: a reply in another channel shows a number; reading it on another device clears it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `unread-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-agent").selectOption("assistant");
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, "E2E slow");
  await expect(page.locator(".msg.agent.running")).toContainText("Working on the slow job");

  // Go to #main while the agent works; its reply then counts as new.
  await openMenu(page, testInfo);
  await press(page.locator("#channels li", { hasText: /^# main$/ }), testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");
  const item = page.locator("#channels li", { hasText: name });
  await expect(item.locator(".unread-count")).toHaveText("1", { timeout: 15000 });
  await expect(page.locator("#channels li", { hasText: /^# main$/ }).locator(".unread-count")).toHaveCount(0);
  await openMenu(page, testInfo);
  await page.locator(".sidebar").screenshot({ path: testInfo.outputPath("unread-sidebar.png") });
  if (isPhone(testInfo)) {
    // Close the menu again: tap the dimmed part on the right.
    const vp = page.viewportSize();
    await page.touchscreen.tap(vp.width - 8, vp.height / 2);
    await expect(page.locator("body")).not.toHaveClass(/nav-open/);
  }

  // Another device sees the same count (the server keeps it)...
  const other = await page.context().newPage();
  await other.goto("/");
  await expect(other.locator("#chat-title")).toContainText("main");
  const otherItem = other.locator("#channels li", { hasText: name });
  await expect(otherItem.locator(".unread-count")).toHaveText("1");
  // ...and reading the channel there clears it here too.
  await openMenu(other, testInfo);
  await press(otherItem, testInfo);
  await expect(other.locator("#chat-title")).toContainText(name);
  await expect(other.locator(".msg.agent", { hasText: "slow job finished." })).toHaveCount(1);
  await expect(item.locator(".unread-count")).toHaveCount(0);
  await other.close();

  // After a reload it stays read.
  await page.reload();
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#channels li", { hasText: name })).toHaveCount(1);
  await expect(page.locator("#channels li", { hasText: name }).locator(".unread-count")).toHaveCount(0);
});

test("appearance: light theme from Settings, kept after a reload; System follows the device", async ({ page }, testInfo) => {
  const bg = () => page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor);
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  expect(await bg()).toBe("rgb(18, 26, 34)"); // dark: the test browser asks for dark
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  await expect(page.locator('input[name="theme"][value="system"]')).toBeChecked();
  await press(page.locator(".theme-pick label", { hasText: "Light" }), testInfo);
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  expect(await bg()).toBe("rgb(255, 255, 255)");
  // The status bar: both theme-color tags take the chosen theme's colour.
  const darkTag = page.locator('meta[name="theme-color"][media*="dark"]');
  const lightTag = page.locator('meta[name="theme-color"][media*="light"]');
  await expect(darkTag).toHaveAttribute("content", "#ffffff");
  await expect(lightTag).toHaveAttribute("content", "#ffffff");
  await page.locator("#settings-modal .modal-box").screenshot({ path: testInfo.outputPath("theme-settings.png") });
  await press(page.locator("#settings-close"), testInfo);

  // Some messages to look at, in the light theme.
  await send(page, "@assistant E2E markdown");
  await expect(page.locator(".msg.agent").last().locator("table")).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("theme-light-chat.png") });
  if (isPhone(testInfo)) {
    await openMenu(page, testInfo);
    await page.locator(".sidebar").screenshot({ path: testInfo.outputPath("theme-light-menu.png") });
    const vp = page.viewportSize();
    await page.touchscreen.tap(vp.width - 8, vp.height / 2);
  }

  // Kept on this device after a reload, without a dark flash first.
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  expect(await bg()).toBe("rgb(255, 255, 255)");
  await expect(darkTag).toHaveAttribute("content", "#ffffff"); // set by theme.js before drawing

  // System: follows the device again (dark here, light when the device is light).
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  await expect(page.locator('input[name="theme"][value="light"]')).toBeChecked();
  await press(page.locator(".theme-pick label", { hasText: "System" }), testInfo);
  await expect(page.locator("html")).not.toHaveAttribute("data-theme", /.*/);
  expect(await bg()).toBe("rgb(18, 26, 34)");
  // Each tag has its own theme's colour again, so the phone switches the status bar by itself.
  await expect(darkTag).toHaveAttribute("content", "#121a22");
  await expect(lightTag).toHaveAttribute("content", "#ffffff");
  await page.emulateMedia({ colorScheme: "light" });
  expect(await bg()).toBe("rgb(255, 255, 255)");
  await page.emulateMedia({ colorScheme: "dark" });
  expect(await bg()).toBe("rgb(18, 26, 34)");
});

test("font: the app loads its own font, and screens fit with it", async ({ page }, testInfo) => {
  const outside = [];
  page.on("request", (r) => { if (/^https?:/.test(r.url()) && !r.url().startsWith("http://127.0.0.1:")) outside.push(r.url()); });
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const loaded = () => page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].some((f) => f.family.includes("Plus Jakarta Sans") && f.status === "loaded");
  });
  await expect.poll(loaded).toBe(true);
  expect(await page.evaluate(() => getComputedStyle(document.body).fontFamily)).toContain("Plus Jakarta Sans");
  // Buttons and fields too, and the message box matches the mirror behind it that paints mentions.
  const font = (sel) => page.locator(sel).evaluate((el) => { const c = getComputedStyle(el); return [c.fontFamily, c.fontSize, c.wordSpacing].join("|"); });
  expect(await font("#composer button[type=submit]")).toContain("Plus Jakarta Sans");
  expect(await font("#composer textarea")).toBe(await font("#composer .input-mirror"));
  // Nothing sticks out sideways: the page, then every Settings group.
  const fits = (sel) => page.locator(sel).evaluate((el) => el.scrollWidth <= el.clientWidth + 1);
  expect(await fits("html")).toBe(true);
  await openMenu(page, testInfo);
  expect(await fits(".sidebar")).toBe(true);
  await page.screenshot({ path: testInfo.outputPath("font-menu.png") });
  await openSettings(page, testInfo, "general");
  for (const group of ["general", "models", "spending", "skills", "server"]) {
    await settingsGroup(page, testInfo, group);
    expect(await fits(".set-content"), group).toBe(true);
    await page.screenshot({ path: testInfo.outputPath(`font-settings-${group}.png`) });
  }
  expect(outside).toEqual([]);
  // The server lets the browser keep the font (the version is in its name).
  const file = await page.request.get("/fonts/plus-jakarta-sans-6.0.2-latin.woff2");
  expect(file.headers()["content-type"]).toBe("font/woff2");
  expect(file.headers()["cache-control"]).toContain("immutable");
});

test("scheduled task form: the schedule / watcher switch keeps its height on a small phone", async ({ page }, testInfo) => {
  if (isPhone(testInfo)) await page.setViewportSize({ width: 375, height: 600 });
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  const watch = page.locator('#routine-form label:has(input[value="watch"])');
  await expect(watch).toBeVisible();
  expect((await watch.boundingBox()).height).toBeGreaterThanOrEqual(28);
  await press(watch, testInfo);
  await expect(page.locator("#rf-watch")).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("scheduled-switch.png") });
});

test("enter key: Settings picks Send or New line for this device", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  await expect(page.locator('input[name="enter-key"][value="send"]')).toBeChecked(); // the default
  await press(page.locator(".theme-pick label", { hasText: "New line" }), testInfo);
  await page.locator("#theme-section").screenshot({ path: testInfo.outputPath("enter-key-settings.png") });
  await press(page.locator("#settings-close"), testInfo);

  // New line: Enter adds a line; Ctrl+Enter sends.
  const box = page.locator("#composer textarea");
  const word = `nl${testInfo.project.name}${Date.now()}`.toLowerCase();
  await box.click();
  await expect(box).toHaveAttribute("enterkeyhint", "enter");
  await box.fill(`@assistant E2E echo ${word}`);
  await box.press("Enter");
  await box.type("second line");
  await expect(box).toHaveValue(`@assistant E2E echo ${word}\nsecond line`);
  await expect(page.locator(".msg.user", { hasText: word })).toHaveCount(0);
  await box.press("Control+Enter");
  await expect(page.locator(".msg.user", { hasText: word })).toHaveCount(1);
  await expect(box).toHaveValue("");

  // Kept after a reload; back to Send: Enter sends again.
  await page.reload();
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  await expect(page.locator('input[name="enter-key"][value="newline"]')).toBeChecked();
  await press(page.locator(".theme-pick label", { hasText: "Sends" }), testInfo);
  await press(page.locator("#settings-close"), testInfo);
  const word2 = `${word}b`;
  await box.click();
  await expect(box).toHaveAttribute("enterkeyhint", "send");
  await box.fill(`@assistant E2E echo ${word2}`);
  await box.press("Enter");
  await expect(page.locator(".msg.user", { hasText: word2 })).toHaveCount(1);
});

test("an empty channel shows No messages yet", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // Create a new channel.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `empty-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  // Should auto-open the new channel.
  await expect(page.locator("#chat-title")).toContainText(name);
  // No messages, so the empty text should show.
  await expect(page.locator("#messages")).toHaveAttribute("data-empty", /No messages yet/);
  // No loading bar or error.
  await expect(page.locator("#messages .load-bar")).toHaveCount(0);
  await expect(page.locator(".messages-error")).toHaveCount(0);
});

test.describe("agents working when the app opens", () => {
  test.use({ serviceWorkers: "block" });

  test("a page opened mid-run shows the working agent; it then finishes", async ({ page }, testInfo) => {
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await send(page, "@assistant E2E slow");
    await expect(page.locator(".msg.agent.running").last()).toContainText("Working on the slow job");

    // A second page = the PWA opened (or woken up) while the agent works.
    const late = await page.context().newPage();
    await late.goto("/");
    await expect(late.locator("#chat-title")).toContainText("main");
    const working = late.locator(".msg.agent.running");
    await expect(working).toHaveCount(1);
    await expect(working).toContainText("@assistant");
    await expect(working).toContainText("Working on the slow job");
    await expect(working.locator("button.stop")).toBeVisible();
    const finished = late.locator(".msg.agent", { hasText: "slow job finished." });
    const before = await finished.count(); // from earlier runs of this test
    await late.screenshot({ path: testInfo.outputPath("mid-run.png") });

    // The live events carry on from there.
    await expect(late.locator(".msg.agent").last()).toContainText("slow job finished.", { timeout: 10_000 });
    await expect(late.locator(".msg.agent.running")).toHaveCount(0);
    await expect(finished).toHaveCount(before + 1); // drawn once, not twice
    await late.close();
  });

  test("the refresh button reloads the messages", async ({ page }, testInfo) => {
    let calls = 0;
    await page.route("**/v1/rpc/History", async (route) => {
      calls++;
      if (calls > 1) await new Promise((r) => setTimeout(r, 800));
      await route.continue();
    });
    await page.goto("/");
    await expect(page.locator("#messages .msg").first()).toBeVisible();
    const btn = page.locator("#refresh-btn");
    await expect(btn).toBeVisible();
    await press(btn, testInfo);
    await expect(page.locator("#messages .load-bar")).toBeVisible();
    await expect(btn).toHaveClass(/busy/);
    await page.screenshot({ path: testInfo.outputPath("refresh.png") });
    await expect(page.locator("#messages .msg").first()).toBeVisible();
    await expect(page.locator("#messages .load-bar")).toHaveCount(0);
    await expect(btn).not.toHaveClass(/busy/);
    await expect(page.locator("#banner")).toBeHidden(); // no error
    expect(calls).toBe(2);
  });
});

test.describe("update banner", () => {
  // The app's service worker would fetch "/" itself, past page.route().
  test.use({ serviceWorkers: "block" });

test("update banner when the server has a newer web app", async ({ page }) => {
  // Make the app's check of "/" see another build (as after a server update).
  await page.route("**/", (route) =>
    route.request().isNavigationRequest() ? route.continue() : route.fulfill({ body: "<html>new build</html>" }));
  await page.goto("/");
  await expect(page.locator("#banner")).toContainText("Gotong was updated");
});
});

test("local models: Settings shows a small Ollama context with a warning", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  const status = page.locator("#lm-status");
  await expect(status).toContainText("local/fake");
  await expect(status).toContainText("running, 4,096 tokens of context");
  await expect(status.locator(".lm-small")).toContainText("OLLAMA_CONTEXT_LENGTH=16384");
  await page.locator("#lm-save").scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("local-models.png") }); // for a look by a person
});

test("an empty answer from the model is shown, not dropped", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const agents = page.locator(".msg.agent");
  const before = await agents.count();
  await send(page, "@assistant E2E empty");
  await expect(agents).toHaveCount(before + 1, { timeout: 15000 });
  await expect(agents.last()).toContainText("The model gave an empty answer");
});

// A 1x1 PNG.
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

test("file library: every file is listed, search and channel filter work, Show opens the message", async ({ page }, testInfo) => {
  const u = `${testInfo.project.name}-${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `lib-${u}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await page.locator("#composer .file-input").setInputFiles([
    { name: `pic-${u}.png`, mimeType: "image/png", buffer: PNG },
    { name: `notes-${u}.md`, mimeType: "text/markdown", buffer: Buffer.from("library notes") },
  ]);
  await expect(page.locator("#composer .att-chip.ready")).toHaveCount(2);
  await send(page, "two files for the library");
  await expect(page.locator(".msg.user").last().locator(".att-file")).toContainText(`notes-${u}.md`);
  await openMenu(page, testInfo);
  await press(page.locator("#channels li", { hasText: /^# main$/ }), testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");

  await openMenu(page, testInfo);
  await press(page.locator("#library-btn"), testInfo);
  const list = page.locator("#library-list");
  await expect(list.locator("li", { hasText: `notes-${u}.md` })).toBeVisible();
  // Search by name (any case): only this test's files.
  await page.locator("#library-search").fill(u.toUpperCase());
  await expect(list.locator("li")).toHaveCount(2);
  await expect(list.locator("li").first()).toContainText(`pic-${u}.png`);
  await expect(list.locator("li").first()).toContainText(`# ${name}`);
  await expect(list.locator("li").first()).toContainText("you");
  await page.locator("#library-modal .modal-box").screenshot({ path: testInfo.outputPath("library-list.png") });
  // Another channel has none of them.
  await page.locator("#library-channel").selectOption({ label: "# main" });
  await expect(list.locator("li.empty")).toHaveText("No file names match.");
  await page.locator("#library-channel").selectOption({ label: `# ${name}` });
  await expect(list.locator("li")).toHaveCount(2);
  // The picture opens big.
  await press(list.locator("li", { hasText: `pic-${u}.png` }).locator(".lib-name"), testInfo);
  await expect(page.locator("#viewer")).toBeVisible();
  await expect(page.locator("#viewer-name")).toHaveText(`pic-${u}.png`);
  await page.keyboard.press("Escape");
  await expect(page.locator("#viewer")).toBeHidden();
  // Show opens the channel at the message.
  await press(list.locator("li", { hasText: `notes-${u}.md` }).locator(".lib-show"), testInfo);
  await expect(page.locator("#library-modal")).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText(name);
  await expect(page.locator(".msg.user", { hasText: "two files for the library" })).toBeVisible();
});

test("agent files: a project's files are listed by folder, hidden ones and links are not, text and pictures open, files save", async ({ page }, testInfo) => {
  const u = `af-${testInfo.project.name}-${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  await page.locator("#proj-add").scrollIntoViewIfNeeded();
  const { repo, pname } = await projectChannel(page, testInfo, u);
  await press(page.locator("#settings-close"), testInfo);

  // Files an agent could have written in the project folder (the server
  // runs on this machine), plus ones the tab must never show.
  const outside = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-outside-"));
  fs.writeFileSync(path.join(outside, `secret-${u}.txt`), "outside the folder");
  fs.mkdirSync(path.join(repo, "notes"), { recursive: true });
  fs.writeFileSync(path.join(repo, "notes", `plan-${u}.md`), `# Plan ${u}\n<b>not bold</b>`);
  fs.writeFileSync(path.join(repo, `pic-${u}.png`), PNG);
  fs.writeFileSync(path.join(repo, `.env-${u}`), "KEY=secret");
  fs.mkdirSync(path.join(repo, "node_modules"), { recursive: true });
  fs.writeFileSync(path.join(repo, "node_modules", `dep-${u}.js`), "js");
  fs.symlinkSync(path.join(outside, `secret-${u}.txt`), path.join(repo, `link-${u}.txt`));

  await openMenu(page, testInfo);
  await press(page.locator("#library-btn"), testInfo);
  await expect(page.locator("#lib-tab-chat")).toHaveAttribute("aria-selected", "true");
  await press(page.locator("#lib-tab-agent"), testInfo);
  await expect(page.locator("#lib-agent")).toBeVisible();
  await expect(page.locator("#lib-chat")).toBeHidden();
  await page.locator("#agent-files-search").fill(u.toUpperCase());
  const group = page.locator("#agent-files .af-group", { hasText: pname });
  await expect(group.locator(".af-kind")).toHaveText("Project");
  await expect(group.locator("li")).toHaveCount(2);
  await expect(group.locator("li", { hasText: `plan-${u}.md` })).toContainText("notes/");
  await expect(page.locator("#agent-files")).not.toContainText(`.env-${u}`);
  await expect(page.locator("#agent-files")).not.toContainText(`dep-${u}.js`);
  await expect(page.locator("#agent-files")).not.toContainText(`link-${u}.txt`);
  await page.locator("#library-modal .modal-box").screenshot({ path: testInfo.outputPath("agent-files.png") });
  // The window fits the screen.
  const box = await page.locator("#library-modal .modal-box").boundingBox();
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize().width + 1);

  // A text file opens as plain text (never as a web page).
  await press(group.locator("li", { hasText: `plan-${u}.md` }).locator(".lib-name"), testInfo);
  await expect(page.locator("#viewer")).toBeVisible();
  await expect(page.locator("#viewer-name")).toHaveText(`plan-${u}.md`);
  await expect(page.locator("#viewer-text")).toContainText(`<b>not bold</b>`);
  await expect(page.locator("#viewer-text b")).toHaveCount(0);
  await expect(page.locator("#viewer-img")).toBeHidden();
  await page.screenshot({ path: testInfo.outputPath("agent-file-text.png") });
  await press(page.locator("#viewer-close"), testInfo);
  await expect(page.locator("#viewer")).toBeHidden();
  // A picture opens big.
  await press(group.locator("li", { hasText: `pic-${u}.png` }).locator(".lib-name"), testInfo);
  await expect(page.locator("#viewer-img")).toHaveAttribute("src", /^data:image\/png;base64,/);
  await expect(page.locator("#viewer-text")).toBeHidden();
  await page.keyboard.press("Escape");
  await expect(page.locator("#viewer")).toBeHidden();
  // Save downloads the file as it is.
  const [download] = await Promise.all([page.waitForEvent("download"),
    press(group.locator("li", { hasText: `plan-${u}.md` }).locator(".lib-save"), testInfo)]);
  expect(download.suggestedFilename()).toBe(`plan-${u}.md`);
  expect(fs.readFileSync(await download.path(), "utf8")).toContain(`# Plan ${u}`);
  await expect(page.locator("#agent-files-msg")).toBeEmpty();

  // A name nothing has.
  await page.locator("#agent-files-search").fill(`nothing-${u}`);
  await expect(page.locator("#agent-files .empty")).toHaveText("No file names match.");
  // The tab you picked opens next time.
  await press(page.locator("#library-close"), testInfo);
  await openMenu(page, testInfo);
  await press(page.locator("#library-btn"), testInfo);
  await expect(page.locator("#lib-tab-agent")).toHaveAttribute("aria-selected", "true");
  await press(page.locator("#lib-tab-chat"), testInfo);
  await expect(page.locator("#lib-chat")).toBeVisible();
});

test("files: attach an image and a text file, the agent gets them, the image opens big", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await page.locator("#composer .file-input").setInputFiles([
    { name: "e2e.png", mimeType: "image/png", buffer: PNG },
    { name: "notes.md", mimeType: "text/markdown", buffer: Buffer.from("the secret word is mango") },
  ]);
  await expect(page.locator("#composer .att-chip.ready")).toHaveCount(2);
  await expect(page.locator("#composer .att-chip img")).toHaveCount(1); // the picture's preview
  const agents = page.locator(".msg.agent");
  const before = await agents.count();
  await send(page, "@assistant E2E files");
  await expect(page.locator("#composer .att-chip")).toHaveCount(0); // the box is empty again
  await expect(agents).toHaveCount(before + 1);
  // local/fake can't see images: it gets a note instead, and the text file's text.
  const reply = agents.last();
  await expect(reply).toContainText("Got 0 image(s), 0 PDF(s), 1 note(s)");
  await expect(reply).toContainText("mango");
  await expect(reply).toContainText(/\[Attached: e2e\.png \(image, 70 bytes, id file_\w+\), notes\.md \(text file, 24 bytes, id file_\w+\)\]/);
  const mine = page.locator(".msg.user").last();
  await expect(mine.locator(".att-img img")).toHaveAttribute("src", /^data:image\/png;base64,/);
  await expect(mine.locator(".att-file")).toContainText("notes.md");
  await page.screenshot({ path: testInfo.outputPath("files-message.png") });
  await press(mine.locator(".att-img"), testInfo);
  await expect(page.locator("#viewer")).toBeVisible();
  await expect(page.locator("#viewer-img")).toHaveAttribute("src", /^data:image\/png;base64,/);
  await expect(page.locator("#viewer-name")).toHaveText("e2e.png");
  await page.screenshot({ path: testInfo.outputPath("files-viewer.png") });
  await press(page.locator("#viewer-close"), testInfo);
  await expect(page.locator("#viewer")).toBeHidden();
});

test("files: a file that can't be sent shows an error; a chip can be removed", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await page.locator("#composer .file-input").setInputFiles([
    { name: "tool.bin", mimeType: "application/octet-stream", buffer: Buffer.from([0x7f, 0x45, 0x4c, 0x46, 0, 1, 2, 3]) },
    { name: "ok.txt", mimeType: "text/plain", buffer: Buffer.from("fine") },
  ]);
  const bad = page.locator("#composer .att-chip.error");
  await expect(bad).toContainText("Can't send");
  await expect(bad).toHaveAttribute("title", /only images/);
  await expect(page.locator("#banner")).toContainText("tool.bin: only images");
  await expect(bad.locator(".att-remove")).toBeInViewport(); // the × stays on screen on a phone
  await expect(page.locator("#composer .att-chip.ready")).toHaveCount(1);
  // Each removal redraws the chips: remove the first one, twice.
  await page.locator("#composer .att-remove").first().click();
  await expect(page.locator("#composer .att-chip")).toHaveCount(1);
  await page.locator("#composer .att-remove").first().click();
  await expect(page.locator("#composer .att-chip")).toHaveCount(0);
  await expect(page.locator("#composer .attachments")).toBeHidden();
});

test("files: a message with only a file is sent, and the file can be saved", async ({ page }, testInfo) => {
  test.skip(isPhone(testInfo), "downloads are checked on desktop");
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const users = page.locator(".msg.user");
  const agents = page.locator(".msg.agent");
  const before = await users.count();
  const agentsBefore = await agents.count();
  await page.locator("#composer .file-input").setInputFiles([{ name: "plan.txt", mimeType: "text/plain", buffer: Buffer.from("step one") }]);
  await expect(page.locator("#composer .att-chip.ready")).toHaveCount(1);
  await page.locator("#composer button[type=submit]").click();
  await expect(users).toHaveCount(before + 1);
  const chip = users.last().locator(".att-file");
  await expect(chip).toContainText("plan.txt");
  const [download] = await Promise.all([page.waitForEvent("download"), chip.click()]);
  expect(download.suggestedFilename()).toBe("plan.txt");
  // The default agent answers a message with only a file; let it finish.
  await expect(agents).toHaveCount(agentsBefore + 1);
});

test("files: an agent opens a file sent earlier with read_file", async ({ page }, testInfo) => {
  const u = `${isPhone(testInfo) ? "iphone" : "desktop"}-${Date.now()}`;
  const name = `old-${u}.md`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const agents = page.locator(".msg.agent");
  const before = await agents.count();
  await page.locator("#composer .file-input").setInputFiles([{ name, mimeType: "text/markdown", buffer: Buffer.from(`kiwi-${u}`) }]);
  await expect(page.locator("#composer .att-chip.ready")).toHaveCount(1);
  await send(page, `@assistant E2E echo stored-${u}`);
  await expect(agents).toHaveCount(before + 1);
  await send(page, `@assistant E2E readfile ${name}`);
  await expect(agents).toHaveCount(before + 2);
  const reply = agents.last();
  await expect(reply).toContainText(`Read: File ${name}:`);
  await expect(reply).toContainText(`kiwi-${u}`);
  await page.screenshot({ path: testInfo.outputPath("read-file.png") });
});

test("model picker: provider first, then its models; tapping a filter keeps the list open", async ({ page }, testInfo) => {
  const who = isPhone(testInfo) ? "writer" : "assistant";
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${who}"]`).click();
  await expect(page.locator("#af-model")).toHaveValue("local/fake");
  await press(page.locator("#af-model"), testInfo);
  const panel = page.locator(".mp-panel:not(.hidden)");
  await expect(panel).toHaveCount(1);
  // It opens on the agent's own provider, with a way back to all of them.
  await expect(panel.locator(".mp-title")).toHaveText("Local models");
  await expect(panel.locator(".mp-row", { hasText: "local/fake" })).toBeVisible();
  for (const name of ["Free", "All"]) {
    await press(panel.locator(".mp-chip", { hasText: name }), testInfo);
    await expect(panel).toHaveCount(1); // still open
    await expect(panel.locator(".mp-chip.on")).toHaveText(name);
  }
  await press(panel.locator(".mp-back"), testInfo);
  const conns = panel.locator(".mp-conn");
  await expect(conns.filter({ hasText: "OpenRouter" })).toHaveCount(1);
  await expect(conns.filter({ hasText: "Local models" })).toContainText("1 model");
  await page.screenshot({ path: testInfo.outputPath("picker-providers.png") });
  await press(conns.filter({ hasText: "OpenRouter" }), testInfo);
  await expect(panel.locator(".mp-title")).toHaveText("OpenRouter");
  await expect(panel.locator(".mp-row").first()).toBeVisible({ timeout: 30_000 });
  await page.screenshot({ path: testInfo.outputPath("picker-filter.png") });
  await press(panel.locator(".mp-back"), testInfo);
  await press(conns.filter({ hasText: "Local models" }), testInfo);
  await press(panel.locator(".mp-row", { hasText: "local/fake" }).first(), testInfo);
  await expect(page.locator(".mp-panel:not(.hidden)")).toHaveCount(0); // picking closes it
  await expect(page.locator("#af-model")).toHaveValue("local/fake");
  await press(page.locator("#agent-close"), testInfo);
});

test("providers: add Anthropic twice with its own names, pick a model from the second, it replies and its spending shows", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const handle = `cl${tag}`, nameA = `Claude A ${tag}`, nameB = `Claude B ${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  const add = async (name, key) => {
    await press(page.locator("#pv-add"), testInfo);
    await expect(page.locator("#pv-catalog .pv-cat")).toContainText(["OpenRouter", "Anthropic (Claude)", "Local server"]);
    await press(page.locator('#pv-catalog .pv-cat[data-p="anthropic"]'), testInfo);
    await expect(page.locator("#pv-form-title")).toHaveText("Add Anthropic (Claude)");
    await expect(page.locator("#pv-name")).toHaveValue(/^Anthropic/);
    await page.locator("#pv-name").fill(name);
    await expect(page.locator("#pv-key")).toHaveAttribute("type", "password");
    await page.locator("#pv-key").fill(key);
    await press(page.locator("#pv-save"), testInfo);
  };
  // Not an Anthropic key, then a key Anthropic refuses: nothing is added.
  await add(nameA, "sk-or-v1-wrong-place");
  await expect(page.locator("#pv-form-msg")).toContainText("starts with sk-ant-");
  await page.locator("#pv-key").fill("sk-ant-e2e-wrong");
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-form-msg")).toContainText("Anthropic did not accept the key");
  await page.locator("#pv-key").fill("sk-ant-e2e-good");
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-msg")).toHaveText("Added. Its models are now in the model list.");
  await add(nameB, "sk-ant-e2e-good");
  await expect(page.locator("#pv-msg")).toHaveText("Added. Its models are now in the model list.");
  const rowA = page.locator(".pv-row", { hasText: nameA }), rowB = page.locator(".pv-row", { hasText: nameB });
  await expect(rowA.locator(".pv-status")).toContainText("2 models"); // the model without a known price is left out
  await expect(rowB.locator(".pv-kind")).toHaveText("Anthropic (Claude)");
  const box = await page.locator("#settings-modal .json-body").boundingBox();
  const r = await rowB.boundingBox();
  expect(r.x + r.width).toBeLessThanOrEqual(box.x + box.width + 1);
  await rowB.scrollIntoViewIfNeeded();
  await page.locator("#pv-section").screenshot({ path: testInfo.outputPath("providers-list.png") });
  await press(page.locator("#settings-close"), testInfo);

  // A new agent: pick the provider first, then its model.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-name").fill("Claude Test");
  await page.locator("#af-prompt").fill("You are a test agent.");
  await page.locator("#af-model").fill("");
  await press(page.locator("#af-model"), testInfo);
  const panel = page.locator(".mp-panel:not(.hidden)");
  await expect(panel.locator(".mp-title")).toHaveText("Pick a provider");
  await press(panel.locator(".mp-conn", { hasText: nameB }), testInfo);
  await expect(panel.locator(".mp-title")).toHaveText(nameB);
  const rows = panel.locator(".mp-row");
  await expect(rows).toHaveCount(2);
  const opus = rows.filter({ hasText: "claude-opus-5-6" });
  await expect(opus.locator(".mp-name")).toHaveText("Claude Opus 5.6");
  expect((await opus.locator(".mp-name").boundingBox()).width).toBeGreaterThan(60); // the name is not squeezed out
  await expect(opus.locator(".mp-meta")).toContainText("$4 in · $20 out /M");
  await page.screenshot({ path: testInfo.outputPath("providers-picker.png") });
  await press(opus, testInfo);
  await expect(page.locator("#af-model")).toHaveValue(/@.+\/claude-opus-5-6$/); // the second one names its provider
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);

  await send(page, `@${handle} hello ${handle}`);
  const reply = page.locator("#messages .msg.agent", { hasText: "Claude here:" }).filter({ hasText: `hello ${handle}` });
  await expect(reply).toHaveCount(1);

  // Its spending is counted for the second one only; rename; remove both.
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  await expect(rowB.locator(".pv-status")).toContainText("$0.01 this month");
  await expect(rowB.locator(".pv-status")).toContainText("1 agent uses it");
  await expect(rowA.locator(".pv-status")).toContainText("$0.00 this month");
  await press(rowB.locator(".pv-rename"), testInfo);
  await rowB.locator(".pv-edit-name").fill(`${nameB} Work`);
  await press(rowB.locator(".pv-edit-save"), testInfo);
  await expect(page.locator(".pv-row", { hasText: `${nameB} Work` })).toHaveCount(1);
  await press(rowA.locator(".pv-remove"), testInfo);
  await expect(rowA.locator(".pv-confirm")).toHaveText(`Remove ${nameA} and its key?`);
  await press(rowA.locator(".pv-edit-save"), testInfo);
  await expect(page.locator(".pv-row", { hasText: nameA })).toHaveCount(0);
  const rowB2 = page.locator(".pv-row", { hasText: `${nameB} Work` });
  await press(rowB2.locator(".pv-remove"), testInfo);
  await expect(rowB2.locator(".pv-confirm")).toContainText(`@${handle}`);
  await rowB2.screenshot({ path: testInfo.outputPath("providers-remove.png") });
  await press(rowB2.locator(".pv-edit-save"), testInfo);
  await expect(page.locator(".pv-row", { hasText: nameB })).toHaveCount(0);
  // The test agent goes too (its provider is gone; the setup check would list it).
  const del = await page.evaluate(async (h) => {
    const r = await fetch("/v1/rpc/DeleteAgent", { method: "POST", headers: {
      Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: JSON.stringify([h]) });
    return r.ok;
  }, handle);
  expect(del).toBe(true);
});

test("providers: OpenAI with prices from models.dev; a model without a price is hidden until asked", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const handle = `oa${tag}`, name = `OpenAI ${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  await press(page.locator("#pv-add"), testInfo);
  await expect(page.locator("#pv-catalog .pv-cat")).toContainText(["OpenRouter", "Anthropic (Claude)", "OpenAI", "Google Gemini", "xAI (Grok)", "Local server"]);
  await page.locator("#pv-catalog").screenshot({ path: testInfo.outputPath("providers-catalog.png") });
  await press(page.locator('#pv-catalog .pv-cat[data-p="openai"]'), testInfo);
  await expect(page.locator("#pv-keyhint a")).toHaveAttribute("href", "https://platform.openai.com/api-keys");
  await page.locator("#pv-name").fill(name);
  await page.locator("#pv-key").fill("sk-e2e-wrong");
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-form-msg")).toContainText("OpenAI did not accept the key");
  await page.locator("#pv-key").fill("sk-e2e-good");
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-msg")).toHaveText("Added. Its models are now in the model list.");
  const row = page.locator(".pv-row", { hasText: name });
  await expect(row.locator(".pv-status")).toContainText("2 models"); // the image model is left out
  await press(page.locator("#settings-close"), testInfo);

  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-name").fill("OpenAI Test");
  await page.locator("#af-prompt").fill("You are a test agent.");
  await page.locator("#af-model").fill("");
  await press(page.locator("#af-model"), testInfo);
  const panel = page.locator(".mp-panel:not(.hidden)");
  await expect(panel.locator(".mp-conn", { hasText: name })).toContainText("1 model"); // the one without a price is hidden
  await press(panel.locator(".mp-conn", { hasText: name }), testInfo);
  await expect(panel.locator(".mp-row")).toHaveCount(1);
  const gpt = panel.locator(".mp-row", { hasText: "GPT E2E" });
  await expect(gpt.locator(".mp-meta")).toContainText("$3 in · $12 out /M · 200k ctx · thinks");
  await press(panel.locator(".mp-chip", { hasText: "No price" }), testInfo);
  await expect(panel.locator(".mp-row")).toHaveCount(1);
  await expect(panel.locator(".mp-row .mp-meta")).toContainText("price unknown");
  await page.screenshot({ path: testInfo.outputPath("providers-noprice.png") });
  await press(panel.locator(".mp-chip", { hasText: "All" }), testInfo);
  await press(gpt, testInfo);
  await expect(page.locator("#af-model")).toHaveValue(/^openai@.+\/gpt-e2e$/);
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);

  await send(page, `@${handle} hello ${handle}`);
  const reply = page.locator("#messages .msg.agent", { hasText: "OpenAI here:" }).filter({ hasText: `hello ${handle}` });
  await expect(reply).toHaveCount(1);
  // 1000 × $3 + 100 × $12 per million = $0.0042, from models.dev's price.
  await expect(reply.locator(".usage")).toContainText("$0.004");

  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  await expect(row.locator(".pv-status")).toContainText(/\$0\.0\d this month · 1 agent uses it/); // (the other size may have used this ID this month)
  // Its own monthly limit: once reached, its agents stop with a "Paused by" card.
  await press(row.locator(".pv-limit"), testInfo);
  await row.locator(".pv-edit-limit").fill("0.001");
  await press(row.locator(".pv-edit-save"), testInfo);
  await expect(row.locator(".pv-status")).toContainText(/\$0\.0\d of \$0\.00 this month/);
  await press(page.locator("#settings-close"), testInfo);
  await send(page, `@${handle} again ${handle}`);
  const card = page.locator("#messages .msg", { hasText: `Stopped before @${handle} answered` }).locator(".pause-card");
  await expect(card).toContainText("Paused by: Provider's monthly limit");
  await expect(card).toContainText(name);
  await card.screenshot({ path: testInfo.outputPath("providers-limit.png") });
  await press(card.locator(".pause-change"), testInfo);
  await expect(page.locator("#pv-section")).toBeInViewport();
  await press(row.locator(".pv-remove"), testInfo);
  await press(row.locator(".pv-edit-save"), testInfo);
  await expect(page.locator(".pv-row", { hasText: name })).toHaveCount(0);
  await page.evaluate(async (h) => fetch("/v1/rpc/DeleteAgent", { method: "POST", headers: {
    Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: JSON.stringify([h]) }), handle);
});

test("providers: Other (OpenAI-compatible) with its own address; its models have no price but still show", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  const handle = `ot${tag}`, name = `My server ${tag}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  await press(page.locator("#pv-add"), testInfo);
  await expect(page.locator("#pv-catalog .pv-cat")).toContainText(["DeepSeek", "Mistral", "Kimi (Moonshot AI)", "Qwen (Alibaba Cloud)", "Other (OpenAI-compatible)"]);
  await press(page.locator('#pv-catalog .pv-cat[data-p="other"]'), testInfo);
  await expect(page.locator("#pv-urlrow")).toBeVisible();
  await page.locator("#pv-name").fill(name);
  await page.locator("#pv-url").fill("ftp://example.com");
  await page.locator("#pv-key").fill("sk-e2e-good");
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-form-msg")).toContainText("address: give the API's address");
  await page.locator("#pv-url").fill("http://127.0.0.1:8799/oai/v1"); // fake-llm.mjs (FAKE_PORT in global-setup.js)
  await page.locator("#pv-form").screenshot({ path: testInfo.outputPath("providers-other.png") });
  await press(page.locator("#pv-save"), testInfo);
  await expect(page.locator("#pv-msg")).toHaveText("Added. Its models are now in the model list.");
  await expect(page.locator(".pv-row", { hasText: name }).locator(".pv-status")).toContainText("3 models");
  await press(page.locator("#settings-close"), testInfo);

  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-name").fill("Other Test");
  await page.locator("#af-prompt").fill("You are a test agent.");
  await page.locator("#af-model").fill("");
  await press(page.locator("#af-model"), testInfo);
  const panel = page.locator(".mp-panel:not(.hidden)");
  await expect(panel.locator(".mp-conn", { hasText: name })).toContainText("3 models without a price");
  await press(panel.locator(".mp-conn", { hasText: name }), testInfo);
  await expect(panel.locator(".mp-row")).toHaveCount(3);
  await press(panel.locator(".mp-row", { hasText: "gpt-e2e" }).first(), testInfo);
  await expect(page.locator("#af-model")).toHaveValue(/^other@.+\/gpt-e2e$/);
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);
  await send(page, `@${handle} hello ${handle}`);
  await expect(page.locator("#messages .msg.agent", { hasText: "OpenAI here:" }).filter({ hasText: `hello ${handle}` })).toHaveCount(1);

  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  const row = page.locator(".pv-row", { hasText: name });
  await press(row.locator(".pv-remove"), testInfo);
  await press(row.locator(".pv-edit-save"), testInfo);
  await expect(page.locator(".pv-row", { hasText: name })).toHaveCount(0);
  await page.evaluate(async (h) => fetch("/v1/rpc/DeleteAgent", { method: "POST", headers: {
    Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: JSON.stringify([h]) }), handle);
});

// mine finds your message with this text in #main and shows its buttons.
async function mine(page, testInfo, text) {
  const el = page.locator("#messages .msg.user", { hasText: text }).last();
  await expect(el).toBeVisible();
  if (!isPhone(testInfo)) await el.hover(); // the buttons show on hover; on a phone they are always there
  return el;
}

test("edit your own message; agents' replies have no edit button", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name}-${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const agents = page.locator("#messages .msg.agent");
  const before = await agents.count();
  await send(page, `@assistant typo here ${tag}`);
  await expect(agents).toHaveCount(before + 1);
  await expect(agents.last().locator('[data-act="edit"], [data-act="delete"]')).toHaveCount(0);
  let msg = await mine(page, testInfo, `typo here ${tag}`);
  await msgAction(msg, "edit", testInfo);
  const box = msg.locator(".edit-box textarea");
  await expect(box).toHaveValue(`@assistant typo here ${tag}`);
  await box.fill(`@assistant fixed text ${tag}`);
  await page.screenshot({ path: testInfo.outputPath("edit-box.png") });
  await box.press("Enter");
  msg = page.locator("#messages .msg.user", { hasText: `fixed text ${tag}` });
  await expect(msg).toHaveCount(1);
  await expect(msg.locator(".edited")).toHaveText("edited");
  await expect(page.locator("#messages .msg.user", { hasText: `typo here ${tag}` })).toHaveCount(0);
  await expect(agents).toHaveCount(before + 1); // editing does not ask the agent again
  // Esc cancels an edit.
  msg = await mine(page, testInfo, `fixed text ${tag}`);
  await msgAction(msg, "edit", testInfo);
  await msg.locator(".edit-box textarea").fill("never saved");
  await msg.locator(".edit-box textarea").press("Escape");
  await expect(msg.locator(".edit-box")).toHaveCount(0);
  await expect(msg.locator(".body")).toContainText(`fixed text ${tag}`);
  // It is saved on the server.
  await page.reload();
  await expect(page.locator("#messages .msg.user", { hasText: `fixed text ${tag}` }).locator(".edited")).toHaveCount(1);
});

test("delete your own message after confirming", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name}-${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const agents = page.locator("#messages .msg.agent");
  const before = await agents.count();
  await send(page, `@assistant please forget ${tag}`);
  await expect(agents).toHaveCount(before + 1);
  const msg = await mine(page, testInfo, `please forget ${tag}`);
  await msgAction(msg, "delete", testInfo);
  await expect(msg.locator(".confirm-delete")).toContainText("Delete this message?");
  await page.screenshot({ path: testInfo.outputPath("delete-confirm.png") });
  await press(msg.locator(".confirm-delete [data-cancel]"), testInfo);
  await expect(msg.locator(".confirm-delete")).toHaveCount(0);
  await msgAction(msg, "delete", testInfo);
  await press(msg.locator(".confirm-delete [data-delete]"), testInfo);
  await expect(page.locator("#messages .msg", { hasText: `please forget ${tag}` })).toHaveCount(0);
  await page.reload();
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#messages .msg.agent").first()).toBeVisible();
  await expect(page.locator("#messages .msg", { hasText: `please forget ${tag}` })).toHaveCount(0);
});

test("deleting a message that started a thread keeps the thread", async ({ page }, testInfo) => {
  const tag = `${testInfo.project.name}-${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const agents = page.locator("#messages .msg.agent");
  const before = await agents.count();
  await send(page, `@assistant thread start ${tag}`);
  await expect(agents).toHaveCount(before + 1);
  let root = await mine(page, testInfo, `thread start ${tag}`);
  await replyInThread(root, testInfo);
  await expect(page.locator("#thread")).toBeVisible();
  const replies = page.locator("#thread-messages .msg.agent");
  await page.locator("#thread-composer textarea").fill(`@assistant a reply ${tag}`);
  await page.locator("#thread-composer button[type=submit]").click();
  await expect(replies).toHaveCount(1);
  // A reply in a thread has no "Reply in thread", only the smiley.
  await expect(replies.first()).not.toHaveClass(/running/, { timeout: 15000 });
  await expect(replies.first().locator('.react-row [data-act="react"]')).toHaveCount(1);
  await replies.first().screenshot({ path: testInfo.outputPath("react-end-thread.png") });
  await press(page.locator("#thread-close"), testInfo);
  root = await mine(page, testInfo, `thread start ${tag}`);
  await expect(root.locator(".thread-links .replies")).toContainText("2 replies");
  const id = await root.getAttribute("data-id");
  await msgAction(root, "delete", testInfo);
  await press(root.locator(".confirm-delete [data-delete]"), testInfo);
  const gone = page.locator(`#messages .msg[data-id="${id}"]`);
  await expect(gone).toHaveClass(/deleted/);
  await expect(gone.locator(".body")).toHaveText("This message was deleted.");
  await expect(gone.locator(".thread-links .replies")).toContainText("2 replies");
  await expect(gone.locator(".msg-actions")).toHaveCount(0);
  await expect(gone.locator('[data-act="react"]')).toHaveCount(0);
  await expect(page.locator("#messages .msg", { hasText: `thread start ${tag}` })).toHaveCount(0);
});

test("MCP editor: the two kinds of server are radio buttons next to their text", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#mcp-btn"), testInfo);
  await press(page.locator("#mcp-list li.new[data-name=\"\"]"), testInfo);
  const radios = page.locator("#mcp-form input[name=mf-type]");
  await expect(radios).toHaveCount(2);
  for (let i = 0; i < 2; i++) {
    const r = await radios.nth(i).boundingBox();
    const label = await radios.nth(i).locator("xpath=..").boundingBox();
    expect(r.width).toBeLessThan(30); // not stretched across the row
    expect(r.x - label.x).toBeLessThan(4); // the circle starts the label
  }
  // Each choice stays on one line on both sizes.
  const first = await radios.nth(0).locator("xpath=..").boundingBox();
  expect(first.height).toBeLessThan(30);
  await page.locator("#mcp-form").screenshot({ path: testInfo.outputPath("mcp-form.png") });
  await press(page.locator("#mcp-close"), testInfo);
});

test("settings: PDF reader for models that can't read PDFs", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const section = page.locator("#pdf-section");
  await section.scrollIntoViewIfNeeded();
  await expect(section).toContainText("PDF reader");
  await expect(section.locator('input[name="pdf-mode"][value=""]')).toBeChecked(); // the free reader by default
  await expect(page.locator("#pdf-model-row")).toBeHidden();
  // A model: the model field shows; Save without one is refused.
  await section.locator("label", { hasText: "A model that reads PDFs" }).click();
  await expect(page.locator("#pdf-model-row")).toBeVisible();
  await page.locator("#pdf-model").fill("");
  await press(page.locator("#pdf-save"), testInfo);
  await expect(page.locator("#pdf-msg")).toContainText("pick a model that reads PDFs");
  const box = await page.locator("#settings-modal .json-body").boundingBox();
  const r = await section.boundingBox();
  expect(r.x + r.width).toBeLessThanOrEqual(box.x + box.width + 1);
  await section.screenshot({ path: testInfo.outputPath("pdf-reader.png") });
  if (!isPhone(testInfo)) { // one size only: the setting is the whole server's
    await section.locator("label", { hasText: "OCR" }).click();
    await expect(page.locator("#pdf-model-row")).toBeHidden();
    await press(page.locator("#pdf-save"), testInfo);
    await expect(page.locator("#pdf-msg")).toHaveText("Saved.");
    await page.reload();
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "skills");
    await expect(page.locator('#pdf-section input[name="pdf-mode"][value="ocr"]')).toBeChecked();
    await page.locator("#pdf-section label", { hasText: "Free text reader" }).click();
    await press(page.locator("#pdf-save"), testInfo);
    await expect(page.locator("#pdf-msg")).toHaveText("Saved.");
  }
  await press(page.locator("#settings-close"), testInfo);
});

test("settings: set the server's keys from the app, never see them", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  // The server's OpenRouter key is a provider; its key is never shown.
  const row = page.locator('#pv-list .pv-row[data-id="openrouter"]');
  await expect(row.locator(".pv-name")).toHaveText("OpenRouter");
  await press(row.locator(".pv-key"), testInfo);
  const field = row.locator(".pv-edit-key");
  await field.scrollIntoViewIfNeeded();
  await expect(field).toHaveValue("");
  await expect(field).toHaveAttribute("type", "password");
  const box = await page.locator("#settings-modal .json-body").boundingBox();
  const f = await field.boundingBox();
  expect(f.x + f.width).toBeLessThanOrEqual(box.x + box.width);
  // An empty key is not sent; a key OpenRouter refuses is not saved.
  await press(row.locator(".pv-edit-save"), testInfo);
  await expect(row.locator(".pv-rowmsg")).toHaveText("Enter the key first.");
  await field.fill(`sk-or-v1-e2e-refused-${testInfo.project.name}`);
  await press(row.locator(".pv-edit-save"), testInfo);
  await expect(row.locator(".pv-rowmsg")).toContainText("OpenRouter did not accept the key", { timeout: 30_000 });
  await press(row.locator(".pv-edit-cancel"), testInfo);
  await page.screenshot({ path: testInfo.outputPath("keys-openrouter.png") });

  // The Tavily key can be set here too (Agents).
  await settingsGroup(page, testInfo, "skills");
  await expect(page.locator("#ws-keyrow")).toBeVisible();
  await expect(page.locator("#ws-server")).toBeHidden();
  if (!isPhone(testInfo)) { // one size only: the search key is shared by the whole server
    await page.locator("#ws-key").fill("tvly-e2e-not-a-real-key");
    await press(page.locator("#ws-save"), testInfo);
    await expect(page.locator("#ws-status")).toContainText("Web search is on");
    await expect(page.locator("#ws-key")).toHaveValue("");
    await press(page.locator("#ws-remove"), testInfo);
    await press(page.locator("#ws-remove"), testInfo); // click again to remove
    await expect(page.locator("#ws-status")).toContainText("Web search is off");
  }
  await page.locator("#ws-key").scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("keys-search.png") });
  // Each section of Settings, for a person to check the layout, and each
  // section's button sits on the right.
  for (const [group, id, btn] of [["skills", "ws-section"], ["skills", "proj-section", "#proj-add"],
    ["models", "pv-section", "#pv-add"], ["models", "lm-section"], ["skills", "cc-section", "#cc-save"]]) {
    if (!(await page.locator(`.set-group[data-group="${group}"]`).isVisible())) await settingsGroup(page, testInfo, group);
    await page.locator(`#${id}`).scrollIntoViewIfNeeded();
    await page.locator(`#${id}`).screenshot({ path: testInfo.outputPath(`keys-layout-${id}.png`) });
    if (btn) {
      const b = await page.locator(btn).boundingBox();
      const box = await page.locator(`#${id}`).boundingBox();
      expect(b.x + b.width).toBeGreaterThan(box.x + box.width - 4);
    }
  }
  // Claude Code's extra fields show only while it is on.
  await expect(page.locator("#cc-opts")).toBeVisible({ visible: await page.locator("#cc-on").isChecked() });
  await press(page.locator("#settings-close"), testInfo);
});

test("a server waiting for its OpenRouter key takes it from the app", async ({ page }, testInfo) => {
  // Make the server look like it has no key yet (only Status is changed).
  const waiting = (route) => route.fulfill({ json: { result: { ready: false, needsKey: true, info: {}, agents: [], channels: [] } } });
  await page.route("**/v1/rpc/Status", waiting);
  await page.goto("/");
  await expect(page.locator("#conn-error")).toBeVisible();
  await expect(page.locator("#ce-title")).toHaveText("OpenRouter key needed");
  await expect(page.locator("#ce-key-input")).toBeVisible();
  const box = await page.locator("#conn-error .modal-box").boundingBox();
  const input = await page.locator("#ce-key-input").boundingBox();
  expect(input.x + input.width).toBeLessThanOrEqual(box.x + box.width);
  await page.screenshot({ path: testInfo.outputPath("keys-needed.png") });
  await press(page.locator("#ce-key-save"), testInfo);
  await expect(page.locator("#ce-key-msg")).toHaveText("Enter the key first.");
  // The real server saves the key; the app reloads and is ready.
  await page.unroute("**/v1/rpc/Status", waiting);
  await page.locator("#ce-key-input").fill(`sk-or-v1-e2e-wait-${testInfo.project.name}-${Date.now()}`);
  await press(page.locator("#ce-key-save"), testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#conn-error")).toBeHidden();
});

test("a server waiting for its OpenRouter key can start with local models from the app", async ({ page }, testInfo) => {
  const waiting = (route) => route.fulfill({ json: { result: { ready: false, needsKey: true, info: {}, agents: [], channels: [] } } });
  await page.route("**/v1/rpc/Status", waiting);
  await page.goto("/");
  await expect(page.locator("#ce-title")).toHaveText("OpenRouter key needed");
  const box = await page.locator("#conn-error .modal-box").boundingBox();
  for (const el of ["#ce-local-input", "#ce-local-save"]) {
    await expect(page.locator(el)).toBeVisible();
    const b = await page.locator(el).boundingBox();
    expect(b.x + b.width).toBeLessThanOrEqual(box.x + box.width);
  }
  await page.screenshot({ path: testInfo.outputPath("local-models-needed.png"), fullPage: true });
  await press(page.locator("#ce-local-save"), testInfo);
  await expect(page.locator("#ce-local-msg")).toHaveText("Enter the address first.");
  // The real server refuses an address that is not http(s) and changes nothing.
  await page.locator("#ce-local-input").fill("ftp://127.0.0.1/v1");
  await press(page.locator("#ce-local-save"), testInfo);
  await expect(page.locator("#ce-local-msg")).toContainText("use an address like");
  // A good address is not sent here: the test server is shared by all tests
  // (and the service worker can send a request past page.route). The Go test
  // TestLocalModelsFromApp and the install test cover a good address.
});

test("settings: the server's version is shown", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "server");
  const v = page.locator("#version-info");
  await expect(v).toContainText("Server: dev");
  await expect(v).toContainText("a build from main, not a release");
  await expect(v).toContainText("Update checks are off on the server.");
  await expect(page.locator("#server-where")).toContainText("Data folder on the server");
  await page.screenshot({ path: testInfo.outputPath("settings-top.png") });
  // Fields fit the screen, with a gap above their buttons.
  await settingsGroup(page, testInfo, "skills");
  await page.locator("#ws-test").scrollIntoViewIfNeeded();
  const field = await page.locator("#ws-model").boundingBox();
  const button = await page.locator("#ws-test").boundingBox();
  const box = await page.locator("#settings-modal .json-body").boundingBox();
  expect(field.x + field.width).toBeLessThanOrEqual(box.x + box.width);
  expect(button.y).toBeGreaterThanOrEqual(field.y + field.height + 4);
  await page.screenshot({ path: testInfo.outputPath("settings-search.png") });
  // The window's content scrolls inside it and stays inside it.
  const win = await page.locator("#settings-modal .modal-box").boundingBox();
  const body = await page.locator("#settings-modal .json-body").boundingBox();
  expect(body.y + body.height).toBeLessThanOrEqual(win.y + win.height + 1);
  await press(page.locator("#settings-close"), testInfo);
});

test("channel options: archive makes it read-only, unarchive, then delete for good", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `old-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, "keep this note");
  const mine = page.locator("#messages .msg", { hasText: "keep this note" });
  await expect(mine).toHaveCount(1);

  // Archive.
  await press(page.locator("#channel-opts-btn"), testInfo);
  await expect(page.locator("#co-title")).toHaveText(`#${name}`);
  await page.screenshot({ path: testInfo.outputPath("channel-options.png") });
  await press(page.locator("#co-archive"), testInfo);
  await expect(page.locator("#channel-opts-modal")).toBeHidden();
  await expect(page.locator("#archived-bar")).toBeVisible();
  await expect(page.locator("#composer")).toBeHidden();
  await expect(mine).toHaveCount(1); // messages stay
  await expect(mine.locator(".msg-actions")).toHaveCount(0); // read-only
  await page.screenshot({ path: testInfo.outputPath("archived.png") });
  // It leaves the menu; Settings lists it, and Open shows it.
  await openMenu(page, testInfo);
  const side = page.locator("#channels");
  await expect(side.locator("li", { hasText: name })).toHaveCount(0);
  await openSettings(page, testInfo, "server");
  const row = page.locator("#archived-list li", { hasText: name });
  await expect(row).toBeVisible();
  await page.locator("#archived-section").screenshot({ path: testInfo.outputPath("settings-archived.png") });
  await press(row.getByRole("button", { name: "Open" }), testInfo);
  await expect(page.locator("#settings-modal")).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText(name);
  await expect(page.locator("#archived-bar")).toBeVisible();

  // Unarchive from the bar.
  await press(page.locator("#archived-unarchive"), testInfo);
  await expect(page.locator("#composer")).toBeVisible();
  await expect(page.locator("#archived-bar")).toBeHidden();
  await expect(mine.locator(".msg-actions")).toHaveCount(1);

  // Delete: asks first; Cancel keeps it.
  await press(page.locator("#channel-opts-btn"), testInfo);
  await press(page.locator("#co-delete"), testInfo);
  await expect(page.locator("#co-confirm")).toContainText(`Delete #${name}`);
  await page.screenshot({ path: testInfo.outputPath("delete-confirm.png") });
  await press(page.locator("#co-confirm-cancel"), testInfo);
  await expect(page.locator("#co-confirm")).toBeHidden();
  await press(page.locator("#co-delete"), testInfo);
  await press(page.locator("#co-confirm-delete"), testInfo);
  await expect(page.locator("#channel-opts-modal")).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await expect(side.locator("li", { hasText: name })).toHaveCount(0);
});

test("channel options: Export to Markdown saves the channel with its thread", async ({ page }, testInfo) => {
  const word = `exp${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // #main (like a DM) can only be exported: no archive, project or delete.
  await press(page.locator("#channel-opts-btn"), testInfo);
  await expect(page.locator("#co-title")).toHaveText("#main");
  await expect(page.locator("#co-export")).toBeVisible();
  await expect(page.locator("#co-manage")).toBeHidden();
  await press(page.locator("#co-close"), testInfo);

  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `export-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, `@assistant E2E echo ${word}`);
  await expect(page.locator("#messages .msg.agent", { hasText: `Echo: ${word}` })).toHaveCount(1);
  const root = await mine(page, testInfo, `E2E echo ${word}`);
  await replyInThread(root, testInfo);
  await expect(page.locator("#thread")).toBeVisible();
  await page.locator("#thread-composer textarea").fill(`thread note ${word}`);
  await page.locator("#thread-composer button[type=submit]").click();
  await expect(page.locator("#thread-messages .msg.user", { hasText: `thread note ${word}` })).toHaveCount(1);
  await press(page.locator("#thread-close"), testInfo);

  await press(page.locator("#channel-opts-btn"), testInfo);
  await expect(page.locator("#co-title")).toHaveText(`#${name}`);
  const button = page.locator("#co-export");
  await expect(button).toHaveText("Export to Markdown");
  await expect(page.locator("#co-manage")).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("channel-options-export.png") });
  // The button fits the window and the screen.
  const b = await button.boundingBox();
  const win = await page.locator("#channel-opts-modal .modal-box").boundingBox();
  const vw = page.viewportSize().width;
  expect(b.x).toBeGreaterThanOrEqual(win.x);
  expect(b.x + b.width).toBeLessThanOrEqual(Math.min(win.x + win.width, vw) + 1);

  const [download] = await Promise.all([page.waitForEvent("download"), press(button, testInfo)]);
  const day = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  expect(download.suggestedFilename()).toBe(`${name}-${day.getFullYear()}-${pad(day.getMonth() + 1)}-${pad(day.getDate())}.md`);
  const md = fs.readFileSync(await download.path(), "utf8");
  expect(md.startsWith(`# #${name}\n`)).toBe(true);
  expect(md).toContain(`**@you** · `);
  expect(md).toContain(`E2E echo ${word}`); // your message
  expect(md).toContain(`**@assistant** · `);
  expect(md).toContain(`Echo: ${word}`); // the agent's reply
  expect(md).toContain(`> thread note ${word}`); // the thread reply, quoted under its message
  expect(md.indexOf(`E2E echo ${word}`)).toBeLessThan(md.indexOf(`> thread note ${word}`));
  expect(md.indexOf(`> thread note ${word}`)).toBeLessThan(md.indexOf(`Echo: ${word}`));
  await expect(button).toBeEnabled();
  await expect(page.locator("#co-msg")).toBeEmpty();
  await press(page.locator("#co-close"), testInfo);
});

test("settings: Back up now makes a backup on the server", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "server");
  await expect(page.locator("#bk-about")).toContainText("They stay on the server computer");
  await press(page.locator("#bk-now"), testInfo);
  // A second backup within a minute is refused (a rerun on the same server).
  await expect(page.locator("#bk-msg")).toHaveText(/^Done \(|try again in a minute/);
  await expect(page.locator("#bk-list li").first()).not.toHaveText("No backups yet.");
  // How much space the database and the backups use on the server.
  await expect(page.locator("#bk-sizes")).toHaveText(/^Database: \d+(\.\d)? (KB|MB)\. All backups: \d+(\.\d)? (KB|MB)\.$/);
  await page.locator("#backup-section").screenshot({ path: testInfo.outputPath("backups.png") });
  // Download the newest one to this device.
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    press(page.locator("#bk-list .bk-download").first(), testInfo),
  ]);
  expect(download.suggestedFilename()).toMatch(/^gotong-\d{8}-\d{6}\.\d{3}\.db$/);
  const file = await download.path();
  const fs = await import("node:fs");
  const head = fs.readFileSync(file).subarray(0, 15).toString();
  expect(head).toBe("SQLite format 3"); // a real database file
  await expect(page.locator("#bk-msg")).toContainText("Downloaded");
  await press(page.locator("#settings-close"), testInfo);
});

test("agent replies show formatting (links, headings, lists, tables) and a time", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, "@assistant E2E markdown");
  const reply = page.locator(".msg.agent", { hasText: "Summary" }).last();
  const body = reply.locator(".body");
  await expect(body.locator(".md-h2")).toHaveText("Summary");
  // Screen readers get it as a heading (## is level 4, under the page's own).
  await expect(body.getByRole("heading", { name: "Summary", level: 4 })).toBeVisible();
  const link = body.locator('a[href="https://example.com/report?a=1&b=2"]');
  await expect(link).toHaveText("the report");
  await expect(link).toHaveAttribute("target", "_blank");
  await expect(body.locator('a[href^="https://example.com/a/very/long"]')).toContainText("…"); // shortened
  await expect(body.locator("ol > li")).toHaveCount(2);
  await expect(body.locator("ol li b")).toHaveText("First");
  await expect(body.locator("ol li ul li")).toHaveText("nested point");
  await expect(body.locator("table th")).toHaveText(["Check", "Result"]);
  await expect(body.locator("table td code")).toHaveText("go vet");
  await expect(body.locator("blockquote")).toContainText("A quote");
  await expect(body).toContainText("<b>not bold</b>"); // HTML stays text
  await expect(body.locator("script, b:text('not bold')")).toHaveCount(0);
  await expect(reply.locator(".meta .msg-time")).toBeVisible();
  // A code block has a Copy button that copies the code (without the
  // language line), and doesn't cover the code.
  const block = body.locator(".code-block");
  expect(await block.locator("pre code").textContent()).toBe('<svg viewBox="0 0 24 24">\n  <circle cx="12" cy="12" r="10"/>\n</svg>\n');
  const copyBtn = block.locator(".code-copy");
  const bb = await copyBtn.boundingBox();
  const pb = await block.locator("pre").boundingBox();
  expect(bb.y + bb.height).toBeLessThanOrEqual(pb.y + 1);
  if (testInfo.project.name === "desktop") {
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  }
  await press(copyBtn, testInfo);
  await expect(copyBtn).toHaveText("Copied");
  if (testInfo.project.name === "desktop") {
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('<svg viewBox="0 0 24 24">\n  <circle cx="12" cy="12" r="10"/>\n</svg>\n');
  }
  await block.screenshot({ path: testInfo.outputPath("code-copy.png") });
  await expect(copyBtn).toHaveText("Copy", { timeout: 4000 });
  // After a reload the reply is drawn from history the same way.
  await page.reload();
  const again = page.locator(".msg.agent", { hasText: "Summary" }).last();
  await expect(again.locator(".body table")).toBeVisible();
  await expect(again.locator(".meta .msg-time")).toBeVisible();
  await again.screenshot({ path: testInfo.outputPath("markdown.png") });
});

test("sidebar: Agents lists the agents (tap = chat with it)", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await expect(page.locator("#dms li", { hasText: "@assistant" })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("sidebar.png") });
  await press(page.locator("#dms li", { hasText: "@assistant" }), testInfo);
  await expect(page.locator("#chat-title")).toContainText("@assistant");
});

test("a notice has a close button, and goes away when you open another channel", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const name = `gone-${testInfo.project.name}-${Date.now()}`;
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);

  // Another device deletes the channel this page shows.
  const other = await page.context().newPage();
  await other.goto("/");
  await expect(other.locator("#chat-title")).toContainText("main");
  const id = await other.evaluate(async (n) => {
    const st = await (await fetch("/v1/rpc/Status", {method: "POST", headers: {"Authorization": "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json"}, body: "[]"})).json();
    return (st.result || st).channels.find((c) => c.name === n)?.id;
  }, name);
  expect(id).toBeTruthy();
  await other.evaluate(async (cid) => {
    await fetch("/v1/rpc/DeleteChannel", {method: "POST", headers: {"Authorization": "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json"}, body: JSON.stringify([cid])});
  }, id);
  await other.close();

  const banner = page.locator("#banner");
  await expect(banner).toContainText(`#${name} was deleted.`);
  await expect(banner).toHaveClass(/info/);
  await expect(page.locator("#chat-title")).toContainText("main");
  await page.screenshot({ path: testInfo.outputPath("banner.png") });
  await press(banner.locator(".banner-close"), testInfo);
  await expect(banner).toBeHidden();
});

test("an agent can create a skill and a routine, after you approve a readable card", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const tag = `${testInfo.project.name}-${Date.now()}`;

  await send(page, `@assistant E2E skill notes-${tag}`);
  const card = page.locator(".approval", { hasText: "wants to create a skill" }).last();
  await expect(card.locator(".agent-preview")).toContainText(`notes-${tag}`);
  await expect(card.locator(".agent-preview")).toContainText("Use when writing release notes");
  await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
  await card.screenshot({ path: testInfo.outputPath("skill-card.png") });
  await press(card.getByRole("button", { name: "Create" }), testInfo);
  await openFoot(page, "skills", testInfo);
  await expect(page.locator("#skill-list li", { hasText: `notes-${tag}` })).toBeVisible();
  await press(page.locator("#skill-close"), testInfo);

  await send(page, `@assistant E2E routine standup-${tag}`);
  const rcard = page.locator(".approval", { hasText: "wants to create a scheduled task" }).last();
  await expect(rcard.locator(".agent-preview")).toContainText("weekdays 08:00");
  await expect(rcard.locator(".agent-preview")).toContainText("no, paused");
  await rcard.screenshot({ path: testInfo.outputPath("routine-card.png") });
  await press(rcard.getByRole("button", { name: "Create" }), testInfo);
  await openFoot(page, "routines", testInfo);
  await expect(page.locator("#routine-list li", { hasText: `standup-${tag}` })).toBeVisible();
});

test("local models: add a second server with a name; its models are local@name/…", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  await expect(page.locator("#lm-status")).toContainText("local/fake");
  const mainURL = await page.locator(".lm-server").first().locator(".lm-url").inputValue();
  const name = `pc-${testInfo.project.name}`;

  await press(page.locator("#lm-add"), testInfo);
  const row = page.locator(".lm-server").last();
  await row.locator(".lm-name").fill(name);
  await row.locator(".lm-url").fill(mainURL); // the fake model server again, under another name
  await press(page.locator("#lm-save"), testInfo);
  await expect(page.locator("#lm-msg")).toHaveText("Saved.");
  await expect(page.locator(".lm-server").filter({ hasText: `local@${name}/fake` })).toHaveCount(1);
  await page.locator("#lm-servers").screenshot({ path: testInfo.outputPath("local-servers.png") });

  // A name with spaces is refused, with a reason.
  await press(page.locator("#lm-add"), testInfo);
  await page.locator(".lm-server").last().locator(".lm-name").fill("PC 2!");
  await page.locator(".lm-server").last().locator(".lm-url").fill(mainURL);
  await press(page.locator("#lm-save"), testInfo);
  await expect(page.locator("#lm-msg")).toContainText("lowercase letters");

  // Remove both again.
  for (const el of (await page.locator(".lm-server").all()).reverse()) { // from the end: removing doesn't move the rest
    const n = el.locator(".lm-name");
    if (await n.count() && [name, "PC 2!"].includes(await n.inputValue())) await press(el.locator(".lm-remove"), testInfo);
  }
  await press(page.locator("#lm-save"), testInfo);
  await expect(page.locator("#lm-msg")).toHaveText("Saved.");
  await expect(page.locator(".lm-server").filter({ hasText: `local@${name}/` })).toHaveCount(0);
});

test("scheduled: a one-time task runs at a date and time; a time that has passed is refused", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await expect(page.locator("#routines-btn").locator("xpath=..")).toContainText("Scheduled");
  await press(page.locator("#routines-btn"), testInfo);
  await expect(page.locator("#routine-modal .modal-head")).toContainText("Scheduled");
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  const pad = (n) => String(n).padStart(2, "0");
  const day = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const tomorrow = new Date(Date.now() + 86400000);
  const name = `remind-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#rf-name").fill(name);
  await page.locator("#rf-prompt").fill("Remind me to call the bank.");
  await page.locator("#rf-schedule").fill(`once ${day(new Date(Date.now() - 86400000))} 09:00`);
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-error")).toContainText("already passed");
  await page.locator("#rf-schedule").fill(`once ${day(tomorrow)} 09:00`);
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-when")).toContainText("Next run: Tomorrow");
  const form = await page.locator("#routine-form").boundingBox();
  const post = await page.locator("#rf-channel").boundingBox();
  expect(post.x + post.width).toBeLessThanOrEqual(form.x + form.width + 1); // fits the screen
  await page.screenshot({ path: testInfo.outputPath("scheduled-once.png") });
  await press(page.locator("#rf-delete"), testInfo); // asks: click again
  await press(page.locator("#rf-delete"), testInfo);
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(0);
});

test("watcher: Check now shows what a tool finds; the first check remembers; a new item wakes the agent with just that item", async ({ page }, testInfo) => {
  const id = `${testInfo.project.name}${Date.now()}`;
  const word = `WATCH${id}`;
  const proj = path.join(state().data, "project");
  fs.writeFileSync(path.join(proj, `w-${id}-a.txt`), `${word} first thing\n`);
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  const name = `watch-${id}`;
  await page.locator("#rf-name").fill(name);
  await page.locator("#rf-schedule").fill("every 1h");
  await page.locator("#rf-prompt").fill(`E2E echo watched${id}`);
  await expect(page.locator("#rf-watch")).toBeHidden();
  await press(page.locator('#routine-form label:has(input[value="watch"])'), testInfo);
  await expect(page.locator("#rf-watch")).toBeVisible();
  await page.locator("#rf-tool").selectOption("gotools__search_code");
  await page.locator("#rf-args").fill(`{"pattern": "${word}"}`);

  // Bad JSON is caught before asking the server.
  await page.locator("#rf-args").fill(`{"pattern": `);
  await press(page.locator("#rf-check"), testInfo);
  await expect(page.locator("#rf-check-msg")).toContainText("write a JSON object");
  await page.locator("#rf-args").fill(`{"pattern": "${word}"}`);
  await press(page.locator("#rf-check"), testInfo);
  await expect(page.locator("#rf-check-msg")).toContainText("Found 1 item(s). The first check after saving only remembers these", { timeout: 15_000 });
  await expect(page.locator("#rf-check-items li")).toContainText("first thing");
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-check.png") });
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-error")).toHaveText("Saved.");
  await expect(page.locator("#rf-watch-state")).toHaveText("Not checked yet.");

  // The first run only remembers: nothing is posted.
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("nothing new", { timeout: 15_000 });

  // A new match: Check now says it would wake the agent; Run now does.
  fs.writeFileSync(path.join(proj, `w-${id}-b.txt`), `${word} second thing\n`);
  await press(page.locator("#rf-check"), testInfo);
  await expect(page.locator("#rf-check-msg")).toContainText("Found 2 item(s). 1 of them would wake the agent now.", { timeout: 15_000 });
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("1 new, sent to the agent", { timeout: 15_000 });
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-woke.png") });
  await press(page.locator("#routine-close"), testInfo);
  const posted = page.locator(".msg", { hasText: `E2E echo watched${id}` });
  await expect(posted).toContainText("second thing", { timeout: 15_000 });
  await expect(posted).not.toContainText("first thing");
  await expect(page.locator(".msg.agent", { hasText: `Echo: watched${id}` })).toBeVisible({ timeout: 15_000 });

  // The smart filter: a cheap model says no, so the agent sleeps.
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li", { hasText: name }), testInfo);
  await page.locator("#rf-ask").fill("Is any of these SMARTNO worth a look?");
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-error")).toHaveText("Saved.");
  fs.writeFileSync(path.join(proj, `w-${id}-c.txt`), `${word} third thing\n`);
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("1 new, but the model said no", { timeout: 15_000 });
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-filter.png") });
  await press(page.locator("#routine-close"), testInfo);
  await expect(page.locator(".msg", { hasText: "third thing" })).toHaveCount(0);

  // Clean up.
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li", { hasText: name }), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(0);
});

test("watcher, just tell me: no prompt needed; new items are posted by the watcher and no agent answers", async ({ page }, testInfo) => {
  const id = `${testInfo.project.name}${Date.now()}`;
  const word = `TELL${id}`;
  const proj = path.join(state().data, "project");
  fs.writeFileSync(path.join(proj, `t-${id}-a.txt`), `${word} old note\n`);
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  const name = `tell-${id}`;
  await page.locator("#rf-name").fill(name);
  await page.locator("#rf-schedule").fill("every 1h");
  await press(page.locator('#routine-form label:has(input[value="watch"])'), testInfo);
  await page.locator("#rf-tool").selectOption("gotools__search_code");
  await page.locator("#rf-args").fill(`{"pattern": "${word}"}`);
  await page.locator("#rf-then").selectOption("tell");
  await expect(page.locator("#rf-prompt")).not.toHaveAttribute("required", "");
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-error")).toHaveText("Saved.");
  await press(page.locator("#rf-run"), testInfo); // the first check only remembers
  await expect(page.locator("#rf-watch-state")).toContainText("nothing new", { timeout: 15_000 });
  fs.writeFileSync(path.join(proj, `t-${id}-b.txt`), `${word} new note\n`);
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("1 new, posted in the channel", { timeout: 15_000 });
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-tell-form.png") });
  await press(page.locator("#routine-close"), testInfo);
  const posted = page.locator(".msg", { hasText: `${word} new note` });
  await expect(posted).toContainText("New from gotools__search_code (1 item(s))", { timeout: 15_000 });
  await expect(posted).not.toContainText("old note");
  await posted.screenshot({ path: testInfo.outputPath("watcher-tell-post.png") });
  await page.waitForTimeout(1500);
  await expect(page.locator(".msg.agent", { hasText: word })).toHaveCount(0); // no agent woke

  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li", { hasText: name }), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(0);
});

test("watcher, a command on the server: its output lines are watched; a new line is told", async ({ page }, testInfo) => {
  const id = `${testInfo.project.name}${Date.now()}`;
  const dir = path.join(state().data, `cmdwatch-${id}`);
  fs.mkdirSync(dir);
  fs.writeFileSync(path.join(dir, "first.txt"), "x");
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  const name = `cmd-${id}`;
  await page.locator("#rf-name").fill(name);
  await page.locator("#rf-schedule").fill("every 1h");
  await press(page.locator('#routine-form label:has(input[value="watch"])'), testInfo);
  await page.locator("#rf-source").selectOption("command");
  await expect(page.locator("#rf-src-tool")).toBeHidden();
  await page.locator("#rf-command").fill("ls");
  await page.locator("#rf-cmd-args").fill(dir);
  await page.locator("#rf-then").selectOption("tell");
  await press(page.locator("#rf-check"), testInfo);
  await expect(page.locator("#rf-check-msg")).toContainText("Found 1 item(s)", { timeout: 15_000 });
  await expect(page.locator("#rf-check-items li")).toHaveText("first.txt");
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-command.png") });
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-error")).toHaveText("Saved.");
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("nothing new", { timeout: 15_000 });
  fs.writeFileSync(path.join(dir, `second-${id}.txt`), "y");
  await press(page.locator("#rf-run"), testInfo);
  await expect(page.locator("#rf-watch-state")).toContainText("1 new, posted in the channel", { timeout: 15_000 });
  await press(page.locator("#routine-close"), testInfo);
  await expect(page.locator(".msg", { hasText: `second-${id}.txt` })).toContainText(`New from command ls ${dir}`, { timeout: 15_000 });

  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li", { hasText: name }), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await press(page.locator("#rf-delete"), testInfo);
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(0);
});

test("watcher, new mail: the mailbox form keeps the password on the server and Check now says why it can't connect", async ({ page }, testInfo) => {
  const user = `sam-${testInfo.project.name}-${Date.now()}@example.com`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator("#routine-list li.new:not([data-template])"), testInfo);
  await press(page.locator('#routine-form label:has(input[value="watch"])'), testInfo);
  await page.locator("#rf-source").selectOption("email");
  await expect(page.locator("#rf-src-email")).toBeVisible();
  await expect(page.locator("#rf-src-tool")).toBeHidden();
  await page.locator("#rf-mail-host").fill("127.0.0.1");
  await page.locator("#rf-mail-port").fill("9"); // nothing listens there
  await page.locator("#rf-mail-user").fill(user);
  await page.locator("#rf-mail-pass").fill("app-password");
  await press(page.locator("#rf-check"), testInfo);
  await expect(page.locator("#rf-check-msg")).toContainText("connect to 127.0.0.1", { timeout: 20_000 });
  await expect(page.locator("#rf-mail-pass")).toHaveValue(""); // sent to the server, not kept in the page
  await expect(page.locator("#rf-mail-saved")).toContainText("saved");
  await page.locator("#rf-watch").scrollIntoViewIfNeeded();
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("watcher-email.png") });
  await press(page.locator("#routine-close"), testInfo);
});

test("reactions and pins: react to an agent's reply, pin it, see it under Pinned, unpin", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `pinme-${testInfo.project.name}-${Date.now()}`;
  await send(page, `@assistant E2E echo ${word}`);
  const reply = page.locator(".msg.agent", { hasText: `Echo: ${word}` }).last();
  await expect(reply).toBeVisible();
  await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
  const msg = page.locator(".msg.agent", { hasText: `Echo: ${word}` }).last();

  // On a computer the smiley shows under the message you point at and takes
  // no room; on the phone "Add a reaction" is in the "…" menu.
  const smiley = msg.locator('.thread-links [data-act="react"]');
  await expect(smiley).toHaveCount(1);
  if (isPhone(testInfo)) await expect(smiley).toBeHidden();
  await openReactions(msg, testInfo);
  const picker = page.locator(".react-picker");
  await expect(picker.locator("button")).toHaveCount(8);
  for (const b of [await picker.boundingBox()]) {
    expect(b.y).toBeGreaterThanOrEqual(0);
    expect(b.y + b.height).toBeLessThanOrEqual(page.viewportSize().height);
  }
  await page.screenshot({ path: testInfo.outputPath("react-picker.png") });
  await press(picker.locator('button[data-r="👍"]'), testInfo);
  await expect(picker).toHaveCount(0);
  await expect(msg.locator(".reactions .reaction")).toHaveText(["👍"]);
  // With a reaction, the smiley sits at the end of the reactions.
  await expect(msg.locator('.reactions [data-act="react"]')).toHaveCount(1);
  await msg.screenshot({ path: testInfo.outputPath("react-end-with.png") });

  await msgAction(msg, "pin", testInfo);
  await expect(msg.locator(".pinned-mark")).toBeVisible();
  // The pinned message's text stays in line with the others (the bar is in
  // the gap to its left, not on the text).
  const pinnedX = (await msg.locator(".body").boundingBox()).x;
  const otherX = (await page.locator(".msg.user .body").last().boundingBox()).x;
  expect(Math.abs(pinnedX - otherX)).toBeLessThanOrEqual(1);
  const bar = await msg.evaluate((el) => {
    const b = getComputedStyle(el, "::before");
    return { left: parseFloat(b.left), width: parseFloat(b.width) };
  });
  expect(bar.left + bar.width).toBeLessThanOrEqual(0);
  await msg.screenshot({ path: testInfo.outputPath("pinned-msg.png") });
  await expect(page.locator("#pins-btn")).toBeVisible();
  await press(page.locator("#pins-btn"), testInfo);
  const row = page.locator("#pins-list li", { hasText: word });
  await expect(row).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("pins-list.png") });
  await press(row.getByRole("button", { name: "Show" }), testInfo);
  await expect(page.locator("#pins-modal")).toBeHidden();

  // After a reload both are still there; tapping the reaction removes it; unpin.
  await page.reload();
  const again = page.locator(".msg.agent", { hasText: `Echo: ${word}` }).last();
  await expect(again.locator(".reactions .reaction")).toHaveText(["👍"]);
  await press(again.locator(".reactions .reaction"), testInfo);
  await expect(again.locator(".reactions")).toHaveCount(0);
  await msgAction(again, "pin", testInfo);
  await expect(again.locator(".pinned-mark")).toHaveCount(0);
});

test("agent activity: replies, cost and failures of the last 7 days; open a reply from it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `act-${testInfo.project.name}-${Date.now()}`;
  await send(page, `@assistant E2E echo ${word}`);
  const reply = page.locator(".msg.agent", { hasText: `Echo: ${word}` }).last();
  await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });

  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await press(page.locator("#agent-list li", { hasText: "@assistant" }).first(), testInfo);
  await expect(page.locator("#af-handle")).toHaveValue("assistant");
  await press(page.locator("#af-activity"), testInfo);
  await expect(page.locator("#activity-title")).toContainText("@assistant");
  const first = page.locator(".activity-list li").first();
  await expect(first).toContainText("done");
  await expect(page.locator(".activity-body .usage-cards")).toContainText("Today");
  await page.screenshot({ path: testInfo.outputPath("activity.png") });
  await press(first.getByRole("button", { name: "Open" }), testInfo);
  await expect(page.locator("#activity-modal")).toBeHidden();
  await expect(page.locator("#agent-modal")).toBeHidden();
  await expect(page.locator(".msg.agent", { hasText: `Echo: ${word}` }).last()).toBeVisible();
});

test("coding task: a project channel, the agent writes a file in its own branch; diff, keep, merge", async ({ page }, testInfo) => {
  const u = `${testInfo.project.name}-${Date.now()}`;
  // A git folder on this machine (the server runs here).
  const repo = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-repo-"));
  const git = (...a) => execFileSync("git", ["-C", repo, ...a], { encoding: "utf8" });
  git("init", "--quiet", "--initial-branch=main");
  git("-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first");

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");

  // Settings → Projects → Add.
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  await page.locator("#proj-add").scrollIntoViewIfNeeded();
  await press(page.locator("#proj-add"), testInfo);
  await page.locator("#pj-name").fill(`p-${u}`.slice(0, 40).toLowerCase());
  await page.locator("#pj-dir").fill(path.join(repo, "nope"));
  await press(page.locator("#pj-save"), testInfo);
  await expect(page.locator("#proj-msg")).toContainText("not a folder");
  await page.locator("#pj-dir").fill(repo);
  // A preview command runs without a shell.
  await page.locator("#pj-preview").fill("npm ci && npm run dev");
  await press(page.locator("#pj-save"), testInfo);
  await expect(page.locator("#proj-msg")).toContainText("without a shell");
  await page.locator("#pj-preview").fill("npx vite --port {port}");
  await page.locator("#pj-preview-setup").fill("npm ci");
  await page.locator("#proj-form").screenshot({ path: testInfo.outputPath("project-preview-form.png") });
  await press(page.locator("#pj-save"), testInfo);
  const pname = `p-${u}`.slice(0, 40).toLowerCase();
  const row = page.locator("#proj-list li", { hasText: pname });
  await expect(row).toContainText("base: main");
  await expect(row).toContainText("preview: npx vite --port {port}");
  // Edit keeps both fields.
  await press(row.getByRole("button", { name: "Edit" }), testInfo);
  await expect(page.locator("#pj-preview-setup")).toHaveValue("npm ci");
  await press(page.locator("#pj-cancel"), testInfo);
  await row.scrollIntoViewIfNeeded();
  await page.locator("#proj-section").screenshot({ path: testInfo.outputPath("projects.png") });
  await press(page.locator("#settings-close"), testInfo);

  // A channel linked to the project.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `code-${u}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await press(page.locator("#channel-opts-btn"), testInfo);
  await page.locator("#co-project").selectOption(pname);
  await expect(page.locator("#co-msg")).toBeEmpty();
  // Styled like the app's other fields (not the white system box).
  expect(await page.locator("#co-project").evaluate((el) => getComputedStyle(el).backgroundColor)).not.toBe("rgb(255, 255, 255)");
  await page.screenshot({ path: testInfo.outputPath("channel-project.png") });
  await press(page.locator("#co-close"), testInfo);

  // A message starts a task: its thread opens and the agent works there.
  await send(page, "@assistant E2E write notes/hello.md");
  await expect(page.locator("#thread")).toBeVisible();
  // Writing files asks first (built-in project tools are "ask" by default).
  await press(page.locator("#thread .approval").last().getByRole("button", { name: "Allow once" }), testInfo);
  const card = page.locator("#task-card");
  await expect(card).toContainText("Not kept yet: 1 file");
  await expect(card).toContainText("notes/hello.md");
  await expect(card.locator(".task-branch")).toContainText("gotong/");
  // Only the task's folder has the file.
  expect(fs.existsSync(path.join(repo, "notes", "hello.md"))).toBe(false);
  await press(card.getByRole("button", { name: "Show the diff" }), testInfo);
  await expect(card.locator(".task-diff")).toContainText("+made by the e2e test");
  await page.screenshot({ path: testInfo.outputPath("task-card.png") });
  // The card fits the screen.
  const cb = await card.boundingBox();
  const vw = page.viewportSize().width;
  expect(cb.x + cb.width).toBeLessThanOrEqual(vw + 1);

  // Undo asks first; Cancel keeps the changes.
  await press(card.getByRole("button", { name: "Undo" }), testInfo);
  await expect(card).toContainText("Throw away these changes?");
  await press(card.getByRole("button", { name: "Cancel" }), testInfo);

  await press(card.getByRole("button", { name: "Keep" }), testInfo);
  await expect(card).toContainText("Kept: 1 commit");
  await expect(card).not.toContainText("Not kept yet");
  await page.screenshot({ path: testInfo.outputPath("task-kept.png") });
  await press(card.getByRole("button", { name: "Merge into main" }), testInfo);
  await expect(card.locator(".task-pill")).toHaveText("merged");
  await expect(card).toContainText("Merged into main");
  await expect(card.getByText("Merged into", { exact: false })).toHaveCount(1); // said once
  expect(fs.readFileSync(path.join(repo, "notes", "hello.md"), "utf8")).toContain("made by the e2e test");
  expect(git("log", "--oneline", "-1")).toContain("Merge Gotong task");
  await page.screenshot({ path: testInfo.outputPath("task-merged.png") });
});

// A project and a channel linked to it, set up through the UI.
async function projectChannel(page, testInfo, u) {
  const repo = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-repo-"));
  const git = (...a) => execFileSync("git", ["-C", repo, ...a], { encoding: "utf8" });
  git("init", "--quiet", "--initial-branch=main");
  git("-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first");
  const pname = `p-${u}`.slice(0, 40).toLowerCase();
  // Projects are in the Agents group of Settings.
  if (!(await page.locator('.set-group[data-group="skills"]').isVisible())) await settingsGroup(page, testInfo, "skills");
  await page.locator("#proj-add").scrollIntoViewIfNeeded();
  await press(page.locator("#proj-add"), testInfo);
  await page.locator("#pj-name").fill(pname);
  await page.locator("#pj-dir").fill(repo);
  await press(page.locator("#pj-save"), testInfo);
  await expect(page.locator("#proj-list li", { hasText: pname })).toBeVisible();
  return { repo, git, pname };
}

test("coding task: a task with no changes can be closed, then its channel can be deleted", async ({ page }, testInfo) => {
  const u = `close-${testInfo.project.name}-${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  await page.locator("#proj-add").scrollIntoViewIfNeeded();
  const { pname } = await projectChannel(page, testInfo, u);
  await press(page.locator("#settings-close"), testInfo);
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `close-${u}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await press(page.locator("#channel-opts-btn"), testInfo);
  await page.locator("#co-project").selectOption(pname);
  await expect(page.locator("#co-msg")).toBeEmpty();
  await press(page.locator("#co-close"), testInfo);

  // The agent writes a file, you undo it: the task is open with nothing in it
  // (like a Claude Code job you didn't want).
  await send(page, `@assistant E2E write notes/${u}.md`);
  await expect(page.locator("#thread")).toBeVisible();
  await press(page.locator("#thread .approval").last().getByRole("button", { name: "Allow once" }), testInfo);
  const card = page.locator("#task-card");
  await expect(card).toContainText("Not kept yet: 1 file");
  await press(card.getByRole("button", { name: "Undo" }), testInfo);
  await press(card.getByRole("button", { name: "Undo changes" }), testInfo);
  await expect(card).toContainText("No changes yet.");
  // An open task stops the channel from being deleted.
  await press(page.locator("#thread-close"), testInfo);
  await press(page.locator("#channel-opts-btn"), testInfo);
  await press(page.locator("#co-delete"), testInfo);
  await press(page.locator("#co-confirm-delete"), testInfo);
  await expect(page.locator("#co-msg")).toContainText("open coding task");
  await press(page.locator("#co-close"), testInfo);
  const root = await mine(page, testInfo, `E2E write notes/${u}.md`);
  await replyInThread(root, testInfo);
  await expect(page.locator("#thread")).toBeVisible();

  // Close task asks first, then closes (this did nothing before).
  await press(card.getByRole("button", { name: "Close task" }), testInfo);
  await expect(card).toContainText("Close the task and throw away its branch?");
  await page.screenshot({ path: testInfo.outputPath("task-close-confirm.png") });
  await press(card.getByRole("button", { name: "Close task" }), testInfo);
  await expect(card.locator(".task-pill")).toHaveText("closed");
  // The state is a dot and a word, not something that looks like a button.
  expect(await card.locator(".task-pill").evaluate((el) => getComputedStyle(el).borderTopWidth)).toBe("0px");
  await card.screenshot({ path: testInfo.outputPath("task-status.png") });
  await expect(card).toContainText("Closed. The changes were thrown away.");

  // Now the channel can be deleted.
  await press(page.locator("#thread-close"), testInfo);
  await press(page.locator("#channel-opts-btn"), testInfo);
  await press(page.locator("#co-delete"), testInfo);
  await press(page.locator("#co-confirm-delete"), testInfo);
  await expect(page.locator("#chat-title")).not.toContainText(name);
  await openMenu(page, testInfo);
  await expect(page.locator("#channels li", { hasText: name })).toHaveCount(0);
});

test("Claude Code: turn it on in Settings, an agent in a coding task hands it a job; its change joins the task", async ({ page }, testInfo) => {
  const u = `cc-${testInfo.project.name}-${Date.now()}`;
  // A fake claude: --version, and a job that writes hello.go in its folder.
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-claude-"));
  const fake = path.join(bin, "claude");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "9.9.9 (Claude Code)"; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    `cat > "${bin}/job"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"type":"result","subtype":"success","is_error":false,"num_turns":3,"result":"Added hello.go."}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const cc = page.locator("#cc-section");
  await cc.scrollIntoViewIfNeeded();
  await expect(cc).toBeVisible();

  // A program that doesn't exist is refused while turning it on.
  await page.locator("#cc-on").check();
  await page.locator("#cc-cmd").fill(path.join(bin, "nope", "claude"));
  await press(page.locator("#cc-save"), testInfo);
  await expect(page.locator("#cc-msg")).toContainText("not found");

  await page.locator("#cc-cmd").fill(fake);
  await page.locator("#cc-min").fill("5");
  await page.locator("#cc-model").fill("--bad");
  await press(page.locator("#cc-save"), testInfo);
  await expect(page.locator("#cc-msg")).toContainText("model:");
  await page.locator("#cc-model").fill("opus");
  await press(page.locator("#cc-save"), testInfo);
  await expect(page.locator("#cc-msg")).toHaveText("Saved.");
  await expect(page.locator("#cc-status")).toContainText("On: 9.9.9 (Claude Code), model opus");
  // Every field fits the Settings window.
  for (const id of ["#cc-cmd", "#cc-model", "#cc-min", "#cc-save"]) {
    const b = await page.locator(id).boundingBox();
    expect(b.x + b.width).toBeLessThanOrEqual(page.viewportSize().width + 1);
  }
  await cc.screenshot({ path: testInfo.outputPath("claude-code-settings.png") });

  const { repo, pname } = await projectChannel(page, testInfo, u);
  await press(page.locator("#settings-close"), testInfo);
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `code-${u}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await press(page.locator("#channel-opts-btn"), testInfo);
  await page.locator("#co-project").selectOption(pname);
  await expect(page.locator("#co-msg")).toBeEmpty();
  await press(page.locator("#co-close"), testInfo);

  await send(page, "@assistant E2E claude add a hello function in hello.go");
  await expect(page.locator("#thread")).toBeVisible();
  await press(page.locator("#thread .approval").last().getByRole("button", { name: "Allow once" }), testInfo);
  const card = page.locator("#task-card");
  await expect(card).toContainText("hello.go", { timeout: 20000 });
  await expect(card).toContainText("Not kept yet: 1 file");
  const reply = page.locator("#thread .msg.agent").last();
  await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
  await expect(reply).toContainText("Added hello.go.");
  // When the reply ends, the card is no longer "agent working" and Keep works.
  await expect(card.locator(".task-pill")).toHaveText("open");
  await expect(card.getByRole("button", { name: "Keep" })).toBeEnabled();
  await page.screenshot({ path: testInfo.outputPath("claude-code-task.png") });

  // Claude Code got the job on stdin, ran without the folder's own settings
  // or MCP servers, and didn't touch the project folder.
  expect(fs.readFileSync(path.join(bin, "job"), "utf8")).toContain("add a hello function in hello.go");
  const args = fs.readFileSync(path.join(bin, "args"), "utf8");
  expect(args).toContain("--setting-sources\nuser\n");
  expect(args).toContain("--strict-mcp-config\n");
  expect(args).toContain("--model\nopus\n");
  expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
});

plain("devices: Log out on this device's row signs this browser out", async ({ page }, testInfo) => {
  // Logged in once only (the usual helper sets the token again on every load,
  // which would undo Log out's reload).
  await page.addInitScript((t) => {
    if (!sessionStorage.getItem("e2e-once")) {
      sessionStorage.setItem("e2e-once", "1");
      localStorage.setItem("gotong.token", t);
    }
  }, state().token);
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "server");
  await press(page.locator("#dv-list li", { hasText: "this device" }).locator(".dv-logout"), testInfo);
  await expect(page.locator("#login")).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem("gotong.token"))).toBeNull();
});

test("devices: pair a new device from Settings, see it in the list, remove it", async ({ page, browser }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "server");
  const list = page.locator("#dv-list");
  await expect(list.locator("li", { hasText: "this device" })).toHaveCount(1);
  await expect(list.locator("li", { hasText: "this device" }).locator(".dv-remove")).toHaveCount(0); // not itself
  // One Devices section: the address and Log out are here, no separate "This device".
  await expect(page.locator("#dv-where")).toContainText("This device is connected to");
  await expect(list.locator("li", { hasText: "this device" }).locator(".dv-logout")).toBeVisible();
  await expect(page.locator("#settings-modal b", { hasText: /^This device$/ })).toHaveCount(0);
  await expect(list.locator(".dv-remove")).toHaveText(Array(await list.locator(".dv-remove").count()).fill("Unpair"));
  await page.locator("#dv-section").screenshot({ path: testInfo.outputPath("devices-merged.png") });

  await press(page.locator("#dv-pair"), testInfo);
  const pin = page.locator("#dv-code .dv-pin");
  await expect(pin).toHaveText(/^[A-Z2-9]{4}-[A-Z2-9]{4}$/);
  await expect(page.locator("#dv-code .dv-left")).toContainText(/works once, for \d+:\d\d more/);
  await page.locator("#dv-section").screenshot({ path: testInfo.outputPath("devices-code.png") });
  const code = await pin.textContent();

  // A new browser with no token pairs with that code.
  const origin = new URL(page.url()).origin;
  const ctx = await browser.newContext({ baseURL: origin });
  const other = await ctx.newPage();
  await other.goto("/");
  await expect(other.locator("#login")).toBeVisible();
  await other.locator("#login-token").fill(code);
  await other.locator("#login-form button[type=submit]").click();
  await expect(other.locator("#chat-title")).toContainText("main");
  // The code worked once: it can't be used again.
  const again = await (await fetch(`${origin}/v1/pair`, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ code }),
  })).status;
  expect(again).toBeGreaterThanOrEqual(400);

  // The new device shows up; its name is whatever it chose when pairing.
  // (Look for it by name, not count: a rerun on the same server adds more.)
  const newName = await other.evaluate(async () => {
    const r = await fetch("/v1/rpc/Devices", { method: "POST", headers: {
      "Authorization": "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: "[]" });
    return (await r.json()).result.find((d) => d.this).name;
  });
  await press(page.locator("#settings-close"), testInfo);
  if (isPhone(testInfo) && !/nav-open/.test(await page.locator("body").getAttribute("class") || "")) {
    await openMenu(page, testInfo);
  }
  await openSettings(page, testInfo, "server");
  await expect(page.locator("#dv-code")).toBeHidden(); // the old code is not shown again
  const row = list.locator("li", { has: page.locator(`.dv-remove[data-name="${newName}"]`) });
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("added");
  await page.locator("#dv-section").screenshot({ path: testInfo.outputPath("devices-list.png") });

  // Remove it: the other browser is signed out.
  page.once("dialog", (d) => d.accept());
  await press(row.locator(".dv-remove"), testInfo);
  await expect(row).toHaveCount(0);
  await other.reload();
  await expect(other.locator("#login")).toBeVisible();
  await ctx.close();
  await press(page.locator("#settings-close"), testInfo);
});

// Take turns for the repair (it changes the data folder). Each size has its
// own server now, so this only matters when tests run more than once at a time.
async function withDataLock(fn) {
  const lock = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", ".run", "doctor.lock");
  for (let i = 0; ; i++) {
    try { fs.closeSync(fs.openSync(lock, "wx")); break; } catch {
      if (i > 600) throw new Error("doctor.lock held too long");
      await new Promise((r) => setTimeout(r, 100));
    }
  }
  try { return await fn(); } finally { fs.rmSync(lock, { force: true }); }
}

test.describe("doctor", () => {
// page.route can't see requests that go through the service worker (WebKit).
test.use({ serviceWorkers: "block" });
test("doctor: Diagnose after a failed reply, a repair card that backs up first, and the health notice", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");

  // A failed reply has a Diagnose button: it opens @assistant's DM with the error ready to send.
  await send(page, "@assistant E2E fail");
  const failed = page.locator(".msg.agent.failed").last();
  await expect(failed.locator(".error")).toContainText("no endpoints found");
  await failed.screenshot({ path: testInfo.outputPath("doctor-failed.png") });
  await press(failed.getByRole("button", { name: "Diagnose" }), testInfo);
  await expect(page.locator("#chat-title")).toContainText("assistant");
  await expect(page.locator("#composer textarea")).toHaveValue(/@assistant stopped with this error:[\s\S]*no endpoints found[\s\S]*Find the cause/);
  await page.locator("#composer textarea").fill("");

  // A repair always asks, says what it changes, and has no "Always".
  const data = state().data;
  await withDataLock(async () => {
    fs.chmodSync(data, 0o755);
    await send(page, "E2E fix data-perms");
    const card = page.locator(".approval.fix-approval").last();
    await expect(card).toContainText("wants to repair Gotong");
    await expect(card.locator(".fix-detail")).toContainText("Make the data folder private");
    await expect(card).toContainText("backed up first");
    await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
    await card.screenshot({ path: testInfo.outputPath("doctor-card.png") });
    await press(card.getByRole("button", { name: "Repair" }), testInfo);
    await expect(card).toContainText("Allowed");
    await expect(page.locator(".msg.agent").last()).toContainText("The data folder is private now");
    expect(fs.statSync(data).mode & 0o777).toBe(0o700);
    const backups = fs.readdirSync(path.join(data, "doctor-backups"));
    expect(backups.length).toBeGreaterThan(0);
    // A repair that isn't offered never reaches you as a card.
    const cards = await page.locator(".approval.fix-approval").count();
    await send(page, "E2E fix restore:devices.json");
    await expect(page.locator(".msg.agent").last()).toContainText("no repair");
    await expect(page.locator(".approval.fix-approval")).toHaveCount(cards);
  });

  // The server finds a problem in itself: a notice; tapping it opens @assistant's DM.
  await page.route("**/v1/rpc/Health", (route) => route.fulfill({ contentType: "application/json",
    body: JSON.stringify({ result: [{ id: "mcp-server:files", status: "problem", title: "MCP server files", detail: "npx: not found" }] }) }));
  await page.reload();
  const banner = page.locator("#banner");
  await expect(banner).toContainText("Something is wrong: MCP server files. Tap to diagnose.", { timeout: 10000 });
  await banner.screenshot({ path: testInfo.outputPath("doctor-banner.png") });
  await press(banner.locator(".banner-text"), testInfo);
  await expect(page.locator("#chat-title")).toContainText("assistant");
  await expect(page.locator("#composer textarea")).toHaveValue(/MCP server files: npx: not found/);
});
});

test("install skills from GitHub: a readable card, then the skill and its files are there", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const name = `skl-${testInfo.project.name}-${Date.now() % 100000}`;
  await send(page, `@assistant E2E install ${name}`);
  const card = page.locator(".approval.install-approval").last();
  await expect(card).toContainText("wants to install skills");
  await expect(card.locator(".fix-detail")).toContainText(`Install 1 skill(s) from github.com/e2e/${name} (commit abc1234) for @assistant`);
  await expect(card.locator(".fix-detail")).toContainText(`${name} [+1 file(s)]: Use when the UI test asks for ${name}`);
  await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
  await card.screenshot({ path: testInfo.outputPath("install-card.png") });
  await press(card.getByRole("button", { name: "Install" }), testInfo);
  await expect(page.locator(".msg.agent").last()).toContainText(`Installed 1 skill(s) from github.com/e2e/${name}`);

  // The skill is in the list, with its file.
  await openFoot(page, "skills", testInfo);
  await expect(page.locator("#skill-modal")).toBeVisible();
  await press(page.locator("#skill-list li", { hasText: name }), testInfo);
  await expect(page.locator("#sf-name")).toHaveValue(name);
  await expect(page.locator("#sf-files")).toContainText("references/more.md");
  await page.locator("#skill-form").screenshot({ path: testInfo.outputPath("skill-files.png") });
});

test("MCP tokens stay on the server: masked in the form, not in mcp.json, kept when saved again", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const name = `sec${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  const token = `e2e-secret-${name}`;
  await openMenu(page, testInfo);
  await press(page.locator("#mcp-btn"), testInfo);
  await press(page.locator("#mcp-list li.new[data-name=\"\"]"), testInfo);
  await page.locator("#mf-name").fill(name);
  await page.locator("#mcp-form input[name=mf-type][value=url]").check();
  await page.locator("#mf-url").fill("http://127.0.0.1:1/mcp"); // nothing listens: it stays not connected
  await page.locator("#mf-headers").fill(`Authorization: Bearer ${token}\nX-MCP-Toolsets: issues`);
  await press(page.locator("#mf-save"), testInfo);
  await expect(page.locator("#mf-status")).toContainText("Not connected", { timeout: 30000 });

  // The form shows a mask for the token, the plain header as it is.
  await expect(page.locator("#mf-headers")).toHaveValue(/Authorization: ••••••••/);
  await expect(page.locator("#mf-headers")).toHaveValue(/X-MCP-Toolsets: issues/);
  await page.locator("#mcp-form").screenshot({ path: testInfo.outputPath("mcp-secret.png") });
  const data = state().data;
  const mcp = () => fs.readFileSync(path.join(data, "mcp.json"), "utf8");
  const secretsFile = () => { try { return fs.readFileSync(path.join(data, "secrets.json"), "utf8"); } catch { return ""; } };
  expect(mcp()).not.toContain(token);
  expect(mcp()).toContain("${keychain}");
  expect(secretsFile()).toContain(token);

  // Saving again without touching the mask keeps the saved token.
  await press(page.locator("#mf-save"), testInfo);
  await expect(page.locator("#mf-status")).toContainText("Not connected", { timeout: 30000 });
  expect(secretsFile()).toContain(token);
  expect(mcp()).not.toContain(token);

  // Removing the server removes its token.
  await press(page.locator("#mf-delete"), testInfo);
  await press(page.locator("#mf-delete"), testInfo);
  await expect(page.locator("#mcp-list li", { hasText: name })).toHaveCount(0);
  expect(secretsFile()).not.toContain(token);
  await press(page.locator("#mcp-close"), testInfo);
});

test("About me: write it in Settings, an agent reads it, suggests a change on a card, and the editor switch", async ({ page }, testInfo) => {
  // iPhone and desktop run at the same time on one server: each writes its own text,
  // and the checks accept either.
  const me = `I am tester ${testInfo.project.name}-${Date.now()}.`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");

  // Settings: a too long text is refused; a good one is saved.
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  const box = page.locator("#about-text");
  await expect(box).toBeVisible();
  await box.fill("x".repeat(4001));
  await expect(page.locator("#about-count")).toHaveText("4001 / 4000");
  await press(page.locator("#about-save"), testInfo);
  await expect(page.locator("#about-msg")).toContainText("at most 4000 characters");
  await box.fill(me);
  await press(page.locator("#about-save"), testInfo);
  await expect(page.locator("#about-msg")).toContainText("Saved");
  await page.locator("#about-section").screenshot({ path: testInfo.outputPath("about-settings.png") });
  await press(page.locator("#settings-close"), testInfo);

  // The agent's instructions have it.
  await send(page, "@assistant E2E whoami");
  await expect(page.locator("#messages .msg.agent", { hasText: "About me says: I am tester" }).last()).toBeVisible();

  // The agent suggests a change: the card shows the old and the new text.
  const next = `${me} I am vegetarian now.`;
  await send(page, `@assistant E2E aboutme ${next}`);
  const card = page.locator(".approval.about-approval").last();
  await expect(card).toContainText("wants to change About me");
  await expect(card.locator(".about-new")).toHaveText(next);
  await expect(card.locator(".about-old")).toContainText("I am tester");
  await expect(card.getByRole("button", { name: /Always/ })).toHaveCount(0);
  const cb = await card.boundingBox(), vw = page.viewportSize().width;
  expect(cb.x + cb.width).toBeLessThanOrEqual(vw);
  await card.screenshot({ path: testInfo.outputPath("about-card.png") });
  await press(card.getByRole("button", { name: "Save change" }), testInfo);
  await expect(page.locator("#messages .msg.agent", { hasText: "Done: Saved" }).last()).toBeVisible();

  // The editor: the switch is on, and the tool is not in the per-tool list.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h="assistant"]').click();
  await expect(page.locator("#af-aboutme")).toBeChecked();
  await expect(page.locator("#af-policies")).not.toContainText(/about me/i);
});

plain("pairing link: the desktop app splits a pasted link; anything else is not a link", async () => {
  expect(parsePairLink("https://mac.tail1.ts.net/#pair=ABCD-EFGH")).toEqual({ url: "https://mac.tail1.ts.net", code: "ABCD-EFGH" });
  expect(parsePairLink("  http://127.0.0.1:8787#pair=abcdefgh ")).toEqual({ url: "http://127.0.0.1:8787", code: "ABCD-EFGH" });
  for (const bad of ["ABCD-EFGH", "https://x.ts.net/#pair=ABCD-EFG0", "https://x.ts.net/?pair=ABCD-EFGH",
    "javascript:alert(1)#pair=ABCD-EFGH", "https://x.ts.net/path#pair=ABCD-EFGH", "https://x.ts.net/#pair=ABCD-EFGH&x=1"]) {
    expect(parsePairLink(bad), bad).toBeNull();
  }
  expect(pairLink("https://mac.tail1.ts.net/", "abcdefgh")).toBe("https://mac.tail1.ts.net/#pair=ABCD-EFGH");
});

test("pairing link: opens with the code filled in, leaves the address bar, pairs only after Connect", async ({ page, browser }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "server");
  await press(page.locator("#dv-pair"), testInfo);
  const code = await page.locator("#dv-code .dv-pin").textContent();
  const origin = new URL(page.url()).origin;
  const link = `${origin}/#pair=${code}`;
  await expect(page.locator("#dv-code .dv-link code")).toHaveText(link);
  await expect(page.locator("#dv-code .dv-copy")).toBeVisible();
  await expect(page.locator("#dv-code")).toContainText("Keep the code, the QR code and the link private");
  // The test server is only on 127.0.0.1: a phone couldn't open it, so no QR code.
  await expect(page.locator("#dv-code .dv-qr")).toHaveCount(0);
  await expect(page.locator("#dv-code")).toContainText("To pair a phone (and see a QR code), share the server over Tailscale");
  await page.locator("#dv-section").screenshot({ path: testInfo.outputPath("pair-link-settings.png") });

  // A new browser opens the link.
  const ctx = await browser.newContext({ baseURL: origin });
  const other = await ctx.newPage();
  await other.goto(link);
  await expect(other.locator("#login")).toBeVisible();
  await expect(other.locator("#login-token")).toHaveValue(code);
  await expect(other.locator("#login-link")).toContainText(origin);
  // The code left the address bar, and nothing paired by itself.
  expect(other.url()).not.toContain("#pair");
  expect(other.url()).not.toContain(code);
  expect(await other.evaluate(() => localStorage.getItem("gotong.token"))).toBeNull();
  await other.screenshot({ path: testInfo.outputPath("pair-link-login.png") });
  await other.locator("#login-form button[type=submit]").click();
  await expect(other.locator("#chat-title")).toContainText("main");
  expect(await other.evaluate(() => localStorage.getItem("gotong.token"))).toMatch(/^gts_/);

  // The new device goes away again (the list stays the same for a rerun).
  const name = await other.evaluate(async () => {
    const r = await fetch("/v1/rpc/Devices", { method: "POST", headers: {
      "Authorization": "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: "[]" });
    return (await r.json()).result.find((d) => d.this).name;
  });
  await ctx.close();
  const del = await fetch(`${origin}/v1/rpc/RemoveDevice`, { method: "POST", headers: {
    "Authorization": "Bearer " + state().token, "Content-Type": "application/json" }, body: JSON.stringify([name]) });
  expect(del.status).toBe(200);
});

plain("pairing link: a broken link fills in nothing; a connected device ignores a link", async ({ page }, testInfo) => {
  await page.goto("/#pair=%3Cb%3Ehi%3C%2Fb%3E");
  await expect(page.locator("#login")).toBeVisible();
  await expect(page.locator("#login-token")).toHaveValue("");
  await expect(page.locator("#login-link")).toBeHidden();
  expect(page.url()).not.toContain("#pair");

  // Already connected: the link's code is not used and the token stays.
  const tok = state().token;
  await page.evaluate((t) => localStorage.setItem("gotong.token", t), tok);
  await page.goto("about:blank"); // a full load: a hash change alone doesn't restart the app
  await page.goto("/#pair=ABCD-EFGH");
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#login")).toBeHidden();
  expect(page.url()).not.toContain("#pair");
  expect(await page.evaluate(() => localStorage.getItem("gotong.token"))).toBe(tok);
});

test.describe("pairing QR code", () => {
  // The app's service worker would send the RPC past page.route().
  test.use({ serviceWorkers: "block" });

  test("the app draws a QR code of the server's Tailscale link; a camera reads exactly the link", async ({ page }, testInfo) => {
    // Act as a server shared in a tailnet: it sends its address and link with
    // the code. (The code itself is a real one from the test server.)
    const addr = "https://mac.tail1.ts.net";
    await page.route("**/v1/rpc/NewPairCode", async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.result.address = addr;
      body.result.link = `${addr}/#pair=${body.result.code}`;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "server");
    await press(page.locator("#dv-pair"), testInfo);
    const code = await page.locator("#dv-code .dv-pin").textContent();
    const link = `${addr}/#pair=${code}`;
    await expect(page.locator("#dv-code")).toContainText(`On the new device, open ${addr}`);
    await expect(page.locator("#dv-code .dv-link code")).toHaveText(link);
    const qr = page.locator("#dv-code .dv-qr svg");
    await expect(qr).toBeVisible();
    await expect(qr).toHaveAttribute("aria-label", "QR code for the pairing link");
    // It fits the screen and is big enough to scan.
    const box = await qr.boundingBox();
    expect(box.width).toBeGreaterThanOrEqual(150);
    expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize().width);
    await page.locator("#dv-section").screenshot({ path: testInfo.outputPath("pair-qr.png") });

    // Read it back like a camera would.
    const png = PNGReader.sync.read(await qr.screenshot());
    const read = jsQR(new Uint8ClampedArray(png.data), png.width, png.height);
    expect(read?.data).toBe(link);

    // When the code expires, the QR code goes away with it.
    await page.evaluate(() => {
      const realNow = Date.now;
      Date.now = () => realNow() + 11 * 60 * 1000;
    });
    await expect(page.locator("#dv-code")).toContainText("That code has expired", { timeout: 3000 });
    await expect(page.locator("#dv-code .dv-qr")).toHaveCount(0);
  });
});

test("connect an app: the list of apps; sign in with OAuth on the app's page, tools appear, sign out", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#mcp-btn"), testInfo);

  // The list of apps (not clicked: they are real apps).
  await press(page.locator('#mcp-list li[data-name="+catalog"]'), testInfo);
  const apps = page.locator("#mcp-catalog-list .catalog-app");
  await expect(apps).toHaveCount(11);
  await expect(apps.first()).toContainText("Web browser");
  await expect(apps.nth(1)).toContainText("Notion");
  await expect(page.locator("#mcp-catalog")).toContainText("Gmail and Google Calendar need a Google Cloud setup first");
  await page.locator("#mcp-catalog").screenshot({ path: testInfo.outputPath("connect-catalog.png") });

  // Any server with sign-in: the fake app (fake-oauth-app.mjs).
  const name = `oa${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  await press(page.locator('#mcp-list li.new[data-name=""]'), testInfo);
  await page.locator("#mf-name").fill(name);
  await page.locator("#mcp-form input[name=mf-type][value=url]").check();
  await page.locator("#mf-url").fill("http://127.0.0.1:8794/mcp");
  await page.locator("#mf-oauth").check();
  await press(page.locator("#mf-save"), testInfo);
  await expect(page.locator("#mf-status")).toContainText("Not signed in yet", { timeout: 30000 });
  await expect(page.locator("#mf-signin")).toHaveText("Sign in");
  await expect(page.locator("#mf-signout")).toBeHidden();

  // Sign in: a tab opens on the app's page, which sends it back to Gotong.
  const [tab] = await Promise.all([page.waitForEvent("popup"), page.locator("#mf-signin").click()]);
  await expect(tab.locator("h1")).toHaveText(`Signed in to ${name}`, { timeout: 30000 });
  expect(new URL(tab.url()).pathname).toBe("/v1/oauth/callback");
  await expect(tab.locator("a.back")).toHaveAttribute("href", `/#tools=${name}`);
  await tab.screenshot({ path: testInfo.outputPath("connect-callback.png") });
  // The page can't reach back into Gotong.
  expect(await tab.evaluate(() => window.opener)).toBeNull();
  await tab.close();

  await expect(page.locator("#mf-status")).toContainText("Connected · 1 tool · signed in", { timeout: 30000 });
  await expect(page.locator("#mf-tools li")).toHaveAttribute("title", `${name}__hello`);
  await expect(page.locator("#mf-signin")).toHaveText("Sign in again");
  await expect(page.locator("#mf-signout")).toBeVisible();
  await page.locator("#mcp-form").screenshot({ path: testInfo.outputPath("connect-signed-in.png") });
  // The token stays on the server: not in mcp.json, never sent to the app.
  const mcp = fs.readFileSync(path.join(state().data, "mcp.json"), "utf8");
  expect(mcp).not.toContain("access-");
  expect(mcp).toContain('"oauth": true');
  const servers = await page.evaluate(async () => {
    const r = await fetch("/v1/rpc/MCPServers", { method: "POST", headers: {
      Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: "[]" });
    return JSON.stringify(await r.json());
  });
  expect(servers).not.toContain("access-");
  expect(servers).not.toContain("refresh-");

  // A used return link does nothing.
  const again = await page.request.get(tab.url());
  expect(again.status()).toBe(400);

  // Sign out.
  await press(page.locator("#mf-signout"), testInfo);
  await expect(page.locator("#mf-status")).toContainText("Not signed in yet");
  await expect(page.locator("#mf-signin-msg")).toContainText("Signed out");
  await press(page.locator("#mf-delete"), testInfo);
  await press(page.locator("#mf-delete"), testInfo);
  await expect(page.locator("#mcp-list li", { hasText: name })).toHaveCount(0);
  await press(page.locator("#mcp-close"), testInfo);
});

test.describe("connect an app: the web browser", () => {
  // The add call is answered here: a real add would start a real browser on
  // the test server.
  test.use({ serviceWorkers: "block" });

  test("Add shows that it is working, then the server's reason when it can't", async ({ page }, testInfo) => {
    let calls = 0;
    await page.route("**/v1/rpc/AddCatalogApp", async (route) => {
      calls++;
      expect(route.request().postDataJSON()).toEqual(["browser"]);
      await new Promise((r) => setTimeout(r, 1500));
      await route.fulfill({ status: 400, contentType: "application/json",
        body: JSON.stringify({ error: "the browser needs Node.js 20 or newer on the server: install it from nodejs.org, then try again" }) });
    });
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await openMenu(page, testInfo);
    await press(page.locator("#mcp-btn"), testInfo);
    await press(page.locator('#mcp-list li[data-name="+catalog"]'), testInfo);
    const browser = page.locator("#mcp-catalog-list .catalog-app").first();
    await expect(browser).toContainText("Web browser");
    await expect(browser).toContainText("Agents open and read web pages (no logins)");
    await expect(browser.locator(".catalog-state")).toHaveText("Add");
    await expect(page.locator("#mcp-catalog")).toContainText("The web browser needs no sign-in.");

    let popups = 0;
    page.on("popup", () => { popups++; });
    await press(browser, testInfo);
    await expect(browser.locator(".catalog-state")).toHaveText("Setting up… (up to a minute)");
    await expect(browser).toBeDisabled();
    await page.locator("#mcp-catalog").screenshot({ path: testInfo.outputPath("browser-adding.png") });

    await expect(page.locator("#mcp-catalog-error")).toContainText("needs Node.js 20 or newer", { timeout: 10000 });
    await expect(browser.locator(".catalog-state")).toHaveText("Add");
    await expect(browser).toBeEnabled();
    expect(calls).toBe(1);
    expect(popups).toBe(0); // no sign-in page for the browser
    await page.locator("#mcp-catalog").screenshot({ path: testInfo.outputPath("browser-error.png") });
  });
});

test("a picture from a tool shows under its card; a model that can't see pictures is told so", async ({ page }, testInfo) => {
  // An MCP server whose tool returns a picture, like a browser screenshot.
  const name = `pic${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  const script = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "fake-mcp-picture.mjs");
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const rpc = (method, ...args) => page.evaluate(async ([m, a]) => {
    const r = await fetch(`/v1/rpc/${m}`, { method: "POST", headers: {
      Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: JSON.stringify(a) });
    return r.json();
  }, [method, args]);
  const added = await rpc("SaveMCPServer", name, { command: process.execPath, args: [script] }, true);
  expect(added.result?.tools).toContain(`${name}__snap`);

  await send(page, `@assistant E2E picture ${name}`);
  const approval = page.locator("#messages .approval").last();
  await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
  const reply = page.locator(".msg.agent", { hasText: "can't see pictures" }).last();
  await expect(reply).toBeVisible({ timeout: 20000 });
  const pic = reply.locator(".tool-pics .att-img img");
  await expect(pic).toBeVisible();
  expect(await pic.evaluate((img) => img.naturalWidth)).toBe(96);
  await reply.screenshot({ path: testInfo.outputPath("tool-picture-live.png") });

  // After a reload the reply keeps the picture.
  await page.reload();
  const again = page.locator(".msg.agent", { hasText: "can't see pictures" }).last();
  await expect(again.locator(".tool-pics .att-img img")).toBeVisible({ timeout: 15000 });
  await again.screenshot({ path: testInfo.outputPath("tool-picture-saved.png") });

  // Tap it: it opens in the viewer.
  await press(again.locator(".tool-pics .att-img"), testInfo);
  await expect(page.locator("#viewer-img")).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("tool-picture-viewer.png") });

  await rpc("DeleteMCPServer", name);
});

test("try a reply again with another model: once, below, after a note", async ({ page }, testInfo) => {
  const word = `retry${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E echo ${word}`);
  const replies = page.locator(".msg.agent", { hasText: `Echo: ${word}` });
  await expect(replies).toHaveCount(1, { timeout: 15000 });
  const first = replies.first();
  // Only agents' replies have it.
  await expect(page.locator(".msg.user", { hasText: word }).locator('[data-act="retry"]')).toHaveCount(0);
  await first.hover();
  await msgAction(first, "retry", testInfo);
  await expect(page.locator("#retry-modal")).toBeVisible();
  await expect(page.locator("#retry-what")).toContainText("@assistant answers again");
  // No model: says so.
  await press(page.locator("#retry-go"), testInfo);
  await expect(page.locator("#retry-error")).toHaveText("Pick a model first.");
  await page.locator("#retry-model").fill("local/fake");
  await page.locator("#retry-model").press("Escape"); // close the model list
  await page.locator("#retry-modal .modal-box").screenshot({ path: testInfo.outputPath("retry-modal.png") });
  await press(page.locator("#retry-go"), testInfo);
  await expect(page.locator("#retry-modal")).toBeHidden();

  await expect(page.locator(".msg.system", { hasText: "Trying again: @assistant answers with local/fake" }).last()).toBeVisible({ timeout: 15000 });
  await expect(replies).toHaveCount(2, { timeout: 15000 });
  await page.screenshot({ path: testInfo.outputPath("retry-done.png") });
});

test("an agent posts in another channel after you allow it; the post starts no agent", async ({ page }, testInfo) => {
  const u = `${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // A second channel to post in.
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `post-${u}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);

  // From #main, @assistant posts into the new channel.
  await openMenu(page, testInfo);
  await press(page.locator('.sidebar li[data-id="main"]'), testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E post ${name} w${u}`);
  const card = page.locator("#messages .approval").last();
  await expect(card).toContainText("Note for the team: w" + u, { timeout: 15000 });
  await card.screenshot({ path: testInfo.outputPath("post-approval.png") });
  await press(card.getByRole("button", { name: "Allow once" }), testInfo);
  await expect(page.locator(".msg.agent", { hasText: `Posted in #${name}` }).last()).toBeVisible({ timeout: 15000 });

  // The post is in the other channel, by @assistant, and nobody answered it.
  await openMenu(page, testInfo);
  await press(page.locator("#channels li", { hasText: name }), testInfo);
  const post = page.locator(".msg.agent", { hasText: "Note for the team: w" + u });
  await expect(post).toHaveCount(1);
  await expect(post).toContainText("@assistant");
  await page.waitForTimeout(1500);
  await expect(page.locator("#messages .msg")).toHaveCount(1);
  await page.screenshot({ path: testInfo.outputPath("post-done.png") });
});

test("scheduled: the ready-made morning digest fills the form; recent_activity reports what happened", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#routines-btn"), testInfo);
  await press(page.locator('#routine-list li[data-template="digest"]'), testInfo);
  await expect(page.locator("#rf-name")).toHaveValue("Morning digest");
  await expect(page.locator("#rf-agent")).toHaveValue("assistant");
  await expect(page.locator("#rf-schedule")).toHaveValue("daily 07:30");
  await expect(page.locator("#rf-prompt")).toHaveValue(/recent_activity/);
  await page.locator("#routine-form").screenshot({ path: testInfo.outputPath("digest-form.png") });
  const name = `digest-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#rf-name").fill(name);
  await press(page.locator("#routine-form button[type=submit]"), testInfo);
  await expect(page.locator("#rf-when")).toContainText("Next run:");
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(1);
  await press(page.locator("#rf-delete"), testInfo); // asks: click again
  await press(page.locator("#rf-delete"), testInfo);
  await expect(page.locator("#routine-list li", { hasText: name })).toHaveCount(0);
  await press(page.locator("#routine-close"), testInfo);

  // The tool the digest uses (it runs without asking).
  await send(page, "@assistant E2E activity");
  await expect(page.locator(".msg.agent", { hasText: "Done: Activity from" }).last()).toBeVisible({ timeout: 15000 });
});

test.describe("voice notes", () => {
  test.use({ serviceWorkers: "block" });

  test("record with the mic button; the text goes into the message box to check and send; Settings picks the model", async ({ page }, testInfo) => {
    // A fake microphone: the test machine has none.
    await page.addInitScript(() => {
      // WebKit ignores a plain assignment to getUserMedia, so replace the whole object.
      Object.defineProperty(navigator, "mediaDevices", { configurable: true,
        value: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) } });
      window.MediaRecorder = class {
        static isTypeSupported(t) { return t === "audio/webm"; }
        constructor() { this.state = "inactive"; this.mimeType = "audio/webm"; }
        start() { this.state = "recording"; }
        stop() {
          this.state = "inactive";
          this.ondataavailable?.({ data: new Blob(["fake audio"], { type: "audio/webm" }) });
          this.onstop?.();
        }
      };
    });
    const sent = [];
    await page.route("**/v1/rpc/Transcribe", async (route) => {
      sent.push(route.request().postDataJSON());
      await new Promise((r) => setTimeout(r, 800));
      await route.fulfill({ contentType: "application/json", body: JSON.stringify({ result: { text: "buy milk tomorrow", costUsd: 0.0001, seconds: 2 } }) });
    });
    await page.route("**/v1/rpc/VoiceModels", (route) => route.fulfill({ contentType: "application/json",
      body: JSON.stringify({ result: [{ id: "cohere/transcribe-2", name: "Cohere: Transcribe 2" }, { id: "openai/whisper-large-v3", name: "OpenAI: Whisper Large V3" }] }) }));

    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    const box = page.locator("#composer textarea");
    const mic = page.locator("#composer .mic-btn");
    await expect(mic).toBeVisible();
    await box.fill("Note:");
    await press(mic, testInfo);
    await expect(page.locator("#composer")).toHaveClass(/recording/);
    await expect(mic).toHaveAttribute("title", "Stop and turn into text");
    await expect(mic.locator(".rec-time")).toHaveText(/^\d:\d\d$/);
    await page.locator("#composer").screenshot({ path: testInfo.outputPath("voice-recording.png") });
    await press(mic, testInfo);
    await expect(mic).toHaveAttribute("title", "Turning your voice into text…");
    await expect(box).toHaveValue("Note: buy milk tomorrow", { timeout: 10000 });
    await expect(page.locator("#composer")).not.toHaveClass(/recording/);
    await expect(mic).toHaveAttribute("title", "Record a voice note");
    expect(sent).toHaveLength(1);
    expect(sent[0][1]).toBe("webm");
    expect(Buffer.from(sent[0][0], "base64").toString()).toBe("fake audio");
    await page.locator("#composer").screenshot({ path: testInfo.outputPath("voice-text.png") });
    // Nothing was sent: you check the words first.
    await expect(page.locator(".msg.user", { hasText: "buy milk tomorrow" })).toHaveCount(0);
    await box.fill("");

    // Settings → Voice notes.
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "skills");
    const sec = page.locator("#voice-section");
    await sec.scrollIntoViewIfNeeded();
    await expect(sec).toBeVisible();
    await expect(page.locator("#voice-model")).toHaveValue("openai/whisper-large-v3");
    await expect(page.locator("#voice-model option")).toHaveCount(2);
    await sec.screenshot({ path: testInfo.outputPath("voice-settings.png") });
    await page.locator("#voice-language").selectOption("id");
    await press(page.locator("#voice-save"), testInfo);
    await expect(page.locator("#voice-msg")).toHaveText("Saved.");
    // Back to the default, so the other size's test sees it.
    await page.locator("#voice-language").selectOption("");
    await press(page.locator("#voice-save"), testInfo);
    await expect(page.locator("#voice-msg")).toHaveText("Saved.");
  });
});

plain("connect an app: the sign-in return page refuses an unknown sign-in and shows nothing from the link", async ({ request }) => {
  const r = await request.get("/v1/oauth/callback?state=made-up&code=x&error=%3Cscript%3Ealert(1)%3C%2Fscript%3E");
  expect(r.status()).toBe(400);
  const html = await r.text();
  expect(html).toContain("Sign-in did not finish");
  expect(html).not.toContain("<script>");
  expect(r.headers()["content-security-policy"]).toContain("default-src 'none'");
  expect(r.headers()["referrer-policy"]).toBe("no-referrer");
});

test("connect an app from the iPhone Home Screen app: the sign-in stays in Gotong's window and Back to Gotong returns to Tools", async ({ page }, testInfo) => {
  // The Home Screen app has no tabs: a window it opens can't be closed.
  await page.addInitScript(() => Object.defineProperty(navigator, "standalone", { value: true, configurable: true }));
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const name = `oh${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  await openMenu(page, testInfo);
  await press(page.locator("#mcp-btn"), testInfo);
  await press(page.locator('#mcp-list li.new[data-name=""]'), testInfo);
  await page.locator("#mf-name").fill(name);
  await page.locator("#mcp-form input[name=mf-type][value=url]").check();
  await page.locator("#mf-url").fill("http://127.0.0.1:8794/mcp");
  await page.locator("#mf-oauth").check();
  await press(page.locator("#mf-save"), testInfo);
  await expect(page.locator("#mf-status")).toContainText("Not signed in yet", { timeout: 30000 });

  // No new window: this page goes to the sign-in and comes back.
  let popups = 0;
  page.on("popup", () => { popups++; });
  await page.locator("#mf-signin").click();
  await expect(page.locator("h1")).toHaveText(`Signed in to ${name}`, { timeout: 30000 });
  expect(popups).toBe(0);
  await page.screenshot({ path: testInfo.outputPath("connect-back.png") });

  await press(page.locator("a.back"), testInfo);
  await expect(page.locator("#mcp-modal")).toBeVisible({ timeout: 15000 });
  await expect(page.locator("#mf-name")).toHaveValue(name);
  await expect(page.locator("#mf-status")).toContainText("Connected · 1 tool · signed in", { timeout: 30000 });
  expect(page.url()).not.toContain("#tools");

  await press(page.locator("#mf-delete"), testInfo);
  await press(page.locator("#mf-delete"), testInfo);
  await expect(page.locator("#mcp-list li", { hasText: name })).toHaveCount(0);
});

test.describe("setup check", () => {
  test.use({ serviceWorkers: "block" }); // page.route must see every call

  test("Settings → Setup check lists what works and what doesn't; Open goes to the fix", async ({ page }, testInfo) => {
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "server");
    const sec = page.locator("#setup-section");
    await sec.scrollIntoViewIfNeeded();
    await expect(sec).toBeVisible();
    await press(page.locator("#setup-run"), testInfo);
    // The test server's OpenRouter key is made up: OpenRouter refuses it (or
    // can't be reached); either way the line says so and offers Open.
    const key = page.locator("#setup-list li", { hasText: "OpenRouter key" });
    await expect(key).toContainText(/refused the key|Could not ask OpenRouter|only local models work/, { timeout: 30_000 });
    await expect(key.locator(".dot.off, .dot.warn")).toBeVisible();
    await expect(page.locator("#setup-list li", { hasText: "Local models" })).toBeVisible();
    await expect(page.locator("#setup-msg")).not.toHaveText(/Checking/);
    await sec.screenshot({ path: testInfo.outputPath("setup-check.png") });
    // Open on the key line scrolls to the key setting (no Open when OpenRouter
    // couldn't be reached: then the fix is not in the app).
    const open = key.locator("button", { hasText: "Open" });
    if (await open.count()) {
      await press(open, testInfo);
      await expect(page.locator("#pv-section")).toBeInViewport();
    }
  });

  test("a new device runs it once: a notice for problems, tap → the list; Open on an agent → its editor", async ({ page }, testInfo) => {
    await page.addInitScript(() => {
      if (!sessionStorage.getItem("e2e.firstRun")) {
        sessionStorage.setItem("e2e.firstRun", "1");
        localStorage.removeItem("gotong.setupChecked");
      }
    });
    const checks = [
      { id: "openrouter-key", status: "problem", title: "OpenRouter key", detail: "OpenRouter refused the key.", where: "keys" },
      { id: "agent:assistant", status: "warning", title: "@assistant's model", detail: "x/y can't use tools.", where: "agent:assistant" },
      { id: "backups", status: "ok", title: "Backups", detail: "The last backup is from today." },
    ];
    let calls = 0;
    await page.route("**/v1/rpc/SetupCheck", (route) => {
      calls++;
      return route.fulfill({ contentType: "application/json", body: JSON.stringify({ result: checks }) });
    });
    await page.route("**/v1/rpc/Health", (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify({ result: [] }) }));
    await page.goto("/");
    const banner = page.locator("#banner");
    await expect(banner).toContainText("Setup check: 1 thing to fix (OpenRouter key). Tap to see.", { timeout: 10_000 });
    await page.screenshot({ path: testInfo.outputPath("setup-notice.png") });
    await press(banner, testInfo);
    await expect(page.locator("#settings-modal")).toBeVisible();
    const rows = page.locator("#setup-list li");
    await expect(rows).toHaveCount(3);
    await expect(rows.nth(0).locator(".dot.off")).toBeVisible();
    await expect(rows.nth(2).locator("button")).toHaveCount(0); // nothing to fix there
    await expect(page.locator("#setup-msg")).toHaveText("1 to fix, 1 to look at.");
    await page.locator("#setup-section").screenshot({ path: testInfo.outputPath("setup-list.png") });
    await press(rows.nth(1).locator("button", { hasText: "Open" }), testInfo);
    await expect(page.locator("#agent-modal")).toBeVisible();
    await expect(page.locator("#af-handle")).toHaveValue("assistant");
    // Seen once: after a reload, only the health notice (no setup check).
    const before = calls;
    await page.reload();
    await expect(page.locator("#chat-title")).toContainText("main");
    await page.waitForTimeout(3500);
    expect(calls).toBe(before);
    await expect(banner).not.toContainText("Setup check");
  });
});

test.describe("spoken replies", () => {
  test.use({ serviceWorkers: "block" }); // page.route must see every call

  test("Settings picks a speech model and voice; Listen on an agent's reply plays it", async ({ page }, testInfo) => {
    // A tiny real WAV (silence), so the browser can play it.
    const wav = (() => {
      const n = 800, b = Buffer.alloc(44 + n);
      b.write("RIFF", 0); b.writeUInt32LE(36 + n, 4); b.write("WAVEfmt ", 8); b.writeUInt32LE(16, 16);
      b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22); b.writeUInt32LE(8000, 24); b.writeUInt32LE(8000, 28);
      b.writeUInt16LE(1, 32); b.writeUInt16LE(8, 34); b.write("data", 36); b.writeUInt32LE(n, 40); b.fill(128, 44);
      return b.toString("base64");
    })();
    let speech = { model: "", voice: "", telegram: false, ready: true };
    const spoken = [];
    const reply = (route, result) => route.fulfill({ contentType: "application/json", body: JSON.stringify({ result }) });
    await page.route("**/v1/rpc/Speech", (route) => reply(route, speech));
    await page.route("**/v1/rpc/SpeechModels", (route) => reply(route, [{ id: "acme/tts-1", name: "Acme TTS", voices: ["amy", "bob"] }]));
    await page.route("**/v1/rpc/SetSpeech", (route) => {
      const [model, voice, telegram] = route.request().postDataJSON();
      speech = { model, voice, telegram, ready: true };
      return reply(route, speech);
    });
    await page.route("**/v1/rpc/SpeakMessage", (route) => {
      spoken.push(route.request().postDataJSON()[0]);
      return reply(route, { audio: wav, format: "wav" });
    });

    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "skills");
    const sec = page.locator("#speech-section");
    await sec.scrollIntoViewIfNeeded();
    await expect(sec).toBeVisible();
    await page.locator("#speech-model").selectOption("acme/tts-1");
    await expect(page.locator("#speech-voice option")).toHaveCount(3);
    await page.locator("#speech-voice").selectOption("bob");
    await page.locator("#speech-telegram").check();
    await press(page.locator("#speech-save"), testInfo);
    await expect(page.locator("#speech-msg")).toContainText("Listen button");
    expect(speech).toEqual({ model: "acme/tts-1", voice: "bob", telegram: true, ready: true });
    await sec.screenshot({ path: testInfo.outputPath("speech-settings.png") });
    await press(page.locator("#settings-close"), testInfo);

    const word = `spk${testInfo.project.name}${Date.now()}`;
    await send(page, `@assistant E2E echo ${word}`);
    const msg = page.locator(".msg.agent", { hasText: `Echo: ${word}` });
    await expect(msg).toBeVisible({ timeout: 15_000 });
    const listenBtn = msg.locator('[data-act="listen"]');
    await msg.hover().catch(() => {});
    await msgAction(msg, "listen", testInfo);
    await expect.poll(() => spoken.length).toBe(1);
    expect(spoken[0]).toBe(await msg.getAttribute("data-id"));
    await expect(page.locator("#banner")).not.toContainText("Can't read this reply aloud");
    await msg.screenshot({ path: testInfo.outputPath("speech-listen.png") });
  });
});

test.describe("pictures", () => {
  test.use({ serviceWorkers: "block" }); // page.route must see every call

  test("Settings → Pictures picks the image model agents make pictures with, and turns it off", async ({ page }, testInfo) => {
    await page.route("**/v1/rpc/PictureModels", (route) => route.fulfill({ contentType: "application/json",
      body: JSON.stringify({ result: [{ id: "acme/pic-1", name: "Acme Pic" }, { id: "zed/pic-2", name: "Zed <b>Pic</b>" }] }) }));
    await page.goto("/");
    await expect(page.locator("#chat-title")).toContainText("main");
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "skills");
    const sec = page.locator("#picture-section");
    await sec.scrollIntoViewIfNeeded();
    await expect(sec).toBeVisible();
    const sel = page.locator("#picture-model");
    await expect(sel).toHaveValue("");
    await expect(sel.locator("option")).toHaveCount(3); // Off + 2
    await expect(sel.locator("option").nth(2)).toHaveText("Zed <b>Pic</b> (zed/pic-2)"); // text, not markup
    await sel.selectOption("acme/pic-1");
    await press(page.locator("#picture-save"), testInfo);
    await expect(page.locator("#picture-msg")).toHaveText("Saved. Agents can make pictures now.");
    await sec.screenshot({ path: testInfo.outputPath("picture-settings.png") });
    // The server kept it: open Settings again.
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "skills");
    await expect(sel).toHaveValue("acme/pic-1");
    // Off again, so the other size's test starts from off.
    await sel.selectOption("");
    await press(page.locator("#picture-save"), testInfo);
    await expect(page.locator("#picture-msg")).toHaveText("Saved. Pictures are off.");
  });
});

test("weekly review: Settings turns the Monday review on, and Review now posts suggestions for each agent in #main", async ({ page }, testInfo) => {
  // Make sure an agent worked this week (an earlier test may not have run).
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `rev${isPhone(testInfo) ? "i" : "d"}${Date.now() % 100000}`;
  await send(page, `@assistant E2E echo ${word}`);
  await expect(page.locator(".msg.agent", { hasText: `Echo: ${word}` })).toBeVisible({ timeout: 15_000 });

  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const sec = page.locator("#review-section");
  await sec.scrollIntoViewIfNeeded();
  await expect(sec).toBeVisible();
  await expect(page.locator("#review-model")).toHaveText("local/fake");
  const on = page.locator("#review-on");
  await expect(on).not.toBeChecked();
  await on.check();
  await expect(page.locator("#review-msg")).toHaveText("On. The first review comes next Monday.");
  await expect(page.locator("#review-last")).toContainText("Next review:");
  await press(page.locator("#review-now"), testInfo);
  await expect(page.locator("#review-msg")).toHaveText("Posted in #main.", { timeout: 30_000 });
  await sec.screenshot({ path: testInfo.outputPath("review-settings.png") });
  await on.uncheck();
  await expect(page.locator("#review-msg")).toHaveText("Off.");
  await press(page.locator("#settings-close"), testInfo);

  const msg = page.locator(".msg", { hasText: "The agents' week" }).last();
  await expect(msg).toBeVisible();
  await expect(msg).toContainText("Weekly review");
  await expect(msg.locator(".md-h", { hasText: "@assistant" })).toBeVisible(); // a "### @assistant" heading
  await expect(msg).toContainText("say which file you changed");
  await msg.screenshot({ path: testInfo.outputPath("review-message.png") });
});

test("what did I miss: the button shows the unread count, sums up the new replies, opens a channel, marks all read", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `miss-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-agent").selectOption("assistant");
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await send(page, "E2E slow");
  await expect(page.locator(".msg.agent.running")).toContainText("Working on the slow job");
  // Go to #main while the agent works: its reply is unread.
  await openMenu(page, testInfo);
  await press(page.locator("#channels li", { hasText: /^# main$/ }), testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#channels li", { hasText: name }).locator(".unread-count")).toHaveText("1", { timeout: 15000 });

  await openMenu(page, testInfo);
  const btn = page.locator("#catchup-btn");
  await expect(btn).toBeVisible();
  await expect(page.locator("#catchup-count")).not.toHaveText("0");
  await page.locator(".sidebar").screenshot({ path: testInfo.outputPath("catchup-button.png") });
  await press(btn, testInfo);
  const modal = page.locator("#catchup-modal");
  await expect(page.locator("#catchup-summary")).toContainText("The slow job is finished.");
  await expect(page.locator("#catchup-summary b")).toHaveText("Needs you:");
  const chip = page.locator("#catchup-channels button", { hasText: name });
  await expect(chip).toBeVisible();
  await expect(page.locator("#catchup-msg")).toContainText("Summary by");
  await modal.locator(".modal-box").screenshot({ path: testInfo.outputPath("catchup-summary.png") });

  // A channel button opens that channel.
  await press(chip, testInfo);
  await expect(modal).toBeHidden();
  await expect(page.locator("#chat-title")).toContainText(name);
  await expect(page.locator(".msg.agent", { hasText: "slow job finished." })).toHaveCount(1);

  // Mark all as read clears every count, and the button goes away.
  await openMenu(page, testInfo);
  if (await btn.isVisible()) {
    await press(btn, testInfo);
    await expect(page.locator("#catchup-read")).toBeEnabled({ timeout: 15000 });
    await press(page.locator("#catchup-read"), testInfo);
    await expect(page.locator("#catchup-msg")).toHaveText("Marked as read.");
    await press(page.locator("#catchup-close"), testInfo);
    await openMenu(page, testInfo);
  }
  await expect(btn).toBeHidden();
  await expect(page.locator(".nav .unread-count")).toHaveCount(0);
});

test("message box: @mentions of agents are highlighted while you type, and the highlight lines up with the text", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const box = page.locator("#composer textarea");
  const mirror = page.locator("#composer .input-mirror");
  await box.click();
  await box.pressSequentially("@assistant update for today, cc @nobody and @you");
  const marks = mirror.locator(".field-mention");
  await expect(marks).toHaveCount(2); // @nobody is not an agent
  await expect(marks.nth(0)).toHaveText("@assistant");
  await expect(marks.nth(1)).toHaveText("@you");
  await expect(mirror).toHaveText("@assistant update for today, cc @nobody and @you ");
  // The highlight sits exactly behind the textarea, in another colour.
  const a = await box.boundingBox(), b = await mirror.boundingBox();
  for (const k of ["x", "y", "width", "height"]) expect(Math.abs(a[k] - b[k])).toBeLessThan(1);
  const colors = await page.evaluate(() => {
    const m = document.querySelector("#composer .input-mirror .field-mention");
    return [getComputedStyle(m).color, getComputedStyle(m.parentElement).color, getComputedStyle(document.querySelector("#composer textarea")).color];
  });
  expect(colors[0]).not.toBe(colors[1]);
  expect(colors[2]).toBe("rgba(0, 0, 0, 0)"); // only the mirror's letters show
  await page.locator("#composer").screenshot({ path: testInfo.outputPath("mention-field.png") });
  // A long text wraps the same in both.
  await box.fill("@assistant " + "word ".repeat(60) + "@writer end");
  await expect(mirror.locator(".field-mention")).toHaveCount(2);
  const tb = await box.boundingBox();
  expect(tb.height).toBeGreaterThan(60);
  await page.locator("#composer").screenshot({ path: testInfo.outputPath("mention-field-long.png") });
  // Sending clears both.
  await box.fill(`@assistant E2E echo mf${testInfo.project.name}${Date.now()}`);
  await page.locator("#composer button[type=submit]").click();
  await expect(box).toHaveValue("");
  await expect(mirror.locator(".field-mention")).toHaveCount(0);
});

test("saved items: Save for later on a message lists it under Saved in the side menu; it opens the message; remove it again", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `sv${testInfo.project.name}${Date.now()}`;
  await send(page, `@assistant E2E echo ${word}`);
  const msg = page.locator(".msg.agent", { hasText: `Echo: ${word}` });
  await expect(msg).toBeVisible({ timeout: 15000 });
  await msg.hover().catch(() => {});
  const saveBtn = msg.locator('[data-act="save"]');
  await expect(saveBtn).toHaveAttribute("title", "Save for later");
  await msgAction(msg, "save", testInfo);
  await expect(msg.locator('[data-act="save"]')).toHaveAttribute("title", "Remove from Saved");
  await expect(msg.locator('[data-act="save"]')).toHaveClass(/on/);

  await openMenu(page, testInfo);
  const item = page.locator("#saved-list li", { hasText: word });
  await expect(page.locator("#saved-section")).toBeVisible();
  await expect(item).toContainText("@assistant");
  await expect(item).toContainText("# main");
  await page.locator("#saved-section").screenshot({ path: testInfo.outputPath("saved-list.png") });

  // From another channel, the item brings you back to the message.
  await press(page.locator("#new-channel-btn"), testInfo);
  const name = `saved-${testInfo.project.name}-${Date.now()}`;
  await page.locator("#new-channel-name").fill(name);
  await addMembers(page);
  await page.locator("#new-channel-form button[type=submit]").click();
  await expect(page.locator("#chat-title")).toContainText(name);
  await openMenu(page, testInfo);
  await press(item, testInfo);
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(msg).toBeInViewport();

  // Remove it: the list forgets it.
  await msg.hover().catch(() => {});
  await msgAction(msg, "save", testInfo);
  await expect(msg.locator('[data-act="save"]')).toHaveAttribute("title", "Save for later");
  await expect(page.locator("#saved-list li", { hasText: word })).toHaveCount(0);
});

test("remind me and send later: both show under Reminders and later, with the time, and can be cancelled", async ({ page }, testInfo) => {
  test.setTimeout(60_000); // many steps on the phone
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `rm${testInfo.project.name}${Date.now()}`;
  await send(page, `@assistant E2E echo ${word}`);
  const msg = page.locator(".msg.agent", { hasText: `Echo: ${word}` });
  await expect(msg).toBeVisible({ timeout: 15000 });

  // Remind me about this → In 3 hours.
  await msg.hover().catch(() => {});
  await msgAction(msg, "remind", testInfo);
  const picker = page.locator(".time-picker");
  await expect(picker).toBeVisible();
  await picker.screenshot({ path: testInfo.outputPath("remind-picker.png") });
  await press(picker.locator("button", { hasText: "In 3 hours" }), testInfo);
  await expect(picker).toHaveCount(0);
  await expect(page.locator("#banner")).toContainText("Reminder set for");

  // Send later → Tomorrow at 9:00; the box empties, nothing is sent now.
  const box = page.locator("#composer textarea");
  const later = `@assistant later ${word}`;
  await box.fill(later);
  await press(page.locator("#composer .later-btn"), testInfo);
  await press(page.locator(".time-picker button", { hasText: "Tomorrow at 9:00" }), testInfo);
  await expect(box).toHaveValue("");
  await expect(page.locator("#banner")).toContainText("Will send");
  await expect(page.locator(".msg.user", { hasText: `later ${word}` })).toHaveCount(0);

  await openMenu(page, testInfo);
  const list = page.locator("#timers-list");
  const rem = list.locator("li", { hasText: `Echo: ${word}` });
  const snd = list.locator("li", { hasText: `later ${word}` });
  await expect(rem).toContainText("Remind");
  await expect(snd).toContainText("Send");
  await expect(snd).toContainText("# main");
  await page.locator("#timers-section").screenshot({ path: testInfo.outputPath("later-list.png") });
  await press(rem.locator(".timer-cancel"), testInfo);
  await expect(rem).toHaveCount(0); // the list is drawn again: wait before the next tap
  await press(snd.locator(".timer-cancel"), testInfo);
  await expect(snd).toHaveCount(0);

  // An empty box can't be sent later.
  if (isPhone(testInfo)) {
    const vp = page.viewportSize();
    await page.touchscreen.tap(vp.width - 8, vp.height / 2);
  }
  await press(page.locator("#composer .later-btn"), testInfo);
  await expect(page.locator("#banner")).toContainText("Write the message first");
  await page.locator("#composer").screenshot({ path: testInfo.outputPath("later-composer.png") });
});

test("quick prompts: save prompts in Settings; / in the message box lists them and puts the text in the box", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const box = page.locator("#composer textarea");
  // None yet: "/" says where to add them.
  await box.fill("/");
  await expect(page.locator("#composer .mention-menu")).toContainText("No quick prompts yet");
  await box.fill("");

  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  const sec = page.locator("#prompts-section");
  await sec.scrollIntoViewIfNeeded();
  await expect(sec).toBeVisible();
  await press(page.locator("#prompts-add"), testInfo);
  let li = page.locator("#prompts-list li").last();
  await li.locator(".prompt-name").fill("two words");
  await li.locator(".prompt-text").fill("x");
  await press(page.locator("#prompts-save"), testInfo);
  await expect(page.locator("#prompts-msg")).toContainText("one short word");
  await li.locator(".prompt-name").fill("standup");
  await li.locator(".prompt-text").fill("Write my standup for today: what agents finished, what is next.");
  await press(page.locator("#prompts-add"), testInfo);
  li = page.locator("#prompts-list li").last();
  await li.locator(".prompt-name").fill("/Summary");
  await li.locator(".prompt-text").fill("Sum up this channel in 5 short points.");
  await press(page.locator("#prompts-save"), testInfo);
  await expect(page.locator("#prompts-msg")).toHaveText("Saved. Type / in the message box to use them.");
  await expect(page.locator("#prompts-list .prompt-name").nth(1)).toHaveValue("summary");
  await sec.screenshot({ path: testInfo.outputPath("prompts-settings.png") });
  await press(page.locator("#settings-close"), testInfo);

  await box.fill("/");
  const menu = page.locator("#composer .mention-menu");
  await expect(menu.locator("[data-prompt]")).toHaveCount(2);
  await box.fill("/su");
  await expect(menu.locator("[data-prompt]")).toHaveCount(1);
  await page.locator("#composer").screenshot({ path: testInfo.outputPath("prompts-menu.png") });
  await menu.locator('[data-prompt="summary"]').click();
  await expect(box).toHaveValue("Sum up this channel in 5 short points.");
  await expect(menu).toBeHidden();
  await box.fill("");

  // Clear them again for the other size.
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  for (let n = await page.locator("#prompts-list .prompt-remove").count(); n > 0; n--) {
    await page.locator("#prompts-list .prompt-remove").first().click();
  }
  await press(page.locator("#prompts-save"), testInfo);
  await expect(page.locator("#prompts-msg")).toHaveText("Saved.");
});

test("ask about Gotong: an agent looks up Gotong's own docs with gotong_help", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await send(page, `@assistant E2E help record a voice note ${testInfo.project.name}${Date.now()}`);
  const reply = page.locator(".msg.agent", { hasText: "From Gotong's docs" }).last();
  await expect(reply).toBeVisible({ timeout: 15000 });
  await expect(reply.locator("details.tool summary")).toContainText("Gotong help");
  await reply.screenshot({ path: testInfo.outputPath("help-reply.png") });
});

test("spending alerts: past half of the monthly limit, Gotong says how much of it is used", async ({ page }, testInfo) => {
  test.setTimeout(120_000); // the server checks every 30 seconds
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  // A $0.30 reply: more than half of a $0.50 limit.
  await send(page, `@assistant E2E costly ${testInfo.project.name}${Date.now()}`);
  await expect(page.locator(".msg.agent", { hasText: "That was a costly answer." }).last()).toBeVisible({ timeout: 15000 });
  const setCap = async (v) => {
    await openMenu(page, testInfo);
    await openSettings(page, testInfo, "spending");
    await page.locator("#tl-month").scrollIntoViewIfNeeded();
    await page.locator("#tl-month").fill(v);
    await press(page.locator("#tl-save"), testInfo);
    await expect(page.locator("#tl-msg")).toHaveClass(/ok/);
    await press(page.locator("#settings-close"), testInfo);
  };
  try {
    await setCap("0.5");
    await expect(page.locator("#banner")).toContainText("Spending: $", { timeout: 70_000 });
    await expect(page.locator("#banner")).toContainText("monthly limit");
    await page.locator("#banner").screenshot({ path: testInfo.outputPath("spend-alert.png") });
  } finally {
    await setCap("0"); // agents must keep answering in the other tests
  }
});

test("translate: a message shown in English or Bahasa Indonesia under it, only for you; Hide removes it", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const word = `tr${testInfo.project.name}${Date.now()}`;
  await send(page, `@assistant E2E echo ${word}`);
  const msg = page.locator(".msg.agent", { hasText: `Echo: ${word}` });
  await expect(msg).toBeVisible({ timeout: 15000 });
  await msg.hover().catch(() => {});
  await msgAction(msg, "translate", testInfo);
  await press(page.locator(".lang-picker button", { hasText: "Bahasa Indonesia" }), testInfo);
  const tr = msg.locator(".translation");
  await expect(tr).toContainText(`[ID] Echo: ${word}`);
  await expect(tr).toContainText("Translated to Bahasa Indonesia (only you see this)");
  await msg.screenshot({ path: testInfo.outputPath("translate-message.png") });
  await msg.hover().catch(() => {});
  await msgAction(msg, "translate", testInfo);
  await press(page.locator(".lang-picker button", { hasText: "English" }), testInfo);
  await expect(tr).toContainText(`[EN] Echo: ${word}`);
  await press(tr.locator(".translation-hide"), testInfo);
  await expect(msg.locator(".translation")).toHaveCount(0);
  await expect(msg.locator(".body").first()).toHaveText(`Echo: ${word}`); // the message itself is unchanged
});

test("deep research: the agent searches the web and writes a report with sources", async ({ page }, testInfo) => {
  const word = `topic-${testInfo.project.name}-${Date.now()}`;
  const tavilyKey = (key) => page.evaluate(async (k) => {
    const r = await fetch("/v1/rpc/SaveTavilyKey", { method: "POST", headers: {
      Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" }, body: JSON.stringify([k]) });
    if (!r.ok) throw new Error(await r.text());
  }, key);
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await tavilyKey(""); // web search off first
  const box = page.locator("#composer textarea");
  const btn = page.locator("#composer .mode-pick");
  const mode = page.locator("#composer .mode-select");
  await mode.selectOption("research");
  await expect(btn).toHaveClass(/\bon\b/);
  await expect(page.locator("#composer .research-note")).toBeVisible();
  await expect(box).toHaveAttribute("placeholder", "What should the agent research?");
  await box.fill(`@assistant E2E research ${word}`);
  await page.screenshot({ path: testInfo.outputPath("research-on.png") });

  // Without web search it says what to do and keeps the question.
  await press(page.locator("#composer button[type=submit]"), testInfo);
  await expect(page.locator("#banner")).toContainText("Settings → Web search");
  await expect(box).toHaveValue(`@assistant E2E research ${word}`);
  await expect(mode).toHaveValue("research");
  await page.locator("#banner .banner-close").click();

  await tavilyKey("tvly-e2e-not-a-real-key");
  try {
    await press(page.locator("#composer button[type=submit]"), testInfo);
    // While it works: the Deep research label and the search card.
    const running = page.locator(".msg .research-tag");
    await expect(running).toBeVisible();
    await expect(page.locator("#messages .tool").last()).toContainText(/web search/i);
    await page.screenshot({ path: testInfo.outputPath("research-running.png") });
    // The report, with its sources.
    const reply = page.locator("#messages .msg.agent").last();
    await expect(reply).toContainText(`${word} is explained in two sources`, { timeout: 15_000 });
    await expect(reply).toContainText("Sources");
    await expect(reply.locator('a[href="https://example.com/about"]')).toBeVisible();
    await expect(running).toHaveCount(0);
    // The mode goes back to normal after one question.
    await expect(mode).toHaveValue("");
    await expect(btn).not.toHaveClass(/\bon\b/);
    await expect(page.locator("#composer .research-note")).toBeHidden();
    await expect(box).toHaveAttribute("placeholder", "Message");
    await reply.scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath("research-report.png") });

    // The × turns it off too.
    await mode.selectOption("research");
    await press(page.locator("#composer .research-off"), testInfo);
    await expect(mode).toHaveValue("");
  } finally {
    await tavilyKey("");
  }
});

test("permission levels: Ask first makes every tool ask; Full access runs without asking", async ({ page }, testInfo) => {
  const handle = `lvl${testInfo.project.name.slice(0, 3)}${Date.now() % 100000}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator('#agent-list li[data-h=""]').click();
  await page.locator("#af-handle").fill(handle);
  await page.locator("#af-model").fill("local/fake");
  await page.locator("#af-prompt").fill("You are a test agent for permission levels.");
  // The levels show only when the agent can use tools (a new agent starts with tools on).
  await expect(page.locator("#af-access")).toBeVisible();
  await page.locator("#af-tools").uncheck();
  await expect(page.locator("#af-access")).toBeHidden();
  await page.locator("#af-tools").check();
  await expect(page.locator("#af-access")).toBeVisible();
  await expect(page.locator('input[name="af-access"][value=""]')).toBeChecked(); // Standard
  const gotools = page.locator('#af-policies details[data-src="Gotools"]');
  await gotools.locator("summary").click();
  await gotools.locator("input[data-group-use]").check();
  const toolSelect = gotools.locator(".pol:not(.pol-all):not(.pol-new) select").first();
  await expect(toolSelect).toBeVisible();

  // Ask first: the level decides, so the per-tool choices hide; the ticks stay.
  await page.locator('#af-access label:has(input[value="ask"])').click();
  await expect(toolSelect).toBeHidden();
  await expect(gotools.locator("input[data-group-use]")).toBeVisible();
  await page.locator("#af-access").scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("level-editor.png") });
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);

  // A tool that normally runs by itself (the clock) now asks, without "Always allow".
  await send(page, `@${handle} E2E steps`);
  const run = page.locator(`.msg.agent[data-author="${handle}"]`).last();
  const card = run.locator(".approval");
  await expect(card).toBeVisible();
  await expect(card).toContainText("set to Ask first");
  await expect(card.getByRole("button", { name: "Always allow" })).toHaveCount(0);
  await expect(card.getByRole("button", { name: "Always deny" })).toBeVisible();
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("level-card.png") });
  await press(card.getByRole("button", { name: "Allow once" }), testInfo);
  await expect(run).toContainText("Done:", { timeout: 10_000 });

  // Full access: a tool that normally asks (go vet) runs without a card.
  await openMenu(page, testInfo);
  await press(page.locator("#agents-btn"), testInfo);
  await page.locator(`#agent-list li[data-h="${handle}"]`).click();
  await expect(page.locator('input[name="af-access"][value="ask"]')).toBeChecked(); // saved
  await page.locator('#af-access label:has(input[value="full"])').click();
  await page.locator("#agent-modal button[type=submit]").click();
  await expect(page.locator("#af-error")).toHaveText("Saved.");
  await press(page.locator("#agent-close"), testInfo);
  await send(page, `@${handle} E2E approve`);
  const run2 = page.locator(`.msg.agent[data-author="${handle}"]`).last();
  await expect(run2).not.toHaveClass(/running/, { timeout: 15_000 });
  await expect(run2.locator(".approval")).toHaveCount(0);
  await expect(run2.locator("details.tool")).toHaveCount(1);
});

test("Codex: turn it on in Settings, an agent in a coding task hands it a job in Codex's sandbox", async ({ page }, testInfo) => {
  const u = `cx-${testInfo.project.name}-${Date.now()}`;
  // A fake codex: --version, and a job that writes hello.go and prints JSON lines.
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-codex-bin-"));
  const fake = path.join(bin, "codex");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "codex-cli 9.9.9"; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    `cat > "${bin}/job"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"type":"item.completed","item":{"id":"1","type":"file_change"}}'`,
    `echo '{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"Codex added hello.go."}}'`,
    `echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const item = page.locator('#ca-list .ca-item[data-id="codex"]');
  await item.scrollIntoViewIfNeeded();
  await expect(item).toBeVisible();
  await expect(item).toContainText("Sign in with ChatGPT");
  // No "run commands" switch: Codex's own sandbox decides.
  await expect(item.locator('[data-f="shell"]')).toHaveCount(0);
  await expect(item).toContainText("no network");

  // A program that doesn't exist is refused while turning it on.
  await item.locator('[data-f="on"]').check();
  await item.locator('[data-f="cmd"]').fill(path.join(bin, "nope", "codex"));
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toContainText("not found");
  await item.locator('[data-f="cmd"]').fill(fake);
  await item.locator('[data-f="model"]').fill("gpt-5-codex");
  await item.locator('[data-f="min"]').fill("5");
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toHaveText("Saved.");
  await expect(item.locator(".ca-status")).toContainText("On: codex-cli 9.9.9, model gpt-5-codex");
  for (const f of ["cmd", "model", "min"]) {
    const b = await item.locator(`[data-f="${f}"]`).boundingBox();
    expect(b.x + b.width).toBeLessThanOrEqual(page.viewportSize().width + 1);
  }
  await item.screenshot({ path: testInfo.outputPath("codex-settings.png") });

  try {
    const { repo, pname } = await projectChannel(page, testInfo, u);
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await press(page.locator("#new-channel-btn"), testInfo);
    const name = `code-${u}`;
    await page.locator("#new-channel-name").fill(name);
    await addMembers(page);
    await page.locator("#new-channel-form button[type=submit]").click();
    await expect(page.locator("#chat-title")).toContainText(name);
    await press(page.locator("#channel-opts-btn"), testInfo);
    await page.locator("#co-project").selectOption(pname);
    await expect(page.locator("#co-msg")).toBeEmpty();
    await press(page.locator("#co-close"), testInfo);

    await send(page, "@assistant E2E codex add a hello function in hello.go");
    await expect(page.locator("#thread")).toBeVisible();
    // Codex runs code, so it asks first.
    const approval = page.locator("#thread .approval").last();
    await expect(approval).toContainText(/codex/i);
    await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
    const card = page.locator("#task-card");
    await expect(card).toContainText("hello.go", { timeout: 20000 });
    const reply = page.locator("#thread .msg.agent").last();
    await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
    await expect(reply).toContainText("Codex added hello.go.");
    await page.screenshot({ path: testInfo.outputPath("codex-task.png") });

    // Codex got the job on stdin, with Gotong's profile; the profile keeps it
    // out of Gotong's data folder and lets it write only in the task.
    expect(fs.readFileSync(path.join(bin, "job"), "utf8")).toContain("add a hello function in hello.go");
    const args = fs.readFileSync(path.join(bin, "args"), "utf8").split("\n");
    expect(args.slice(0, 3)).toEqual(["exec", "-p", "gotong"]);
    expect(args).toContain("--ignore-rules");
    expect(args).toContain("gpt-5-codex");
    const profile = fs.readFileSync(path.join(state().codexHome, "gotong.config.toml"), "utf8");
    expect(profile).toContain('default_permissions = "gotong"');
    expect(profile).toContain(`${JSON.stringify(state().data)} = "none"`);
    expect(profile).toContain('":project_roots" = "write"');
    expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
  } finally {
    // Turn it off again: other tests share this server.
    await page.evaluate(async () => {
      await fetch("/v1/rpc/SetCodingAgent", { method: "POST", headers: {
        Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" },
        body: JSON.stringify(["codex", { enabled: false }]) });
    });
  }
});

test("Copilot CLI: turn it on with commands allowed; a job runs with file tools and Copilot's sandbox", async ({ page }, testInfo) => {
  const u = `cp-${testInfo.project.name}-${Date.now()}`;
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-copilot-bin-"));
  const fake = path.join(bin, "copilot");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "GitHub Copilot CLI 9.9.9."; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    `cat > "${bin}/job"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"type":"tool.execution_complete","data":{"toolCallId":"t1","success":true}}'`,
    `echo '{"type":"assistant.message","data":{"messageId":"m1","content":"Copilot added hello.go.","toolRequests":[]}}'`,
    `echo '{"type":"result","exitCode":0,"usage":{}}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const item = page.locator('#ca-list .ca-item[data-id="copilot"]');
  await item.scrollIntoViewIfNeeded();
  await expect(item).toContainText("/login");
  await item.locator('[data-f="on"]').check();
  // Copilot has a run-commands choice (Codex doesn't).
  const shell = item.locator('[data-f="shell"]');
  await expect(shell).toBeVisible();
  await shell.check();
  await item.locator('[data-f="cmd"]').fill(fake);
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toHaveText("Saved.");
  await expect(item.locator(".ca-status")).toContainText("On: GitHub Copilot CLI 9.9.9.");
  await item.screenshot({ path: testInfo.outputPath("copilot-settings.png") });

  try {
    const { repo, pname } = await projectChannel(page, testInfo, u);
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await press(page.locator("#new-channel-btn"), testInfo);
    const name = `code-${u}`;
    await page.locator("#new-channel-name").fill(name);
    await addMembers(page);
    await page.locator("#new-channel-form button[type=submit]").click();
    await expect(page.locator("#chat-title")).toContainText(name);
    await press(page.locator("#channel-opts-btn"), testInfo);
    await page.locator("#co-project").selectOption(pname);
    await expect(page.locator("#co-msg")).toBeEmpty();
    await press(page.locator("#co-close"), testInfo);

    await send(page, "@assistant E2E copilot add a hello function in hello.go");
    await expect(page.locator("#thread")).toBeVisible();
    const approval = page.locator("#thread .approval").last();
    await expect(approval).toContainText(/copilot/i);
    await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
    await expect(page.locator("#task-card")).toContainText("hello.go", { timeout: 20000 });
    const reply = page.locator("#thread .msg.agent").last();
    await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
    await expect(reply).toContainText("Copilot added hello.go.");
    await page.screenshot({ path: testInfo.outputPath("copilot-task.png") });

    expect(fs.readFileSync(path.join(bin, "job"), "utf8")).toContain("add a hello function in hello.go");
    const args = fs.readFileSync(path.join(bin, "args"), "utf8").split("\n");
    expect(args).toContain("--available-tools=view,create,edit,grep,glob,bash,read_bash,write_bash,stop_bash,list_bash");
    expect(args).toContain("--sandbox");
    expect(args).toContain("--deny-tool=url");
    expect(args).toContain("--disable-builtin-mcps");
    expect(args.join(" ")).not.toContain("--allow-all");
    expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
  } finally {
    await page.evaluate(async () => {
      await fetch("/v1/rpc/SetCodingAgent", { method: "POST", headers: {
        Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" },
        body: JSON.stringify(["copilot", { enabled: false }]) });
    });
  }
});

test("Antigravity CLI: files only; a job runs in accept-edits mode with Antigravity's sandbox", async ({ page }, testInfo) => {
  const u = `ag-${testInfo.project.name}-${Date.now()}`;
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-agy-bin-"));
  const fake = path.join(bin, "agy");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "agy 9.9.9"; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"conversation_id":"c1","status":"SUCCESS","response":"Antigravity added hello.go.","num_turns":2}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const item = page.locator('#ca-list .ca-item[data-id="antigravity"]');
  await item.scrollIntoViewIfNeeded();
  await expect(item).toContainText("Google account");
  await expect(item).toContainText("runs no commands");
  await expect(item.locator('[data-f="shell"]')).toHaveCount(0);
  await item.locator('[data-f="on"]').check();
  await item.locator('[data-f="cmd"]').fill(fake);
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toHaveText("Saved.");
  await expect(item.locator(".ca-status")).toContainText("On: agy 9.9.9");
  await item.screenshot({ path: testInfo.outputPath("antigravity-settings.png") });

  try {
    const { repo, pname } = await projectChannel(page, testInfo, u);
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await press(page.locator("#new-channel-btn"), testInfo);
    const name = `code-${u}`;
    await page.locator("#new-channel-name").fill(name);
    await addMembers(page);
    await page.locator("#new-channel-form button[type=submit]").click();
    await expect(page.locator("#chat-title")).toContainText(name);
    await press(page.locator("#channel-opts-btn"), testInfo);
    await page.locator("#co-project").selectOption(pname);
    await expect(page.locator("#co-msg")).toBeEmpty();
    await press(page.locator("#co-close"), testInfo);

    await send(page, "@assistant E2E antigravity add a hello function in hello.go");
    await expect(page.locator("#thread")).toBeVisible();
    const approval = page.locator("#thread .approval").last();
    await expect(approval).toContainText(/antigravity/i);
    await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
    await expect(page.locator("#task-card")).toContainText("hello.go", { timeout: 20000 });
    const reply = page.locator("#thread .msg.agent").last();
    await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
    await expect(reply).toContainText("Antigravity added hello.go.");
    await page.screenshot({ path: testInfo.outputPath("antigravity-task.png") });

    const args = fs.readFileSync(path.join(bin, "args"), "utf8").split("\n");
    expect(args.slice(0, 5)).toEqual(["--mode", "accept-edits", "--sandbox", "--output-format", "json"]);
    expect(args).toContain("--prompt=add a hello function in hello.go");
    expect(args.join(" ")).not.toContain("dangerously");
    expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
  } finally {
    await page.evaluate(async () => {
      await fetch("/v1/rpc/SetCodingAgent", { method: "POST", headers: {
        Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" },
        body: JSON.stringify(["antigravity", { enabled: false }]) });
    });
  }
});

test("Grok Build: a run-commands choice with the macOS note; a job runs in the strict sandbox with telemetry off", async ({ page }, testInfo) => {
  const u = `gk-${testInfo.project.name}-${Date.now()}`;
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-grok-bin-"));
  const fake = path.join(bin, "grok");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "grok 9.9.9"; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    `env | grep '^GROK_TELEMETRY' > "${bin}/env"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"text":"Grok added hello.go.","stopReason":"end_turn","sessionId":"s1","num_turns":2}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const item = page.locator('#ca-list .ca-item[data-id="grok"]');
  await item.scrollIntoViewIfNeeded();
  await expect(item).toContainText("xAI account");
  await expect(item.locator('[data-f="shell"]')).toHaveCount(1);
  await expect(item).toContainText("on macOS Grok Build does not block their network");
  await item.locator('[data-f="on"]').check();
  await item.locator('[data-f="cmd"]').fill(fake);
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toHaveText("Saved.");
  await expect(item.locator(".ca-status")).toContainText("On: grok 9.9.9");
  await item.screenshot({ path: testInfo.outputPath("grok-settings.png") });

  try {
    const { repo, pname } = await projectChannel(page, testInfo, u);
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await press(page.locator("#new-channel-btn"), testInfo);
    const name = `code-${u}`;
    await page.locator("#new-channel-name").fill(name);
    await addMembers(page);
    await page.locator("#new-channel-form button[type=submit]").click();
    await expect(page.locator("#chat-title")).toContainText(name);
    await press(page.locator("#channel-opts-btn"), testInfo);
    await page.locator("#co-project").selectOption(pname);
    await expect(page.locator("#co-msg")).toBeEmpty();
    await press(page.locator("#co-close"), testInfo);

    await send(page, "@assistant E2E grok add a hello function in hello.go");
    await expect(page.locator("#thread")).toBeVisible();
    const approval = page.locator("#thread .approval").last();
    await expect(approval).toContainText(/grok/i);
    await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
    await expect(page.locator("#task-card")).toContainText("hello.go", { timeout: 20000 });
    const reply = page.locator("#thread .msg.agent").last();
    await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
    await expect(reply).toContainText("Grok added hello.go.");
    await page.screenshot({ path: testInfo.outputPath("grok-task.png") });

    const args = fs.readFileSync(path.join(bin, "args"), "utf8").split("\n");
    expect(args).toEqual(expect.arrayContaining(["--sandbox", "strict", "--deny", "MCPTool"]));
    expect(args).toContain("--single=add a hello function in hello.go");
    expect(args[args.indexOf("--disallowed-tools") + 1]).toContain("run_terminal_cmd");
    expect(fs.readFileSync(path.join(bin, "env"), "utf8")).toContain("GROK_TELEMETRY_ENABLED=false");
    expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
  } finally {
    await page.evaluate(async () => {
      await fetch("/v1/rpc/SetCodingAgent", { method: "POST", headers: {
        Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" },
        body: JSON.stringify(["grok", { enabled: false }]) });
    });
  }
});

test("OpenCode: files only; a job runs on a private server with project config off and a model like provider/model", async ({ page }, testInfo) => {
  const u = `oc-${testInfo.project.name}-${Date.now()}`;
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "gotong-e2e-opencode-bin-"));
  const fake = path.join(bin, "opencode");
  fs.writeFileSync(fake, [
    "#!/bin/sh",
    'if [ "$1" = "--version" ]; then echo "9.9.9"; exit 0; fi',
    `printf '%s\\n' "$@" > "${bin}/args"`,
    `env | grep '^OPENCODE_DISABLE_PROJECT_CONFIG' > "${bin}/env"`,
    "printf 'package main\\n\\nfunc hello() string { return \"hi\" }\\n' > hello.go",
    `echo '{"type":"tool_use","part":{"messageID":"m1","tool":"write"}}'`,
    `echo '{"type":"text","part":{"messageID":"m1","text":"OpenCode added hello.go."}}'`,
  ].join("\n") + "\n", { mode: 0o755 });

  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "skills");
  const item = page.locator('#ca-list .ca-item[data-id="opencode"]');
  await item.scrollIntoViewIfNeeded();
  await expect(item).toContainText("opencode auth login");
  await expect(item).toContainText("runs no commands");
  await expect(item.locator('[data-f="shell"]')).toHaveCount(0);
  await item.locator('[data-f="on"]').check();
  await item.locator('[data-f="cmd"]').fill(fake);
  await item.locator('[data-f="model"]').fill("anthropic/claude-sonnet-5-5");
  await press(item.locator(".ca-save"), testInfo);
  await expect(item.locator(".ca-msg")).toHaveText("Saved.");
  await expect(item.locator(".ca-status")).toContainText("On: 9.9.9");
  await item.screenshot({ path: testInfo.outputPath("opencode-settings.png") });

  try {
    const { repo, pname } = await projectChannel(page, testInfo, u);
    await press(page.locator("#settings-close"), testInfo);
    await openMenu(page, testInfo);
    await press(page.locator("#new-channel-btn"), testInfo);
    const name = `code-${u}`;
    await page.locator("#new-channel-name").fill(name);
    await addMembers(page);
    await page.locator("#new-channel-form button[type=submit]").click();
    await expect(page.locator("#chat-title")).toContainText(name);
    await press(page.locator("#channel-opts-btn"), testInfo);
    await page.locator("#co-project").selectOption(pname);
    await expect(page.locator("#co-msg")).toBeEmpty();
    await press(page.locator("#co-close"), testInfo);

    await send(page, "@assistant E2E opencode add a hello function in hello.go");
    await expect(page.locator("#thread")).toBeVisible();
    const approval = page.locator("#thread .approval").last();
    await expect(approval).toContainText(/opencode/i);
    await press(approval.getByRole("button", { name: "Allow once" }), testInfo);
    await expect(page.locator("#task-card")).toContainText("hello.go", { timeout: 20000 });
    const reply = page.locator("#thread .msg.agent").last();
    await expect(reply).not.toHaveClass(/running/, { timeout: 15000 });
    await expect(reply).toContainText("OpenCode added hello.go.");
    await page.screenshot({ path: testInfo.outputPath("opencode-task.png") });

    const args = fs.readFileSync(path.join(bin, "args"), "utf8").split("\n");
    expect(args.slice(0, 4)).toEqual(["run", "--standalone", "--format", "json"]);
    expect(args).toEqual(expect.arrayContaining(["--model", "anthropic/claude-sonnet-5-5", "add a hello function in hello.go"]));
    expect(args.join(" ")).not.toMatch(/--auto|dangerously/);
    expect(fs.readFileSync(path.join(bin, "env"), "utf8")).toContain("OPENCODE_DISABLE_PROJECT_CONFIG=1");
    expect(fs.existsSync(path.join(repo, "hello.go"))).toBe(false);
  } finally {
    await page.evaluate(async () => {
      await fetch("/v1/rpc/SetCodingAgent", { method: "POST", headers: {
        Authorization: "Bearer " + localStorage.getItem("gotong.token"), "Content-Type": "application/json" },
        body: JSON.stringify(["opencode", { enabled: false }]) });
    });
  }
});

test("goal mode: the mode menu keeps the text box wide; the agent works in rounds until the check says done", async ({ page }, testInfo) => {
  const word = `goal-${testInfo.project.name}-${Date.now()}`;
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  const box = page.locator("#composer textarea");
  const boxWidth = (await box.boundingBox()).width;
  const mode = page.locator("#composer .mode-select");
  await expect(mode.locator("option")).toHaveText(["Normal message", "Deep research", "Goal: work until done"]);
  await mode.selectOption("goal");
  const note = page.locator("#composer .goal-note");
  await expect(note).toBeVisible();
  await expect(page.locator("#composer .mode-pick")).toHaveClass(/\bon\b/);
  await expect(page.locator('#composer .mode-icon[data-mode="goal"]')).toBeVisible();
  await expect(page.locator('#composer .mode-icon[data-mode=""]')).toBeHidden();
  await expect(box).toHaveAttribute("placeholder", /What is the goal/);
  // The note sits above the row, so the text box is as wide as before.
  expect(Math.abs((await box.boundingBox()).width - boxWidth)).toBeLessThan(2);
  // The note and its inputs fit the screen.
  const vw = page.viewportSize().width;
  for (const el of [note, note.locator(".goal-rounds"), note.locator(".goal-budget"), note.locator(".goal-off")]) {
    const b = await el.boundingBox();
    expect(b.x + b.width).toBeLessThanOrEqual(vw + 1);
  }
  await note.locator(".goal-rounds").fill("1");
  await box.fill(`@assistant E2E goal ${word}`);
  await page.screenshot({ path: testInfo.outputPath("goal-on.png") });
  await press(page.locator("#composer button[type=submit]"), testInfo);
  await expect(page.locator("#banner")).toContainText("Rounds: pick 2 to 20");
  await page.locator("#banner .banner-close").click();
  await expect(box).toHaveValue(`@assistant E2E goal ${word}`);
  await note.locator(".goal-rounds").fill("3");
  await press(page.locator("#composer button[type=submit]"), testInfo);

  // Round 1 shows its label while it works, then the check asks for round 2.
  await expect(page.locator(".msg .goal-tag").first()).toContainText("Goal · round 1 of 3");
  await page.screenshot({ path: testInfo.outputPath("goal-running.png") });
  const msgs = page.locator("#messages");
  await expect(msgs).toContainText(`${word} part 1 done.`, { timeout: 15_000 });
  await expect(msgs).toContainText("Goal: round 2 of 3");
  await expect(msgs).toContainText("Next: write part 2");
  await expect(msgs).toContainText(`${word} part 2 done.`, { timeout: 15_000 });
  await expect(msgs).toContainText("Goal done in 2 round(s)", { timeout: 15_000 });
  await expect(msgs).toContainText("Both parts are written.");
  await expect(page.locator(".msg .goal-tag")).toHaveCount(0);
  // The mode is back to normal.
  await expect(mode).toHaveValue("");
  await expect(page.locator('#composer .mode-icon[data-mode=""]')).toBeVisible();
  await expect(note).toBeHidden();
  await page.locator("#messages .msg").last().scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath("goal-done.png") });
});

test("settings groups: the phone shows the list first; a computer shows the list beside one group", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await press(page.locator("#settings-btn"), testInfo);
  const nav = page.locator(".set-nav");
  await expect(nav.locator(".set-nav-item")).toHaveText([/General/, /Models/, /Usage/, /Agents/, /Server/]);
  if (isPhone(testInfo)) {
    // The list, with what each group holds; no group yet.
    await expect(nav).toBeVisible();
    await expect(page.locator(".set-content")).toBeHidden();
    await expect(page.locator("#settings-back")).toBeHidden();
    await expect(nav.locator('[data-group="skills"] small')).toContainText("Claude Code");
    // Settings covers the whole phone screen.
    const win = await page.locator("#settings-modal .settings-box").boundingBox();
    expect(win.width).toBeGreaterThanOrEqual(page.viewportSize().width - 1);
    expect(win.height).toBeGreaterThanOrEqual(page.viewportSize().height - 1);
    await page.screenshot({ path: testInfo.outputPath("settings-groups-list.png") });
    await press(nav.locator('[data-group="skills"]'), testInfo);
    await expect(page.locator("#settings-title")).toHaveText("Agents");
    await expect(nav).toBeHidden();
    await expect(page.locator("#ws-section")).toBeVisible();
    await expect(page.locator("#theme-section")).toBeHidden();
    await page.screenshot({ path: testInfo.outputPath("settings-groups-skills.png") });
    await press(page.locator("#settings-back"), testInfo);
    await expect(nav).toBeVisible();
    await expect(page.locator("#settings-title")).toHaveText("Settings");
  } else {
    // The list and the first group side by side; a click changes the group.
    await expect(nav).toBeVisible();
    await expect(page.locator("#settings-back")).toBeHidden();
    await expect(page.locator("#theme-section")).toBeVisible();
    await expect(nav.locator('[data-group="general"]')).toHaveAttribute("aria-current", "page");
    await press(nav.locator('[data-group="server"]'), testInfo);
    await expect(page.locator("#version-section")).toBeVisible();
    await expect(page.locator("#theme-section")).toBeHidden();
    await expect(page.locator("#settings-title")).toHaveText("Settings");
    const n = await nav.boundingBox();
    const c = await page.locator(".set-content").boundingBox();
    expect(c.x).toBeGreaterThanOrEqual(n.x + n.width - 1); // beside, not below
    await page.screenshot({ path: testInfo.outputPath("settings-groups-desktop.png") });
    // Closing and opening again keeps the last group.
    await press(page.locator("#settings-close"), testInfo);
    await press(page.locator("#settings-btn"), testInfo);
    await expect(page.locator("#version-section")).toBeVisible();
  }
  await press(page.locator("#settings-close"), testInfo);
});

test("language: Bahasa Indonesia from Settings; messages stay as written; back to English", async ({ page }, testInfo) => {
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "general");
  await press(page.locator('.theme-pick label:has(input[name="app-lang"][value="id"])'), testInfo);
  // The page reloads in Indonesian.
  await expect(page.locator("html")).toHaveAttribute("lang", "id");
  await expect(page.locator("#chat-title")).toContainText("main");
  await expect(page.locator("#composer button[type=submit]")).toHaveText("Kirim");
  // The bottom of the side menu is still one row with these longer words.
  const foot = await page.locator(".side-foot button").evaluateAll((l) => l.map((b) => Math.round(b.getBoundingClientRect().top)));
  expect(new Set(foot).size).toBe(1);
  // A message's own words are never translated.
  await send(page, "Settings");
  await expect(page.locator(".msg.user .body").last()).toHaveText("Settings");
  // Text the code makes is translated too: the author label.
  await expect(page.locator(".msg.user .who").last()).toHaveText("kamu");
  await openMenu(page, testInfo);
  await press(page.locator("#settings-btn"), testInfo);
  await expect(page.locator('.set-nav-item[data-group="general"] b')).toHaveText("Umum");
  if (isPhone(testInfo)) await press(page.locator('.set-nav-item[data-group="general"]'), testInfo);
  await expect(page.locator("#settings-title")).toHaveText(isPhone(testInfo) ? "Umum" : "Pengaturan");
  // A sentence with inline code is translated whole, the code kept.
  const hint = page.locator("#prompts-section p.hint").first();
  await expect(hint).toContainText("Ketik");
  await expect(hint.locator("code").first()).toHaveText("/");
  await expect(page.locator('input[name="app-lang"][value="id"]')).toBeChecked();
  await page.screenshot({ path: testInfo.outputPath("lang-id-settings.png") });

  // Back to English.
  await press(page.locator('.theme-pick label:has(input[name="app-lang"][value="en"])'), testInfo);
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page.locator("#composer button[type=submit]")).toHaveText("Send");
});

test("i18n files: every key is in en.json and id.json, with the same tags and {names}", async () => {
  const fs = await import("node:fs");
  const read = (f) => fs.readFileSync(new URL(`../../frontend/${f}`, import.meta.url), "utf8");
  const flat = (o, p = "", out = {}) => {
    for (const [k, v] of Object.entries(o)) {
      if (v && typeof v === "object") flat(v, `${p}${k}.`, out); else out[p + k] = v;
    }
    return out;
  };
  const en = flat(JSON.parse(read("src/locales/en.json")));
  const id = flat(JSON.parse(read("src/locales/id.json")));
  expect(Object.keys(id).filter((k) => !(k in en)), "keys in id.json but not in en.json").toEqual([]);
  expect(Object.keys(en).filter((k) => !(k in id)), "keys missing in id.json").toEqual([]);
  const shape = (s) => [...s.matchAll(/<\/?[a-z]+[^>]*>|\{[a-zA-Z]\w*\}/g)].map((m) => m[0]).sort().join(" ");
  expect(Object.keys(en).filter((k) => shape(en[k]) !== shape(id[k])), "tags or {names} differ").toEqual([]);
  // Every key the page and the code use is in en.json.
  const html = read("index.html");
  const used = [...html.matchAll(/data-i18n(?:-html|-title|-placeholder|-aria-label)?="([^"]+)"/g)].map((m) => m[1]);
  const srcDir = new URL("../../frontend/src/", import.meta.url);
  for (const f of fs.readdirSync(srcDir).filter((f) => f.endsWith(".js"))) {
    const js = fs.readFileSync(new URL(f, srcDir), "utf8");
    used.push(...[...js.matchAll(/\bt\("([a-z0-9_]+\.[a-z0-9_.]+)"/g)].map((m) => m[1]));
  }
  expect([...new Set(used.filter((k) => !(k in en)))], "keys not in en.json").toEqual([]);
});

test.describe("usage bars", () => {
  test.use({ serviceWorkers: "block" }); // page.route must see every RPC
  test("this month against the monthly limit, OpenRouter credits and the key's limit", async ({ page }, testInfo) => {
  const reset = new Date();
  reset.setMonth(reset.getMonth() + 1, 1);
  reset.setHours(0, 0, 0, 0);
  let usage = { monthSpentUsd: 4.5, monthlyCapUsd: 20, resetsAt: reset.toISOString(), hasKey: true,
    creditsTotal: 25, creditsUsed: 21, keyLimit: 10, keyUsed: 10 };
  let calls = 0;
  await page.route("**/v1/rpc/OpenRouterUsage", (route) => {
    calls++;
    return route.fulfill({ contentType: "application/json", body: JSON.stringify({ result: usage }) });
  });
  await page.goto("/");
  await expect(page.locator("#chat-title")).toContainText("main");
  await openMenu(page, testInfo);
  await openSettings(page, testInfo, "models");
  const box = page.locator("#or-usage");
  const month = box.locator('[data-bar="month"]');
  await expect(month).toContainText("This month in Gotong");
  await expect(month).toContainText(/Resets (tomorrow|in \d+ days)/);
  await expect(month.locator(".ub-pct")).toHaveText("23% used");
  await expect(month.locator(".ub-detail")).toHaveText("$4.50 of $20.00");
  await expect(month.locator('[role="progressbar"]')).toHaveAttribute("aria-valuenow", "23");
  const credits = box.locator('[data-bar="credits"]');
  await expect(credits.locator(".ub-pct")).toHaveText("84% used");
  await expect(credits).toContainText("$4.00 left");
  await expect(credits.locator(".ub-bar")).toHaveClass(/high/);
  await expect(box.locator('[data-bar="key"] .ub-bar')).toHaveClass(/full/);
  // Everything fits the screen.
  const sec = await page.locator("#pv-section").boundingBox();
  for (const row of await box.locator(".ub-row").all()) {
    const r = await row.boundingBox();
    expect(r.x + r.width).toBeLessThanOrEqual(sec.x + sec.width + 1);
  }
  await page.locator("#pv-section").screenshot({ path: testInfo.outputPath("usage-bars.png") });

  // No monthly limit: no bar for the month, and a button to set one.
  usage = { ...usage, monthlyCapUsd: 0, creditsTotal: undefined, creditsUsed: undefined, keyLimit: undefined, keyUsed: undefined };
  const before = calls;
  await press(box.locator(".ub-refresh"), testInfo);
  await expect.poll(() => calls).toBeGreaterThan(before);
  await expect(month).toContainText("$4.50 spent, no monthly limit.");
  await expect(box.locator(".ub-row")).toHaveCount(1);
  await page.locator("#pv-section").screenshot({ path: testInfo.outputPath("usage-bars-nolimit.png") });
  await press(month.locator(".ub-set"), testInfo);
  await expect(page.locator("#tl-month")).toBeVisible();
});
});

test.describe("server not reachable", () => {
  test.use({ serviceWorkers: "block" }); // page.route must see every RPC
  test("in Bahasa Indonesia the whole message is Indonesian", async ({ page }, testInfo) => {
    await page.addInitScript(() => localStorage.setItem("gotong.lang", "id"));
    await page.route("**/v1/rpc/**", (route) => route.abort("internetdisconnected"));
    await page.goto("/");
    await expect(page.locator("#ce-title")).toHaveText("Server tidak bisa dijangkau");
    const text = page.locator("#conn-error-text");
    await expect(text).toContainText("Tidak bisa menjangkau server Gotong. Periksa koneksi kamu (dan Tailscale). Apakah gotong-server berjalan");
    await expect(text).not.toContainText("Cannot");
    await expect(text).not.toContainText("..");
    await page.screenshot({ path: testInfo.outputPath("lang-id-unreachable.png") });
  });
});
