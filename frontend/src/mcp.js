// Tools: MCP servers.

import {t} from "./i18n.js";
import {icon, toolName} from "./icons.js";
import {$, conn, go, on, state} from "./core.js";
import {openURL, platform} from "gotong-runtime";
import {errText} from "./notices.js";
import {loadReadOnly, renderTools} from "./sidebar.js";
import {esc} from "./markdown.js";

let mcpServers = [];
let editingMCP = null; // server name, "" for new, "builtin" for the built-in list, CATALOG for "Connect an app"
const CATALOG = "+catalog"; // not a valid server name, so it can't clash

$("mcp-btn").onclick = () => openMCP();
$("mcp-close").onclick = () => $("mcp-modal").classList.add("hidden");

on("chat:tools", (ev) => {
    const info = ev.data || {};
    state.tools = info.tools || [];
    renderTools({info: {...info, configDir: info.configDir}});
    loadReadOnly(); // a server may have been added or changed
    if (!$("mcp-modal").classList.contains("hidden")) refreshMCPList();
});

// refreshMCPList updates the server list and the open server's status, but
// never the form's fields: you may be typing there (or saving a new server,
// whose own save sends this event).
async function refreshMCPList() {
    try {
        mcpServers = (await go.mcpServers()) || [];
    } catch {
        return;
    }
    renderMCPList();
    const s = mcpServers.find((x) => x.name === editingMCP);
    if (s) showMCPStatus(s);
}

// openToolsAt opens Tools on one server (the sign-in page's Back to Gotong
// button comes back to /#tools=<server>).
export function openToolsAt(name) {
    return openMCP(name);
}

async function openMCP(select) {
    $("mcp-modal").classList.remove("hidden");
    await refreshMCP(select ?? (editingMCP === null ? (mcpServers[0]?.name ?? "builtin") : editingMCP));
}

async function refreshMCP(select = editingMCP) {
    try {
        mcpServers = (await go.mcpServers()) || [];
    } catch (err) {
        $("mf-error").textContent = errText(err);
    }
    editMCP(select ?? "builtin");
}

function renderMCPList() {
    const dot = (s) => `<span class="dot ${s.running ? "on" : s.config.disabled ? "idle" : "off"}"></span>`;
    $("mcp-list").innerHTML =
        `<li data-name="builtin" class="${editingMCP === "builtin" ? "active" : ""}"><span class="dot on"></span>${esc(t("mcp.builtin"))}</li>` +
        mcpServers.map((s) => `<li data-name="${esc(s.name)}" class="${s.name === editingMCP ? "active" : ""}">${dot(s)}${esc(s.name)}</li>`).join("") +
        `<li data-name="${CATALOG}" class="new ${editingMCP === CATALOG ? "active" : ""}">${esc(t("mcp.connect_app"))}</li>` +
        `<li data-name="" class="new ${editingMCP === "" ? "active" : ""}">${esc(t("mcp.add_server"))}</li>`;
    for (const li of $("mcp-list").querySelectorAll("li")) li.onclick = () => editMCP(li.dataset.name);
}

const lines = (text) => text.split("\n").map((l) => l.trim()).filter(Boolean);
function pairs(text, sep) {
    const out = {};
    for (const l of lines(text)) {
        const i = l.indexOf(sep);
        if (i > 0) out[l.slice(0, i).trim()] = l.slice(i + 1).trim();
    }
    return out;
}
const unpairs = (obj, sep) => Object.entries(obj || {}).map(([k, v]) => `${k}${sep}${v}`).join("\n");

function mcpType() {
    return document.querySelector("input[name=mf-type]:checked")?.value || "command";
}
function showMCPType() {
    $("mf-cmd-box").classList.toggle("hidden", mcpType() !== "command");
    $("mf-url-box").classList.toggle("hidden", mcpType() !== "url");
}
for (const r of document.querySelectorAll("input[name=mf-type]")) r.onchange = showMCPType;

function editMCP(name) {
    editingMCP = name;
    renderMCPList();
    const builtin = name === "builtin", catalog = name === CATALOG;
    $("mcp-builtin").classList.toggle("hidden", !builtin);
    $("mcp-catalog").classList.toggle("hidden", !catalog);
    $("mcp-form").classList.toggle("hidden", builtin || catalog);
    if (catalog) {
        loadCatalog();
        return;
    }
    if (builtin) {
        $("mcp-builtin-tools").innerHTML = state.tools.filter((t) => t.startsWith("builtin__"))
            .map((t) => `<li title="${esc(t)}">${esc(toolName(t))}</li>`).join("");
        return;
    }
    const s = mcpServers.find((x) => x.name === name) || {name: "", config: {}, tools: [], running: false};
    const c = s.config || {};
    $("mf-name").value = s.name;
    $("mf-name").readOnly = name !== "";
    for (const r of document.querySelectorAll("input[name=mf-type]")) r.checked = r.value === (c.url ? "url" : "command");
    showMCPType();
    $("mf-command").value = c.command || "";
    $("mf-args").value = (c.args || []).join("\n");
    $("mf-env").value = unpairs(hideSecrets(c.env), "=");
    $("mf-url").value = c.url || "";
    $("mf-headers").value = unpairs(hideSecrets(c.headers), ": ");
    $("mf-oauth").checked = !!c.oauth;
    $("mf-signin-msg").textContent = "";
    $("mf-new-note").textContent = "";
    $("mf-enabled").checked = !c.disabled;
    $("mf-error").textContent = "";
    $("mf-restart").classList.toggle("hidden", name === "");
    $("mf-delete").classList.toggle("hidden", name === "");
    $("mf-save").textContent = t(name === "" ? "mcp.add_connect" : "mcp.save_reconnect");
    showMCPStatus(s);
}

function showMCPStatus(s) {
    const oauth = !!(s.name && s.config?.oauth);
    $("mf-signin-box").classList.toggle("hidden", !oauth || !!s.config?.disabled);
    if (!s.name) {
        $("mf-status").innerHTML = "";
        $("mf-tools").innerHTML = "";
        return;
    }
    $("mf-status").innerHTML = s.running
        ? `<span class="dot on"></span>${esc(t(s.tools.length === 1 ? "mcp.connected_one" : "mcp.connected", {n: s.tools.length}))}${oauth ? esc(t("mcp.signed_in")) : ""}`
        : s.config.disabled ? `<span class="dot idle"></span>${esc(t("mcp.turned_off"))}`
            : oauth && !s.signedIn ? `<span class="dot off"></span>${esc(t("mcp.not_signed_in"))}`
                : `<span class="dot off"></span>${esc(t("mcp.not_connected"))}${s.error ? `: ${esc(s.error)}` : ""}`;
    if (oauth) {
        $("mf-signin").textContent = t(s.signedIn ? "mcp.sign_in_again" : "mcp.sign_in");
        $("mf-signout").classList.toggle("hidden", !s.signedIn);
        if (s.running) $("mf-signin-msg").textContent = "";
    }
    if (s.warning) $("mf-status").innerHTML += `<div class="key-error">${icon("warning")} ${esc(s.warning)}</div>`;
    $("mf-tools").innerHTML = s.tools.map((t) => `<li title="${esc(t)}">${esc(toolName(t))}</li>`).join("");
}

// Secrets (tokens, keys) stay on the server in its keychain: the server
// sends SECRET_REF in their place, the form shows SECRET_MASK, and an
// untouched mask goes back as SECRET_REF ("keep the saved value").
const SECRET_REF = "${keychain}", SECRET_MASK = "••••••••";
const hideSecrets = (m) => Object.fromEntries(Object.entries(m || {}).map(([k, v]) => [k, v === SECRET_REF ? SECRET_MASK : v]));
const keepSecrets = (m) => Object.fromEntries(Object.entries(m).map(([k, v]) => [k, v === SECRET_MASK ? SECRET_REF : v]));

function mcpConfig() {
    const c = {disabled: !$("mf-enabled").checked};
    if (mcpType() === "url") {
        c.url = $("mf-url").value.trim();
        if ($("mf-oauth").checked) c.oauth = true;
        const h = keepSecrets(pairs($("mf-headers").value, ":"));
        if (Object.keys(h).length) c.headers = h;
    } else {
        c.command = $("mf-command").value.trim();
        const a = lines($("mf-args").value);
        if (a.length) c.args = a;
        const e = keepSecrets(pairs($("mf-env").value, "="));
        if (Object.keys(e).length) c.env = e;
    }
    return c;
}

$("mcp-form").onsubmit = async (e) => {
    e.preventDefault();
    const isNew = editingMCP === "";
    const btn = $("mf-save");
    btn.disabled = true;
    $("mf-error").textContent = "";
    $("mf-status").innerHTML = `<span class="dot idle"></span>${esc(t("mcp.connecting"))}`;
    try {
        const s = await go.saveMCPServer($("mf-name").value.trim(), mcpConfig(), isNew);
        mcpServers = (await go.mcpServers()) || [];
        editMCP(s.name);
        if (isNew) $("mf-new-note").textContent = NEW_SERVER_NOTE;
    } catch (err) {
        $("mf-status").innerHTML = "";
        $("mf-error").textContent = errText(err);
    } finally {
        btn.disabled = false;
    }
};

$("mf-restart").onclick = async () => {
    $("mf-status").innerHTML = `<span class="dot idle"></span>${esc(t("mcp.restarting"))}`;
    try {
        await go.restartMCPServer(editingMCP);
        await refreshMCP(editingMCP);
    } catch (err) {
        $("mf-error").textContent = errText(err);
    }
};

$("mf-delete").onclick = async () => {
    const btn = $("mf-delete");
    if (btn.dataset.armed !== editingMCP) {
        btn.dataset.armed = editingMCP;
        btn.textContent = t("common.click_again_remove");
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = t("common.remove"); }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = t("common.remove");
    try {
        await go.deleteMCPServer(editingMCP);
        editingMCP = null;
        await refreshMCP("builtin");
    } catch (err) {
        $("mf-error").textContent = errText(err);
    }
};

// ---- One-tap connections: sign in to an app's MCP server with OAuth ----

async function loadCatalog() {
    $("mcp-catalog-error").textContent = "";
    let apps;
    try {
        apps = (await go.mcpCatalog()) || [];
    } catch (err) {
        $("mcp-catalog-error").textContent = errText(err);
        return;
    }
    $("mcp-catalog-list").innerHTML = apps.map((a) =>
        `<li><button type="button" class="catalog-app" data-id="${esc(a.id)}">` +
        `<b>${esc(a.name)}</b><small>${esc(a.about)}</small>` +
        `<span class="catalog-state">${esc(t(a.added ? "mcp.set_up_open" : a.kind === "local" ? "team.add" : "mcp.connect"))}</span></button></li>`).join("");
    for (const b of $("mcp-catalog-list").querySelectorAll(".catalog-app")) {
        b.onclick = () => connectApp(apps.find((a) => a.id === b.dataset.id), b);
    }
}

// The iPhone Home Screen app has no tabs, so a window it opens can't be
// closed: there the sign-in happens in Gotong's own window, and the sign-in's
// last page has a Back to Gotong button.
const homeScreenApp = () =>
    window.matchMedia?.("(display-mode: standalone)").matches || navigator.standalone === true;

// signInWindow opens the browser tab for the sign-in right away, while the
// tap still counts as a tap: phones block a tab opened later, after the
// server answers. The desktop app opens the system browser later instead.
function signInWindow() {
    if (platform !== "web" || homeScreenApp()) return null;
    const w = window.open("", "_blank");
    if (!w) return null;
    try {
        w.opener = null; // the app's sign-in page must not reach back into Gotong
        w.document.title = t("mcp.signing_in");
        w.document.body.textContent = t("mcp.opening_sign_in");
    } catch { /* ignore */ }
    return w;
}

const NEW_SERVER_NOTE = t("mcp.new_server_note", {agent: "@assistant"});

async function connectApp(app, btn) {
    if (app.added) {
        editMCP(app.id);
        return;
    }
    if (app.kind === "local") {
        await addLocalApp(app, btn);
        return;
    }
    const win = signInWindow();
    btn.disabled = true;
    try {
        await go.saveMCPServer(app.id, {url: app.url, oauth: true}, true);
        mcpServers = (await go.mcpServers()) || [];
        editMCP(app.id);
        await signIn(app.id, win);
        $("mf-new-note").textContent = NEW_SERVER_NOTE;
    } catch (err) {
        win?.close();
        $("mcp-catalog-error").textContent = errText(err);
        btn.disabled = false;
    }
}

const BROWSER_NOTE = t("mcp.browser_note", {agent: "@assistant"});

// addLocalApp sets up an app that runs on the server and needs no sign-in
// (the web browser). The first time, the server downloads its program.
async function addLocalApp(app, btn) {
    btn.disabled = true;
    const state = btn.querySelector(".catalog-state");
    state.textContent = t("mcp.setting_up");
    $("mcp-catalog-error").textContent = "";
    try {
        await go.addCatalogApp(app.id);
        mcpServers = (await go.mcpServers()) || [];
        editMCP(app.id);
        $("mf-new-note").textContent = BROWSER_NOTE;
    } catch (err) {
        $("mcp-catalog-error").textContent = errText(err);
        state.textContent = t("team.add");
        btn.disabled = false;
    }
}

async function signIn(name, win) {
    const msg = $("mf-signin-msg");
    $("mf-error").textContent = "";
    msg.textContent = t("mcp.getting_sign_in");
    try {
        const r = await go.startMCPSignIn(name, conn.url || location.origin);
        if (!r?.url) {
            win?.close();
            msg.textContent = t("mcp.no_sign_in");
            return;
        }
        if (win) {
            win.location.href = r.url;
        } else if (platform === "web" && homeScreenApp()) {
            msg.textContent = t("mcp.opening_sign_in");
            location.href = r.url; // comes back with the page's Back to Gotong button
            return;
        } else if (platform === "web") {
            // The browser blocked the tab: a link works, because tapping it is a tap.
            msg.innerHTML = `<a href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">${esc(t("mcp.open_sign_in"))}</a>`;
            return;
        } else {
            openURL(r.url);
        }
        msg.textContent = t("mcp.sign_in_wait");
    } catch (err) {
        win?.close();
        msg.textContent = "";
        $("mf-error").textContent = errText(err);
    }
}

$("mf-signin").onclick = () => signIn(editingMCP, signInWindow());

$("mf-signout").onclick = async () => {
    $("mf-error").textContent = "";
    try {
        await go.signOutMCP(editingMCP);
        await refreshMCP(editingMCP);
        $("mf-signin-msg").textContent = t("mcp.signed_out");
    } catch (err) {
        $("mf-error").textContent = errText(err);
    }
};
