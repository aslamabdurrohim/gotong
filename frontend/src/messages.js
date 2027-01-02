// Messages: dates, message elements, reactions, pins, editing.

import {locale, t} from "./i18n.js";
import {openURL, platform} from "gotong-runtime";
import {icon, toolName} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {agentColor, botIcon, channelLabel, plainText, YOU_RE, youIcon} from "./sidebar.js";
import {isArchived, openChannel, openThread} from "./channels.js";
import {esc, mdBlocks} from "./markdown.js";
import {filesHTML, wireFiles} from "./composer.js";
import {isSendKey} from "./keys.js";
import {openRetry} from "./retry.js";
import {loadSaved} from "./saved.js";
import {pickTime} from "./timepick.js";
import {listen} from "./speech.js";
import {addPause, addUsage, NOTICE_IN_CARD} from "./pause.js";
import {addMemberCard} from "./members.js";

// ---------- dates ----------

const hm = (d) => d.toLocaleTimeString(locale(), {hour: "2-digit", minute: "2-digit"});
const dayDiff = (d) => {
    const a = new Date(d), b = new Date();
    a.setHours(0, 0, 0, 0);
    b.setHours(0, 0, 0, 0);
    return Math.round((a - b) / 86400000);
};

// tr is t for functions whose tool step is named t.
const tr = t;

// shortWhen is a message time: "14:05", "Yesterday 14:05", "10 Dec, 14:05",
// or "10 Dec 2025" for an older year.
export function shortWhen(d) {
    const diff = dayDiff(d);
    if (diff === 0) return hm(d);
    if (diff === -1) return t("time.yesterday_at", {time: hm(d)});
    if (d.getFullYear() === new Date().getFullYear()) return `${d.toLocaleDateString(locale(), {day: "numeric", month: "short"})}, ${hm(d)}`;
    return d.toLocaleDateString(locale(), {day: "numeric", month: "short", year: "numeric"});
}

// friendlyWhen is a time near now, past or future: "Today 07:23",
// "Tomorrow 07:23", "Yesterday 07:23", "Fri 12 Dec, 07:23".
export function friendlyWhen(d) {
    const diff = dayDiff(d);
    const day = {0: "time.today_at", 1: "time.tomorrow_at", [-1]: "time.yesterday_at"}[diff];
    if (day) return t(day, {time: hm(d)});
    const opts = {weekday: "short", day: "numeric", month: "short"};
    if (d.getFullYear() !== new Date().getFullYear()) opts.year = "numeric";
    return `${d.toLocaleDateString(locale(), opts)}, ${hm(d)}`;
}

export function timeHTML(t) {
    if (!t || String(t).startsWith("0001")) return "";
    const at = new Date(t);
    return `<time class="msg-time" datetime="${esc(at.toISOString())}" title="${esc(at.toLocaleString(locale()))}">${esc(shortWhen(at))}</time>`;
}

// ---------- message elements ----------

// topLevel: show "Reply" / "N replies" links that open the thread panel.
export function messageEl(m, topLevel) {
    const el = document.createElement("div");
    const status = m.status && m.status !== "done" ? m.status : "";
    el.className = `msg ${m.authorType} ${status}`;
    if (m.authorType === "agent") {
        el.dataset.author = m.author;
        el.classList.add(`c-${agentColor(m.author)}`);
    }
    if (m.id) el.dataset.id = m.id;
    const who = {
        user: esc(t("message.you")), system: esc("Gotong"),
        routine: `${icon("routine")}${esc(m.author)}`, webhook: `${icon("webhook")}${esc(m.author)}`,
    }[m.authorType] ?? esc(`@${m.author}`);
    const bot = m.authorType === "agent" ? botIcon(m.author) : m.authorType === "user" ? youIcon() : "";
    if (m.authorType === "agent" && YOU_RE.test(m.text || "")) el.classList.add("asks-you");
    el.innerHTML = `<div class="meta">${bot}<b class="who">${who}</b>${timeHTML(m.createdAt)}</div>` +
        (m.tools || []).map((t) => (t.kind === "steer" ? steerStepHTML(t) : toolLogCard(t))).join("") +
        (m.status === "deleted" ? `<div class="body">${esc(t("message.deleted"))}</div>`
            : `<div class="body">${render(m.text || "")}</div>` + filesHTML(m.files));
    wireFiles(el);
    if (m.editedAt && m.status !== "deleted") {
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="edited" title="${esc(t("message.edited_at", {when: new Date(m.editedAt).toLocaleString(locale())}))}">${esc(t("message.edited"))}</span>`);
    }
    const live = m.id && m.status !== "deleted" && m.authorType !== "system" && !isArchived(m.channelId);
    if (m.pinnedAt && m.status !== "deleted") {
        el.classList.add("pinned");
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="pinned-mark" title="${esc(t("message.pinned_at", {when: new Date(m.pinnedAt).toLocaleString(locale())}))}">${icon("pin")}${esc(t("message.pinned"))}</span>`);
    }
    if (m.reactions?.length && m.status !== "deleted") addReactions(el, m, live);
    if (live) addMsgActions(el, m);
    if (m.authorType === "agent" && m.status !== "deleted") addUsage(el, m);
    if (m.pause && m.authorType === "system" && NOTICE_IN_CARD.includes(m.pause.by)) el.querySelector(".body")?.remove();
    if (m.authorType === "agent" || m.pause) addPause(el, m);
    if (m.notMember && m.authorType === "system") addMemberCard(el, m);
    if (topLevel && m.id && m.authorType !== "system") addThreadLinks(el, m);
    if (live) addEndReact(el, m);
    return el;
}

// addMsgActions: Pin on every message; Edit and Delete on yours. (The
// reaction smiley is at the end of the message: addEndReact.) With a mouse
// they are icons that show when you point at the message; on a touch screen
// one "…" button opens the same buttons as a menu with their names.
export function addMsgActions(el, m) {
    const meta = el.querySelector(".meta");
    const btn = (act, ic, label) => `<button type="button" class="icon-btn" data-act="${act}" title="${label}" aria-label="${label}">${icon(ic)}</button>`;
    meta.insertAdjacentHTML("beforeend", `<span class="msg-actions">` +
        btn("pin", "pin", t(m.pinnedAt ? "message.unpin" : "message.pin")) +
        btn("save", "bookmark", t(m.savedAt ? "message.unsave" : "message.save")) +
        btn("remind", "routine", t("message.remind")) +
        (m.text ? btn("translate", "translate", t("message.translate")) : "") +
        (m.authorType === "user" ? btn("edit", "edit", t("message.edit")) + btn("delete", "trash", t("message.delete")) : "") +
        (m.authorType === "agent" && state.speechOn ? btn("listen", "speaker", t("message.listen")) : "") +
        (m.authorType === "agent" ? btn("retry", "refresh", t("retry.try_again_with_another_model")) : "") +
        `</span><button type="button" class="icon-btn msg-more" aria-haspopup="true" aria-expanded="false" title="${esc(t("message.more"))}" aria-label="${esc(t("message.more"))}">${icon("more")}</button>`);
    const more = meta.querySelector(".msg-more");
    more.onclick = () => (more.getAttribute("aria-expanded") === "true" ? closeActions() : openActions(more));
    meta.querySelector('[data-act="pin"]').onclick = () => setPin(m, !m.pinnedAt);
    const sb = meta.querySelector('[data-act="save"]');
    sb.classList.toggle("on", !!m.savedAt);
    sb.onclick = () => setSaved(m, !m.savedAt);
    const rb = meta.querySelector('[data-act="remind"]');
    rb.dataset.timeAnchor = "1";
    rb.onclick = () => remindMe(m, rb);
    const tb = meta.querySelector('[data-act="translate"]');
    if (tb) {
        tb.dataset.langAnchor = "1";
        tb.onclick = () => openTranslate(el, m, tb);
    }
    if (m.authorType === "agent") meta.querySelector('[data-act="retry"]').onclick = () => openRetry(m);
    const lb = meta.querySelector('[data-act="listen"]');
    if (lb) lb.onclick = () => listen(m, lb);
    if (m.authorType === "user") {
        meta.querySelector('[data-act="edit"]').onclick = () => startEdit(el, m);
        meta.querySelector('[data-act="delete"]').onclick = () => confirmDelete(el, m);
    }
}

// The "…" menu of a message: its action buttons, opened next to the "…".
let openMore = null;
function closeActions() {
    if (!openMore) return;
    openMore.setAttribute("aria-expanded", "false");
    openMore.parentElement?.querySelector(".msg-actions")?.classList.remove("open");
    openMore = null;
}
function openActions(more) {
    closeActions();
    const menu = more.parentElement.querySelector(".msg-actions");
    more.setAttribute("aria-expanded", "true");
    menu.classList.add("open");
    const a = more.getBoundingClientRect(), h = menu.offsetHeight;
    menu.style.left = `${Math.max(8, a.right - menu.offsetWidth)}px`;
    menu.style.top = `${Math.max(8, a.bottom + 4 + h > innerHeight ? Math.min(a.top - h - 4, innerHeight - h - 8) : a.bottom + 4)}px`;
    openMore = more;
}
// A choice closes the menu after its button has worked: the time and language
// menus take their place from that button.
document.addEventListener("click", (e) => { if (openMore && !openMore.contains(e.target)) closeActions(); });
document.addEventListener("scroll", (e) => { // it would stay behind while its message moves
    if (!e.target.closest?.(".msg-actions")) closeActions(); // (not when the menu itself scrolls)
}, true);
document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !openMore) return;
    openMore.focus();
    closeActions();
});

// ---------- reactions and pins ----------

// The reaction smiley sits at the END of a message, so a long reply needs no
// scrolling up: after its reactions, else next to "Reply in thread", else
// (a reply inside a thread) on a small row of its own.
export function addEndReact(el, m) {
    if (el.querySelector(".react-end")) return;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "icon-btn react-end";
    b.dataset.act = "react";
    b.title = t("message.react");
    b.setAttribute("aria-label", t("message.react"));
    b.innerHTML = icon("smile");
    b.onclick = (e) => openReactPicker(e.currentTarget, m);
    addToMenu(el, "add-reaction", "smile", t("message.react"), (btn) => openReactPicker(btn, m));
    const reactions = el.querySelector(".reactions");
    const links = el.querySelector(".thread-links");
    if (reactions) reactions.append(b);
    else if (links) links.prepend(b);
    else {
        const row = document.createElement("div");
        row.className = "react-row";
        row.append(b);
        (el.querySelector(".files") || el.querySelector(".body")).after(row);
    }
}

// addToMenu puts an action first in the "…" menu of a message. Only phones
// show it there; with a mouse the same action is at the end of the message.
function addToMenu(el, act, ic, label, run) {
    const menu = el.querySelector(".msg-actions");
    if (!menu) return;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "icon-btn menu-only";
    b.dataset.act = act;
    b.setAttribute("aria-label", label);
    b.innerHTML = icon(ic);
    b.onclick = () => run(b);
    menu.prepend(b);
}

const REACTIONS = ["👍", "👎", "❤️", "😂", "🎉", "👀", "✅", "🙏"];

function addReactions(el, m, live) {
    const box = document.createElement("div");
    box.className = "reactions";
    box.innerHTML = m.reactions.map((r) =>
        `<button type="button" class="reaction" data-r="${esc(r)}" title="${esc(tr(live ? "message.reaction_remove" : "message.reaction"))}"${live ? "" : " disabled"}>${esc(r)}</button>`).join("");
    for (const b of box.querySelectorAll(".reaction")) b.onclick = () => react(m, b.dataset.r);
    const after = el.querySelector(".files") || el.querySelector(".body");
    after.after(box);
}

async function react(m, emoji) {
    closeReactPicker();
    try {
        replaceMessage(await go.react(m.id, emoji));
    } catch (err) {
        showBanner(errText(err));
    }
}

let reactPicker = null;
function closeReactPicker() {
    reactPicker?.remove();
    reactPicker = null;
}

function openReactPicker(anchor, m) {
    const again = reactPicker?.dataset.for === m.id;
    closeReactPicker();
    if (again) return;
    const p = document.createElement("div");
    p.className = "react-picker";
    p.dataset.for = m.id;
    p.setAttribute("role", "menu");
    p.innerHTML = REACTIONS.map((r) =>
        `<button type="button" role="menuitem" class="${(m.reactions || []).includes(r) ? "on" : ""}" data-r="${r}" aria-label="React ${r}">${r}</button>`).join("");
    for (const b of p.querySelectorAll("button")) b.onclick = () => react(m, b.dataset.r);
    document.body.appendChild(p);
    const a = anchor.getBoundingClientRect();
    const w = p.offsetWidth;
    p.style.left = `${Math.max(8, Math.min(a.right - w, innerWidth - w - 8))}px`;
    p.style.top = `${a.bottom + 4 + p.offsetHeight > innerHeight ? a.top - p.offsetHeight - 4 : a.bottom + 4}px`;
    reactPicker = p;
}

document.addEventListener("mousedown", (e) => {
    if (reactPicker && !e.composedPath().includes(reactPicker) && !e.target.closest?.('[data-act="react"], [data-act="add-reaction"]')) closeReactPicker();
});
document.addEventListener("keydown", (e) => { if (e.key === "Escape") closeReactPicker(); });

// Translate: pick English or Bahasa Indonesia; the translation shows under
// the message (only for you) until you hide it.
let langMenu = null;
function closeLangMenu() {
    langMenu?.remove();
    langMenu = null;
}
function openTranslate(el, m, anchor) {
    closeLangMenu();
    const p = document.createElement("div");
    p.className = "time-picker lang-picker";
    p.setAttribute("role", "menu");
    p.innerHTML = `<b>${esc(t("message.translate_to"))}</b><button type="button" role="menuitem" data-lang="en">English</button>` +
        `<button type="button" role="menuitem" data-lang="id">Bahasa Indonesia</button>`;
    p.onclick = (e) => {
        const b = e.target.closest("button[data-lang]");
        if (!b) return;
        closeLangMenu();
        showTranslation(el, m, b.dataset.lang, b.textContent);
    };
    document.body.appendChild(p);
    const a = anchor.getBoundingClientRect();
    p.style.left = `${Math.max(8, Math.min(a.right - p.offsetWidth, innerWidth - p.offsetWidth - 8))}px`;
    p.style.top = `${a.bottom + 4 + p.offsetHeight > innerHeight ? a.top - p.offsetHeight - 4 : a.bottom + 4}px`;
    langMenu = p;
}
document.addEventListener("mousedown", (e) => {
    if (langMenu && !e.composedPath().includes(langMenu) && !e.target.closest?.("[data-lang-anchor]")) closeLangMenu();
});

async function showTranslation(el, m, lang, name) {
    el.querySelector(".translation")?.remove();
    const box = document.createElement("div");
    box.className = "translation";
    box.innerHTML = `<div class="translation-head"><span>${esc(t("message.translating", {language: name}))}</span></div>`;
    (el.querySelector(".files") || el.querySelector(".body")).after(box);
    try {
        const text = await go.translateMessage(m.id, lang);
        box.innerHTML = `<div class="translation-head"><span>${icon("translate")}${esc(t("message.translated", {language: name}))}</span>` +
            `<button type="button" class="link-btn translation-hide">${esc(t("message.hide"))}</button></div><div class="body">${render(text)}</div>`;
        box.querySelector(".translation-hide").onclick = () => box.remove();
    } catch (err) {
        box.remove();
        showBanner(errText(err));
    }
}

async function remindMe(m, anchor) {
    const at = await pickTime(anchor, t("message.remind_me"));
    if (!at) return;
    try {
        await go.remindMe(m.id, at.toISOString());
        showBanner(t("message.reminder_set", {when: at.toLocaleString(locale(), {weekday: "short", hour: "2-digit", minute: "2-digit"})}), {info: true});
    } catch (err) {
        showBanner(errText(err));
    }
}

async function setSaved(m, save) {
    try {
        replaceMessage(await go.save(m.id, save));
        loadSaved();
    } catch (err) {
        showBanner(errText(err));
    }
}

async function setPin(m, pin) {
    try {
        replaceMessage(await go.pin(m.id, pin));
        loadPins();
    } catch (err) {
        showBanner(errText(err));
    }
}

// The Pinned button in the channel header: shows how many, lists them.
let pins = [];
export async function loadPins() {
    const id = state.current;
    const c = state.channels.find((x) => x.id === id);
    if (!c) return $("pins-btn").classList.add("hidden");
    try {
        const list = (await go.pinned(id)) || [];
        if (state.current !== id) return;
        pins = list;
    } catch {
        pins = []; // an older server
    }
    $("pins-count").textContent = pins.length || "";
    $("pins-btn").classList.toggle("hidden", !pins.length);
    if (!$("pins-modal").classList.contains("hidden")) renderPins();
}

function renderPins() {
    const c = state.channels.find((x) => x.id === state.current);
    $("pins-title").textContent = c ? t("pins.pinned_in", {channel: channelLabel(c)}) : t("pins.pinned_here");
    $("pins-list").innerHTML = pins.length ? pins.map((m) => {
        const who = m.authorType === "agent" ? `@${m.author}` : m.authorType === "user" ? t("message.you") : m.author;
        return `<li data-id="${esc(m.id)}"><div class="pin-meta"><b>${esc(who)}</b>${timeHTML(m.createdAt)}</div>` +
            `<div class="pin-text">${esc(plainText(m.text).slice(0, 300))}</div>` +
            `<div class="row"><button type="button" class="small" data-act="show">${esc(t("pins.show"))}</button>` +
            (isArchived(m.channelId) ? "" : `<button type="button" class="small secondary-btn" data-act="unpin">${esc(t("message.unpin"))}</button>`) + `</div></li>`;
    }).join("") : `<li class="empty">${esc(t("pins.empty"))}</li>`;
}

$("pins-btn").onclick = () => {
    renderPins();
    $("pins-modal").classList.remove("hidden");
};
$("pins-close").onclick = () => $("pins-modal").classList.add("hidden");
$("pins-list").onclick = async (e) => {
    const b = e.target.closest("button[data-act]");
    if (!b) return;
    const m = pins.find((x) => x.id === b.closest("li").dataset.id);
    if (!m) return;
    if (b.dataset.act === "unpin") return setPin(m, false);
    $("pins-modal").classList.add("hidden");
    if (m.threadRootId) return openThread(m.threadRootId);
    const el = $("messages").querySelector(`.msg[data-id="${CSS.escape(m.id)}"]`);
    if (el) {
        el.scrollIntoView({block: "center"});
        el.classList.add("flash");
        setTimeout(() => el.classList.remove("flash"), 1600);
    } else {
        openThread(m.id); // older than the loaded messages: show it on its own
    }
};

function startEdit(el, m) {
    if (el.querySelector(".edit-box")) return;
    el.querySelector(".confirm-delete")?.remove();
    const body = el.querySelector(".body");
    const box = document.createElement("div");
    box.className = "edit-box";
    box.innerHTML = `<textarea rows="2" aria-label="${esc(t("message.edit"))}"></textarea>` +
        `<div class="row"><span class="hint">${esc(t("message.edit_hint"))}</span>` +
        `<button type="button" class="small secondary-btn" data-cancel>${esc(t("common.cancel"))}</button><button type="button" class="small" data-save>${esc(t("common.save"))}</button></div>`;
    const input = box.querySelector("textarea");
    input.value = m.text || "";
    body.classList.add("hidden");
    body.after(box);
    const grow = () => { input.style.height = "auto"; input.style.height = Math.min(input.scrollHeight, 300) + "px"; };
    input.addEventListener("input", grow);
    grow();
    input.focus();
    input.setSelectionRange(input.value.length, input.value.length);
    const cancel = () => { box.remove(); body.classList.remove("hidden"); };
    const save = async () => {
        const text = input.value.trim();
        if (text === (m.text || "").trim()) return cancel();
        box.querySelectorAll("button").forEach((b) => (b.disabled = true));
        try {
            replaceMessage(await go.editMessage(m.id, text));
        } catch (err) {
            box.querySelectorAll("button").forEach((b) => (b.disabled = false));
            showBanner(errText(err));
        }
    };
    box.querySelector("[data-cancel]").onclick = cancel;
    box.querySelector("[data-save]").onclick = save;
    input.addEventListener("keydown", (e) => {
        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); cancel(); }
        else if (isSendKey(e)) { e.preventDefault(); save(); }
    });
}

function confirmDelete(el, m) {
    if (el.querySelector(".confirm-delete")) return;
    const box = document.createElement("div");
    box.className = "confirm-delete";
    box.innerHTML = `<span>${esc(t(m.files?.length ? "message.confirm_delete_files" : "message.confirm_delete"))}</span>` +
        `<button type="button" class="small secondary-btn" data-cancel>${esc(t("common.cancel"))}</button><button type="button" class="small danger" data-delete>${esc(t("common.delete"))}</button>`;
    (el.querySelector(".msg-files") || el.querySelector(".body")).after(box);
    box.querySelector("[data-cancel]").onclick = () => box.remove();
    box.querySelector("[data-delete]").onclick = async () => {
        box.querySelectorAll("button").forEach((b) => (b.disabled = true));
        try {
            await go.deleteMessage(m.id);
            replaceMessage({...m, text: "", files: [], status: "deleted"});
        } catch (err) {
            box.querySelectorAll("button").forEach((b) => (b.disabled = false));
            showBanner(errText(err));
        }
    };
}

// replaceMessage redraws an edited or deleted message wherever it is shown.
// A deleted message disappears, unless it started a thread with replies.
function replaceMessage(m) {
    for (const box of [$("messages"), $("thread-messages")]) {
        const old = box.querySelector(`.msg[data-id="${CSS.escape(m.id)}"]`);
        if (!old) continue;
        const replies = Number(old.dataset.replies || 0);
        const isRoot = box.id === "thread-messages" && old === box.querySelector(".msg");
        if (m.status === "deleted" && !replies && !isRoot) {
            old.remove();
            continue;
        }
        const topLevel = box.id === "messages" && !m.threadRootId;
        old.replaceWith(messageEl({...m, replyCount: replies}, topLevel));
    }
}

on("chat:message-update", (ev) => {
    replaceMessage(ev.data);
    if (ev.data.channelId === state.current) loadPins();
});

// A tool call saved with an agent's reply (shown after a reload; inputs and
// results are shortened by the server).
// steerStepHTML is your message that a working agent read at this point of
// its work (a "steer" step): shown in its reply, in the order of the work.
export function steerStepHTML(t) {
    return `<div class="steer-step" data-mid="${esc(t.messageId || "")}">${youIcon()}<div><b class="who">${esc(tr("message.you"))}</b>` +
        `<small>${esc(tr("message.steer_note"))}</small><div class="steer-text">${render(t.result || "")}</div></div></div>`;
}

// foldSteered hides your messages that appear inside an agent's reply (as
// steer steps), so each shows once, where the agent read it.
export function foldSteered(list) {
    for (const s of list.querySelectorAll(".steer-step[data-mid]")) {
        const id = s.dataset.mid;
        if (id) list.querySelector(`.msg[data-id="${CSS.escape(id)}"]`)?.classList.add("folded");
    }
}

function toolLogCard(t) {
    return `<details class="tool ${t.failed ? "err" : "ok"}"><summary title="${esc(t.tool)}">${icon(t.failed ? "warning" : "check")}` +
        `<span>${esc(toolName(t.tool))}</span><span class="tool-state">${esc(tr(t.failed ? "tool.failed" : "tool.done"))}</span></summary>` +
        `<pre>${esc(tr("tool.input"))} ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}</details>` +
        // A made picture is sent with the reply; don't show it twice.
        (/(^|__)make_picture$/.test(t.tool) ? "" : toolPicsHTML(t.files));
}

// toolPicsHTML shows the pictures a tool returned (a browser screenshot)
// under its card, so you see what the agent saw. Tap one to open it.
export function toolPicsHTML(files) {
    return files?.length ? `<div class="tool-pics">${filesHTML(files)}</div>` : "";
}

export function addThreadLinks(el, m) {
    if (el.querySelector(".thread-links")) return;
    const n = m.replyCount || 0;
    el.dataset.replies = n;
    el.insertAdjacentHTML("beforeend", `<div class="thread-links">
        <button type="button" class="replies ${n ? "" : "hidden"}">${esc(n === 1 ? t("message.one_reply") : t("message.replies", {n}))}</button>
        <button type="button" class="reply">${esc(t("composer.reply_in_thread"))}</button></div>`);
    for (const a of el.querySelectorAll(".thread-links button:not(.react-end)")) a.onclick = () => openThread(m.id);
    addToMenu(el, "reply", "reply", t("composer.reply_in_thread"), () => openThread(m.id));
}

export function scrollDown(list) {
    list.scrollTop = list.scrollHeight;
}

// Safe markdown for messages. Every piece of text is HTML-escaped before it
// is formatted. Blocks: code fences, headings, lists, tables, quotes, rules,
// paragraphs. Inline: `code`, links (http, https, mailto only), bare links,
// **bold**, *italic*, ~~struck~~, @mentions.
export function render(text) {
    return String(text ?? "").split("```").map((p, i) => {
        if (i % 2 === 1) {
            return `<div class="code-block"><button type="button" class="code-copy" aria-label="${esc(t("message.copy_code"))}" title="${esc(t("common.copy"))}">` +
                `${icon("copy")}<span>${esc(t("common.copy"))}</span></button>` +
                `<pre><code>${esc(p.replace(/^[a-zA-Z0-9_+-]*\n/, ""))}</code></pre></div>`;
        }
        return mdBlocks(p);
    }).join("");
}

// copyText puts text on the clipboard. navigator.clipboard needs a secure
// page (https, localhost); the old way covers the rest (a server reached by
// a plain http address).
export async function copyText(text) {
    try {
        await navigator.clipboard.writeText(text);
        return;
    } catch {
        // fall through
    }
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    ta.setSelectionRange(0, text.length);
    const ok = document.execCommand("copy");
    ta.remove();
    if (!ok) throw new Error("copy failed");
}

// The Copy button on code blocks in messages (one handler for all of them).
document.addEventListener("click", async (e) => {
    const b = e.target.closest(".code-copy");
    if (!b) return;
    e.preventDefault();
    const code = b.closest(".code-block")?.querySelector("pre code");
    if (!code) return;
    const label = b.querySelector("span");
    try {
        await copyText(code.textContent);
        b.classList.add("done");
        b.innerHTML = `${icon("check")}<span>${esc(t("common.copied"))}</span>`;
    } catch {
        label.textContent = t("common.cant_copy");
    }
    clearTimeout(b._t);
    b._t = setTimeout(() => {
        b.classList.remove("done");
        b.innerHTML = `${icon("copy")}<span>${esc(t("common.copy"))}</span>`;
    }, 1600);
});

// The desktop app opens links in your browser, not inside the app.
document.addEventListener("click", (e) => {
    const a = e.target.closest?.(".body a[target=_blank], .wh-info a[target=_blank]");
    if (!a || platform !== "desktop") return;
    e.preventDefault();
    openURL(a.href);
});

// In a DM, an @mention of an agent is a link to that agent's DM (it does
// not call the agent there). In channels it stays a plain mention.
document.addEventListener("click", (e) => {
    const m = e.target.closest?.(".mention");
    if (!m || !document.body.classList.contains("in-dm")) return;
    const h = m.textContent.replace(/^@/, "").toLowerCase();
    if (!state.channels.some((c) => c.id === `dm-${h}`)) return;
    e.preventDefault();
    openChannel(`dm-${h}`);
});
