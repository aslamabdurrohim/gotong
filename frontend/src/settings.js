// Settings: version, devices, keys, web search, backups, archived channels.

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
    let html = `<div>Server: <code>${esc(v.current)}</code>${v.release ? "" : ` <span class="hint">(a build from main, not a release)</span>`}</div>`;
    if (v.off) return html + `<div class="hint">Update checks are off on the server.</div>`;
    if (v.error) return html + `<div class="hint">${esc(v.error)}</div>`;
    if (v.newer) {
        return html + `<div class="update-new">${latest} is out. To update, run this on the server's computer:</div>` +
            `<pre class="update-cmd">${esc(UPDATE_CMD)}</pre><div class="hint">When the new server starts, it copies your database to <code>backups/</code> before upgrading it.</div>`;
    }
    return html + (latest ? `<div class="hint">Latest release: ${latest}${v.release ? " — you have it." : ""}</div>` : "");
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
        `<button type="button" class="small" data-act="open">Open</button>` +
        `<button type="button" class="small" data-act="unarchive">Unarchive</button>` +
        `<button type="button" class="small danger" data-act="delete">Delete</button></li>`).join("");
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
    const keep = b.keep ? `The server makes one every day and keeps the newest ${b.keep}.` : "Daily backups are off; backups you make here are all kept.";
    $("bk-about").innerHTML = `${keep} They stay on the server computer, in <code>${esc(b.folder)}</code>. Download saves a copy on this device.`;
    // Older servers don't send sizes.
    $("bk-sizes").textContent = b.db_size ? `Database: ${sizeText(b.db_size)}. All backups: ${sizeText(b.backups_size || 0)}.` : "";
    const list = b.list || [];
    $("bk-list").innerHTML = list.length
        ? list.slice(0, 5).map((x) => `<li><b title="${esc(new Date(x.at).toLocaleString(locale()))}">${esc(friendlyWhen(new Date(x.at)))}</b>` +
            `<span>${sizeText(x.size)}</span><button type="button" class="small bk-download" data-name="${esc(x.name)}">Download</button></li>`).join("") +
            (list.length > 5 ? `<li>and ${list.length - 5} older</li>` : "")
        : `<li>No backups yet.</li>`;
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
                if (!n && offset < size) throw new Error("the download stopped early");
                await put(c.data || "");
                offset += n;
                msg.textContent = `Downloading… ${Math.round((offset / size) * 100)}%`;
            }
        });
        if (path === null) msg.textContent = "";
        else msg.textContent = path ? savedText(path) : `Downloaded ${name}.`;
    } catch (err) {
        msg.textContent = errText(err);
    }
    b.disabled = false;
};

$("bk-now").onclick = async () => {
    const msg = $("bk-msg");
    $("bk-now").disabled = true;
    msg.textContent = "Backing up…";
    try {
        const b = await go.backupNow();
        showBackups(await go.listBackups());
        msg.textContent = `Done (${sizeText(b.size)}).`;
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
        $("dv-list").innerHTML = web ? thisDeviceRow({name: "This device", this: true}, web) : "";
        $("dv-pair").classList.add("hidden");
        return;
    }
    $("dv-section").classList.remove("hidden");
    $("dv-pair").classList.remove("hidden");
    $("dv-status").innerHTML = `<span><span class="dot on"></span>${ds.length} ${ds.length === 1 ? "device" : "devices"} paired</span>`;
    $("dv-list").innerHTML = ds.map((d) => d.this ? thisDeviceRow(d, web) :
        `<li><b>${esc(d.name)}</b>` +
        `<span title="${esc(new Date(d.createdAt).toLocaleString(locale()))}">added ${esc(friendlyWhen(new Date(d.createdAt)))}</span>` +
        `<button type="button" class="small secondary-btn dv-remove" data-name="${esc(d.name)}">Unpair</button>` +
        `</li>`).join("");
}

// This device's row: in the web app it has Log out (other devices have Unpair).
function thisDeviceRow(d, web) {
    return `<li><b>${esc(d.name)}</b><span class="dv-this">this device</span>` +
        (web ? `<button type="button" class="small secondary-btn dv-logout">Log out</button>` : "") + `</li>`;
}

function showPairCode(pc) {
    clearInterval(pairTimer);
    const box = $("dv-code");
    const until = new Date(pc.expiresAt);
    const tick = () => {
        const left = Math.max(0, Math.round((until - Date.now()) / 1000));
        if (!left) {
            clearInterval(pairTimer);
            box.innerHTML = `<span>That code has expired. Make a new one if you still need it.</span>`;
            return;
        }
        const mm = Math.floor(left / 60), ss = String(left % 60).padStart(2, "0");
        box.querySelector(".dv-left").textContent = `works once, for ${mm}:${ss} more`;
    };
    // The server sends its Tailscale address when it has one, so an app
    // connected through 127.0.0.1 still shows a link that works on a phone.
    const base = pc.address || conn.url || location.origin;
    const link = pc.link || pairLink(base, pc.code);
    const here = onlyHere(base);
    box.innerHTML = `<span>On the new device, open <code>${esc(base)}</code> and enter:</span>` +
        `<code class="dv-pin">${esc(pc.code)}</code><span class="dv-left"></span>` +
        (here ? "" : `<span>Or scan this QR code with the new device's camera:</span><div class="dv-qr"></div>`) +
        `<span>Or open this pairing link on the new device:</span>` +
        `<span class="dv-link"><code>${esc(link)}</code>` +
        `<button type="button" class="small secondary-btn dv-copy">Copy link</button></span>` +
        `<span class="hint">Keep the code, the QR code and the link private: anyone who has them can connect a device until one is used.` +
        (here ? " This address works only on this computer. To pair a phone (and see a QR code), share the server over Tailscale on its setup page." : "") +
        `</span>` +
        `<span>Then the new device shows up in the list above.</span>`;
    if (!here) box.querySelector(".dv-qr").append(qrSVG(link, "QR code for the pairing link"));
    box.querySelector(".dv-copy").onclick = async (e) => {
        try {
            await copyText(link);
            e.target.textContent = "Copied";
        } catch {
            e.target.textContent = "Select the link and copy it";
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
    if (!confirm(`Unpair "${name}"? It stops working at once and needs a new pairing code to connect again.`)) return;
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
    $("server-where").innerHTML = `<div>Address: <code>${esc(conn.url || "")}</code></div>` +
        (state.configDir ? `<div>Data folder on the server: <code>${esc(state.configDir)}</code></div>` : "");
    $("wh-remote").innerHTML = `Scripts can post a message: <code>POST ${esc(conn.url)}/v1/message</code> with a
        device token (<code>Authorization: Bearer gts_…</code>); JSON fields: text, channel, agent, thread, from.
        To start one scheduled task without a device token, give it a trigger link (Scheduled).`;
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
    const spent = `This month so far: $${(l.monthSpentUsd || 0).toFixed(2)}`;
    $("tl-spent").textContent = l.monthlyCapUsd ? `${spent} of $${l.monthlyCapUsd.toFixed(2)}` : spent;
}

$("tl-save").onclick = async () => {
    const msg = $("tl-msg");
    msg.classList.remove("ok");
    try {
        showTeamLimits(await go.setTeamLimits({maxHops: Number($("tl-hops").value), costCapUsd: Number($("tl-cost").value),
            monthlyCapUsd: Number($("tl-month").value || 0)}));
        msg.textContent = "Saved. It counts from your next message.";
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
}

function showOpenRouterStatus(ks) {
    $("or-status").innerHTML = !ks
        ? `<span class="hint">To set the key here, update the server. Until then, set it on the server with <code>gotong-server setup</code>.</span>`
        : (ks.openRouter
            ? `<span><span class="dot on"></span>A key is set on the server</span>`
            : `<span><span class="dot off"></span>No key: agents can use only local models</span>`) +
          (ks.openRouterFromEnv ? `<span class="hint">The key comes from the OPENROUTER_API_KEY environment variable on the
              server. Change it there and restart the server.</span>` : "");
}

$("or-save").onclick = async () => {
    const key = $("or-key").value.trim();
    const msg = (text, ok = false) => { $("or-msg").textContent = text; $("or-msg").classList.toggle("ok", ok); };
    if (!key) return msg("Enter the new key first.");
    try {
        await go.saveOpenRouterKey(key);
        $("or-key").value = "";
        showOpenRouterStatus(await loadKeys());
        msg("Saved. Agents use the new key from now on.", true);
    } catch (err) {
        msg(errText(err));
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
    $("ws-remove").textContent = "Remove key";
    try {
        showWebStatus(await go.webStatus());
    } catch (err) {
        $("ws-status").innerHTML = "";
        $("ws-msg").textContent = errText(err);
    }
}

function showWebStatus(s) {
    const month = new Date(`${s.month}-01T00:00:00`).toLocaleDateString(undefined, {month: "long"});
    const line = s.hasKey
        ? `<span><span class="dot on"></span>Web search is on · ${s.searches} of ${s.freeLimit.toLocaleString(locale())} free searches used in ${esc(month)}</span>`
        : `<span><span class="dot off"></span>Web search is off. Agents can still read pages you link to.</span>`;
    $("ws-status").innerHTML = line +
        (s.keyFromEnv ? `<span class="hint">The key comes from the TAVILY_API_KEY environment variable.</span>` : "") +
        (s.lastError ? `<span class="key-error">Last search failed: ${esc(s.lastError)}</span>` : "") +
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
        wsMessage(key ? "Saved. Agents can search the web now." : "Saved.", true);
    } catch (err) {
        wsMessage(errText(err));
    }
};

$("ws-test").onclick = async () => {
    wsMessage("Searching…");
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
        b.textContent = "Click again to remove";
        return;
    }
    try {
        await go.saveTavilyKey("");
        showWebStatus(await go.webStatus());
        wsMessage("Key removed. Agents can no longer search the web.", true);
    } catch (err) {
        wsMessage(errText(err));
    }
    b.dataset.confirm = "";
    b.textContent = "Remove key";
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
        $("pdf-msg").textContent = "Saved.";
        $("pdf-msg").classList.add("ok");
    } catch (err) {
        $("pdf-msg").textContent = errText(err);
        $("pdf-msg").classList.remove("ok");
    }
};
