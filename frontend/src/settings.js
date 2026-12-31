// Settings: version, devices, keys, web search, backups, archived channels.

import {loadUsageBars} from "./usagebars.js";
import {locale, t} from "./i18n.js";
import {$, conn, go, state} from "./core.js";
import {errText} from "./notices.js";
import {oldServer} from "./startup.js";
import {channelLabel} from "./sidebar.js";
import {fillChannelOpts, openChannel, setArchived} from "./channels.js";
import {copyText, friendlyWhen} from "./messages.js";
import {onlyHere, pairLink} from "./pairlink.js";
import {qrSVG} from "./pairqr.js";
import {esc} from "./markdown.js";
import {saveDownload, savedText, sizeText} from "./composer.js";
import {showThemeChoice} from "./appearance.js";
import {loadLocalModels} from "./localmodels.js";
import {loadClaudeCode, loadProjects} from "./projects.js";
import {loadCodingAgents} from "./codingagents.js";
import {b64ToBytes, loadPush, logOut} from "./webapp.js";
import {loadAboutMe} from "./aboutme.js";
import {loadVoiceSettings} from "./voice.js";
import {loadPromptSettings} from "./prompts.js";
import {loadReviewSettings} from "./review.js";
import {loadPictureSettings} from "./pictures.js";
import {loadSpeechSettings} from "./speech.js";
import {showSetupSection} from "./setupcheck.js";

// ---------- settings ----------

$("settings-btn").onclick = () => openSettings();
$("settings-close").onclick = () => $("settings-modal").classList.add("hidden");

// ---------- settings: groups ----------
// The sections are grouped (General, Models & spending, …). A computer shows
// the group list beside one group; a phone shows the list first, then one
// group with a Back button, like the phone's own Settings.

const phone = matchMedia("(max-width: 760px)");
let lastGroup = "general";

// showGroup opens one group ("" = only the list, on a phone).
export function showGroup(name) {
    const box = $("settings-modal").querySelector(".settings-box");
    if (!name && !phone.matches) name = lastGroup; // a computer always shows a group
    let title = t("settings.settings");
    for (const g of document.querySelectorAll(".set-group")) g.hidden = g.dataset.group !== name;
    for (const b of document.querySelectorAll(".set-nav-item")) {
        const on = b.dataset.group === name;
        b.classList.toggle("active", on);
        if (on) {
            b.setAttribute("aria-current", "page");
            title = b.querySelector("b").textContent;
        } else {
            b.removeAttribute("aria-current");
        }
    }
    box.classList.toggle("in-group", !!name);
    $("settings-title").textContent = phone.matches && name ? title : t("settings.settings");
    if (name) lastGroup = name;
    $("settings-modal").querySelector(".settings-body").scrollTop = 0;
    const content = $("settings-modal").querySelector(".set-content");
    if (content) content.scrollTop = 0;
}

for (const b of document.querySelectorAll(".set-nav-item")) b.onclick = () => showGroup(b.dataset.group);
$("settings-back").onclick = () => showGroup("");
phone.addEventListener("change", () => {
    if ($("settings-modal").classList.contains("hidden")) return;
    showGroup($("settings-modal").querySelector(".settings-box").classList.contains("in-group") ? lastGroup : "");
});

// showSection opens the group that holds a section and scrolls to it.
export function showSection(id, smooth = false) {
    const el = $(id);
    const group = el && el.closest(".set-group");
    if (!group) return;
    showGroup(group.dataset.group);
    el.scrollIntoView({block: "start", behavior: smooth ? "smooth" : "auto"});
}

// ---------- settings: version ----------

const UPDATE_CMD = "curl -fsSL https://github.com/aslamabdurrohim/gotong/releases/latest/download/install.sh | bash";

function versionHTML(v) {
    const latest = v.latest ? (v.url ? `<a href="${esc(v.url)}" target="_blank" rel="noopener">${esc(v.latest)}</a>` : esc(v.latest)) : "";
    let html = `<div>${t("version.server", {version: `<code>${esc(v.current)}</code>`})}${v.release ? "" : ` <span class="hint">${esc(t("version.from_main"))}</span>`}</div>`;
    if (v.off) return html + `<div class="hint">${esc(t("version.checks_off"))}</div>`;
    if (v.error) return html + `<div class="hint">${esc(v.error)}</div>`;
    if (v.newer) {
        return html + `<div class="update-new">${t("version.newer", {version: latest})}</div>` +
            `<pre class="update-cmd">${esc(UPDATE_CMD)}</pre><div class="hint">${t("version.backup_note")}</div>`;
    }
    return html + (latest ? `<div class="hint">${t(v.release ? "version.latest_have" : "version.latest", {version: latest})}</div>` : "");
}

async function loadVersion() {
    const box = $("version-info");
    try {
        box.innerHTML = versionHTML(await go.updateInfo());
    } catch (err) {
        box.innerHTML = `<span class="hint">${esc(errText(err))}</span>`; // an older server has no UpdateInfo
    }
}

// ---------- archived channels (Settings) ----------

export function renderArchived() {
    const list = state.channels.filter((c) => c.kind === "channel" && c.archived);
    $("archived-section").classList.toggle("hidden", !list.length);
    $("archived-list").innerHTML = list.map((c) => `<li data-id="${esc(c.id)}"><span>${esc(channelLabel(c))}</span>` +
        `<button type="button" class="small" data-act="open">${esc(t("activity.open"))}</button>` +
        `<button type="button" class="small" data-act="unarchive">${esc(t("archived_bar.unarchive"))}</button>` +
        `<button type="button" class="small danger" data-act="delete">${esc(t("common.delete"))}</button></li>`).join("");
    $("archived-msg").textContent = "";
}

$("archived-list").onclick = async (e) => {
    const b = e.target.closest("button[data-act]");
    if (!b) return;
    const c = state.channels.find((x) => x.id === b.closest("li").dataset.id);
    if (!c) return;
    if (b.dataset.act === "open") {
        $("settings-modal").classList.add("hidden");
        openChannel(c.id);
    } else if (b.dataset.act === "unarchive") {
        b.disabled = true;
        if (await setArchived(c, false, $("archived-msg"))) renderArchived();
        else b.disabled = false;
    } else if (b.dataset.act === "delete") {
        // The channel options ask before deleting for good.
        $("settings-modal").classList.add("hidden");
        openChannel(c.id);
        fillChannelOpts(c);
        $("channel-opts-modal").classList.remove("hidden");
        $("co-delete").click();
    }
};

// ---------- backups (they stay on the server computer) ----------

function showBackups(b) {
    const keep = b.keep ? t("backup.daily", {n: b.keep}) : t("backup.daily_off");
    $("bk-about").innerHTML = `${esc(keep)} ${t("backup.where", {folder: `<code>${esc(b.folder)}</code>`})}`;
    // Older servers don't send sizes.
    $("bk-sizes").textContent = b.db_size ? t("backup.sizes", {db: sizeText(b.db_size), all: sizeText(b.backups_size || 0)}) : "";
    const list = b.list || [];
    $("bk-list").innerHTML = list.length
        ? list.slice(0, 5).map((x) => `<li><b title="${esc(new Date(x.at).toLocaleString(locale()))}">${esc(friendlyWhen(new Date(x.at)))}</b>` +
            `<span>${sizeText(x.size)}</span><button type="button" class="small bk-download" data-name="${esc(x.name)}">${esc(t("app.download"))}</button></li>`).join("") +
            (list.length > 5 ? `<li>${esc(t("backup.older", {n: list.length - 5}))}</li>` : "")
        : `<li>${esc(t("backup.none"))}</li>`;
}

async function loadBackups() {
    $("bk-msg").textContent = "";
    $("bk-now").disabled = false;
    try {
        showBackups(await go.listBackups());
        $("backup-section").classList.remove("hidden");
    } catch {
        $("backup-section").classList.add("hidden"); // an older server
    }
}

// Download a backup to this device, in pieces (the file can be big).
$("bk-list").onclick = async (e) => {
    const b = e.target.closest(".bk-download");
    if (!b || b.disabled) return;
    const msg = $("bk-msg");
    const name = b.dataset.name;
    b.disabled = true;
    try {
        const path = await saveDownload(name, async (put) => {
            let offset = 0, size = 1;
            while (offset < size) {
                const c = await go.readBackup(name, offset);
                size = c.size;
                const n = b64ToBytes(c.data || "").length;
                if (!n && offset < size) throw new Error(t("backup.stopped_early"));
                await put(c.data || "");
                offset += n;
                msg.textContent = t("backup.downloading", {pct: Math.round((offset / size) * 100)});
            }
        });
        if (path === null) msg.textContent = "";
        else msg.textContent = path ? savedText(path) : t("backup.downloaded", {name});
    } catch (err) {
        msg.textContent = errText(err);
    }
    b.disabled = false;
};

$("bk-now").onclick = async () => {
    const msg = $("bk-msg");
    $("bk-now").disabled = true;
    msg.textContent = t("backup.backing_up");
    try {
        const b = await go.backupNow();
        showBackups(await go.listBackups());
        msg.textContent = t("backup.done", {size: sizeText(b.size)});
    } catch (err) {
        msg.textContent = errText(err);
    }
    $("bk-now").disabled = false;
};

// ---------- settings: devices ----------

// A paired device can pair more devices and remove others (not itself:
// that's Disconnect / Log out). Codes come from the server, work once, for
// 10 minutes; the section hides on an older server.
let pairTimer = null;

async function loadDevices() {
    $("dv-msg").textContent = "";
    clearInterval(pairTimer); // a code from last time is not shown again
    $("dv-code").classList.add("hidden");
    let ds;
    const web = conn.mode === "web"; // the web app logs out here; the desktop app has Server
    $("dv-where").classList.toggle("hidden", !web);
    try {
        ds = await go.devices();
    } catch {
        // An older server can't list devices: the web app still needs Log out.
        $("dv-section").classList.toggle("hidden", !web);
        $("dv-status").textContent = "";
        $("dv-list").innerHTML = web ? thisDeviceRow({name: t("devices.this_device"), this: true}, web) : "";
        $("dv-pair").classList.add("hidden");
        return;
    }
    $("dv-section").classList.remove("hidden");
    $("dv-pair").classList.remove("hidden");
    $("dv-status").innerHTML = `<span><span class="dot on"></span>${esc(t(ds.length === 1 ? "devices.paired_one" : "devices.paired", {n: ds.length}))}</span>`;
    $("dv-list").innerHTML = ds.map((d) => d.this ? thisDeviceRow(d, web) :
        `<li><b>${esc(d.name)}</b>` +
        `<span title="${esc(new Date(d.createdAt).toLocaleString(locale()))}">${esc(t("devices.added", {when: friendlyWhen(new Date(d.createdAt))}))}</span>` +
        `<button type="button" class="small secondary-btn dv-remove" data-name="${esc(d.name)}">${esc(t("devices.unpair"))}</button>` +
        `</li>`).join("");
}

// This device's row: in the web app it has Log out (other devices have Unpair).
function thisDeviceRow(d, web) {
    return `<li><b>${esc(d.name)}</b><span class="dv-this">${esc(t("devices.this_device_lower"))}</span>` +
        (web ? `<button type="button" class="small secondary-btn dv-logout">${esc(t("devices.log_out"))}</button>` : "") + `</li>`;
}

function showPairCode(pc) {
    clearInterval(pairTimer);
    const box = $("dv-code");
    const until = new Date(pc.expiresAt);
    const tick = () => {
        const left = Math.max(0, Math.round((until - Date.now()) / 1000));
        if (!left) {
            clearInterval(pairTimer);
            box.innerHTML = `<span>${esc(t("devices.expired"))}</span>`;
            return;
        }
        const mm = Math.floor(left / 60), ss = String(left % 60).padStart(2, "0");
        box.querySelector(".dv-left").textContent = t("devices.works_for", {time: `${mm}:${ss}`});
    };
    // The server sends its Tailscale address when it has one, so an app
    // connected through 127.0.0.1 still shows a link that works on a phone.
    const base = pc.address || conn.url || location.origin;
    const link = pc.link || pairLink(base, pc.code);
    const here = onlyHere(base);
    box.innerHTML = `<span>${t("devices.open_enter", {address: `<code>${esc(base)}</code>`})}</span>` +
        `<code class="dv-pin">${esc(pc.code)}</code><span class="dv-left"></span>` +
        (here ? "" : `<span>${esc(t("devices.scan_qr"))}</span><div class="dv-qr"></div>`) +
        `<span>${esc(t("devices.open_link"))}</span>` +
        `<span class="dv-link"><code>${esc(link)}</code>` +
        `<button type="button" class="small secondary-btn dv-copy">${esc(t("team_file.copy_link"))}</button></span>` +
        `<span class="hint">${esc(t("devices.keep_private"))}` +
        (here ? " " + esc(t("devices.only_here")) : "") +
        `</span>` +
        `<span>${esc(t("devices.then_listed"))}</span>`;
    if (!here) box.querySelector(".dv-qr").append(qrSVG(link, t("devices.qr_label")));
    box.querySelector(".dv-copy").onclick = async (e) => {
        try {
            await copyText(link);
            e.target.textContent = t("common.copied");
        } catch {
            e.target.textContent = t("devices.select_link");
        }
    };
    box.classList.remove("hidden");
    tick();
    pairTimer = setInterval(tick, 1000);
}

$("dv-pair").onclick = async () => {
    $("dv-msg").textContent = "";
    $("dv-pair").disabled = true;
    try {
        showPairCode(await go.newPairCode(""));
    } catch (err) {
        $("dv-msg").textContent = errText(err);
    }
    $("dv-pair").disabled = false;
};

$("dv-list").onclick = async (e) => {
    if (e.target.closest(".dv-logout")) return logOut();
    const b = e.target.closest(".dv-remove");
    if (!b) return;
    const name = b.dataset.name;
    if (!confirm(t("devices.confirm_unpair", {name}))) return;
    try {
        await go.removeDevice(name);
        await loadDevices();
    } catch (err) {
        $("dv-msg").textContent = errText(err);
    }
};

// openSettings opens Settings at the group list (phone) or the last group
// (computer); section = an element ID to open its group at.
export async function openSettings(section) {
    showThemeChoice();
    $("settings-modal").classList.remove("hidden");
    if (section) showSection(section); else showGroup("");
    $("cn-msg").textContent = conn.error || "";
    const web = conn.mode === "web";
    $("web-section").classList.toggle("hidden", !web);
    $("cn-section").classList.toggle("hidden", web);
    $("web-url").textContent = conn.url || "";
    if (web) loadPush();
    const saved = await go.connection().catch(() => conn);
    $("cn-url").value = saved.url || "";
    $("cn-token").value = "";
    loadKeys().catch(() => null).then((ks) => {
        loadOpenRouterKey(ks);
        loadClaudeKey();
        loadWebSearch();
        loadPDFReader();
        loadVoiceSettings();
        loadPromptSettings();
        loadReviewSettings();
        loadPictureSettings();
        loadSpeechSettings();
    });
    loadAboutMe();
    showSetupSection();
    loadTeamLimits();
    loadLocalModels();
    loadProjects();
    loadClaudeCode();
    loadCodingAgents();
    loadVersion();
    loadBackups();
    loadDevices();
    renderArchived();
    $("server-where").innerHTML = `<div>${t("server.address", {address: `<code>${esc(conn.url || "")}</code>`})}</div>` +
        (state.configDir ? `<div>${t("server.data_folder", {folder: `<code>${esc(state.configDir)}</code>`})}</div>` : "");
    $("wh-remote").innerHTML = t("server.webhook_remote", {endpoint: `<code>POST ${esc(conn.url)}/v1/message</code>`, auth: "<code>Authorization: Bearer gts_…</code>"});
}

async function loadTeamLimits() {
    $("tl-msg").textContent = "";
    try {
        showTeamLimits(await go.teamLimits());
    } catch (err) {
        $("tl-msg").textContent = errText(err);
    }
}

function showTeamLimits(l) {
    $("tl-hops").value = l.maxHops;
    $("tl-cost").value = l.costCapUsd;
    $("tl-month").value = l.monthlyCapUsd || 0;
    const spent = (l.monthSpentUsd || 0).toFixed(2);
    $("tl-spent").textContent = l.monthlyCapUsd ? t("limits.spent_of", {spent, cap: l.monthlyCapUsd.toFixed(2)}) : t("limits.spent", {spent});
}

$("tl-save").onclick = async () => {
    const msg = $("tl-msg");
    msg.classList.remove("ok");
    try {
        showTeamLimits(await go.setTeamLimits({maxHops: Number($("tl-hops").value), costCapUsd: Number($("tl-cost").value),
            monthlyCapUsd: Number($("tl-month").value || 0)}));
        msg.textContent = t("limits.saved");
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

// ---------- settings: keys ----------

// A paired device can set the server's keys but never read them: the server
// only says whether each key is set. null = an older server without Keys.
let keyInfo = null;

async function loadKeys() {
    try {
        keyInfo = await go.keys();
    } catch (err) {
        keyInfo = null;
        if (!oldServer(err)) throw err;
    }
    return keyInfo;
}

async function loadOpenRouterKey(ks) {
    $("or-msg").textContent = "";
    $("or-msg").classList.remove("ok");
    $("or-key").value = "";
    const settable = !!ks && !ks.openRouterFromEnv;
    $("or-keyrow").classList.toggle("hidden", !settable);
    $("or-save").classList.toggle("hidden", !settable);
    showOpenRouterStatus(ks);
    loadUsageBars();
}

function showOpenRouterStatus(ks) {
    $("or-status").innerHTML = !ks
        ? `<span class="hint">${t("openrouter.update_server")}</span>`
        : (ks.openRouter
            ? `<span><span class="dot on"></span>${esc(t("openrouter.key_set"))}</span>`
            : `<span><span class="dot off"></span>${esc(t("openrouter.no_key"))}</span>`) +
          (ks.openRouterFromEnv ? `<span class="hint">${esc(t("openrouter.from_env", {name: "OPENROUTER_API_KEY"}))}</span>` : "");
}

$("or-save").onclick = async () => {
    const key = $("or-key").value.trim();
    const msg = (text, ok = false) => { $("or-msg").textContent = text; $("or-msg").classList.toggle("ok", ok); };
    if (!key) return msg(t("openrouter.enter_key"));
    try {
        await go.saveOpenRouterKey(key);
        $("or-key").value = "";
        showOpenRouterStatus(await loadKeys());
        msg(t("openrouter.saved"), true);
    } catch (err) {
        msg(errText(err));
    }
};

// ---------- settings: Claude (Anthropic API key) ----------

// Claude models with the user's own Anthropic API key (claude/… models).
// The server only says whether a key is set; it never sends it back.
let claudeSettable = false;

async function loadClaudeKey() {
    $("cl-msg").textContent = "";
    $("cl-msg").classList.remove("ok");
    $("cl-key").value = "";
    let st = null;
    try {
        st = await go.claudeStatus();
    } catch (err) {
        if (!oldServer(err)) $("cl-msg").textContent = errText(err);
    }
    claudeSettable = !!st;
    showClaudeStatus(st);
}

function showClaudeStatus(st) {
    $("cl-keyrow").classList.toggle("hidden", !claudeSettable);
    $("cl-save").classList.toggle("hidden", !claudeSettable);
    $("cl-remove").classList.toggle("hidden", !st?.hasKey);
    if (!st) {
        $("cl-status").innerHTML = `<span class="hint">${esc(t("claude.update_server"))}</span>`;
        return;
    }
    if (!st.hasKey) {
        $("cl-status").innerHTML = `<span><span class="dot off"></span>${esc(t("claude.no_key"))}</span>`;
        return;
    }
    $("cl-status").innerHTML = st.error
        ? `<span><span class="dot warn"></span>${esc(t("claude.key_set_list_failed", {error: st.error}))}</span>`
        : `<span><span class="dot on"></span>${esc(t("claude.key_set", {n: st.models}))}</span>`;
}

function claudeMsg(text, ok = false) {
    $("cl-msg").textContent = text;
    $("cl-msg").classList.toggle("ok", ok);
}

$("cl-save").onclick = async () => {
    const key = $("cl-key").value.trim();
    if (!key) return claudeMsg(t("openrouter.enter_key"));
    claudeMsg(t("claude.checking"));
    $("cl-save").disabled = true;
    try {
        const st = await go.saveAnthropicKey(key);
        $("cl-key").value = "";
        showClaudeStatus(st);
        claudeMsg(t("claude.saved"), true);
    } catch (err) {
        claudeMsg(errText(err));
    } finally {
        $("cl-save").disabled = false;
    }
};

$("cl-remove").onclick = async () => {
    try {
        showClaudeStatus(await go.saveAnthropicKey(""));
        claudeMsg(t("claude.removed"), true);
    } catch (err) {
        claudeMsg(errText(err));
    }
};

// ---------- settings: web search ----------

// The search key can be set here when the server has SaveTavilyKey (and the
// key does not come from TAVILY_API_KEY there).
const canSetSearchKey = () => !!keyInfo && !keyInfo.tavilyFromEnv;

async function loadWebSearch() {
    const local = canSetSearchKey();
    $("ws-keyrow").classList.toggle("hidden", !local);
    $("ws-remove").classList.toggle("hidden", !local);
    $("ws-server").classList.toggle("hidden", local || !!keyInfo); // keyInfo without local: key from TAVILY_API_KEY
    $("ws-msg").textContent = "";
    $("ws-msg").classList.remove("ok");
    $("ws-key").value = "";
    $("ws-remove").dataset.confirm = "";
    $("ws-remove").textContent = t("web_search.remove_key");
    try {
        showWebStatus(await go.webStatus());
    } catch (err) {
        $("ws-status").innerHTML = "";
        $("ws-msg").textContent = errText(err);
    }
}

function showWebStatus(s) {
    const month = new Date(`${s.month}-01T00:00:00`).toLocaleDateString(locale(), {month: "long"});
    const line = s.hasKey
        ? `<span><span class="dot on"></span>${esc(t("web_search.on", {n: s.searches, free: s.freeLimit.toLocaleString(locale()), month}))}</span>`
        : `<span><span class="dot off"></span>${esc(t("web_search.off"))}</span>`;
    $("ws-status").innerHTML = line +
        (s.keyFromEnv ? `<span class="hint">${esc(t("web_search.from_env", {name: "TAVILY_API_KEY"}))}</span>` : "") +
        (s.lastError ? `<span class="key-error">${esc(t("web_search.last_failed", {error: s.lastError}))}</span>` : "") +
        (s.keyError ? `<span class="key-error">${esc(s.keyError)}</span>` : "");
    $("ws-model").value = s.readModel || "";
    $("ws-test").disabled = !s.hasKey;
    $("ws-remove").disabled = !s.hasKey || s.keyFromEnv;
}

function wsMessage(text, ok = false) {
    $("ws-msg").textContent = text;
    $("ws-msg").classList.toggle("ok", ok);
}

$("ws-save").onclick = async () => {
    try {
        const key = $("ws-key").value.trim();
        let st;
        if (key && canSetSearchKey()) await go.saveTavilyKey(key);
        const model = $("ws-model").value.trim();
        const current = st || await go.webStatus();
        if (model !== current.readModel) st = await go.setWebReadModel(model);
        showWebStatus(st || current);
        $("ws-key").value = "";
        wsMessage(t(key ? "web_search.saved_key" : "common.saved"), true);
    } catch (err) {
        wsMessage(errText(err));
    }
};

$("ws-test").onclick = async () => {
    wsMessage(t("web_search.searching"));
    try {
        const msg = await go.testWebSearch();
        showWebStatus(await go.webStatus());
        wsMessage(msg, true);
    } catch (err) {
        go.webStatus().then(showWebStatus).catch(() => {});
        wsMessage(errText(err));
    }
};

$("ws-remove").onclick = async () => {
    const b = $("ws-remove");
    if (!b.dataset.confirm) {
        b.dataset.confirm = "1";
        b.textContent = t("common.click_again_remove");
        return;
    }
    try {
        await go.saveTavilyKey("");
        showWebStatus(await go.webStatus());
        wsMessage(t("web_search.removed"), true);
    } catch (err) {
        wsMessage(errText(err));
    }
    b.dataset.confirm = "";
    b.textContent = t("web_search.remove_key");
};

// ---------- settings: PDF reader ----------

const pdfMode = () => document.querySelector('input[name="pdf-mode"]:checked')?.value ?? "";

function showPDFReader(st) {
    for (const r of document.querySelectorAll('input[name="pdf-mode"]')) r.checked = r.value === (st.mode || "");
    $("pdf-model").value = st.model || "";
    $("pdf-model-row").classList.toggle("hidden", pdfMode() !== "model");
}

async function loadPDFReader() {
    $("pdf-msg").textContent = "";
    $("pdf-msg").classList.remove("ok");
    try {
        showPDFReader(await go.pdfReader());
        $("pdf-section").classList.remove("hidden");
    } catch {
        $("pdf-section").classList.add("hidden"); // an older server
    }
}

for (const r of document.querySelectorAll('input[name="pdf-mode"]')) {
    r.onchange = () => {
        $("pdf-model-row").classList.toggle("hidden", pdfMode() !== "model");
        if (pdfMode() === "model") $("pdf-model").focus();
    };
}

$("pdf-save").onclick = async () => {
    try {
        showPDFReader(await go.setPDFReader(pdfMode(), $("pdf-model").value.trim()));
        $("pdf-msg").textContent = t("common.saved");
        $("pdf-msg").classList.add("ok");
    } catch (err) {
        $("pdf-msg").textContent = errText(err);
        $("pdf-msg").classList.remove("ok");
    }
};
