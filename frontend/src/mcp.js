// Tools: MCP servers.

import {icon, toolName} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {loadReadOnly, renderTools} from "./sidebar.js";
import {esc} from "./markdown.js";

let mcpServers = [];
let editingMCP = null; // server name, "" for new, "builtin" for the built-in list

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
        `<li data-name="builtin" class="${editingMCP === "builtin" ? "active" : ""}"><span class="dot on"></span>Built-in</li>` +
        mcpServers.map((s) => `<li data-name="${esc(s.name)}" class="${s.name === editingMCP ? "active" : ""}">${dot(s)}${esc(s.name)}</li>`).join("") +
        `<li data-name="" class="new ${editingMCP === "" ? "active" : ""}">+ Add MCP server</li>`;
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
    const builtin = name === "builtin";
    $("mcp-builtin").classList.toggle("hidden", !builtin);
    $("mcp-form").classList.toggle("hidden", builtin);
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
    $("mf-enabled").checked = !c.disabled;
    $("mf-error").textContent = "";
    $("mf-restart").classList.toggle("hidden", name === "");
    $("mf-delete").classList.toggle("hidden", name === "");
    $("mf-save").textContent = name === "" ? "Add and connect" : "Save and reconnect";
    showMCPStatus(s);
}

function showMCPStatus(s) {
    if (!s.name) {
        $("mf-status").innerHTML = "";
        $("mf-tools").innerHTML = "";
        return;
    }
    $("mf-status").innerHTML = s.running
        ? `<span class="dot on"></span>Connected · ${s.tools.length} tool${s.tools.length === 1 ? "" : "s"}`
        : s.config.disabled ? `<span class="dot idle"></span>Turned off`
            : `<span class="dot off"></span>Not connected${s.error ? `: ${esc(s.error)}` : ""}`;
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
    $("mf-status").innerHTML = `<span class="dot idle"></span>Connecting… (a new npx server may take a minute to download)`;
    try {
        const s = await go.saveMCPServer($("mf-name").value.trim(), mcpConfig(), isNew);
        mcpServers = (await go.mcpServers()) || [];
        editMCP(s.name);
    } catch (err) {
        $("mf-status").innerHTML = "";
        $("mf-error").textContent = errText(err);
    } finally {
        btn.disabled = false;
    }
};

$("mf-restart").onclick = async () => {
    $("mf-status").innerHTML = `<span class="dot idle"></span>Restarting…`;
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
        btn.textContent = "Click again to remove";
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = "Remove"; }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = "Remove";
    try {
        await go.deleteMCPServer(editingMCP);
        editingMCP = null;
        await refreshMCP("builtin");
    } catch (err) {
        $("mf-error").textContent = errText(err);
    }
};
