// The file library, agent files and usage.

import {locale, t} from "./i18n.js";
import {platform} from "gotong-runtime";
import {icon} from "./icons.js";
import {$, go, state} from "./core.js";
import {errText} from "./notices.js";
import {channelLabel} from "./sidebar.js";
import {openChannel, openThread} from "./channels.js";
import {shortWhen} from "./messages.js";
import {esc} from "./markdown.js";
import {
    IMAGE_TYPES, openViewer, saveDownload, saveFile, showInViewer, sizeText,
} from "./composer.js";
import {openActivity} from "./agenteditor.js";
import {b64ToBytes, closeNav} from "./webapp.js";

// ---------- usage ----------

$("usage-btn").onclick = openUsage;

// ---------- file library ----------

// showMessage opens a message where it was sent and flashes it. A reply
// opens its thread; a message older than the loaded ones opens as a thread.
async function showMessage(channelId, threadRootId, messageId) {
    await openChannel(channelId);
    const flash = (el) => {
        el.scrollIntoView({block: "center"});
        el.classList.add("flash");
        setTimeout(() => el.classList.remove("flash"), 1600);
    };
    if (threadRootId) {
        await openThread(threadRootId);
        const el = $("thread-messages").querySelector(`.msg[data-id="${CSS.escape(messageId)}"]`);
        if (el) flash(el);
        return;
    }
    const el = $("messages").querySelector(`.msg[data-id="${CSS.escape(messageId)}"]`);
    if (el) flash(el);
    else openThread(messageId);
}

let libFiles = [], libNext = 0, libSeq = 0;
async function loadLibrary(more = false) {
    const seq = ++libSeq;
    $("library-msg").textContent = "";
    if (!more) {
        libFiles = [];
        libNext = 0;
        $("library-list").innerHTML = `<li class="empty">${esc(t("common.loading"))}</li>`;
    }
    try {
        const page = await go.listFiles($("library-search").value.trim(), $("library-channel").value, more ? libNext : 0);
        if (seq !== libSeq) return; // a newer search started
        libFiles = libFiles.concat(page.files || []);
        libNext = page.next || 0;
    } catch (err) {
        if (seq !== libSeq) return;
        $("library-msg").textContent = errText(err);
    }
    drawLibrary();
}

function drawLibrary() {
    const q = $("library-search").value.trim();
    $("library-more").classList.toggle("hidden", !libNext);
    if (!libFiles.length) {
        $("library-list").innerHTML = `<li class="empty">${q ? "No file names match." : "No files yet. Files you or your agents send show up here."}</li>`;
        return;
    }
    $("library-list").innerHTML = libFiles.map((f, i) => {
        const c = state.channels.find((x) => x.id === f.channelId);
        const where = c ? channelLabel(c) : t("library.deleted_channel");
        const who = f.authorType === "agent" ? `@${f.author}` : f.author === "you" ? t("message.you") : f.author;
        const img = IMAGE_TYPES.has(f.type);
        return `<li data-i="${i}"><span class="lib-icon">${icon(img ? "image" : "file")}</span>` +
            `<span class="lib-main"><button type="button" class="lib-name" title="${esc(t(img ? "library.open_file" : "library.save_file", {file: f.name}))}">${esc(f.name)}</button>` +
            `<span class="lib-meta">${sizeText(f.size)} · ${esc(where)}${f.threadRootId ? esc(t("library.in_thread")) : ""} · ${esc(who)} · ${esc(shortWhen(new Date(f.createdAt)))}</span></span>` +
            `<button type="button" class="icon-btn lib-save" title="${esc(t("library.save_file", {file: f.name}))}" aria-label="${esc(t("common.save"))}">${icon("download")}</button>` +
            (c ? `<button type="button" class="lib-show">${esc(t("pins.show"))}</button>` : "") + `</li>`;
    }).join("");
}

$("library-list").onclick = (e) => {
    const li = e.target.closest("li[data-i]");
    if (!li) return;
    const f = libFiles[Number(li.dataset.i)];
    if (e.target.closest(".lib-save")) return saveFile(f.id);
    if (e.target.closest(".lib-name")) return IMAGE_TYPES.has(f.type) ? openViewer(f.id) : saveFile(f.id);
    if (e.target.closest(".lib-show")) {
        closeLibrary();
        closeNav();
        showMessage(f.channelId, f.threadRootId || "", f.messageId);
    }
};

function openLibrary() {
    const opt = (c) => `<option value="${esc(c.id)}">${esc(channelLabel(c))}${c.archived ? esc(t("library.archived")) : ""}</option>`;
    const keep = $("library-channel").value;
    $("library-channel").innerHTML = `<option value="">${esc(t("library.all_channels"))}</option>` +
        state.channels.filter((c) => c.kind === "channel").map(opt).join("") +
        state.channels.filter((c) => c.kind === "dm").map(opt).join("");
    if (keep && state.channels.some((c) => c.id === keep)) $("library-channel").value = keep;
    $("library-modal").classList.remove("hidden");
    setLibraryTab(libTab);
}

// The Files window has two tabs: files sent in chat, and files your agents
// wrote in their folders. The last tab you picked opens next time.
let libTab = "chat";
function setLibraryTab(tab) {
    libTab = tab;
    for (const [t, btn, pane] of [["chat", "lib-tab-chat", "lib-chat"], ["agent", "lib-tab-agent", "lib-agent"]]) {
        $(btn).classList.toggle("on", t === tab);
        $(btn).setAttribute("aria-selected", String(t === tab));
        $(pane).classList.toggle("hidden", t !== tab);
    }
    if (tab === "agent") loadAgentFiles();
    else loadLibrary();
}
$("lib-tab-chat").onclick = () => setLibraryTab("chat");
$("lib-tab-agent").onclick = () => setLibraryTab("agent");

// ---------- agent files ----------

// AGENT_FILE_MAX is the biggest agent file the app opens or saves
// (agentfiles.MaxRead on the server).
const AGENT_FILE_MAX = 10 << 20;
const IMAGE_NAME = /\.(png|jpe?g|gif|webp)$/i;
const FOLDER_KIND = {workspace: "library.kind_mcp", project: "library.kind_project", task: "library.kind_task"};
let afGroups = [], afSeq = 0, afTimer = 0;

async function loadAgentFiles() {
    const seq = ++afSeq;
    $("agent-files-msg").textContent = "";
    if (!afGroups.length) $("agent-files").innerHTML = `<p class="empty">${esc(t("common.loading"))}</p>`;
    try {
        const groups = await go.listAgentFiles($("agent-files-search").value.trim());
        if (seq !== afSeq) return; // a newer search started
        afGroups = groups || [];
    } catch (err) {
        if (seq !== afSeq) return;
        afGroups = [];
        $("agent-files-msg").textContent = errText(err);
    }
    drawAgentFiles();
}

function drawAgentFiles() {
    const box = $("agent-files");
    const q = $("agent-files-search").value.trim();
    if (!afGroups.length) {
        box.innerHTML = `<p class="empty">${esc(t(q ? "library.no_match" : "library.no_folders"))}</p>`;
        return;
    }
    box.innerHTML = afGroups.map((g, gi) => {
        const rows = (g.files || []).map((f, fi) => {
            const big = f.size > AGENT_FILE_MAX;
            const dir = f.path.includes("/") ? f.path.slice(0, f.path.lastIndexOf("/") + 1) : "";
            const name = big
                ? `<span class="lib-name" title="${esc(f.path)}">${esc(f.name)}</span>`
                : `<button type="button" class="lib-name" title="${esc(t("library.open_file", {file: f.path}))}">${esc(f.name)}</button>`;
            return `<li data-g="${gi}" data-f="${fi}"><span class="lib-icon">${icon(IMAGE_NAME.test(f.name) ? "image" : "file")}</span>` +
                `<span class="lib-main">${name}<span class="lib-meta">${dir ? `${esc(dir)} · ` : ""}${sizeText(f.size)}` +
                `${big ? esc(t("library.too_big")) : ""} · ${esc(shortWhen(new Date(f.modified)))}</span></span>` +
                (big ? "" : `<button type="button" class="icon-btn lib-save" title="${esc(t("library.save_file", {file: f.name}))}" aria-label="${esc(t("common.save"))}">${icon("download")}</button>`) +
                `</li>`;
        }).join("");
        const notes = [];
        if (g.error) notes.push(g.error);
        else if (!g.files?.length) notes.push(t("agent.no_files"));
        if (g.more) notes.push(t(g.more === 1 ? "library.more_one" : "library.more", {n: g.more}));
        if (g.partial) notes.push(t("library.partial"));
        return `<section class="af-group"><div class="af-head"><span class="af-kind">${esc(t(FOLDER_KIND[g.kind] || "library.kind_folder"))}</span>` +
            `<b>${esc(g.label || g.path)}</b></div><div class="af-path" title="${esc(g.path)}">${esc(g.path)}</div>` +
            (rows ? `<ul class="library-list">${rows}</ul>` : "") +
            notes.map((n) => `<p class="hint">${esc(n)}</p>`).join("") + `</section>`;
    }).join("");
}

$("agent-files").onclick = (e) => {
    const li = e.target.closest("li[data-g]");
    if (!li) return;
    const g = afGroups[Number(li.dataset.g)];
    const f = g?.files?.[Number(li.dataset.f)];
    if (!f) return;
    if (e.target.closest(".lib-save")) return saveAgentFile(g.path, f.path);
    if (e.target.closest("button.lib-name")) return openAgentFile(g.path, f.path);
};

async function saveAgentFile(folder, path, f) {
    $("agent-files-msg").textContent = "";
    try {
        f = f || await go.getAgentFile(folder, path);
        await saveDownload(f.name, async (put) => put(f.data));
    } catch (err) {
        $("agent-files-msg").textContent = errText(err);
    }
}

// openAgentFile shows a picture or text file in the viewer. A PDF opens in
// a new browser tab (the web app; the page's rules don't allow it inside
// the app). Anything else, or when the tab can't open, is saved.
async function openAgentFile(folder, path) {
    $("agent-files-msg").textContent = "";
    try {
        const f = await go.getAgentFile(folder, path);
        const save = () => saveAgentFile(folder, path, f);
        if (IMAGE_TYPES.has(f.type) || f.type === "text/plain") return showInViewer(f, save);
        if (f.type === "application/pdf" && platform !== "desktop") {
            const url = URL.createObjectURL(new Blob([b64ToBytes(f.data)], {type: "application/pdf"}));
            const w = window.open(url, "_blank");
            setTimeout(() => URL.revokeObjectURL(url), 60000);
            if (w) {
                w.opener = null;
                return;
            }
        }
        return save();
    } catch (err) {
        $("agent-files-msg").textContent = errText(err);
    }
}

$("agent-files-search").oninput = () => {
    clearTimeout(afTimer);
    afTimer = setTimeout(() => loadAgentFiles(), 250);
};
const closeLibrary = () => $("library-modal").classList.add("hidden");
let libTimer = 0;
$("library-search").oninput = () => {
    clearTimeout(libTimer);
    libTimer = setTimeout(() => loadLibrary(), 250);
};
$("library-channel").onchange = () => loadLibrary();
$("library-more").onclick = () => loadLibrary(true);
$("library-btn").onclick = openLibrary;
$("library-close").onclick = closeLibrary;
$("library-modal").addEventListener("keydown", (e) => {
    // Escape closes a picture opened from here first.
    if (e.key === "Escape" && $("viewer").classList.contains("hidden")) closeLibrary();
});
$("cost").onclick = openUsage;
$("usage-close").onclick = () => $("usage-modal").classList.add("hidden");

async function openUsage() {
    $("usage-modal").classList.remove("hidden");
    const body = $("usage-body");
    body.textContent = t("common.loading");
    try {
        const u = await go.usage();
        const money = (v) => `$${(v || 0).toFixed(4)}`;
        const card = (label, x) => `<div><small>${esc(label)}</small><b>${money(x.costUsd)}</b><small>${esc(t("usage.runs_tokens", {runs: x.runs, tokens: x.tokens}))}</small></div>`;
        const live = new Set(state.agents.map((a) => a.handle));
        const table = (title, rows, key, agentKey) => rows.length
            ? `<table><tr><th>${esc(title)}</th><th class="num">${esc(t("usage.runs"))}</th><th class="num">${esc(t("usage.tokens"))}</th><th class="num">${esc(t("usage.cost"))}</th></tr>` +
              rows.map((r) => `<tr><td>${agentKey && live.has(r.agent)
                  ? `<a class="usage-agent" data-agent="${esc(r.agent)}" title="${esc(t("activity.title", {agent: r.agent}))}">${esc(key(r))}</a>` : esc(key(r))}</td>` +
                  `<td class="num">${r.runs}</td><td class="num">${r.tokens}</td><td class="num">${money(r.costUsd)}</td></tr>`).join("") +
              `</table>`
            : "";
        const ws = await go.webStatus().catch(() => null);
        const searches = ws && ws.hasKey
            ? `<p class="hint">${t("usage.web_searches", {n: `<b>${ws.searches}</b>`, free: ws.freeLimit.toLocaleString(locale())})}</p>` : "";
        body.innerHTML = `<div class="usage-cards">${card(t("activity.today"), u.today)}${card(t("activity.week"), u.week)}${card(t("usage.month"), u.month)}</div>` +
            searches +
            table(t("usage.by_agent"), u.byAgent || [], (r) => `@${r.agent}`, true) +
            table(t("usage.by_model"), u.byModel || [], (r) => r.model) +
            `<small class="hint">${esc(t("usage.source"))}</small>`;
    } catch (err) {
        body.textContent = errText(err);
    }
}

$("usage-body").onclick = (e) => {
    const a = e.target.closest(".usage-agent");
    if (a) openActivity(a.dataset.agent);
};
