import {Call, Events, platform, openURL, token as webToken, rpc as webRpc, pair as webPair} from "gotong-runtime";
import {icon, fillIcons, toolName, toolSource, groupTools} from "./icons.js";
import {attachModelPicker} from "./modelpicker.js";

// Bound Go methods (see chatservice.go). Calling by name avoids depending
// on the generated bindings folder.
const local = (method, ...args) => Call.ByName(`main.ChatService.${method}`, ...args);

// In Remote mode the same calls go to gotong-server through Go
// (ChatService.RemoteCall), and Go relays the server's live events as the
// same window events. These calls always stay on this device:
const LOCAL_ONLY = new Set(["Connection", "SetConnection", "TestConnection", "RemoteCall", "RemoteState",
    "Pair", "Disconnect", "SaveStart", "SaveWrite", "SaveEnd", "SaveCancel"]);
// The desktop app is a client of a gotong-server: mode "remote" (set up) or
// "setup" (no server yet: show the connect screen). The web app is "web".
let conn = {mode: "setup"}; // from Connection()

const call = (method, ...args) =>
    conn.mode === "remote" && !LOCAL_ONLY.has(method) ? local("RemoteCall", method, args) : local(method, ...args);

const on = (name, fn) => Events.On(name, fn);

const go = {
    status: () => call("Status"),
    setViewing: (viewer, channelId, threadRootId) => call("SetViewing", viewer, channelId, threadRootId),
    createChannel: (name, agent) => call("CreateChannel", name, agent),
    archiveChannel: (id) => call("ArchiveChannel", id),
    unarchiveChannel: (id) => call("UnarchiveChannel", id),
    deleteChannel: (id) => call("DeleteChannel", id),
    telegramStatus: (h) => call("TelegramStatus", h),
    setTelegramBot: (h, token) => call("SetTelegramBot", h, token),
    removeTelegramBot: (h) => call("RemoveTelegramBot", h),
    unlinkTelegram: (h) => call("UnlinkTelegram", h),
    listFiles: (name, channelId, before) => call("ListFiles", name, channelId, before),
    listAgentFiles: (name) => call("ListAgentFiles", name),
    getAgentFile: (folder, path) => call("GetAgentFile", folder, path),
    markRead: (id) => call("MarkRead", id),
    unreadCounts: () => call("UnreadCounts"),
    backupNow: () => call("BackupNow"),
    listBackups: () => call("ListBackups"),
    readBackup: (name, offset) => call("ReadBackup", name, offset),
    history: (channelId) => call("History", channelId),
    exportChannel: (channelId) => call("ExportChannel", channelId),
    needsYou: () => call("NeedsYou"),
    dismissAsk: (id) => call("DismissAsk", id),
    thread: (rootId) => call("Thread", rootId),
    send: (channelId, threadRootId, text) => call("Send", channelId, threadRootId, text),
    sendFiles: (channelId, threadRootId, text, fileIds) => call("SendFiles", channelId, threadRootId, text, fileIds),
    uploadFile: (name, dataBase64) => call("UploadFile", name, dataBase64),
    getFile: (id) => call("GetFile", id),
    editMessage: (id, text) => call("EditMessage", id, text),
    updateInfo: () => call("UpdateInfo"),
    deleteMessage: (id) => call("DeleteMessage", id),
    react: (id, emoji) => call("React", id, emoji),
    pin: (id, pin) => call("Pin", id, pin),
    pinned: (channelId) => call("Pinned", channelId),
    cancel: (runId) => call("Cancel", runId),
    activeRuns: (channelId) => call("ActiveRuns", channelId),
    saveAgent: (agent, isNew) => call("SaveAgent", agent, isNew),
    deleteAgent: (handle) => call("DeleteAgent", handle),
    health: () => call("Health"),
    resolveApproval: (id, allow, always) => call("ResolveApproval", id, allow, always),
    models: () => call("Models"),
    defaultModel: () => call("DefaultModel"),
    usage: () => call("Usage"),
    activity: (handle) => call("Activity", handle),
    search: (q) => call("Search", q),
    notes: (handle) => call("Notes", handle),
    noteHistory: (handle) => call("NoteHistory", handle),
    undoNoteChange: (handle, id) => call("UndoNoteChange", handle, id),
    addNote: (handle, text) => call("AddNote", handle, text),
    deleteNote: (handle, id) => call("DeleteNote", handle, id),
    exportAgents: () => call("ExportAgents"),
    exportTeam: (name) => call("ExportTeam", name),
    importTeam: (md, apply) => call("ImportTeam", md, apply),
    teamTemplates: () => call("TeamTemplates"),
    importAgents: (json) => call("ImportAgents", json),
    routines: () => call("Routines"),
    saveRoutine: (r) => call("SaveRoutine", r),
    deleteRoutine: (id) => call("DeleteRoutine", id),
    runRoutine: (id) => call("RunRoutine", id),
    newRoutineLink: (id) => call("NewRoutineLink", id),
    removeRoutineLink: (id) => call("RemoveRoutineLink", id),
    localModels: () => call("LocalModels"),
    setLocalModels: (url) => call("SetLocalModels", url),
    setLocalServers: (servers) => call("SetLocalServers", servers),
    documents: (handle) => call("Documents", handle),
    addDocument: (handle, name, text) => call("AddDocument", handle, name, text),
    deleteDocument: (id) => call("DeleteDocument", id),
    mcpServers: () => call("MCPServers"),
    saveMCPServer: (name, cfg, isNew) => call("SaveMCPServer", name, cfg, isNew),
    restartMCPServer: (name) => call("RestartMCPServer", name),
    deleteMCPServer: (name) => call("DeleteMCPServer", name),
    skills: () => call("Skills"),
    saveSkill: (sk, isNew, agents) => call("SaveSkill", sk, isNew, agents),
    deleteSkill: (id) => call("DeleteSkill", id),
    parseSkill: (md) => call("ParseSkill", md),
    skillMarkdown: (sk) => call("SkillMarkdown", sk),
    connection: () => call("Connection"),
    devices: () => call("Devices"),
    newPairCode: (name) => call("NewPairCode", name),
    removeDevice: (name) => call("RemoveDevice", name),
    setConnection: (url, token) => call("SetConnection", url, token),
    testConnection: (url, token) => call("TestConnection", url, token),
    webStatus: () => call("WebStatus"),
    setTavilyKey: (key) => call("SetTavilyKey", key), // old: not callable over the network
    keys: () => call("Keys"),
    saveOpenRouterKey: (key) => call("SaveOpenRouterKey", key),
    saveTavilyKey: (key) => call("SaveTavilyKey", key),
    testWebSearch: () => call("TestWebSearch"),
    setWebReadModel: (model) => call("SetWebReadModel", model),
    teamLimits: () => call("TeamLimits"),
    setTeamLimits: (l) => call("SetTeamLimits", l),
    projects: () => call("Projects"),
    saveProject: (p, oldName) => call("SaveProject", p, oldName),
    deleteProject: (name) => call("DeleteProject", name),
    claudeCode: () => call("ClaudeCode"),
    setClaudeCode: (s) => call("SetClaudeCode", s),
    setChannelProject: (id, name) => call("SetChannelProject", id, name),
    task: (rootId) => call("Task", rootId),
    keepTask: (rootId) => call("KeepTask", rootId),
    undoTask: (rootId) => call("UndoTask", rootId),
    mergeTask: (rootId) => call("MergeTask", rootId),
    pushTask: (rootId) => call("PushTask", rootId),
    closeTask: (rootId) => call("CloseTask", rootId),
};

const $ = (id) => document.getElementById(id);

const state = {
    agents: [],
    tools: [],         // tool names, for per-tool policies
    channels: [],      // [{id, kind, name, dmAgent, defaultAgent}]
    current: null,     // channel id shown in the middle
    thread: null,      // root message id shown in the thread panel
    unread: new Map(), // channel id → new agent messages since you read it (kept on the server)
    asks: [], // agent replies that wait for you (@you)
    runs: new Map(),   // runId -> {channelId, threadRootId, el, body, text, tools}
    cost: 0,
};

// The MCP server a tool comes from: "repo-go-ro__go_vet" → "repo-go-ro".
const serverOf = (tool) => tool.slice(0, tool.indexOf("__"));

// Servers started with "-readonly" in their args (gotools -readonly),
// loaded from go.mcpServers, so the tool lists can say "read-only".
const readOnlyServers = new Set();
let lastRenderSt = null;
async function loadReadOnly() {
    try {
        const servers = await go.mcpServers() || [];
        readOnlyServers.clear();
        for (const s of servers) {
            if ((s.config?.args || []).includes("-readonly")) readOnlyServers.add(s.name);
        }
    } catch { /* keep the old set */ }
    if (lastRenderSt) renderTools(lastRenderSt);
}

// ---------- startup ----------

async function init() {
    conn = await go.connection();
    document.body.classList.toggle("web", platform === "web");
    if (conn.mode === "setup" || (conn.mode === "web" && !webToken.get())) return showLogin();
    return initRemote();
}

// initRemote loads everything from the server. "conn:state" events tell
// when the event stream drops and comes back; after a drop the UI reloads,
// since events may have been missed.
async function initRemote() {
    let wasDown = false;
    on("conn:state", async (ev) => {
        const st = ev.data || {};
        $("conn-state").classList.toggle("down", !st.up);
        if (st.fatal && conn.mode === "web") {
            webToken.clear();
            return showLogin(`The server refused this device's token. Enter a new one.`);
        }
        if (st.fatal) return showLogin(`Server: ${st.error}. Enter a new pairing code from the server's setup page.`);
        if (!st.up) {
            wasDown = true;
            return showBanner(`Reconnecting to the server at ${conn.url}… (${st.error || "lost"})`);
        }
        hideBanner();
        reportViewing(true); // a restarted server has forgotten what's on screen
        if (wasDown && state.channels.length) {
            wasDown = false;
            try { refreshAfterReconnect(await go.status()); } catch (err) { showBanner(errText(err)); }
        }
    });
    if (conn.error && conn.mode === "remote") return showLogin(`Server: ${conn.error}. Enter a new pairing code.`);
    try {
        const st = await go.status();
        if (!st.ready) return st.needsKey
            ? showNeedsKey()
            : showConnError(`The server's core is not ready: ${st.error || "check the server"}`);
        showReady(st);
        const rs = await local("RemoteState");
        $("conn-state").classList.toggle("down", !rs.up);
    } catch (err) {
        if (conn.mode === "web" && !webToken.get()) return showLogin();
        // The server answered but refused this device's token (removed on
        // the setup page, or from an older server): pair again.
        if (/wrong device token|refused this device|token/i.test(errText(err)) && !/cannot reach/i.test(errText(err))) {
            if (conn.mode === "web") webToken.clear();
            return showLogin("The server did not accept this device's token. Enter a new pairing code from the server's setup page.");
        }
        showConnError(`${errText(err)}. Is gotong-server running, and is Tailscale on?`);
    }
}

// showLogin asks for a pairing code (the desktop app also for the server
// address; a phone or browser is already on the server's address).
function showLogin(message = "") {
    const desktop = conn.mode !== "web";
    $("login").classList.remove("hidden");
    document.body.classList.add("logged-out");
    $("login-error").textContent = message;
    $("login-url").classList.toggle("hidden", !desktop);
    if (desktop && !$("login-url").value) $("login-url").value = conn.url || "";
    (desktop && !$("login-url").value ? $("login-url") : $("login-token")).focus();
    $("login-form").onsubmit = async (e) => {
        e.preventDefault();
        const input = $("login-token").value.trim();
        if (!input) return;
        $("login-error").textContent = "Checking…";
        if (desktop) {
            try {
                await local("Pair", $("login-url").value, input);
                location.reload();
            } catch (err) {
                $("login-error").textContent = errText(err);
            }
            return;
        }
        try {
            // A device token (gts_…) still works; normally it's a pairing code.
            const tok = input.startsWith("gts_") ? input : await webPair(input, deviceName());
            await webRpc("DefaultModel", [], tok);
            webToken.set(tok);
            location.reload();
        } catch (err) {
            $("login-error").textContent = /refused|wrong device token/.test(errText(err))
                ? "The server did not accept this token. Make a pairing code instead: on the server computer, run gotong-server setup"
                : errText(err);
        }
    };
}

// deviceName names this device on the server's device list.
function deviceName() {
    const ua = navigator.userAgent;
    const kind = /iPhone/.test(ua) ? "iphone" : /iPad/.test(ua) ? "ipad" : /Android/.test(ua) ? "android"
        : /Macintosh/.test(ua) ? "mac-browser" : /Windows/.test(ua) ? "windows-browser" : "browser";
    return kind;
}

function refreshAfterReconnect(st) {
    state.agents = st.agents || [];
    state.tools = st.info.tools || [];
    state.channels = st.channels || [];
    renderTools(st);
    loadReadOnly();
    renderAgentSelect();
    renderSidebar();
    loadAsks();
    loadRoutineCount();
    loadUnread();
    const thread = state.thread;
    if (state.current) return openChannel(state.current).then(() => thread && openThread(thread));
}

// The refresh button reloads the channel list, the messages and the
// agents working right now (an iPhone home-screen app has no pull to
// refresh, and events can be missed while the phone sleeps).
$("refresh-btn").onclick = async () => {
    const b = $("refresh-btn");
    if (b.disabled) return;
    b.disabled = true;
    b.classList.add("busy");
    try {
        await refreshAfterReconnect(await go.status());
    } catch (err) {
        showBanner(errText(err));
    } finally {
        b.disabled = false;
        b.classList.remove("busy");
    }
};

function showConnError(text, title = "Server not reachable") {
    $("ce-title").textContent = title;
    $("conn-error-text").textContent = text;
    $("ce-key").classList.add("hidden");
    $("conn-error").classList.remove("hidden");
}

// The server runs but its agents wait for an OpenRouter key: take it here.
function showNeedsKey() {
    showConnError("The server is waiting for its OpenRouter key. Enter it here; it is kept on the server.",
        "OpenRouter key needed");
    $("ce-key").classList.remove("hidden");
    $("ce-key-msg").textContent = "";
    $("ce-key-input").value = "";
}

// An older server has no Keys, SaveOpenRouterKey or SaveTavilyKey.
const oldServer = (err) => /no method/.test(errText(err));

$("ce-key-save").onclick = async () => {
    const key = $("ce-key-input").value.trim();
    if (!key) return void ($("ce-key-msg").textContent = "Enter the key first.");
    $("ce-key-msg").textContent = "Saving…";
    try {
        const st = await go.saveOpenRouterKey(key);
        $("ce-key-input").value = "";
        if (!st.ready) return void ($("ce-key-msg").textContent = st.error || "Saved, but the agents did not start. Check the server.");
        location.reload();
    } catch (err) {
        $("ce-key-msg").textContent = oldServer(err)
            ? "This server is too old to take the key from here. On the server computer, run: gotong-server setup"
            : errText(err);
    }
};

let updateNoted = false;
function showReady(st) {
    loadSkills();
    hideBanner();
    if (!updateNoted) {
        updateNoted = true;
        setTimeout(noteUpdate, 3000);
        setTimeout(noteHealth, 2500);
    }
    state.agents = st.agents || [];
    state.tools = st.info.tools || [];
    state.channels = st.channels || [];
    renderTools(st);
    loadReadOnly();
    renderAgentSelect();
    loadAsks();
    loadRoutineCount();
    openChannel(state.channels.find((c) => c.kind === "channel")?.id || state.channels[0]?.id);
    loadUnread();
}

// showBanner shows a notice above the messages. It has a close button and
// goes away when you open another channel. info: a plain notice (not an
// error), which also hides by itself after a few seconds.
let bannerTimer = null;
function showBanner(text, {info = false} = {}) {
    const b = $("banner");
    clearTimeout(bannerTimer);
    b.innerHTML = `<span class="banner-text"></span>` +
        `<button type="button" class="icon-btn banner-close" title="Close" aria-label="Close">${icon("close")}</button>`;
    b.querySelector(".banner-text").textContent = text;
    b.querySelector(".banner-close").onclick = (e) => {
        e.stopPropagation();
        updateWaiting = false; // closing the update notice means "not now"
        healthWaiting = null;
        hideBanner();
    };
    b.onclick = null;
    b.classList.remove("hidden", "clickable");
    b.classList.toggle("info", info);
    if (info) bannerTimer = setTimeout(hideBanner, 6000);
}

// The server has a newer web app (it was updated while this page was open).
// The notice stays until the page reloads: hiding other notices (after a
// reconnect or when the app is ready) brings it back.
let updateWaiting = false;
function showUpdate() {
    showBanner("Gotong was updated. Tap here to reload.");
    const b = $("banner");
    b.classList.add("clickable");
    b.onclick = () => location.reload();
}
on("app:update", () => {
    updateWaiting = true;
    showUpdate();
});

function hideBanner() {
    clearTimeout(bannerTimer);
    if (updateWaiting) return showUpdate();
    if (healthWaiting) return showHealth();
    $("banner").classList.add("hidden");
}

function errText(err) {
    return String(err?.message || err);
}

// ---------- sidebar ----------

// Bot icons: one bot, in the agent's color. Agents that no longer exist
// get a grey one.
const COLORS = ["blue", "green", "amber", "pink", "teal", "orange", "purple", "red", "sky", "lime"];

function agentColor(handle) {
    const c = state.agents.find((a) => a.handle === handle)?.color;
    return COLORS.includes(c) ? c : "none";
}

// You: a person, never a bot.
function youIcon() {
    return `<span class="bot human" aria-hidden="true">${icon("person")}</span>`;
}

const YOU_RE = /(^|[^\w@])@you\b/i;

function botIcon(handle) {
    return `<span class="bot c-${agentColor(handle)}" aria-hidden="true">${icon("agents")}</span>`;
}

// After an agent's color changes, repaint what is already on screen.
function recolorMessages() {
    for (const el of document.querySelectorAll(".msg.agent[data-author]")) {
        const cls = `c-${agentColor(el.dataset.author)}`;
        el.className = el.className.replace(/\bc-[a-z]+\b/g, "").trim() + " " + cls;
        el.querySelector(".meta .bot")?.setAttribute("class", `bot ${cls}`);
    }
    const c = state.channels.find((x) => x.id === state.current);
    if (c?.kind === "dm") $("chat-title").innerHTML = botIcon(c.dmAgent) + esc(channelLabel(c));
}

// ---------- "Needs you": agent replies that mention @you ----------

async function loadAsks() {
    try {
        state.asks = (await go.needsYou()) || [];
    } catch {
        state.asks = [];
    }
    renderAsks();
}

// plainText drops the markdown that render() would format (code fences,
// backticks, bold, links, headings, quotes) for one-line previews.
function plainText(text) {
    return String(text ?? "").replace(/```[a-zA-Z0-9_+-]*\n?/g, "")
        .replace(/\[([^\]\n]+)\]\([^)\s]+\)/g, "$1")
        .replace(/^\s{0,3}#{1,6}\s+/gm, "").replace(/^\s{0,3}>\s?/gm, "")
        .replace(/`|\*\*|__|~~/g, "").replace(/\s+/g, " ").trim();
}

function renderAsks() {
    const asks = state.asks;
    $("asks-section").classList.toggle("hidden", asks.length === 0);
    $("asks-count").textContent = asks.length;
    $("asks").innerHTML = asks.map((a) => {
        const c = state.channels.find((x) => x.id === a.channelId);
        const where = c ? channelLabel(c) : "";
        return `<li data-id="${esc(a.id)}" title="${esc(a.text)}">${botIcon(a.agent)}<span class="ask-text">` +
            `<b>@${esc(a.agent)}</b> <span class="ask-where">${esc(where)}</span><br>${esc(plainText(a.text))}</span>` +
            `<button class="icon-btn ask-done" title="Done (close without answering)">${icon("close")}</button></li>`;
    }).join("");
    renderSidebar();
}

$("asks").onclick = async (e) => {
    const li = e.target.closest("li");
    if (!li) return;
    const ask = state.asks.find((a) => a.id === li.dataset.id);
    if (!ask) return;
    if (e.target.closest(".ask-done")) {
        try {
            await go.dismissAsk(ask.id);
        } catch (err) {
            showBanner(errText(err));
        }
        return;
    }
    closeNav();
    await openChannel(ask.channelId);
    // Answer where the question was asked: in its thread.
    await openThread(ask.threadRootId || ask.id);
};

on("chat:asks", (ev) => {
    state.asks = ev.data || [];
    renderAsks();
});

function channelLabel(c) {
    return c.kind === "dm" ? `@${c.dmAgent}` : `# ${c.name}`;
}

function renderSidebar() {
    const item = (c) => {
        const n = state.unread.get(c.id) || 0;
        const cls = [c.id === state.current ? "active" : "", n ? "unread" : "",
            state.asks.some((a) => a.channelId === c.id) ? "needs-you" : ""].join(" ");
        const bot = c.kind === "dm" ? botIcon(c.dmAgent) : "";
        const badge = n ? `<span class="unread-count" title="${n} new">${n > 99 ? "99+" : n}</span>` : "";
        return `<li class="${cls}" data-id="${esc(c.id)}">${badge}${bot}${esc(channelLabel(c))}</li>`;
    };
    // Archived channels are listed in Settings, not here.
    $("channels").innerHTML = state.channels.filter((c) => c.kind === "channel" && !c.archived).map(item).join("");
    const live = new Set(state.agents.map((a) => a.handle));
    $("dms").innerHTML = state.channels.filter((c) => c.kind === "dm" && live.has(c.dmAgent)).map(item).join("");
    for (const li of document.querySelectorAll(".nav li[data-id]")) {
        li.onclick = () => openChannel(li.dataset.id);
    }
}

// The sidebar shows one line per tool source ("Built-in · 13"); tap it to
// see the tools. Which ones are open is kept while the app runs.
const openToolGroups = new Set();
function renderTools(st) {
    lastRenderSt = st;
    $("tools").innerHTML = groupTools(st.info.tools || []).map(([source, ids]) =>
        `<li class="tool-group"><details data-src="${esc(source)}"${openToolGroups.has(source) ? " open" : ""}>` +
        `<summary><span class="tool-source">${esc(source)}</span>${readOnlyServers.has(serverOf(ids[0])) ? `<span class="ro-label">read-only</span>` : ""}<span class="tool-count">${ids.length}</span></summary><ul>` +
        ids.map((t) => `<li title="${esc(t)}">${esc(toolName(t))}</li>`).join("") + `</ul></details></li>`).join("");
    for (const d of $("tools").querySelectorAll("details")) {
        d.ontoggle = () => (d.open ? openToolGroups.add(d.dataset.src) : openToolGroups.delete(d.dataset.src));
    }
    $("mcp-errors").innerHTML = Object.entries(st.info.mcpErrors || {})
        .map(([k, v]) => `<li title="${esc(v)}">${icon("warning")}<span>${esc(k)} could not start: ${esc(v)}</span></li>`).join("");
    if (st.info.configDir) state.configDir = st.info.configDir;
}

function renderAgentSelect() {
    $("new-channel-agent").innerHTML = `<option value="">None (only @mentioned agents answer)</option>` +
        state.agents.map((a) => `<option value="${esc(a.handle)}">@${esc(a.handle)}</option>`).join("");
}

const closeChannelDialog = () => $("channel-modal").classList.add("hidden");
$("new-channel-btn").onclick = () => {
    $("new-channel-name").value = "";
    $("new-channel-agent").value = "";
    $("new-channel-error").textContent = "";
    $("channel-modal").classList.remove("hidden");
    $("new-channel-name").focus();
};
$("new-channel-cancel").onclick = closeChannelDialog;
$("new-channel-close").onclick = closeChannelDialog;
$("channel-modal").addEventListener("keydown", (e) => { if (e.key === "Escape") closeChannelDialog(); });
$("new-channel-form").onsubmit = async (e) => {
    e.preventDefault();
    $("new-channel-error").textContent = "";
    try {
        const c = await go.createChannel($("new-channel-name").value, $("new-channel-agent").value);
        closeChannelDialog();
        addChannel(c);
        openChannel(c.id);
    } catch (err) {
        $("new-channel-error").textContent = errText(err);
    }
};

function addChannel(c) {
    if (!state.channels.some((x) => x.id === c.id)) state.channels.push(c);
    renderSidebar();
}

// ---------- channel view ----------

let openSeq = 0; // only the newest openChannel draws its messages

async function openChannel(id) {
    if (!id) return;
    const seq = ++openSeq;
    if (id !== state.current) hideBanner(); // a notice belongs to the channel it came up in
    state.current = id;
    readChannel(id);
    closeThread();
    renderSidebar();

    const c = state.channels.find((x) => x.id === id);
    $("chat-title").innerHTML = (c.kind === "dm" ? botIcon(c.dmAgent) : "") + esc(channelLabel(c));
    document.body.classList.toggle("in-dm", c.kind === "dm");
    showChannelState(c);
    loadPins();
    reportViewing();
    $("chat-hint").textContent = c.kind === "dm"
        ? "direct chat · @mentions here open that agent's DM"
        : c.defaultAgent ? `@${c.defaultAgent} answers when nobody is mentioned` : "@mention an agent to get an answer";
    $("composer").querySelector("textarea").placeholder =
        c.kind === "dm" ? `Message @${c.dmAgent}`
            : matchMedia("(max-width: 760px)").matches ? `Message #${c.name}`
            : `Message #${c.name} — use @handle to ask a specific agent`;

    const list = $("messages");
    list.innerHTML = "";
    list.removeAttribute("data-empty");
    // Show a thin loading bar while history loads.
    const bar = document.createElement("div");
    bar.className = "load-bar";
    list.appendChild(bar);
    // Remove any old error node.
    const oldErr = list.querySelector(".messages-error");
    if (oldErr) oldErr.remove();
    const done = () => { bar.remove(); };

    const emptyText = c.kind === "dm"
        ? `No messages yet.\nSay hi to @${c.dmAgent}.`
        : c.defaultAgent
            ? `No messages yet.\n@${c.defaultAgent} answers anything you write here. Type @ to ask another agent.`
            : "No messages yet.\nType @ to pick an agent, then write your message.";

    let active = null;
    try {
        // Agents still working here: this app may have missed their start
        // (opened or reconnected mid-run). An older server has no
        // ActiveRuns; then only live events show them.
        const [hist, runs] = await Promise.all([go.history(id), go.activeRuns(id).catch(() => null)]);
        const msgs = hist || [];
        active = runs;
        // User switched away while we were loading: discard everything.
        if (state.current !== id || seq !== openSeq) { done(); return; }
        done();
        // A deleted message stays only as the root of its thread.
        const shown = msgs.filter((m) => m.status !== "deleted" || m.replyCount > 0);
        if (shown.length > 0) {
            for (const m of shown) list.appendChild(messageEl(m, true));
        } else {
            list.dataset.empty = emptyText;
        }
    } catch (err) {
        if (state.current !== id || seq !== openSeq) { done(); return; }
        done();
        const div = document.createElement("div");
        div.className = "messages-error";
        div.innerHTML = `<p>Could not load messages.</p><p><button>Try again</button></p>`;
        div.querySelector("button").onclick = () => openChannel(id);
        list.appendChild(div);
    }
    if (state.current === id && active) syncRuns(id, active);
    updateDock();
    // Re-attach agents that are still answering in this channel.
    for (const run of state.runs.values()) {
        if (run.channelId === id && !run.threadRootId) list.appendChild(run.el);
    }
    scrollDown(list);
    $("composer").querySelector("textarea").focus();
}

// ---------- thread view ----------

async function openThread(rootId) {
    state.thread = rootId;
    reportViewing();
    $("thread").classList.remove("hidden");
    $("app").classList.add("with-thread");
    const c = state.channels.find((x) => x.id === state.current);
    $("thread-where").textContent = c ? channelLabel(c) : "";
    const list = $("thread-messages");
    list.innerHTML = "";
    try {
        const msgs = (await go.thread(rootId)) || [];
        msgs.forEach((m, i) => {
            list.appendChild(messageEl(m, false));
            if (i === 0) list.insertAdjacentHTML("beforeend",
                `<div class="divider" id="thread-count" data-n="${msgs.length - 1}">${repliesText(msgs.length - 1)}</div>`);
        });
    } catch (err) {
        showBanner(errText(err));
    }
    for (const run of state.runs.values()) {
        if (run.threadRootId === rootId) list.appendChild(run.el);
    }
    scrollDown(list);
    loadTask(rootId);
    $("thread-composer").querySelector("textarea").focus();
}

function closeThread() {
    state.thread = null;
    hideTask();
    $("thread").classList.add("hidden");
    $("app").classList.remove("with-thread");
    reportViewing();
}

// ---------- what's on screen ----------
// Each window tells the server which channel it shows while it is on screen
// (and again every 30 s), so you get no notification for the conversation
// you are looking at. Hidden or in the background: nothing.
const viewerId = globalThis.crypto?.randomUUID?.() || `v${Date.now()}${Math.random().toString(36).slice(2)}`;
let lastView = null;
function reportViewing(again = false) {
    const ch = document.visibilityState === "visible" ? state.current || "" : "";
    const key = `${ch}/${ch ? state.thread || "" : ""}`;
    if (!again && key === lastView) return;
    lastView = key;
    go.setViewing(viewerId, ch, ch ? state.thread || "" : "").catch(() => { lastView = null; });
}
document.addEventListener("visibilitychange", () => {
    reportViewing();
    // Back on screen: what came in for this channel meanwhile is read now.
    if (document.visibilityState === "visible" && state.current && state.unread.has(state.current)) readChannel(state.current);
});
window.addEventListener("pagehide", () => go.setViewing(viewerId, "", "").catch(() => {}));
setInterval(() => document.visibilityState === "visible" && state.current && reportViewing(true), 30000);

$("thread-close").onclick = closeThread;

// ---------- where does a message belong? ----------

// Returns the list element a message/run should be shown in, or null if
// it is not visible right now.
function targetList(channelId, threadRootId) {
    if (threadRootId) return state.thread === threadRootId ? $("thread-messages") : null;
    return channelId === state.current ? $("messages") : null;
}

const repliesText = (n) => (n === 1 ? "1 reply" : `${n} replies`);

// Thread replies update the "N replies" link on their root message, and
// the count at the top of the thread panel when that thread is open.
function bumpReplies(rootId, by = 1) {
    const counter = $("thread-count");
    if (counter && state.thread === rootId) {
        counter.dataset.n = Number(counter.dataset.n || 0) + by;
        counter.textContent = repliesText(Number(counter.dataset.n));
    }
    const root = $("messages").querySelector(`.msg[data-id="${CSS.escape(rootId)}"]`);
    if (!root) return;
    const n = Number(root.dataset.replies || 0) + by;
    root.dataset.replies = n;
    root.querySelector(".replies").textContent = n === 1 ? "1 reply" : `${n} replies`;
    root.querySelector(".replies").classList.remove("hidden");
}

// An agent message arrived. In the channel you are looking at it is read
// at once; elsewhere (or while the app is in the background) it counts.
function markUnread(channelId) {
    if (channelId === state.current && document.visibilityState === "visible") {
        readChannel(channelId);
        return;
    }
    state.unread.set(channelId, (state.unread.get(channelId) || 0) + 1);
    renderSidebar();
}

// readChannel clears a channel's count here and on the server (which tells
// your other devices). Several calls in a row send one request.
const readTimers = new Map();
function readChannel(id) {
    if (state.unread.delete(id)) renderSidebar();
    clearTimeout(readTimers.get(id));
    readTimers.set(id, setTimeout(() => {
        readTimers.delete(id);
        go.markRead(id).catch(() => {}); // an older server has no read state
    }, 300));
}

async function loadUnread() {
    try {
        const counts = await go.unreadCounts();
        state.unread = new Map(Object.entries(counts || {}).filter(([id]) => id !== state.current || document.visibilityState !== "visible"));
        renderSidebar();
    } catch {
        // An older server: counts start at zero and come from live events.
    }
}

on("chat:read", (ev) => {
    if (state.unread.delete(ev.data?.channelId)) renderSidebar();
});

// ---------- events from Go ----------

on("chat:channel", (ev) => addChannel(ev.data));

// ---------- archive and delete channels ----------

const isArchived = (id) => !!state.channels.find((c) => c.id === id)?.archived;

// showChannelState fits the screen to the open channel: the options button
// (every channel and DM can be exported), and no composer in an archived
// channel.
function showChannelState(c) {
    const archived = !!c?.archived;
    $("channel-opts-btn").classList.toggle("hidden", !c);
    $("composer").classList.toggle("hidden", archived);
    $("thread-composer").classList.toggle("hidden", archived);
    $("archived-bar").classList.toggle("hidden", !archived);
    $("chat-hint").classList.toggle("hidden", archived);
}

function setChannel(c) {
    const i = state.channels.findIndex((x) => x.id === c.id);
    const changed = i < 0 || !!state.channels[i].archived !== !!c.archived;
    // The server leaves "archived" and "project" out when they are empty.
    c = {...c, archived: !!c.archived, project: c.project || ""};
    if (i >= 0) state.channels[i] = {...state.channels[i], ...c};
    else state.channels.push(c);
    renderSidebar();
    if (changed && c.id === state.current) {
        // Own messages lose (or get back) their edit and delete buttons.
        openChannel(c.id);
    }
    if (!$("channel-opts-modal").classList.contains("hidden") && coChannel?.id === c.id) fillChannelOpts(c);
}

on("chat:channel-update", (ev) => {
    setChannel(ev.data);
    if (!$("settings-modal").classList.contains("hidden")) renderArchived();
});

on("chat:channel-delete", (ev) => {
    const {id, name} = ev.data;
    state.channels = state.channels.filter((c) => c.id !== id);
    state.unread.delete(id);
    if (coChannel?.id === id) closeChannelOpts();
    if (state.current === id) {
        openChannel("main");
        showBanner(`#${name} was deleted.`, {info: true});
    } else {
        renderSidebar();
    }
    loadAsks();
});

let coChannel = null;
const closeChannelOpts = () => {
    coChannel = null;
    $("channel-opts-modal").classList.add("hidden");
};

// canManage: #main and DMs can't be archived, deleted or get a project;
// they only get Export.
const canManage = (c) => c.kind === "channel" && c.id !== "main";

function fillChannelOpts(c) {
    coChannel = c;
    $("co-title").textContent = c.kind === "dm" ? `@${c.name}` : `#${c.name}`;
    $("co-manage").classList.toggle("hidden", !canManage(c));
    $("co-archive-title").textContent = c.archived ? "Unarchive channel" : "Archive channel";
    $("co-archive-hint").textContent = c.archived
        ? "Shows the channel in the list again, so you and agents can write in it."
        : "Hides the channel from the list and makes it read-only. Messages stay and search still finds them. You can unarchive it any time.";
    $("co-archive").textContent = c.archived ? "Unarchive" : "Archive";
    if (canManage(c)) fillProjectSelect(c);
    $("co-confirm").classList.add("hidden");
    $("co-msg").textContent = "";
    $("co-msg").classList.remove("ok");
    for (const b of $("channel-opts-modal").querySelectorAll("button")) b.disabled = false;
}

$("channel-opts-btn").onclick = () => {
    const c = state.channels.find((x) => x.id === state.current);
    if (!c) return;
    fillChannelOpts(c);
    $("channel-opts-modal").classList.remove("hidden");
};
$("co-close").onclick = closeChannelOpts;

// exportFileName: <channel-name>-<YYYY-MM-DD>.md, with this device's date.
function exportFileName(c, now = new Date()) {
    const name = (c.name || "channel").replace(/[^A-Za-z0-9_-]+/g, "-").replace(/^-+|-+$/g, "") || "channel";
    const pad = (n) => String(n).padStart(2, "0");
    return `${name}-${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}.md`;
}

// Export to Markdown: the server writes the text; save it the same way as
// Settings → Backups → Download, so it works in the web app on iPhone and
// on desktop.
$("co-export").onclick = async () => {
    const c = coChannel;
    if (!c) return;
    const b = $("co-export");
    b.disabled = true;
    b.textContent = "Exporting…";
    $("co-msg").textContent = "";
    $("co-msg").classList.remove("ok");
    try {
        const md = await go.exportChannel(c.id);
        const path = await saveDownload(exportFileName(c), async (put) => put(textToB64(md)));
        $("co-msg").textContent = savedText(path);
        $("co-msg").classList.add("ok");
    } catch (err) {
        $("co-msg").textContent = errText(err);
    }
    b.textContent = "Export to Markdown";
    b.disabled = false;
};

async function setArchived(c, archived, msgEl) {
    try {
        const ch = await (archived ? go.archiveChannel(c.id) : go.unarchiveChannel(c.id));
        setChannel(ch);
        return true;
    } catch (err) {
        if (msgEl) msgEl.textContent = errText(err);
        else showBanner(errText(err));
        return false;
    }
}

$("co-archive").onclick = async () => {
    const c = coChannel;
    if (!c) return;
    $("co-archive").disabled = true;
    if (await setArchived(c, !c.archived, $("co-msg"))) closeChannelOpts();
    else $("co-archive").disabled = false;
};

$("co-delete").onclick = () => {
    const c = coChannel;
    if (!c) return;
    $("co-msg").textContent = "";
    $("co-msg").classList.remove("ok");
    $("co-confirm-text").textContent = `Delete #${c.name} and everything in it? This can't be undone.`;
    $("co-confirm").classList.remove("hidden");
};
$("co-confirm-cancel").onclick = () => $("co-confirm").classList.add("hidden");
$("co-confirm-delete").onclick = async () => {
    const c = coChannel;
    if (!c) return;
    const btns = $("co-confirm").querySelectorAll("button");
    btns.forEach((b) => (b.disabled = true));
    try {
        await go.deleteChannel(c.id);
        // The delete event updates the list (and this device may miss it
        // while reconnecting), so do it here too.
        state.channels = state.channels.filter((x) => x.id !== c.id);
        closeChannelOpts();
        if (state.current === c.id) openChannel("main");
        else renderSidebar();
    } catch (err) {
        btns.forEach((b) => (b.disabled = false));
        $("co-msg").textContent = errText(err);
    }
};

$("archived-unarchive").onclick = async () => {
    const c = state.channels.find((x) => x.id === state.current);
    if (!c) return;
    $("archived-unarchive").disabled = true;
    await setArchived(c, false);
    $("archived-unarchive").disabled = false;
};

on("chat:agents", async (ev) => {
    state.agents = ev.data || [];
    renderAgentSelect();
    renderSidebar();
    recolorMessages();
    if (!$("agent-modal").classList.contains("hidden")) renderAgentList();
    // Deleting an agent can change channels' default agent: reload them.
    try {
        const st = await go.status();
        state.channels = st.channels || state.channels;
        renderSidebar();
        const c = state.channels.find((x) => x.id === state.current);
        if (c && c.kind === "channel") {
            $("chat-hint").textContent = c.defaultAgent ? `@${c.defaultAgent} answers when nobody is mentioned` : "@mention an agent to get an answer";
        }
    } catch { /* the next reload will show it */ }
});

on("chat:notice", (ev) => {
    const m = ev.data;
    const list = targetList(m.channelId, m.threadRootId);
    if (list) {
        list.appendChild(messageEl(m, false));
        scrollDown(list);
    } else if (m.channelId) {
        markUnread(m.channelId);
    } else {
        showBanner(m.text);
    }
});

// A tool call waits for you: show a card inside the agent's reply.
function addApprovalCard(run, a) {
    if ($(`approval-${a.id}`)) return;
    const card = DETAIL_CARDS[a.tool] ? detailApprovalCard(a, DETAIL_CARDS[a.tool])
        : AGENT_CHANGE_TOOLS.includes(a.tool) ? agentApprovalCard(a)
        : SKILL_ROUTINE_TOOLS.includes(a.tool) ? specApprovalCard(a) : toolApprovalCard(a);
    card.dataset.agent = a.agent;
    card.dataset.tool = a.tool;
    run.el.insertBefore(card, run.body);
    watchApproval(card);
    // The card sits above the agent's text, which may be long: bring the
    // card itself into view (scrolling to the bottom would hide it).
    if (run.el.isConnected) card.scrollIntoView({block: "nearest"});
}

// ---------- approval dock ----------
// An approval card can be out of view (above a long reply, or scrolled
// away). While one is waiting and not on screen, a bar above the composer
// says so; "Show" scrolls to the card.

const offscreen = new Set(); // waiting cards that are not on screen
const cardSeen = "IntersectionObserver" in window ? new IntersectionObserver((entries) => {
    for (const e of entries) {
        if (e.isIntersecting) offscreen.delete(e.target); else offscreen.add(e.target);
    }
    updateDock();
}) : null;

function watchApproval(card) {
    offscreen.add(card); // until the observer says otherwise
    cardSeen?.observe(card);
    updateDock();
}

function updateDock() {
    const dock = $("approval-dock");
    const waiting = [...offscreen].filter((c) => c.isConnected && !c.classList.contains("done"));
    for (const c of offscreen) if (!c.isConnected || c.classList.contains("done")) { offscreen.delete(c); cardSeen?.unobserve(c); }
    if (!waiting.length) {
        dock.classList.add("hidden");
        return;
    }
    const first = waiting[0];
    const what = waiting.length === 1
        ? `<b>@${esc(first.dataset.agent || "?")}</b> is waiting for your OK to use <b>${esc(toolName(first.dataset.tool || ""))}</b>`
        : `<b>${waiting.length}</b> tool calls are waiting for your OK`;
    dock.innerHTML = `${icon("approval")}<span>${what}</span><button type="button" class="small">Show</button>`;
    dock.querySelector("button").onclick = () => {
        first.scrollIntoView({block: "center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth"});
        first.classList.remove("flash");
        void first.offsetWidth; // restart the animation
        first.classList.add("flash");
    };
    dock.classList.remove("hidden");
}

on("run:approval", (ev) => {
    const a = ev.data;
    const run = state.runs.get(a.runId);
    if (run) {
        addApprovalCard(run, a);
    } else {
        showBanner(`@${a.agent} wants to run ${a.tool} in another channel.`);
    }
    if (!targetList(a.channelId, a.threadRootId || "")) markUnread(a.channelId);
});

// Tools whose card shows the server's description of the change (detail)
// and asks every time, so there are no "Always" buttons.
const DETAIL_CARDS = {
    "builtin__fix_issue": {cls: "fix-approval", head: "wants to repair Gotong", yes: "Repair", arg: "fix",
        hint: `The files it changes are backed up first. You can undo it: ask the agent, or run <code>gotong-server doctor -undo</code>.`},
    "builtin__install_skills": {cls: "install-approval", head: "wants to install skills", yes: "Install", arg: "source",
        hint: "Skills are instructions your agents follow. Install only from sources you trust, and read the warnings."},
};

function detailApprovalCard(a, kind) {
    let what = "";
    try { what = JSON.parse(a.args || "{}")[kind.arg] || ""; } catch { /* shown raw below */ }
    const card = document.createElement("div");
    card.className = `approval ${kind.cls}`;
    card.id = `approval-${a.id}`;
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span><b>@${esc(a.agent)}</b> ${esc(kind.head)}</span></div>
        <p class="fix-detail"></p>
        <p class="hint">${kind.hint}</p>
        <div class="buttons">
            <button class="allow" data-allow="1">${esc(kind.yes)}</button>
            <button class="deny" data-allow="0">Deny</button>
        </div>`;
    card.querySelector(".fix-detail").textContent = a.detail || `${kind.yes}: ${what || a.args}`;
    for (const b of card.querySelectorAll("button")) {
        b.onclick = async () => {
            card.querySelectorAll("button").forEach((x) => (x.disabled = true));
            try {
                await go.resolveApproval(a.id, b.dataset.allow === "1", false);
            } catch (err) {
                showBanner(errText(err));
            }
        };
    }
    return card;
}

function toolApprovalCard(a) {
    const card = document.createElement("div");
    card.className = "approval";
    card.id = `approval-${a.id}`;
    const src = toolSource(a.tool);
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span><b>@${esc(a.agent)}</b> wants to use
        <b title="${esc(a.tool)}">${esc(toolName(a.tool))}</b>${src ? ` <span class="hint">(${esc(src)})</span>` : ""}</span></div>
        <pre>${esc(a.args || "{}")}</pre>
        <div class="buttons">
            <button class="allow" data-allow="1">Allow once</button>
            <button data-allow="1" data-always="1">Always allow</button>
            <button class="deny" data-allow="0">Deny</button>
            <button data-allow="0" data-always="1">Always deny</button>
        </div>`;
    for (const b of card.querySelectorAll("button")) {
        b.onclick = async () => {
            card.querySelectorAll("button").forEach((x) => (x.disabled = true));
            try {
                await go.resolveApproval(a.id, b.dataset.allow === "1", !!b.dataset.always);
            } catch (err) {
                showBanner(errText(err));
            }
        };
    }
    return card;
}

// ---------- agents built by an agent ----------

// Tools only agents with "Can build agents" get; they are not listed in
// the per-tool settings (the "Can build agents" switch controls them).
const BUILDER_TOOLS = ["builtin__agent_design_guide", "builtin__list_models", "builtin__list_agents",
    "builtin__list_tools", "builtin__create_agent", "builtin__update_agent",
    "builtin__list_skills", "builtin__create_skill", "builtin__update_skill",
    "builtin__list_routines", "builtin__create_routine", "builtin__update_routine",
    "builtin__diagnose", "builtin__fix_issue", "builtin__install_skills"];
const SKILL_ROUTINE_TOOLS = ["builtin__create_skill", "builtin__update_skill", "builtin__create_routine", "builtin__update_routine"];
const AGENT_CHANGE_TOOLS = ["builtin__create_agent", "builtin__update_agent"];
// Built-in tools that ask first unless set otherwise; keep in sync with
// askFirstBuiltins in core/agent/agent.go.
const ASK_FIRST_BUILTINS = ["builtin__run_go", "builtin__claude_code", "builtin__write_file",
    "builtin__edit_file", "builtin__delete_file", "builtin__remember"];
const defaultPolicy = (t) => t.startsWith("builtin__") && !ASK_FIRST_BUILTINS.includes(t) ? "auto" : "ask";

// agentFromSpec turns create_agent / update_agent arguments into an agent
// as the editor knows it, on top of base (the current agent for updates).
// It mirrors core/app/builder.go.
function agentFromSpec(spec, base, isNew) {
    const ag = {...base, toolPolicy: {...(base.toolPolicy || {})}};
    if (isNew) Object.assign(ag, {handle: String(spec.handle || "").replace(/^@/, "").toLowerCase(), useTools: true});
    const set = (key, field) => { if (spec[key] !== undefined) ag[field] = spec[key]; };
    set("name", "name"); set("instructions", "systemPrompt"); set("model", "model"); set("fallbacks", "fallbacks");
    set("use_tools", "useTools"); set("skills", "skills"); set("max_steps", "maxSteps"); set("temperature", "temperature");
    set("color", "color"); set("max_cost_usd", "maxCostUsd"); set("max_minutes", "maxMinutes"); set("repeat_limit", "repeatLimit");
    if (spec.mcp_tools !== undefined || isNew) {
        const want = new Set(spec.mcp_tools || []);
        for (const t of state.tools) {
            if (t.startsWith("builtin__")) continue;
            ag.toolPolicy[t] = !want.has(t) ? "deny" : base.toolPolicy?.[t] === "auto" ? "auto" : "ask";
        }
    }
    return ag;
}

function modelText(id) {
    const m = (state.models || []).find((x) => x.id === id);
    if (!id) return "";
    if (!m) return id;
    return isLocalID(id) ? `${id} (local)` : `${id} · $${m.promptPerM.toFixed(2)} in / $${m.completionPerM.toFixed(2)} out per million tokens`;
}

function agentRows(ag) {
    const mcp = Object.entries(ag.toolPolicy || {}).filter(([t, p]) => !t.startsWith("builtin__") && !t.endsWith("__*") && p !== "deny")
        .map(([t, p]) => toolName(t) + (p === "auto" ? " (runs without asking)" : ""));
    return [
        ["Agent", `@${ag.handle || "?"}${ag.name ? " · " + ag.name : ""}`],
        ["Model", modelText(ag.model)],
        ["Backup models", (ag.fallbacks || []).join(", ") || "none"],
        ["Tools", !ag.useTools ? "no tools" : mcp.length ? "built-in, " + mcp.join(", ") + " (ask you first)" : "built-in only"],
        ["Skills", (ag.skills || []).join(", ") || "none"],
        ["Limits per reply", limitsText(ag)],
        ["Temperature", ag.temperature ?? "model default"],
        ["Instructions", ag.systemPrompt || ""],
    ];
}

// limitsText describes an agent's limits for one reply in a line.
function limitsText(ag) {
    const parts = [`${ag.maxSteps || 8} steps`];
    if (ag.maxCostUsd > 0) parts.push(`$${ag.maxCostUsd}`);
    if (ag.maxMinutes > 0) parts.push(`${ag.maxMinutes} min`);
    const r = ag.repeatLimit || 0;
    parts.push(r < 0 ? "no repeat limit" : `stops after ${(r || 3) + 2} same tool calls`);
    return parts.join(", ");
}

function setLimitFields(ag) {
    $("af-steps").value = ag.maxSteps || "";
    $("af-cost").value = ag.maxCostUsd || "";
    $("af-minutes").value = ag.maxMinutes || "";
    const r = String(ag.repeatLimit || 0);
    const sel = $("af-repeat");
    if (![...sel.options].some((o) => o.value === r)) sel.add(new Option(`Stop after ${Number(r) + 2}`, r));
    sel.value = r;
}

// A create/update card: a readable preview instead of raw JSON, with
// Create / Open in editor / Deny. These tools ask every time, so there is
// no "Always allow".
function agentApprovalCard(a) {
    let spec = {};
    try { spec = JSON.parse(a.args || "{}"); } catch { /* shown as raw text below */ }
    const isNew = a.tool === "builtin__create_agent";
    const handle = String(spec.handle || "").replace(/^@/, "").toLowerCase();
    const base = isNew ? {} : state.agents.find((x) => x.handle === handle) || {handle};
    const ag = agentFromSpec(spec, base, isNew);
    const card = document.createElement("div");
    card.className = "approval";
    card.id = `approval-${a.id}`;
    const render = () => {
        const now = agentRows(ag);
        const before = isNew ? null : agentRows(base);
        const rows = now.map(([label, val], i) => {
            const old = before?.[i][1];
            if (before && String(old) === String(val) && label !== "Agent") return "";
            const v = label === "Instructions" ? `<pre>${esc(String(val))}</pre>` : esc(String(val));
            const o = before && label !== "Agent" ? (label === "Instructions" ? `<pre class="old">${esc(String(old))}</pre>` : `<span class="old">${esc(String(old))}</span> → `) : "";
            return `<dt>${esc(label)}</dt><dd>${o}${v}</dd>`;
        }).join("");
        card.querySelector(".agent-preview").innerHTML = rows || `<dt></dt><dd>No changes.</dd>`;
    };
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span><b>@${esc(a.agent)}</b> wants to
        ${isNew ? "create a new agent" : `change <b>@${esc(handle)}</b>`}</span></div>
        <dl class="agent-preview"></dl>
        ${a.args && !Object.keys(spec).length ? `<pre>${esc(a.args)}</pre>` : ""}
        <div class="buttons">
            <button class="allow" data-act="allow">${isNew ? "Create" : "Save changes"}</button>
            <button data-act="edit">Open in editor</button>
            <button class="deny" data-act="deny">Deny</button>
        </div>`;
    render();
    loadModels().then(render).catch(() => {}); // prices, when the list arrives
    for (const b of card.querySelectorAll("button")) {
        b.onclick = async () => {
            card.querySelectorAll("button").forEach((x) => (x.disabled = true));
            try {
                if (b.dataset.act === "edit") card.dataset.edited = "1";
                await go.resolveApproval(a.id, b.dataset.act === "allow", false);
                if (b.dataset.act === "edit") await openAgentDraft(ag, isNew, a.agent);
            } catch (err) {
                showBanner(errText(err));
            }
        };
    }
    return card;
}

// A create/update card for a skill or a routine: what will be saved, as
// labelled rows (for an update: only what changes, old → new). The server
// checked the call before this card, and saves it only after Allow.
function specApprovalCard(a) {
    let spec = {};
    try { spec = JSON.parse(a.args || "{}"); } catch { /* raw text below */ }
    const isSkill = a.tool.includes("_skill");
    const isNew = a.tool.includes("__create_");
    const what = isSkill ? "skill" : "scheduled task";
    const target = isSkill ? spec.name : spec.routine;
    const handles = (xs) => (xs || []).map((h) => "@" + String(h).replace(/^@/, "")).join(", ") || "no agent";
    const rows = isSkill ? [
        ["Name", spec.new_name ?? (isNew ? spec.name : undefined)],
        ["When to use", spec.description],
        ["Used by", spec.agents === undefined ? undefined : handles(spec.agents)],
        ["Instructions", spec.instructions],
    ] : [
        ["Name", spec.name],
        ["Agent", spec.agent === undefined ? undefined : "@" + String(spec.agent).replace(/^@/, "")],
        ["Posts in", spec.channel === undefined ? (isNew ? "#main" : undefined) : "#" + String(spec.channel).replace(/^#/, "")],
        ["Runs", spec.schedule],
        ["On", spec.enabled === undefined ? (isNew ? "yes" : undefined) : spec.enabled ? "yes" : "no, paused"],
        ["Prompt", spec.prompt],
    ];
    const long = ["Instructions", "Prompt"];
    const shown = rows.filter(([, v]) => v !== undefined && v !== null);
    // For a change: the value it had, when this app knows it.
    const cur = isNew ? null : isSkill ? skills.find((k) => k.name === String(target || "").toLowerCase())
        : routines.find((r) => r.id === target || r.name.toLowerCase() === String(target || "").toLowerCase());
    const before = !cur ? {} : isSkill ? {"Name": cur.name, "When to use": cur.description, "Used by": handles(cur.agents), "Instructions": cur.instructions}
        : {"Name": cur.name, "Agent": "@" + cur.agent, "Runs": cur.schedule, "On": cur.enabled ? "yes" : "no, paused", "Prompt": cur.prompt,
            "Posts in": channelLabel(state.channels.find((c) => c.id === cur.channelId) || {kind: "channel", name: cur.channelId}).replace("# ", "#")};
    const oldOf = (k, v) => before[k] === undefined || String(before[k]) === String(v) ? ""
        : long.includes(k) ? `<pre class="old">${esc(String(before[k]))}</pre>` : `<span class="old">${esc(String(before[k]))}</span> → `;
    const card = document.createElement("div");
    card.className = "approval";
    card.id = `approval-${a.id}`;
    const head = isNew ? `create a ${what}` : `change the ${what} <b>${esc(target || "?")}</b>`;
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span><b>@${esc(a.agent)}</b> wants to ${head}</span></div>
        <dl class="agent-preview">${shown.map(([k, v]) =>
            `<dt>${esc(k)}</dt><dd>${oldOf(k, v)}${long.includes(k) ? `<pre>${esc(String(v))}</pre>` : esc(String(v))}</dd>`).join("") ||
            "<dt></dt><dd>No changes.</dd>"}</dl>
        ${a.args && !Object.keys(spec).length ? `<pre>${esc(a.args)}</pre>` : ""}
        <div class="buttons">
            <button class="allow" data-act="allow">${isNew ? "Create" : "Save changes"}</button>
            <button class="deny" data-act="deny">Deny</button>
        </div>`;
    for (const b of card.querySelectorAll("button")) {
        b.onclick = async () => {
            card.querySelectorAll("button").forEach((x) => (x.disabled = true));
            try {
                await go.resolveApproval(a.id, b.dataset.act === "allow", false);
            } catch (err) {
                card.querySelectorAll("button").forEach((x) => (x.disabled = false));
                showBanner(errText(err));
            }
        };
    }
    return card;
}

// openAgentDraft opens the agent editor filled with an agent's proposal,
// so you can change it before saving yourself.
let draftExtra = {}; // draft fields the editor has no input for (skills)
async function openAgentDraft(ag, isNew, by) {
    $("agent-modal").classList.remove("hidden");
    await editAgent(isNew ? "" : ag.handle);
    loadModels().then(showModelInfo).catch(() => {});
    if (isNew) $("af-handle").value = ag.handle || "";
    $("af-name").value = ag.name || "";
    renderColors(ag.color || "");
    $("af-model").value = ag.model || "";
    $("af-prompt").value = ag.systemPrompt || "";
    setLimitFields(ag);
    $("af-temp").value = ag.temperature ?? "";
    $("af-tools").checked = !!ag.useTools;
    $("af-fallbacks").value = (ag.fallbacks || []).join(", ");
    renderPolicies(ag.toolPolicy || {});
    if (isNew && (ag.skills || []).length) draftExtra = {skills: ag.skills};
    showModelInfo();
    $("af-error").textContent = `Draft from @${by}. Check it, then Save.`;
}

// "Help me write this": open a DM with an agent that can build agents,
// with a message about the agent you are editing.
$("af-help").onclick = async () => {
    const builder = state.agents.find((x) => x.canBuildAgents && x.handle !== editing);
    if (!builder) {
        $("af-error").textContent = state.agents.some((x) => x.canBuildAgents)
            ? "An agent can't change itself. Turn on \u201cCan build agents\u201d for another agent, or edit this one here."
            : "No agent can build agents yet. Turn on \u201cCan build agents\u201d for one (for example @assistant) and Save.";
        return;
    }
    const lines = [];
    const add = (label, v) => { if (v) lines.push(`${label}: ${v}`); };
    add("Handle", $("af-handle").value.trim());
    add("Name", $("af-name").value.trim());
    add("Model", $("af-model").value.trim());
    add("Instructions so far", $("af-prompt").value.trim());
    const text = (editing ? `Help me improve @${editing}.` : "Help me create a new agent.") +
        (lines.length ? " Here is what I have:\n" + lines.join("\n") : " Ask me what you need to know.");
    for (const p of modelPickers) p.hide();
    $("agent-modal").classList.add("hidden");
    await openChannel(`dm-${builder.handle}`);
    const input = $("composer").querySelector("textarea");
    input.value = text;
    input.dispatchEvent(new Event("input"));
    input.focus();
};

on("run:approval-done", (ev) => {
    const d = ev.data;
    const card = $(`approval-${d.id}`);
    if (!card) return;
    card.classList.add("done");
    const label = card.dataset.edited && !d.allowed ? "Opened in the agent editor" : {user: d.allowed ? "Allowed" : "Denied", always: d.allowed ? "Always allowed" : "Always denied",
        timeout: "No answer in time: denied", cancelled: "Cancelled"}[d.reason] || "Answered";
    card.querySelector(".buttons").outerHTML = `<div>${label}</div>`;
    updateDock();
});

on("chat:message", (ev) => {
    const m = ev.data;
    if (m.authorType === "agent" || m.authorType === "system") return; // those arrive with run:end / chat:notice
    const list = targetList(m.channelId, m.threadRootId);
    if (list) {
        list.appendChild(messageEl(m, !m.threadRootId));
        scrollDown(list);
    }
    // Your own messages (from another device too) are never unread.
    if (m.threadRootId) bumpReplies(m.threadRootId);
});

// A message you sent while an agent was working went to that agent, which
// reads it before its next step (no new turn starts).
on("run:steer", (ev) => {
    for (const box of [$("messages"), $("thread-messages")]) {
        const el = box.querySelector(`.msg[data-id="${CSS.escape(ev.messageId)}"]`);
        if (!el || el.querySelector(".steer-note")) continue;
        const note = document.createElement("div");
        note.className = "steer-note";
        note.textContent = `Sent to @${ev.agent} while it was working; it reads this before its next step.`;
        el.querySelector(".body")?.after(note);
    }
});

// startRun draws a working agent (from run:start, or from ActiveRuns
// when this app missed the start).
function startRun(r) {
    const el = messageEl({authorType: "agent", author: r.agent, text: "", status: "running"}, false);
    const stop = document.createElement("button");
    stop.className = "stop";
    stop.textContent = "Stop";
    stop.onclick = () => go.cancel(r.runId);
    el.querySelector(".meta").appendChild(stop);
    const run = {channelId: r.channelId, threadRootId: r.threadRootId || "", agent: r.agent, el, body: el.querySelector(".body"), text: "", tools: new Map()};
    state.runs.set(r.runId, run);
    const list = targetList(run.channelId, run.threadRootId);
    if (list) {
        list.appendChild(el);
        scrollDown(list);
    }
    return run;
}

on("run:start", (ev) => { startRun(ev.data); });

// syncRuns makes the working agents shown for channel id match the
// server's list: it adds runs this app missed and drops runs whose end it
// missed (their reply is in the history that was just loaded).
function syncRuns(id, active) {
    const live = new Set(active.map((r) => r.runId));
    for (const [runId, run] of state.runs) {
        if (run.channelId === id && !live.has(runId)) {
            run.el.remove();
            state.runs.delete(runId);
        }
    }
    for (const r of active) {
        if (state.runs.has(r.runId)) continue;
        const run = startRun(r);
        run.text = r.text || "";
        if (run.text) run.body.innerHTML = render(run.text) + '<span class="cursor">▍</span>';
        for (const t of r.tools || []) drawTool(run, t);
        for (const a of r.approvals || []) addApprovalCard(run, a);
    }
}

on("run:delta", (ev) => {
    const run = state.runs.get(ev.data.runId);
    if (!run || !ev.data.text) return;
    run.text += ev.data.text;
    run.body.innerHTML = render(run.text) + '<span class="cursor">▍</span>';
    scrollIfShown(run);
});

on("run:tool", (ev) => {
    const t = ev.data;
    const run = state.runs.get(t.runId);
    if (!run) return;
    drawTool(run, t);
});

function drawTool(run, t) {
    let card = run.tools.get(t.callId);
    if (!card) {
        card = document.createElement("details");
        if (run.text.trim()) {
            // Keep the order of the work: the text so far stays above this
            // tool, and what the agent writes next goes below it.
            run.body.innerHTML = render(run.text);
            run.body.classList.add("step-text");
            const next = document.createElement("div");
            next.className = "body";
            run.body.after(card);
            card.after(next);
            run.body = next;
            run.text = "";
        } else {
            run.el.insertBefore(card, run.body);
        }
        run.tools.set(t.callId, card);
    }
    const label = t.phase === "start" ? "Running…" : (t.isError ? "Failed" : "Done");
    card.className = `tool ${t.phase === "end" ? (t.isError ? "err" : "ok") : ""}`;
    card.innerHTML = `<summary title="${esc(t.tool)}">${icon("tool")}<span>${esc(toolName(t.tool))}</span><span class="tool-state">${label}</span></summary>
        <pre>Input: ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}`;
    scrollIfShown(run);
}

on("run:end", (ev) => {
    const e = ev.data;
    const run = state.runs.get(e.runId);
    if (!run) return;
    state.runs.delete(e.runId);
    run.el.querySelector(".stop")?.remove();
    run.el.classList.remove("running");
    run.body.innerHTML = render(e.message ? e.message.text : run.text);
    if (e.message && YOU_RE.test(e.message.text || "")) run.el.classList.add("asks-you");
    if (e.message) {
        run.el.dataset.id = e.message.id;
        if (!run.el.querySelector(".msg-time")) run.el.querySelector(".meta .who")?.insertAdjacentHTML("afterend", timeHTML(e.message.createdAt));
        // Now it has an ID: React and Pin.
        if (!run.el.querySelector(".msg-actions") && !isArchived(e.message.channelId)) addMsgActions(run.el, e.message);
    }
    if (e.message?.limit) addContinue(run.el, e.message);
    if (e.status !== "done") {
        run.el.classList.add(e.status);
        if (e.error) run.body.innerHTML += `<div class="error">${esc(e.error)}</div>`;
        if (e.status === "failed" && e.error && state.agents.some((x) => x.canBuildAgents)) {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "diagnose-btn";
            btn.textContent = "Diagnose";
            btn.onclick = () => askDiagnose(`@${run.agent} stopped with this error:\n${e.error}\nFind the cause and tell me how to fix it.`, run.agent);
            run.body.appendChild(btn);
        }
    }
    const u = e.usage || {};
    state.cost += u.cost || 0;
    run.el.querySelector(".meta").insertAdjacentHTML("beforeend",
        `<span class="usage">${e.steps} step(s) · ${u.total_tokens || 0} tok · $${(u.cost || 0).toFixed(5)}</span>`);
    $("cost").textContent = `session $${state.cost.toFixed(4)}`;

    if (run.threadRootId) {
        if (e.message) bumpReplies(run.threadRootId);
    } else if (e.message) {
        addThreadLinks(run.el, e.message); // a finished top-level reply can start a thread
    }
    // Every agent message counts, thread replies too (like the server).
    if (e.message && e.message.status !== "deleted") markUnread(run.channelId);
    if (e.message && !isArchived(e.message.channelId)) addEndReact(run.el, e.message);
    scrollIfShown(run);
});

function scrollIfShown(run) {
    const list = targetList(run.channelId, run.threadRootId);
    if (list && run.el.parentElement === list) scrollDown(list);
}

// ---------- dates ----------

const hm = (d) => d.toLocaleTimeString([], {hour: "2-digit", minute: "2-digit"});
const dayDiff = (d) => {
    const a = new Date(d), b = new Date();
    a.setHours(0, 0, 0, 0);
    b.setHours(0, 0, 0, 0);
    return Math.round((a - b) / 86400000);
};

// shortWhen is a message time: "14:05", "Yesterday 14:05", "10 Dec, 14:05",
// or "10 Dec 2025" for an older year.
function shortWhen(d) {
    const diff = dayDiff(d);
    if (diff === 0) return hm(d);
    if (diff === -1) return `Yesterday ${hm(d)}`;
    if (d.getFullYear() === new Date().getFullYear()) return `${d.toLocaleDateString([], {day: "numeric", month: "short"})}, ${hm(d)}`;
    return d.toLocaleDateString([], {day: "numeric", month: "short", year: "numeric"});
}

// friendlyWhen is a time near now, past or future: "Today 07:23",
// "Tomorrow 07:23", "Yesterday 07:23", "Fri 12 Dec, 07:23".
function friendlyWhen(d) {
    const diff = dayDiff(d);
    const day = {0: "Today", 1: "Tomorrow", [-1]: "Yesterday"}[diff];
    if (day) return `${day} ${hm(d)}`;
    const opts = {weekday: "short", day: "numeric", month: "short"};
    if (d.getFullYear() !== new Date().getFullYear()) opts.year = "numeric";
    return `${d.toLocaleDateString([], opts)}, ${hm(d)}`;
}

function timeHTML(t) {
    if (!t || String(t).startsWith("0001")) return "";
    const at = new Date(t);
    return `<time class="msg-time" datetime="${esc(at.toISOString())}" title="${esc(at.toLocaleString())}">${esc(shortWhen(at))}</time>`;
}

// ---------- message elements ----------

// topLevel: show "Reply" / "N replies" links that open the thread panel.
function messageEl(m, topLevel) {
    const el = document.createElement("div");
    const status = m.status && m.status !== "done" ? m.status : "";
    el.className = `msg ${m.authorType} ${status}`;
    if (m.authorType === "agent") {
        el.dataset.author = m.author;
        el.classList.add(`c-${agentColor(m.author)}`);
    }
    if (m.id) el.dataset.id = m.id;
    const who = {
        user: esc("you"), system: esc("Gotong"),
        routine: `${icon("routine")}${esc(m.author)}`, webhook: `${icon("webhook")}${esc(m.author)}`,
    }[m.authorType] ?? esc(`@${m.author}`);
    const bot = m.authorType === "agent" ? botIcon(m.author) : m.authorType === "user" ? youIcon() : "";
    if (m.authorType === "agent" && YOU_RE.test(m.text || "")) el.classList.add("asks-you");
    el.innerHTML = `<div class="meta">${bot}<b class="who">${who}</b>${timeHTML(m.createdAt)}</div>` +
        (m.tools || []).map(toolLogCard).join("") +
        (m.status === "deleted" ? `<div class="body">This message was deleted.</div>`
            : `<div class="body">${render(m.text || "")}</div>` + filesHTML(m.files));
    wireFiles(el);
    if (m.editedAt && m.status !== "deleted") {
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="edited" title="Edited ${esc(new Date(m.editedAt).toLocaleString())}">edited</span>`);
    }
    const live = m.id && m.status !== "deleted" && m.authorType !== "system" && !isArchived(m.channelId);
    if (m.pinnedAt && m.status !== "deleted") {
        el.classList.add("pinned");
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="pinned-mark" title="Pinned ${esc(new Date(m.pinnedAt).toLocaleString())}">${icon("pin")}pinned</span>`);
    }
    if (m.reactions?.length && m.status !== "deleted") addReactions(el, m, live);
    if (live) addMsgActions(el, m);
    if (m.authorType === "agent" && m.limit) addContinue(el, m);
    if (topLevel && m.id && m.authorType !== "system") addThreadLinks(el, m);
    if (live) addEndReact(el, m);
    return el;
}

// addMsgActions: Pin on every message; Edit and Delete on yours. (The
// reaction smiley is at the end of the message: addEndReact.)
function addMsgActions(el, m) {
    const meta = el.querySelector(".meta");
    const btn = (act, ic, label) => `<button type="button" class="icon-btn" data-act="${act}" title="${label}" aria-label="${label}">${icon(ic)}</button>`;
    meta.insertAdjacentHTML("beforeend", `<span class="msg-actions">` +
        btn("pin", "pin", m.pinnedAt ? "Unpin" : "Pin to this channel") +
        (m.authorType === "user" ? btn("edit", "edit", "Edit message") + btn("delete", "trash", "Delete message") : "") +
        `</span>`);
    meta.querySelector('[data-act="pin"]').onclick = () => setPin(m, !m.pinnedAt);
    if (m.authorType === "user") {
        meta.querySelector('[data-act="edit"]').onclick = () => startEdit(el, m);
        meta.querySelector('[data-act="delete"]').onclick = () => confirmDelete(el, m);
    }
}

// ---------- reactions and pins ----------

// The reaction smiley sits at the END of a message, so a long reply needs no
// scrolling up: after its reactions, else next to "Reply in thread", else
// (a reply inside a thread) on a small row of its own.
function addEndReact(el, m) {
    if (el.querySelector(".react-end")) return;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "icon-btn react-end";
    b.dataset.act = "react";
    b.title = "Add a reaction";
    b.setAttribute("aria-label", "Add a reaction");
    b.innerHTML = icon("smile");
    b.onclick = (e) => openReactPicker(e.currentTarget, m);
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

const REACTIONS = ["👍", "👎", "❤️", "😂", "🎉", "👀", "✅", "🙏"];

function addReactions(el, m, live) {
    const box = document.createElement("div");
    box.className = "reactions";
    box.innerHTML = m.reactions.map((r) =>
        `<button type="button" class="reaction" data-r="${esc(r)}" title="${live ? "Your reaction: tap to remove" : "Your reaction"}"${live ? "" : " disabled"}>${esc(r)}</button>`).join("");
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
    if (reactPicker && !e.composedPath().includes(reactPicker) && !e.target.closest?.('[data-act="react"]')) closeReactPicker();
});
document.addEventListener("keydown", (e) => { if (e.key === "Escape") closeReactPicker(); });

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
async function loadPins() {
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
    $("pins-title").textContent = `Pinned in ${c ? channelLabel(c) : "this channel"}`;
    $("pins-list").innerHTML = pins.length ? pins.map((m) => {
        const who = m.authorType === "agent" ? `@${m.author}` : m.authorType === "user" ? "you" : m.author;
        return `<li data-id="${esc(m.id)}"><div class="pin-meta"><b>${esc(who)}</b>${timeHTML(m.createdAt)}</div>` +
            `<div class="pin-text">${esc(plainText(m.text).slice(0, 300))}</div>` +
            `<div class="row"><button type="button" class="small" data-act="show">Show</button>` +
            (isArchived(m.channelId) ? "" : `<button type="button" class="small secondary-btn" data-act="unpin">Unpin</button>`) + `</div></li>`;
    }).join("") : `<li class="empty">Nothing is pinned here.</li>`;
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
    box.innerHTML = `<textarea rows="2" aria-label="Edit message"></textarea>` +
        `<div class="row"><span class="hint">Enter saves · Esc cancels. Agents that already answered are not asked again.</span>` +
        `<button type="button" class="small secondary-btn" data-cancel>Cancel</button><button type="button" class="small" data-save>Save</button></div>`;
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
        else if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); save(); }
    });
}

function confirmDelete(el, m) {
    if (el.querySelector(".confirm-delete")) return;
    const box = document.createElement("div");
    box.className = "confirm-delete";
    box.innerHTML = `<span>Delete this message${m.files?.length ? " and its files" : ""}? This can't be undone.</span>` +
        `<button type="button" class="small secondary-btn" data-cancel>Cancel</button><button type="button" class="small danger" data-delete>Delete</button>`;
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

// addContinue puts a Continue button under a reply that stopped at a
// limit. One tap asks the same agent to go on, with a fresh budget. CSS
// shows it only while that reply is the last message.
function addContinue(el, m) {
    if (el.querySelector(".continue")) return;
    el.classList.add("limited");
    const b = document.createElement("button");
    b.type = "button";
    b.className = "continue small";
    b.textContent = "Continue";
    b.title = `Ask @${m.author} to continue where it stopped`;
    b.onclick = async () => {
        b.disabled = true;
        try {
            await go.send(m.channelId, m.threadRootId || "", `@${m.author} Continue where you stopped.`);
            b.remove();
        } catch (err) {
            b.disabled = false;
            showBanner(errText(err));
        }
    };
    const links = el.querySelector(".thread-links");
    if (links) el.insertBefore(b, links); else el.appendChild(b);
}

// A tool call saved with an agent's reply (shown after a reload; inputs and
// results are shortened by the server).
function toolLogCard(t) {
    return `<details class="tool ${t.failed ? "err" : "ok"}"><summary title="${esc(t.tool)}">${icon("tool")}` +
        `<span>${esc(toolName(t.tool))}</span><span class="tool-state">${t.failed ? "Failed" : "Done"}</span></summary>` +
        `<pre>Input: ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}</details>`;
}

function addThreadLinks(el, m) {
    if (el.querySelector(".thread-links")) return;
    const n = m.replyCount || 0;
    el.dataset.replies = n;
    el.insertAdjacentHTML("beforeend", `<div class="thread-links">
        <a class="replies ${n ? "" : "hidden"}">${n === 1 ? "1 reply" : `${n} replies`}</a>
        <a class="reply">Reply in thread</a></div>`);
    for (const a of el.querySelectorAll(".thread-links a")) a.onclick = () => openThread(m.id);
}

function scrollDown(list) {
    list.scrollTop = list.scrollHeight;
}

// Safe markdown for messages. Every piece of text is HTML-escaped before it
// is formatted. Blocks: code fences, headings, lists, tables, quotes, rules,
// paragraphs. Inline: `code`, links (http, https, mailto only), bare links,
// **bold**, *italic*, ~~struck~~, @mentions.
function render(text) {
    return String(text ?? "").split("```").map((p, i) => {
        if (i % 2 === 1) {
            return `<div class="code-block"><button type="button" class="code-copy" aria-label="Copy code" title="Copy">` +
                `${icon("copy")}<span>Copy</span></button>` +
                `<pre><code>${esc(p.replace(/^[a-zA-Z0-9_+-]*\n/, ""))}</code></pre></div>`;
        }
        return mdBlocks(p);
    }).join("");
}

// copyText puts text on the clipboard. navigator.clipboard needs a secure
// page (https, localhost); the old way covers the rest (a server reached by
// a plain http address).
async function copyText(text) {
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
        b.innerHTML = `${icon("check")}<span>Copied</span>`;
    } catch {
        label.textContent = "Can't copy";
    }
    clearTimeout(b._t);
    b._t = setTimeout(() => {
        b.classList.remove("done");
        b.innerHTML = `${icon("copy")}<span>Copy</span>`;
    }, 1600);
});

const MD_LIST = /^(\s*)([-*+]|\d{1,3}[.)])\s+(.*)$/;
const MD_TABLE_SEP = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

function mdBlocks(src) {
    const lines = src.split("\n");
    const out = [];
    let para = [];
    const flush = () => {
        if (para.length) out.push(`<p>${para.map(mdInline).join("<br>")}</p>`);
        para = [];
    };
    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        let m;
        if (!line.trim()) {
            flush();
        } else if ((m = line.match(/^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/))) {
            flush();
            // A real heading for screen readers, below the page's own
            // (level 2 sidebar sections): "#" is level 3, "##" level 4, …
            out.push(`<div class="md-h md-h${Math.min(m[1].length, 4)}" role="heading" aria-level="${Math.min(m[1].length + 2, 6)}">${mdInline(m[2])}</div>`);
        } else if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) {
            flush();
            out.push("<hr>");
        } else if (line.trim().startsWith("|") && MD_TABLE_SEP.test(lines[i + 1] || "")) {
            flush();
            const rows = [line];
            i += 2;
            while (i < lines.length && lines[i].trim().startsWith("|")) rows.push(lines[i++]);
            i--;
            out.push(mdTable(rows));
        } else if (/^\s{0,3}>/.test(line)) {
            flush();
            const quote = [];
            while (i < lines.length && /^\s{0,3}>/.test(lines[i])) quote.push(lines[i++].replace(/^\s{0,3}>\s?/, ""));
            i--;
            out.push(`<blockquote>${mdBlocks(quote.join("\n"))}</blockquote>`);
        } else if (MD_LIST.test(line)) {
            flush();
            const items = [];
            while (i < lines.length) {
                const l = lines[i];
                const lm = l.match(MD_LIST);
                if (lm) {
                    items.push({indent: lm[1].replace(/\t/g, "    ").length, ordered: /\d/.test(lm[2]), start: parseInt(lm[2], 10), parts: [lm[3]]});
                } else if (l.trim() && /^\s+/.test(l) && items.length) {
                    items[items.length - 1].parts.push(l.trim()); // a wrapped line of the item above
                } else {
                    break;
                }
                i++;
            }
            i--;
            out.push(mdList(items));
        } else {
            para.push(line);
        }
    }
    flush();
    return out.join("");
}

// mdList nests items by indent (2 or more spaces deeper = one level down).
function mdList(items) {
    let html = "";
    const stack = []; // {indent, tag}
    for (const it of items) {
        while (stack.length && it.indent < stack[stack.length - 1].indent) html += `</li></${stack.pop().tag}>`;
        const tag = it.ordered ? "ol" : "ul";
        let top = stack[stack.length - 1];
        if (top && it.indent < top.indent + 2 && top.tag !== tag) { // "1." list, then "-" list
            html += `</li></${stack.pop().tag}>`;
            top = stack[stack.length - 1]; // the new list opens in the same place
        }
        if (!top || it.indent >= top.indent + 2) {
            html += `<${tag}${it.ordered && it.start > 1 ? ` start="${it.start}"` : ""}>`;
            stack.push({indent: it.indent, tag});
        } else {
            html += "</li>";
        }
        html += `<li>${it.parts.map(mdInline).join("<br>")}`;
    }
    while (stack.length) html += `</li></${stack.pop().tag}>`;
    return html;
}

function mdTable(rows) {
    const cells = (r) => r.trim().replace(/^\||\|$/g, "").split("|").map((c) => mdInline(c.trim()));
    const head = cells(rows[0]);
    const body = rows.slice(1).map(cells);
    return `<div class="md-table"><table><thead><tr>${head.map((c) => `<th>${c}</th>`).join("")}</tr></thead>` +
        `<tbody>${body.map((r) => `<tr>${r.map((c) => `<td>${c}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`;
}

// shortURL shows a long link as host and the start of its path.
function shortURL(url) {
    const s = url.replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, "");
    return s.length > 48 ? s.slice(0, 45) + "…" : s;
}

const mdLink = (url, label) => `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer" title="${esc(url)}">${label}</a>`;

function mdInline(text) {
    // `code` first: nothing inside it is formatted.
    return String(text).split("`").map((seg, i, all) => {
        if (i % 2 === 1 && i < all.length - 1) return `<code>${esc(seg)}</code>`;
        const raw = i % 2 === 1 ? "`" + seg : seg; // a lone backtick stays as it is
        const keep = []; // finished links, put back at the end
        const hold = (html) => `\u0000${keep.push(html) - 1}\u0000`;
        let t = raw
            .replace(/\[([^\]\n]+)\]\(\s*((?:https?:\/\/|mailto:)[^\s)]+)\s*\)/g, (_, label, url) => hold(mdLink(url, esc(label))))
            .replace(/(^|[\s(])(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]'])/g, (_, pre, url) => pre + hold(mdLink(url, esc(shortURL(url)))));
        t = esc(t)
            .replace(/\*\*([^*\n]+)\*\*/g, "<b>$1</b>")
            .replace(/__([^_\n]+)__/g, "<b>$1</b>")
            .replace(/(^|[^\w*])\*([^*\s](?:[^*\n]*[^*\s])?)\*(?![\w*])/g, "$1<i>$2</i>")
            .replace(/(^|[^\w])_([^_\s](?:[^_\n]*[^_\s])?)_(?!\w)/g, "$1<i>$2</i>")
            .replace(/~~([^~\n]+)~~/g, "<s>$1</s>")
            .replace(/(^|\s)@([a-zA-Z0-9_-]+)/g, (_, pre, h) =>
                `${pre}<span class="mention${h.toLowerCase() === "you" ? " you" : ""}">@${h}</span>`);
        return t.replace(/\u0000(\d+)\u0000/g, (_, n) => keep[Number(n)]);
    }).join("");
}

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

function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) =>
        ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
}

// ---------- composers + @mention autocomplete ----------

const sendTo = (thread) => (text, files) => files.length
    ? go.sendFiles(state.current, thread(), text, files) : go.send(state.current, thread(), text);
// In a project channel a message starts a task: the agents answer in its
// thread, so open it.
setupComposer($("composer"), (text, files) => sendTo(() => "")(text, files).then((res) => {
    if (res?.thread) openThread(res.thread);
    return res;
}));
setupComposer($("thread-composer"), sendTo(() => state.thread));

// ---------- files in messages ----------

// MAX_FILE_MB matches the server (service.MaxFileBytes).
const MAX_FILE_MB = 10;
// Image types shown as pictures; anything else is a file chip (an SVG is
// never shown as a picture).
const IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
const fileCache = new Map(); // file id -> Promise of {name, type, data}

function getFileCached(id) {
    if (!fileCache.has(id)) {
        const p = go.getFile(id);
        p.catch(() => fileCache.delete(id)); // try again next time
        fileCache.set(id, p);
    }
    return fileCache.get(id);
}

function sizeText(n) {
    return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} bytes`;
}

function readBase64(file) {
    return new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
        r.onerror = () => reject(r.error || new Error("Can't read the file"));
        r.readAsDataURL(file);
    });
}

// setupAttachments adds files to a composer: the paperclip, paste and drop.
// Each file is uploaded at once and shown as a chip until the message goes.
function setupAttachments(form) {
    const box = form.querySelector(".attachments");
    const picker = form.querySelector(".file-input");
    let items = []; // {key, name, size, type, preview, id, state: "uploading"|"ready"|"error", error}
    let seq = 0;
    const draw = () => {
        box.classList.toggle("hidden", items.length === 0);
        box.innerHTML = items.map((it) => `<span class="att-chip ${it.state}" data-key="${it.key}" title="${esc(it.error || it.name)}">` +
            (it.preview ? `<img src="${it.preview}" alt=""/>` : icon("file")) +
            `<span class="att-name">${esc(it.name)}</span><span class="att-size">${
                it.state === "uploading" ? "Uploading…" : it.state === "error" ? "Can't send" : sizeText(it.size)}</span>` +
            `<button type="button" class="att-remove" title="Remove ${esc(it.name)}" aria-label="Remove ${esc(it.name)}">${icon("close")}</button></span>`).join("");
        for (const b of box.querySelectorAll(".att-remove")) {
            b.onclick = () => {
                const key = b.closest(".att-chip").dataset.key;
                items = items.filter((it) => String(it.key) !== key);
                draw();
            };
        }
    };
    const add = async (file) => {
        const it = {key: ++seq, name: file.name || "pasted image", size: file.size, type: file.type, state: "uploading"};
        items.push(it);
        draw();
        try {
            if (file.size > MAX_FILE_MB << 20) throw new Error(`Too big (at most ${MAX_FILE_MB} MB)`);
            const data = await readBase64(file);
            if (IMAGE_TYPES.has(file.type)) it.preview = `data:${file.type};base64,${data}`;
            draw();
            const ref = await go.uploadFile(it.name, data);
            Object.assign(it, {id: ref.id, name: ref.name, type: ref.type, state: "ready"});
        } catch (err) {
            Object.assign(it, {state: "error", error: errText(err)});
            showBanner(`${it.name}: ${it.error}`);
        }
        draw();
    };
    const addAll = (list) => { for (const f of list) add(f); };
    form.querySelector(".attach-btn").onclick = () => picker.click();
    picker.onchange = () => { addAll([...picker.files]); picker.value = ""; };
    form.querySelector("textarea").addEventListener("paste", (e) => {
        const list = [...(e.clipboardData?.files || [])];
        if (list.length) { e.preventDefault(); addAll(list); }
    });
    form.addEventListener("dragover", (e) => {
        if ([...(e.dataTransfer?.types || [])].includes("Files")) { e.preventDefault(); form.classList.add("drop"); }
    });
    form.addEventListener("dragleave", () => form.classList.remove("drop"));
    form.addEventListener("drop", (e) => {
        form.classList.remove("drop");
        const list = [...(e.dataTransfer?.files || [])];
        if (list.length) { e.preventDefault(); addAll(list); }
    });
    return {
        uploading: () => items.some((it) => it.state === "uploading"),
        ready: () => items.filter((it) => it.state === "ready").map((it) => it.id),
        // take empties the box (the message is on its way); restore puts the
        // files back when sending failed.
        take: () => { const t = items; items = []; draw(); return t; },
        restore: (t) => { items = t.concat(items); draw(); },
    };
}

// filesHTML shows a message's files: images as pictures (loaded from the
// server), other files as chips you can tap to save.
function filesHTML(files) {
    if (!files?.length) return "";
    return `<div class="msg-files">` + files.map((f) => IMAGE_TYPES.has(f.type)
        ? `<button type="button" class="att-img" data-file="${esc(f.id)}" title="${esc(f.name)}" aria-label="Open ${esc(f.name)}"><span class="att-loading">${esc(f.name)}</span></button>`
        : `<button type="button" class="att-file" data-file="${esc(f.id)}" title="Save ${esc(f.name)}">${icon("file")}` +
          `<span class="att-name">${esc(f.name)}</span><span class="att-size">${sizeText(f.size)}</span></button>`).join("") + `</div>`;
}

function wireFiles(el) {
    for (const b of el.querySelectorAll(".att-img")) {
        getFileCached(b.dataset.file).then((f) => {
            if (!IMAGE_TYPES.has(f.type)) return;
            b.innerHTML = `<img src="data:${f.type};base64,${f.data}" alt="${esc(f.name)}"/>`;
        }).catch(() => { b.querySelector(".att-loading").textContent = "Can't load the image"; });
        b.onclick = () => openViewer(b.dataset.file);
    }
    for (const b of el.querySelectorAll(".att-file")) b.onclick = () => saveFile(b.dataset.file);
}

// saveDownload saves a file on this device. write(put) calls put(base64)
// for each piece. The desktop web view ignores <a download> links, so there
// Go shows the normal Save window first and writes the pieces; the web app
// collects them and uses a download link. Returns where the file went on
// desktop, "" for the web app, or null if the Save window was cancelled.
async function saveDownload(name, write) {
    if (platform === "desktop") {
        const id = await local("SaveStart", name);
        if (!id) return null;
        try {
            await write((b64) => local("SaveWrite", id, b64));
            return await local("SaveEnd", id);
        } catch (err) {
            local("SaveCancel", id).catch(() => {});
            throw err;
        }
    }
    const parts = [];
    await write((b64) => { parts.push(b64ToBytes(b64)); });
    // Always a plain download: a file saved with its own type (text/html)
    // could open as a page inside the app on some browsers.
    const url = URL.createObjectURL(new Blob(parts, {type: "application/octet-stream"}));
    const a = Object.assign(document.createElement("a"), {href: url, download: name});
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
    return "";
}

function textToB64(text) {
    const bytes = new TextEncoder().encode(text);
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(bin);
}

const savedText = (path) => path ? `Saved to ${path}.` : "";

async function saveFile(id) {
    try {
        const f = await getFileCached(id);
        await saveDownload(f.name, async (put) => put(f.data));
    } catch (err) {
        showBanner(errText(err));
    }
}

async function openViewer(id) {
    try {
        const f = await getFileCached(id);
        if (!IMAGE_TYPES.has(f.type)) return saveFile(id);
        showInViewer(f, () => saveFile(id));
    } catch (err) {
        showBanner(errText(err));
    }
}

// TEXT_PREVIEW is how much of a text file the viewer shows (characters).
const TEXT_PREVIEW = 200000;

// showInViewer shows a picture, or a text file as plain text (never as a
// web page), big over the app. save is the Download button.
function showInViewer(f, save) {
    const img = IMAGE_TYPES.has(f.type);
    $("viewer-img").classList.toggle("hidden", !img);
    $("viewer-text").classList.toggle("hidden", img);
    if (img) {
        $("viewer-img").src = `data:${f.type};base64,${f.data}`;
        $("viewer-img").alt = f.name;
        $("viewer-text").textContent = "";
    } else {
        $("viewer-img").removeAttribute("src");
        let text = new TextDecoder().decode(b64ToBytes(f.data));
        if (text.length > TEXT_PREVIEW) {
            text = text.slice(0, TEXT_PREVIEW) + "\n\n… Only the start of this file is shown. Save it to see all of it.";
        }
        $("viewer-text").textContent = text;
        $("viewer-text").scrollTop = 0;
    }
    $("viewer-name").textContent = f.name;
    $("viewer-save").onclick = save;
    $("viewer").classList.remove("hidden");
}

function closeViewer() {
    $("viewer").classList.add("hidden");
    $("viewer-img").removeAttribute("src");
    $("viewer-text").textContent = "";
}
$("viewer-close").onclick = closeViewer;
$("viewer").onclick = (e) => { if (e.target.id === "viewer") closeViewer(); };
document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !$("viewer").classList.contains("hidden")) closeViewer();
});

function setupComposer(form, send) {
    const input = form.querySelector("textarea");
    const menu = form.querySelector(".mention-menu");
    const hideMenu = () => menu.classList.add("hidden");
    const autoGrow = () => {
        input.style.height = "auto";
        input.style.height = Math.min(input.scrollHeight, 200) + "px";
    };
    const complete = (handle) => {
        const pos = input.selectionStart;
        const before = input.value.slice(0, pos).replace(/@([a-zA-Z0-9_-]*)$/, `@${handle} `);
        input.value = before + input.value.slice(pos);
        input.selectionStart = input.selectionEnd = before.length;
        hideMenu();
        input.focus();
    };

    const files = setupAttachments(form);

    form.addEventListener("submit", async (e) => {
        e.preventDefault();
        const text = input.value.trim();
        if (files.uploading()) {
            showBanner("Wait until the files are uploaded.");
            return;
        }
        const ids = files.ready();
        if ((!text && !ids.length) || !state.current) return;
        input.value = "";
        autoGrow();
        hideMenu();
        const sent = files.take();
        try {
            await send(text, ids);
        } catch (err) {
            files.restore(sent);
            showBanner(errText(err));
        }
    });

    input.addEventListener("keydown", (e) => {
        if (!menu.classList.contains("hidden")) {
            const items = [...menu.querySelectorAll("div")];
            let i = items.findIndex((d) => d.classList.contains("sel"));
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                items[i]?.classList.remove("sel");
                i = (i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length;
                items[i].classList.add("sel");
                return;
            }
            if (e.key === "Enter" || e.key === "Tab") {
                e.preventDefault();
                complete(items[Math.max(i, 0)].dataset.handle);
                return;
            }
            if (e.key === "Escape") return hideMenu();
        }
        if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
            e.preventDefault();
            form.requestSubmit();
        }
    });

    input.addEventListener("input", () => {
        autoGrow();
        const m = input.value.slice(0, input.selectionStart).match(/(?:^|\s)@([a-zA-Z0-9_-]*)$/);
        if (!m) return hideMenu();
        const matches = state.agents.filter((a) => a.handle.startsWith(m[1].toLowerCase()));
        if (!matches.length) return hideMenu();
        menu.innerHTML = matches.map((a, i) =>
            `<div data-handle="${esc(a.handle)}" class="${i === 0 ? "sel" : ""}">${botIcon(a.handle)}<b>@${esc(a.handle)}</b> ${esc(a.name || "")}</div>`).join("");
        menu.querySelectorAll("div").forEach((d) =>
            d.addEventListener("mousedown", (ev) => { ev.preventDefault(); complete(d.dataset.handle); }));
        menu.classList.remove("hidden");
    });
}

init().catch((err) => showBanner(errText(err)));

// ---------- agent editor ----------

let editing = null; // handle being edited, or "" for a new agent
let modelsLoaded = false;
let modelsPromise = null; // the model list, loaded once (see forgetModels)

function loadModels() {
    modelsPromise ??= go.models().then((ms) => {
        state.models = ms || [];
        modelsLoaded = true;
        showModelInfo();
        return state.models;
    }).catch((err) => {
        modelsPromise = null; // try again next time
        throw err;
    });
    return modelsPromise;
}

const modelPickers = [
    attachModelPicker($("af-model"), {load: loadModels}),
    attachModelPicker($("af-fallbacks"), {load: loadModels, multi: true}),
    attachModelPicker($("ws-model"), {load: loadModels}),
];

// forgetModels makes the pickers load the list again (local models changed).
function forgetModels() {
    modelsPromise = null;
    modelsLoaded = false;
    for (const p of modelPickers) p.reload();
}

$("agents-btn").onclick = openAgentEditor;
$("agent-close").onclick = () => {
    for (const p of modelPickers) p.hide();
    $("agent-modal").classList.add("hidden");
};

async function openAgentEditor() {
    $("agent-modal").classList.remove("hidden");
    renderAgentList();
    editAgent(state.agents[0]?.handle ?? "");
    loadModels().catch((err) => ($("af-model-info").textContent = `(could not load models: ${errText(err)})`));
}

function renderAgentList() {
    $("agent-list").innerHTML = state.agents.map((a) =>
        `<li data-h="${esc(a.handle)}" class="${a.handle === editing ? "active" : ""}">${botIcon(a.handle)}@${esc(a.handle)}</li>`).join("") +
        `<li data-h="" class="new ${editing === "" ? "active" : ""}">+ New agent</li>`;
    for (const li of $("agent-list").querySelectorAll("li")) li.onclick = () => editAgent(li.dataset.h);
}

// A new agent starts with a cost limit for one reply (you can clear it).
const NEW_AGENT_COST = 0.5;

async function editAgent(handle) {
    editing = handle;
    renderAgentList();
    const a = state.agents.find((x) => x.handle === handle) ||
        {handle: "", name: "", model: await go.defaultModel(), systemPrompt: "", useTools: true, toolPolicy: {},
            maxCostUsd: NEW_AGENT_COST};
    $("af-handle").value = a.handle;
    $("af-handle").disabled = handle !== "";
    $("af-name").value = a.name || "";
    renderColors(a.color || "");
    $("af-model").value = a.model || "";
    $("af-prompt").value = a.systemPrompt || "";
    setLimitFields(a);
    $("af-temp").value = a.temperature ?? "";
    $("af-tools").checked = !!a.useTools;
    $("af-build").checked = !!a.canBuildAgents;
    $("af-alltools").checked = !!a.allTools;
    loadTelegram(handle);
    $("af-fallbacks").value = (a.fallbacks || []).join(", ");
    draftExtra = {};
    renderNotes(handle);
    renderDocs(handle);
    $("af-delete").classList.toggle("hidden", handle === "");
    $("af-activity").classList.toggle("hidden", handle === "");
    $("af-error").textContent = "";
    renderPolicies(a.toolPolicy || {});
    $("af-skills").innerHTML = a.handle && (a.skills || []).length
        ? `Skills: ${a.skills.map(esc).join(", ")}. Change them in Skills.`
        : a.handle ? "No skills yet. Give it some in Skills." : "";
    showModelInfo();
}

// ---------- agent editor → Telegram ----------

// Each agent can have its own Telegram bot; your private chat with it is
// the agent's DM. The token is sent once and never comes back.
let tgHandle = "", tgTimer = 0;
async function loadTelegram(handle) {
    clearTimeout(tgTimer);
    tgHandle = handle;
    $("af-tg-token").value = "";
    $("af-tg-msg").textContent = "";
    if (!handle) {
        $("af-tg").classList.add("hidden"); // after the agent is saved
        return;
    }
    try {
        showTelegram(await go.telegramStatus(handle));
        $("af-tg").classList.remove("hidden");
    } catch {
        $("af-tg").classList.add("hidden"); // an older server
    }
}

function showTelegram(st) {
    clearTimeout(tgTimer);
    const box = $("af-tg-status");
    const err = st.error ? `<span><span class="dot off"></span>${esc(st.error)}</span>` : "";
    if (!st.bot) {
        box.innerHTML = `<span><span class="dot idle"></span>No bot yet.</span>`;
    } else if (st.linked) {
        box.innerHTML = `<span><span class="dot on"></span>Linked to ${esc(st.name || "your account")} through @${esc(st.bot)}.</span>` + err;
    } else {
        box.innerHTML = `<span><span class="dot idle"></span>@${esc(st.bot)} is ready. Link your Telegram account:</span>` +
            (st.code ? `<span><a href="${esc(st.link)}" target="_blank" rel="noopener">Open @${esc(st.bot)} in Telegram</a> and tap Start, ` +
                `or send it this code: <span class="tg-code">${esc(st.code)}</span></span>` : "") + err;
        // Wait for the code to arrive, then show "Linked".
        tgTimer = setTimeout(async () => {
            if (!tgHandle || $("agent-modal").classList.contains("hidden")) return;
            try { showTelegram(await go.telegramStatus(tgHandle)); } catch { /* keep the last state */ }
        }, 3000);
    }
    $("af-tg-save").textContent = st.bot ? "Change token" : "Save token";
    $("af-tg-unlink").classList.toggle("hidden", !st.linked);
    $("af-tg-remove").classList.toggle("hidden", !st.bot);
}

async function telegramAction(fn, done) {
    $("af-tg-msg").textContent = "";
    try {
        showTelegram(await fn());
        if (done) done();
    } catch (err) {
        $("af-tg-msg").textContent = errText(err);
    }
}
$("af-tg-save").onclick = () => {
    const token = $("af-tg-token").value.trim();
    if (!token) {
        $("af-tg-msg").textContent = "Paste the bot token from BotFather first.";
        return;
    }
    telegramAction(() => go.setTelegramBot(tgHandle, token), () => { $("af-tg-token").value = ""; });
};
$("af-tg-token").addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
        e.preventDefault(); // not the agent form's Save
        $("af-tg-save").click();
    }
});
$("af-tg-unlink").onclick = () => telegramAction(() => go.unlinkTelegram(tgHandle));
// Remove asks once more on the button itself (a second tap within 4 s).
let tgRemoveAt = 0;
$("af-tg-remove").onclick = () => {
    const btn = $("af-tg-remove");
    if (Date.now() - tgRemoveAt > 4000) {
        tgRemoveAt = Date.now();
        btn.textContent = "Tap again to remove";
        setTimeout(() => { btn.textContent = "Remove bot"; }, 4000);
        return;
    }
    tgRemoveAt = 0;
    btn.textContent = "Remove bot";
    telegramAction(() => go.removeTelegramBot(tgHandle));
};

// Color swatches. A new agent starts with none picked: the server gives it
// the least used color.
function renderColors(current) {
    $("af-colors").innerHTML = COLORS.map((c) =>
        `<label class="swatch c-${c}" title="${c}"><input type="radio" name="af-color" value="${c}"${c === current ? " checked" : ""}/>` +
        `<span class="bot">${icon("agents", c)}</span></label>`).join("");
}

// Tools with Auto / Ask / Deny. Built-in tools default to Auto, others to Ask.
function renderPolicies(policy) {
    const box = $("af-policies");
    box.classList.toggle("hidden", !$("af-tools").checked || !state.tools.length);
    const select = (key, cur, label, extra = "") => {
        const opt = (v, text) => `<option value="${v}" ${cur === v ? "selected" : ""}>${text}</option>`;
        return `<select data-tool="${esc(key)}" aria-label="${esc(label)}"${extra}>
                ${opt("auto", "Run without asking")}${opt("ask", "Ask me first")}${opt("deny", "Never")}</select>`;
    };
    box.innerHTML = groupTools(state.tools.filter((t) => !BUILDER_TOOLS.includes(t))).map(([source, ids]) => {
        const builtin = ids[0].startsWith("builtin__");
        // "<server>__*": the setting for this server's tools without their
        // own setting, also for tools the server adds later.
        const wild = builtin ? "" : ids[0].slice(0, ids[0].indexOf("__")) + "__*";
        const ro = !builtin && readOnlyServers.has(serverOf(ids[0])) ? ' <span class="ro-label">read-only</span>' : "";
        const setAll = wild ? `<div class="pol pol-all"><span>Set all tools</span><select data-all="${esc(wild)}"><option value="">Choose…</option><option value="auto">Run without asking</option><option value="ask">Ask me first</option><option value="deny">Never</option></select></div>` : "";
        const head = `<div class="pol-source">${esc(source)}${ro}</div>` + setAll + (wild
            ? `<div class="pol pol-new"><span>New tools from this server</span>${select(wild, policy[wild] || "ask", "New tools from " + source, ' data-wild="1"')}</div>` : "");
        return head + ids.map((t) => {
            const cur = policy[t] || (wild && policy[wild]) || defaultPolicy(t);
            return `<div class="pol"><span title="${esc(t)}">${esc(toolName(t))}</span>${select(t, cur, toolName(t))}</div>`;
        }).join("");
    }).join("");
    // "Set all tools": sets every tool of that server (not "New tools from
    // this server"), then shows "Choose…" again.
    for (const all of box.querySelectorAll("select[data-all]")) {
        all.onchange = () => {
            if (!all.value) return;
            const prefix = all.dataset.all.replace(/__\*$/, "__");
            for (const sel of box.querySelectorAll("select[data-tool]:not([data-wild])")) {
                if (sel.dataset.tool.startsWith(prefix)) sel.value = all.value;
            }
            all.value = "";
        };
    }
}

$("af-tools").onchange = () => $("af-policies").classList.toggle("hidden", !$("af-tools").checked || !state.tools.length);
$("af-model").oninput = showModelInfo;

function showModelInfo() {
    const m = (state.models || []).find((x) => x.id === $("af-model").value.trim());
    const id = $("af-model").value.trim();
    $("af-model-info").textContent = m && isLocalID(id)
        ? `${m.name} · runs on your local model server; check that it supports tools if this agent uses them`
        : m ? `${m.name} · $${m.promptPerM.toFixed(2)} in / $${m.completionPerM.toFixed(2)} out per million tokens · supports tools`
        : isLocalID(id) ? "(a local model; set its server in Settings → Local models)"
        : (modelsLoaded && id ? "(not in OpenRouter's list of tool-capable models)" : "");
}

$("agent-form").onsubmit = async (e) => {
    e.preventDefault();
    const isNew = editing === "";
    const old = state.agents.find((x) => x.handle === editing) || {};
    const policy = {};
    const wilds = {};
    for (const sel of $("af-policies").querySelectorAll("select[data-wild]")) {
        if (sel.value !== "ask") policy[sel.dataset.tool] = wilds[sel.dataset.tool] = sel.value;
    }
    for (const sel of $("af-policies").querySelectorAll("select[data-tool]:not([data-wild])")) {
        const t = sel.dataset.tool;
        const def = defaultPolicy(t);
        // With a server setting, each tool keeps its own value explicitly,
        // so it doesn't follow the server's setting by accident.
        const wild = t.startsWith("builtin__") ? "" : t.slice(0, t.indexOf("__")) + "__*";
        if (sel.value !== def || wilds[wild]) policy[t] = sel.value;
    }
    const temp = $("af-temp").value;
    const agent = {
        ...old,
        ...(isNew ? draftExtra : {}),
        handle: $("af-handle").value.trim().toLowerCase(),
        name: $("af-name").value.trim(),
        model: $("af-model").value.trim(),
        systemPrompt: $("af-prompt").value,
        maxSteps: Number($("af-steps").value || 0),
        maxCostUsd: Number($("af-cost").value || 0),
        maxMinutes: Number($("af-minutes").value || 0),
        repeatLimit: Number($("af-repeat").value || 0),
        temperature: temp === "" ? null : Number(temp),
        useTools: $("af-tools").checked,
        canBuildAgents: $("af-build").checked,
        allTools: $("af-alltools").checked,
        toolPolicy: policy,
        fallbacks: $("af-fallbacks").value.split(",").map((x) => x.trim()).filter(Boolean),
        color: $("af-colors").querySelector("input:checked")?.value || old.color || "",
    };
    $("af-error").textContent = "";
    try {
        const saved = await go.saveAgent(agent, isNew);
        editing = saved.handle;
        renderAgentList();
        renderNotes(saved.handle);
        renderDocs(saved.handle);
        $("af-handle").disabled = true;
        $("af-delete").classList.remove("hidden");
        $("af-error").textContent = "Saved.";
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
};

// Click twice to delete (native confirm dialogs are unreliable in the web view).
$("af-delete").onclick = async () => {
    if (!editing) return;
    const btn = $("af-delete");
    if (btn.dataset.armed !== editing) {
        btn.dataset.armed = editing;
        btn.textContent = `Click again to delete @${editing}`;
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = "Delete"; }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = "Delete";
    try {
        await go.deleteAgent(editing);
        editAgent(state.agents[0]?.handle ?? "");
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
};

// ---------- agent notes (memory) ----------

async function renderNotes(handle) {
    $("af-notes-box").classList.toggle("hidden", !handle);
    if (!handle) return;
    let notes = [];
    try {
        notes = (await go.notes(handle)) || [];
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
    $("af-notes").innerHTML = notes.length
        ? notes.map((n) => `<li><span>${esc(n.text)}</span><button type="button" data-id="${esc(n.id)}" title="Forget" aria-label="Forget">${icon("close")}</button></li>`).join("")
        : `<li><span class="hint">No notes yet. The agent can save some with its remember tool.</span></li>`;
    for (const b of $("af-notes").querySelectorAll("button")) {
        b.onclick = async () => {
            await go.deleteNote(handle, b.dataset.id).catch((err) => ($("af-error").textContent = errText(err)));
            renderNotes(handle);
        };
    }
    if ($("af-history").open) renderNoteHistory(handle);
}

// The memory history lists note changes, newest first, with Undo.
async function renderNoteHistory(handle) {
    let list = [];
    try {
        list = (await go.noteHistory(handle)) || [];
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
    const who = {agent: `@${handle}`, you: "you", undo: "undo"};
    $("af-history-list").innerHTML = list.length ? list.map((c) => {
        const what = c.action === "add" ? "added" : "removed";
        const when = new Date(c.at).toLocaleString(undefined, {dateStyle: "medium", timeStyle: "short"});
        const undo = c.by !== "undo" && !c.undone
            ? `<button type="button" class="small secondary-btn" data-id="${esc(c.id)}">Undo</button>`
            : c.undone ? `<small class="hint">undone</small>` : "";
        return `<li class="${c.undone ? "undone" : ""}"><span><b>${esc(who[c.by] || c.by)}</b> ${what}: ${esc(c.text)}` +
            `<small class="hint"> · ${esc(when)}</small></span>${undo}</li>`;
    }).join("") : `<li><span class="hint">No changes yet.</span></li>`;
    for (const b of $("af-history-list").querySelectorAll("button[data-id]")) {
        b.onclick = async () => {
            try {
                await go.undoNoteChange(handle, b.dataset.id);
            } catch (err) {
                $("af-error").textContent = errText(err);
            }
            renderNotes(handle);
            renderNoteHistory(handle);
        };
    }
}

$("af-history").ontoggle = () => {
    if ($("af-history").open && editing) renderNoteHistory(editing);
};

// An agent's notes changed (e.g. it used remember): refresh if shown.
on("chat:notes", (handle) => {
    if (handle === editing && !$("agent-modal").classList.contains("hidden")) renderNotes(handle);
});

$("af-note-add").onclick = async () => {
    const text = $("af-note-new").value.trim();
    if (!text || !editing) return;
    try {
        await go.addNote(editing, text);
        $("af-note-new").value = "";
        renderNotes(editing);
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
};

// ---------- export / import agents ----------

// The window serves the team file (export: copy or download; import: open
// or paste, Check shows what will happen, Import applies it).
$("agents-export").onclick = async () => {
    openJSON("Export team", "", false);
    await refreshTeamExport();
};
$("agents-import").onclick = () => {
    openJSON("Import team: open a team file, paste it, or pick a ready-made team", "", true);
    loadTemplates();
};

// Ready-made teams ship with the server; picking one fills the box and
// checks it, like opening a team file. An older server has none.
let teamTemplates = [];
async function loadTemplates() {
    const sel = $("team-template");
    try {
        teamTemplates = (await go.teamTemplates()) || [];
    } catch {
        teamTemplates = [];
    }
    sel.innerHTML = `<option value="">Ready-made team…</option>` +
        teamTemplates.map((t) => `<option value="${esc(t.id)}" title="${esc(t.description)}">${esc(t.name)}</option>`).join("");
    sel.value = "";
    sel.classList.toggle("hidden", !teamTemplates.length);
}
$("team-template").onchange = () => {
    const t = teamTemplates.find((x) => x.id === $("team-template").value);
    if (!t) return;
    $("json-text").value = t.file;
    $("team-check").click();
};
$("json-close").onclick = () => $("json-modal").classList.add("hidden");

function openJSON(title, text, importing) {
    $("json-title").textContent = title;
    $("json-text").value = text;
    $("json-msg").textContent = "";
    $("json-msg").classList.remove("ok");
    $("team-preview").classList.add("hidden");
    $("team-row").classList.remove("hidden");
    $("team-name").parentElement.classList.toggle("hidden", importing);
    $("team-file").classList.toggle("hidden", !importing);
    $("team-template").classList.add("hidden"); // loadTemplates shows it when importing
    $("team-check").classList.toggle("hidden", !importing);
    $("json-apply").classList.toggle("hidden", !importing);
    $("json-apply").disabled = true; // Check first
    $("json-copy").classList.toggle("hidden", importing);
    $("team-download").classList.toggle("hidden", importing);
    $("json-modal").classList.remove("hidden");
    if (importing) $("json-text").focus();
}

async function refreshTeamExport() {
    try {
        $("json-text").value = await go.exportTeam($("team-name").value.trim() || "My team");
    } catch (err) {
        $("json-msg").textContent = errText(err);
    }
}
$("team-name").onchange = refreshTeamExport;

$("team-download").onclick = async () => {
    const name = ($("team-name").value.trim() || "my-team").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
    try {
        await saveDownload(`team-${name || "export"}.md`, async (put) => put(textToB64($("json-text").value)));
    } catch (err) {
        showBanner(errText(err));
    }
};

$("team-file").onclick = () => $("team-file-input").click();
$("team-file-input").onchange = async () => {
    const file = $("team-file-input").files[0];
    $("team-file-input").value = "";
    if (!file) return;
    $("json-text").value = await file.text();
    $("team-check").click();
};
$("json-text").oninput = () => {
    $("json-apply").disabled = true; // changed: Check again
    $("team-preview").classList.add("hidden");
};

function showTeamReport(r) {
    const verb = {add: "Add", update: "Update", skip: "Skip"};
    const box = $("team-preview");
    box.innerHTML = `<b>${esc(r.name || "Team")}</b>: ${r.applied ? "imported" : "this will happen when you import"}` +
        `<ul>${(r.items || []).map((it) => `<li class="ti-${esc(it.action)}"><span>${esc(verb[it.action] || it.action)} ${esc(it.kind)} <b>${esc(it.name)}</b></span>` +
            (it.note ? `<small>${esc(it.note)}</small>` : "") + "</li>").join("")}</ul>`;
    box.classList.remove("hidden");
}

$("team-check").onclick = async () => {
    $("json-msg").classList.remove("ok");
    try {
        const r = await go.importTeam($("json-text").value, false);
        showTeamReport(r);
        const n = (r.items || []).filter((it) => it.action !== "skip").length;
        $("json-msg").textContent = n ? "Check the list, then Import." : "Nothing to import.";
        $("json-apply").disabled = n === 0;
    } catch (err) {
        $("team-preview").classList.add("hidden");
        $("json-msg").textContent = errText(err);
        $("json-apply").disabled = true;
    }
};

$("json-copy").onclick = async () => {
    $("json-text").select();
    try {
        await navigator.clipboard.writeText($("json-text").value);
        $("json-msg").textContent = "Copied.";
    } catch {
        $("json-msg").textContent = "Selected: press ⌘C to copy.";
    }
};

$("json-apply").onclick = async () => {
    try {
        showTeamReport(await go.importTeam($("json-text").value, true));
        $("json-msg").textContent = "Imported. Imported scheduled tasks are paused.";
        $("json-msg").classList.add("ok");
        $("json-apply").disabled = true;
    } catch (err) {
        $("json-msg").textContent = errText(err);
    }
};

// ---------- appearance ----------

// The theme is a choice on this device: "system" (follow the computer or
// phone), "light" or "dark". theme.js sets it before the page is drawn; this
// keeps the browser's bar colour in step and handles the Settings choice.
const lightQuery = matchMedia("(prefers-color-scheme: light)");
function themeChoice() {
    try {
        const t = localStorage.getItem("gotong.theme");
        return t === "light" || t === "dark" ? t : "system";
    } catch {
        return "system";
    }
}
function applyTheme(choice) {
    if (choice === "light" || choice === "dark") document.documentElement.dataset.theme = choice;
    else delete document.documentElement.dataset.theme;
    // The phone's status bar and the browser's bar follow the page.
    const bg = getComputedStyle(document.documentElement).getPropertyValue("--bg").trim();
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", bg || "#18181b");
}
function setTheme(choice) {
    try {
        if (choice === "system") localStorage.removeItem("gotong.theme");
        else localStorage.setItem("gotong.theme", choice);
    } catch {
        // No storage: the choice lasts until the page reloads.
    }
    applyTheme(choice);
}
applyTheme(themeChoice());
lightQuery.addEventListener("change", () => applyTheme(themeChoice()));
for (const r of document.querySelectorAll('input[name="theme"]')) {
    r.onchange = () => r.checked && setTheme(r.value);
}
function showThemeChoice() {
    const c = themeChoice();
    for (const r of document.querySelectorAll('input[name="theme"]')) r.checked = r.value === c;
}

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
        $("library-list").innerHTML = `<li class="empty">Loading…</li>`;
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
        const where = c ? channelLabel(c) : "a deleted channel";
        const who = f.authorType === "agent" ? `@${f.author}` : f.author === "you" ? "you" : f.author;
        const img = IMAGE_TYPES.has(f.type);
        return `<li data-i="${i}"><span class="lib-icon">${icon(img ? "image" : "file")}</span>` +
            `<span class="lib-main"><button type="button" class="lib-name" title="${img ? "Open" : "Save"} ${esc(f.name)}">${esc(f.name)}</button>` +
            `<span class="lib-meta">${sizeText(f.size)} · ${esc(where)}${f.threadRootId ? " (thread)" : ""} · ${esc(who)} · ${esc(shortWhen(new Date(f.createdAt)))}</span></span>` +
            `<button type="button" class="icon-btn lib-save" title="Save ${esc(f.name)}" aria-label="Save">${icon("download")}</button>` +
            (c ? `<button type="button" class="lib-show">Show</button>` : "") + `</li>`;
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
    const opt = (c) => `<option value="${esc(c.id)}">${esc(channelLabel(c))}${c.archived ? " (archived)" : ""}</option>`;
    const keep = $("library-channel").value;
    $("library-channel").innerHTML = `<option value="">All channels</option>` +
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
const FOLDER_KIND = {workspace: "MCP folder", project: "Project", task: "Coding task"};
let afGroups = [], afSeq = 0, afTimer = 0;

async function loadAgentFiles() {
    const seq = ++afSeq;
    $("agent-files-msg").textContent = "";
    if (!afGroups.length) $("agent-files").innerHTML = `<p class="empty">Loading…</p>`;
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
        box.innerHTML = `<p class="empty">${q ? "No file names match."
            : "No agent folders yet. Files show up here when an agent works in a project (Settings → Projects) or an MCP server works in a folder."}</p>`;
        return;
    }
    box.innerHTML = afGroups.map((g, gi) => {
        const rows = (g.files || []).map((f, fi) => {
            const big = f.size > AGENT_FILE_MAX;
            const dir = f.path.includes("/") ? f.path.slice(0, f.path.lastIndexOf("/") + 1) : "";
            const name = big
                ? `<span class="lib-name" title="${esc(f.path)}">${esc(f.name)}</span>`
                : `<button type="button" class="lib-name" title="Open ${esc(f.path)}">${esc(f.name)}</button>`;
            return `<li data-g="${gi}" data-f="${fi}"><span class="lib-icon">${icon(IMAGE_NAME.test(f.name) ? "image" : "file")}</span>` +
                `<span class="lib-main">${name}<span class="lib-meta">${dir ? `${esc(dir)} · ` : ""}${sizeText(f.size)}` +
                `${big ? " · too big to open here" : ""} · ${esc(shortWhen(new Date(f.modified)))}</span></span>` +
                (big ? "" : `<button type="button" class="icon-btn lib-save" title="Save ${esc(f.name)}" aria-label="Save">${icon("download")}</button>`) +
                `</li>`;
        }).join("");
        const notes = [];
        if (g.error) notes.push(g.error);
        else if (!g.files?.length) notes.push("No files yet.");
        if (g.more) notes.push(`${g.more} older ${g.more === 1 ? "file is" : "files are"} not shown. Search to find ${g.more === 1 ? "it" : "them"}.`);
        if (g.partial) notes.push("This folder is very big, so only part of it was looked at.");
        return `<section class="af-group"><div class="af-head"><span class="af-kind">${FOLDER_KIND[g.kind] || "Folder"}</span>` +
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
    body.textContent = "Loading…";
    try {
        const u = await go.usage();
        const money = (v) => `$${(v || 0).toFixed(4)}`;
        const card = (label, t) => `<div><small>${label}</small><b>${money(t.costUsd)}</b><small>${t.runs} runs · ${t.tokens} tokens</small></div>`;
        const live = new Set(state.agents.map((a) => a.handle));
        const table = (title, rows, key, agentKey) => rows.length
            ? `<table><tr><th>${title}</th><th class="num">Runs</th><th class="num">Tokens</th><th class="num">Cost</th></tr>` +
              rows.map((r) => `<tr><td>${agentKey && live.has(r.agent)
                  ? `<a class="usage-agent" data-agent="${esc(r.agent)}" title="Activity of @${esc(r.agent)}">${esc(key(r))}</a>` : esc(key(r))}</td>` +
                  `<td class="num">${r.runs}</td><td class="num">${r.tokens}</td><td class="num">${money(r.costUsd)}</td></tr>`).join("") +
              `</table>`
            : "";
        const ws = await go.webStatus().catch(() => null);
        const searches = ws && ws.hasKey
            ? `<p class="hint">Web searches this month: <b>${ws.searches}</b> of ${ws.freeLimit.toLocaleString()} free (Tavily).</p>` : "";
        body.innerHTML = `<div class="usage-cards">${card("Today", u.today)}${card("Last 7 days", u.week)}${card("Last 30 days", u.month)}</div>` +
            searches +
            table("Agent (30 days)", u.byAgent || [], (r) => `@${r.agent}`, true) +
            table("Model (30 days)", u.byModel || [], (r) => r.model) +
            `<small class="hint">Costs come from OpenRouter's usage data for each reply.</small>`;
    } catch (err) {
        body.textContent = errText(err);
    }
}

$("usage-body").onclick = (e) => {
    const a = e.target.closest(".usage-agent");
    if (a) openActivity(a.dataset.agent);
};

// ---------- an agent's activity ----------

$("af-activity").onclick = () => editing && openActivity(editing);
$("activity-close").onclick = () => $("activity-modal").classList.add("hidden");

const LIMIT_WORDS = {steps: "its step limit", cost: "its cost limit", time: "its time limit", repeat: "a repeated tool call"};

async function openActivity(handle) {
    $("activity-title").innerHTML = `${botIcon(handle)} Activity of @${esc(handle)}`;
    $("activity-modal").classList.remove("hidden");
    const body = $("activity-body");
    body.innerHTML = `<span class="hint">Loading…</span>`;
    try {
        const a = await go.activity(handle);
        const money = (v) => `$${(v || 0).toFixed((v || 0) < 0.1 ? 4 : 2)}`;
        const card = (label, t) => `<div><small>${label}</small><b>${money(t.costUsd)}</b><small>${t.runs} replies` +
            `${t.failed ? ` · <span class="bad">${t.failed} failed</span>` : ""}${t.stopped ? ` · ${t.stopped} stopped at a limit` : ""}</small></div>`;
        const state_ = (r) => r.status === "failed" ? `<span class="bad">failed</span>`
            : r.limit ? `<span class="warn">stopped at ${LIMIT_WORDS[r.limit] || r.limit}</span>`
            : r.status === "cancelled" ? "stopped by you" : "done";
        const runs = a.runs.length ? a.runs.map((r, i) => `<li>
            <div class="act-head">${state_(r)}<span class="hint">${esc(shortWhen(new Date(r.startedAt)))}${r.channel ? ` · ${esc(r.channel)}` : ""}</span>
                <span class="act-cost">${money(r.costUsd)}</span>${r.messageId && r.channel ? `<button type="button" class="act-open" data-i="${i}">Open</button>` : ""}</div>
            <div class="hint">${esc(r.model)}${r.steps ? ` · ${r.steps} step${r.steps > 1 ? "s" : ""}` : ""} · ${Math.max(1, Math.round(r.seconds))} s · ${(r.promptTokens + r.completionTokens).toLocaleString("en-US")} tokens</div>
            ${r.error ? `<div class="key-error">${esc(r.error)}</div>` : ""}
        </li>`).join("") : `<li class="empty">No replies in the last 7 days.</li>`;
        body.innerHTML = `<div class="usage-cards">${card("Today", a.today)}${card("Last 7 days", a.week)}</div>` +
            `<ul class="activity-list">${runs}</ul>`;
        body.onclick = (e) => {
            const b = e.target.closest("button[data-i]");
            if (!b) return;
            const r = a.runs[Number(b.dataset.i)];
            $("activity-modal").classList.add("hidden");
            $("agent-modal")?.classList.add("hidden");
            $("usage-modal").classList.add("hidden");
            openChannel(r.channelId);
            if (r.threadRootId) openThread(r.threadRootId);
            else setTimeout(() => {
                const el = $("messages").querySelector(`.msg[data-id="${CSS.escape(r.messageId)}"]`);
                if (el) {
                    el.scrollIntoView({block: "center"});
                    el.classList.add("flash");
                    setTimeout(() => el.classList.remove("flash"), 1600);
                } else {
                    openThread(r.messageId); // older than the loaded messages
                }
            }, 400);
        };
    } catch (err) {
        body.innerHTML = `<span class="key-error">${esc(errText(err))}</span>`;
    }
}

// ---------- search ----------

$("search-form").onsubmit = async (e) => {
    e.preventDefault();
    const q = $("search-input").value.trim();
    if (!q) return;
    closeThread();
    state.current = null; // leaving the channel view
    renderSidebar();
    showChannelState(null);
    $("chat-title").textContent = `Search: ${q}`;
    $("chat-hint").textContent = "";
    const list = $("messages");
    list.innerHTML = "";
    let hits = [];
    try {
        hits = (await go.search(q)) || [];
    } catch (err) {
        return showBanner(errText(err));
    }
    if (!hits.length) list.innerHTML = `<div class="hint">No messages found.</div>`;
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    for (const m of hits) {
        const c = state.channels.find((x) => x.id === m.channelId);
        const el = messageEl(m, false);
        el.classList.add("search-hit");
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="where">${esc(c ? channelLabel(c) : m.channelId)}${m.threadRootId ? " · thread" : ""}</span>`);
        highlight(el.querySelector(".body"), words);
        el.onclick = async () => {
            await openChannel(m.channelId);
            if (m.threadRootId) openThread(m.threadRootId);
        };
        list.appendChild(el);
    }
};

// Wrap matches of any word in <mark>, touching only text (never tags).
function highlight(root, words) {
    if (!words.length) return;
    const re = new RegExp(`(${words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "gi");
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    for (const node of nodes) {
        if (!re.test(node.nodeValue)) continue;
        re.lastIndex = 0;
        const span = document.createElement("span");
        span.innerHTML = esc(node.nodeValue).replace(re, "<mark>$1</mark>");
        node.replaceWith(span);
    }
}

// ---------- knowledge files ----------

async function renderDocs(handle) {
    $("af-docs-box").classList.toggle("hidden", !handle);
    if (!handle) return;
    let docs = [];
    try {
        docs = (await go.documents(handle)) || [];
    } catch (err) {
        $("af-error").textContent = errText(err);
    }
    $("af-docs").innerHTML = docs.length
        ? docs.map((d) => `<li><span class="doc">${icon("file")}${esc(d.name)} <small class="hint">${d.size.toLocaleString()} characters</small></span>
            <button type="button" data-id="${esc(d.id)}" title="Remove" aria-label="Remove">${icon("close")}</button></li>`).join("")
        : `<li><span class="hint">No files yet.</span></li>`;
    for (const b of $("af-docs").querySelectorAll("button")) {
        b.onclick = async () => {
            await go.deleteDocument(b.dataset.id).catch((err) => ($("af-error").textContent = errText(err)));
            renderDocs(handle);
        };
    }
}

$("af-doc-file").onchange = async (e) => {
    const handle = editing;
    if (!handle) return;
    for (const file of e.target.files) {
        try {
            await go.addDocument(handle, file.name, await file.text());
        } catch (err) {
            $("af-error").textContent = `${file.name}: ${errText(err)}`;
        }
    }
    e.target.value = "";
    renderDocs(handle);
};

// ---------- routines ----------

let routines = [];
let editingRoutine = null; // id, or "" for new

$("routines-btn").onclick = openRoutines;
$("routine-close").onclick = () => $("routine-modal").classList.add("hidden");
async function loadRoutineCount() {
    try {
        routines = (await go.routines()) || [];
        renderRoutinesSide(routines);
    } catch { /* an older server */ }
}

// The sidebar lists routines; tap one to open it.
function renderRoutinesSide(list) {
    $("routines-side").innerHTML = list.length
        ? list.map((r) => `<li data-id="${esc(r.id)}" title="${esc(r.name)}">${icon(r.enabled ? "routine" : "pause")}<span>${esc(r.name)}</span>` +
            `${routineState(r)}</li>`).join("")
        : `<li class="empty">None yet</li>`;
    for (const li of $("routines-side").querySelectorAll("li[data-id]")) li.onclick = () => openRoutines(li.dataset.id);
}

on("chat:routines", (ev) => {
    routines = ev.data || [];
    renderRoutinesSide(routines);
    if (!$("routine-modal").classList.contains("hidden")) renderRoutineList();
});

async function openRoutines(id) {
    $("routine-modal").classList.remove("hidden");
    routines = (await go.routines().catch(() => [])) || [];
    $("rf-agent").innerHTML = state.agents.map((a) => `<option value="${esc(a.handle)}">@${esc(a.handle)}</option>`).join("");
    $("rf-channel").innerHTML = state.channels.filter((c) => c.kind === "channel" || state.agents.some((a) => a.handle === c.dmAgent))
        .map((c) => `<option value="${esc(c.id)}">${esc(channelLabel(c))}</option>`).join("");
    renderRoutinesSide(routines);
    editRoutine(typeof id === "string" && routines.some((r) => r.id === id) ? id : routines[0]?.id ?? "");
}

function renderRoutineList() {
    $("routine-list").innerHTML = routines.map((r) =>
        `<li data-id="${esc(r.id)}" class="${r.id === editingRoutine ? "active" : ""}">${icon(r.enabled ? "routine" : "pause")}${esc(r.name)}${routineState(r)}</li>`).join("") +
        `<li data-id="" class="new ${editingRoutine === "" ? "active" : ""}">+ New scheduled task</li>`;
    for (const li of $("routine-list").querySelectorAll("li")) li.onclick = () => editRoutine(li.dataset.id);
    const r = routines.find((x) => x.id === editingRoutine);
    $("rf-when").textContent = r ? routineWhen(r) : "";
}

// A one-time task that has run is "done", not "paused".
const routineDone = (r) => !r.enabled && /^once /.test(r.schedule || "") && r.lastRun && !r.lastRun.startsWith("0001");
const routineState = (r) => (r.enabled ? "" : ` <small class="hint">${routineDone(r) ? "done" : "paused"}</small>`);

function routineWhen(r) {
    const fmt = (t) => (t && !t.startsWith("0001") ? friendlyWhen(new Date(t)) : "never");
    return `Next run: ${r.enabled ? fmt(r.nextRun) : routineDone(r) ? "none (it ran once)" : "off"} · Last run: ${fmt(r.lastRun)}`;
}

function editRoutine(id) {
    editingRoutine = id;
    const r = routines.find((x) => x.id === id) ||
        {name: "", agent: state.agents[0]?.handle, channelId: "main", schedule: "weekdays 08:00", prompt: "", enabled: true};
    $("rf-name").value = r.name;
    $("rf-agent").value = r.agent;
    $("rf-channel").value = r.channelId;
    $("rf-schedule").value = r.schedule;
    $("rf-prompt").value = r.prompt;
    $("rf-enabled").checked = r.enabled;
    $("rf-error").textContent = "";
    $("rf-run").classList.toggle("hidden", id === "");
    $("rf-delete").classList.toggle("hidden", id === "");
    showRoutineLink(r, "");
    renderRoutineList();
}

$("routine-form").onsubmit = async (e) => {
    e.preventDefault();
    const old = routines.find((x) => x.id === editingRoutine) || {};
    try {
        const saved = await go.saveRoutine({
            ...old, id: editingRoutine || "",
            name: $("rf-name").value, agent: $("rf-agent").value, channelId: $("rf-channel").value,
            schedule: $("rf-schedule").value, prompt: $("rf-prompt").value, enabled: $("rf-enabled").checked,
        });
        routines = (await go.routines()) || [];
        editRoutine(saved.id);
        $("rf-error").textContent = "Saved.";
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

// showRoutineLink shows the trigger link part of the routine form. token
// is set only right after making a link (Gotong keeps only its hash).
async function showRoutineLink(r, token) {
    const box = $("rf-link-box");
    box.classList.toggle("hidden", !r.id);
    if (!r.id) return;
    $("rf-link-new").textContent = r.hasLink || token ? "New link" : "Make link";
    $("rf-link-remove").classList.toggle("hidden", !(r.hasLink || token));
    if (!token) {
        $("rf-link").innerHTML = r.hasLink
            ? `<span>This task has a link. It was shown once when it was made; if you lost it, make a new one (the old one stops working).</span>`
            : `<span class="hint">No link.</span>`;
        return;
    }
    const base = conn.url || "";
    const url = `${base || "<your Gotong address>"}/v1/hook/${token}`;
    const example = `curl -X POST ${url} \\\n  -d 'Build 142 failed on main'`;
    $("rf-link").innerHTML = `
        <span><b>Copy this link now:</b> it is not shown again.</span>
        <span><code id="rf-link-url">${esc(url)}</code> <button type="button" id="rf-link-copy" class="small">Copy</button></span>
        ${base ? "" : `<span class="key-error">Turn on the webhook in Settings so programs on this computer can reach the link.</span>`}
        <span class="hint">Example (the text or JSON you send reaches the agent as data):</span><pre>${esc(example)}</pre>
        <span class="hint">Keep the link secret: anyone who has it can start this task (at most once every 10 seconds).</span>`;
    $("rf-link-copy").onclick = () => navigator.clipboard.writeText(url)
        .then(() => ($("rf-error").textContent = "Link copied."))
        .catch(() => ($("rf-error").textContent = "Select the link and copy it."));
}

$("rf-link-new").onclick = async () => {
    const r = routines.find((x) => x.id === editingRoutine);
    if (!r) return;
    if (r.hasLink && !confirm("Make a new link? The old link stops working.")) return;
    try {
        const token = await go.newRoutineLink(r.id);
        await showRoutineLink({...r, hasLink: true}, token);
        $("rf-error").textContent = "";
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

$("rf-link-remove").onclick = async () => {
    const r = routines.find((x) => x.id === editingRoutine);
    if (!r || !confirm("Remove the link? Programs that use it can no longer start this task.")) return;
    try {
        await go.removeRoutineLink(r.id);
        await showRoutineLink({...r, hasLink: false}, "");
        $("rf-error").textContent = "Link removed.";
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

$("rf-run").onclick = async () => {
    try {
        await go.runRoutine(editingRoutine);
        $("rf-error").textContent = "Started. The answer appears in the task's channel.";
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

$("rf-delete").onclick = async () => {
    const btn = $("rf-delete");
    if (btn.dataset.armed !== editingRoutine) {
        btn.dataset.armed = editingRoutine;
        btn.textContent = "Click again to delete";
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = "Delete"; }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = "Delete";
    try {
        await go.deleteRoutine(editingRoutine);
        routines = (await go.routines()) || [];
        editRoutine(routines[0]?.id ?? "");
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

// ---------- settings: webhook ----------

$("settings-btn").onclick = openSettings;
$("settings-close").onclick = () => $("settings-modal").classList.add("hidden");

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

// ---------- projects (Settings) and a channel's project ----------

let projectList = []; // [{name, dir, base}]
let projEditing = null; // name of the project being changed ("" for a new one)

async function loadProjects() {
    try {
        projectList = (await go.projects()) || [];
    } catch (err) {
        projectList = [];
        // An older server has no projects: hide the section.
        $("proj-section").classList.toggle("hidden", /unknown method|not found/i.test(errText(err)));
        return;
    }
    $("proj-section").classList.remove("hidden");
    renderProjects();
}

// ---------- Claude Code (Settings → Projects) ----------

async function loadClaudeCode() {
    $("cc-msg").textContent = "";
    try {
        showClaudeCode(await go.claudeCode());
        $("cc-section").classList.remove("hidden");
    } catch (err) {
        // An older server has no Claude Code settings: hide them.
        $("cc-section").classList.add("hidden");
    }
}

function showClaudeCode(c) {
    $("cc-on").checked = !!c.enabled;
    $("cc-cmd").value = c.command && c.command !== "claude" ? c.command : "";
    $("cc-shell").checked = !!c.allowShell;
    $("cc-model").value = c.model || "";
    $("cc-min").value = c.minutes || 20;
    showCCOptions();
    $("cc-status").innerHTML = !c.enabled
        ? `<span><span class="dot off"></span>Off</span>`
        : c.problem
            ? `<span class="key-error">${esc(c.problem)}</span>`
            : `<span><span class="dot on"></span>On: ${esc(c.version || "claude")}${c.model ? `, model ${esc(c.model)}` : ""}</span>`;
}

// The program, commands and time limit only matter while Claude Code is on.
const showCCOptions = () => $("cc-opts").classList.toggle("hidden", !$("cc-on").checked);
$("cc-on").onchange = showCCOptions;

$("cc-save").onclick = async () => {
    const msg = $("cc-msg");
    msg.classList.remove("ok");
    msg.textContent = $("cc-on").checked ? "Checking…" : "";
    $("cc-save").disabled = true;
    try {
        showClaudeCode(await go.setClaudeCode({
            enabled: $("cc-on").checked, command: $("cc-cmd").value.trim(),
            allowShell: $("cc-shell").checked, minutes: Number($("cc-min").value || 0),
            model: $("cc-model").value.trim(),
        }));
        msg.textContent = "Saved.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    } finally {
        $("cc-save").disabled = false;
    }
};

function renderProjects() {
    $("proj-list").innerHTML = projectList.length ? projectList.map((p) =>
        `<li data-name="${esc(p.name)}"><div class="proj-main"><b>${esc(p.name)}</b>` +
        `<code>${esc(p.dir)}</code><span class="hint">base: ${esc(p.base)}</span></div>` +
        `<button type="button" class="small" data-act="edit">Edit</button>` +
        `<button type="button" class="small danger" data-act="delete">Remove</button></li>`).join("")
        : `<li class="hint">No projects yet.</li>`;
}

function openProjectForm(p) {
    projEditing = p ? p.name : "";
    $("pj-name").value = p?.name || "";
    $("pj-dir").value = p?.dir || "";
    $("pj-base").value = p?.base || "";
    $("proj-form").classList.remove("hidden");
    $("proj-add").classList.add("hidden");
    $("proj-msg").textContent = "";
    $("pj-name").focus();
}

function closeProjectForm() {
    projEditing = null;
    $("proj-form").classList.add("hidden");
    $("proj-add").classList.remove("hidden");
}

$("proj-add").onclick = () => openProjectForm(null);
$("pj-cancel").onclick = closeProjectForm;
$("pj-save").onclick = async () => {
    const msg = $("proj-msg");
    msg.classList.remove("ok");
    msg.textContent = "Checking…";
    $("pj-save").disabled = true;
    try {
        projectList = (await go.saveProject({
            name: $("pj-name").value.trim(), dir: $("pj-dir").value.trim(), base: $("pj-base").value.trim(),
        }, projEditing || "")) || [];
        closeProjectForm();
        renderProjects();
        msg.textContent = "Saved.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    } finally {
        $("pj-save").disabled = false;
    }
};
$("proj-list").onclick = async (e) => {
    const b = e.target.closest("button[data-act]");
    if (!b) return;
    const p = projectList.find((x) => x.name === b.closest("li").dataset.name);
    if (!p) return;
    if (b.dataset.act === "edit") return openProjectForm(p);
    b.disabled = true;
    try {
        projectList = (await go.deleteProject(p.name)) || [];
        renderProjects();
        $("proj-msg").textContent = "";
    } catch (err) {
        b.disabled = false;
        $("proj-msg").classList.remove("ok");
        $("proj-msg").textContent = errText(err);
    }
};

async function fillProjectSelect(c) {
    const sel = $("co-project");
    const draw = () => {
        const names = projectList.map((p) => p.name);
        if (c.project && !names.includes(c.project)) names.push(c.project);
        sel.innerHTML = `<option value="">None</option>` +
            names.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join("");
        sel.value = c.project || "";
    };
    draw();
    await loadProjects();
    if (coChannel?.id === c.id) draw();
}

$("co-project").onchange = async () => {
    const c = coChannel;
    if (!c) return;
    const sel = $("co-project");
    sel.disabled = true;
    $("co-msg").textContent = "";
    $("co-msg").classList.remove("ok");
    try {
        setChannel(await go.setChannelProject(c.id, sel.value));
        showChannelState(state.channels.find((x) => x.id === c.id));
    } catch (err) {
        $("co-msg").textContent = errText(err);
        sel.value = c.project || "";
    } finally {
        sel.disabled = false;
    }
};

// ---------- a coding task's card (in its thread) ----------
// A thread in a project channel is a task with its own git branch and
// folder. The card shows what the agents changed, with Keep and Undo, and
// the kept work, with Merge and Push.

let taskSeq = 0;
let taskDiffOpen = false;
let taskConfirm = ""; // "undo" or "close" while asking
let taskNote = "";    // the last action's result, shown on the card

function hideTask() {
    taskSeq++;
    $("task-card").classList.add("hidden");
    $("task-card").innerHTML = "";
    taskDiffOpen = false;
    taskConfirm = "";
    taskNote = "";
}

async function loadTask(rootId) {
    const seq = ++taskSeq;
    const ch = state.channels.find((x) => x.id === state.current);
    if (!ch?.project) {
        $("task-card").classList.add("hidden");
        return;
    }
    let t;
    try {
        t = await go.task(rootId);
    } catch (err) {
        if (seq !== taskSeq) return;
        // No task yet (nothing changed) or an older server.
        if (/not found/i.test(errText(err))) {
            renderTaskEmpty(ch.project);
        } else {
            $("task-card").classList.remove("hidden");
            $("task-card").innerHTML = `<div class="task-msg">${esc(errText(err))}</div>`;
        }
        return;
    }
    if (seq !== taskSeq || state.thread !== rootId) return;
    renderTask(t);
}

function renderTaskEmpty(project) {
    const card = $("task-card");
    card.classList.remove("hidden");
    card.innerHTML = `<div class="task-head"><span class="task-title">Task in ${esc(project)}</span>` +
        `<span class="task-pill">no changes yet</span></div>`;
}

function diffHTML(diff) {
    return diff.split("\n").map((l) => {
        const cls = l.startsWith("+++") || l.startsWith("---") || l.startsWith("diff ") || l.startsWith("index ")
            ? "d-file" : l.startsWith("+") ? "d-add" : l.startsWith("-") ? "d-del" : l.startsWith("@@") ? "d-hunk" : "";
        return `<span class="${cls}">${esc(l) || " "}</span>`;
    }).join("\n");
}

function renderTask(t) {
    const card = $("task-card");
    card.classList.remove("hidden");
    card.dataset.root = t.rootId;
    const c = t.changes || {};
    const files = c.files || [];
    const kept = c.kept || [];
    const status = t.status === "open" ? (t.busy ? "agent working" : "open") : t.status;
    let h = `<div class="task-head"><span class="task-title" title="${esc(t.title)}">${esc(t.title)}</span>` +
        `<span class="task-pill ${esc(t.status)}${t.busy ? " busy" : ""}">${esc(status)}</span></div>` +
        `<div class="task-branch"><code>${esc(t.branch)}</code> <span class="hint">from ${esc(t.base || "")}</span></div>`;
    if (t.status === "merged") {
        h += `<p class="task-done">Merged into <b>${esc(t.base)}</b>. The task's folder and branch are removed.</p>`;
    } else if (t.status === "pushed") {
        h += `<p class="task-done">Pushed <code>${esc(t.branch)}</code> to origin: open a pull request there.</p>`;
    } else if (t.status === "closed") {
        h += `<p class="task-done">Closed. The changes were thrown away.</p>`;
    } else {
        const dis = t.busy ? " disabled" : "";
        if (c.conflicts?.length) {
            h += `<p class="task-warn">Merge conflicts in ${c.conflicts.map((f) => `<code>${esc(f)}</code>`).join(", ")}: ` +
                `ask the agent to fix them, then Keep.</p>`;
        }
        if (files.length) {
            const add = files.reduce((n, f) => n + (f.added || 0), 0);
            const del = files.reduce((n, f) => n + (f.removed || 0), 0);
            h += `<div class="task-sub"><b>Not kept yet:</b> ${files.length} file${files.length > 1 ? "s" : ""} ` +
                `<span class="d-add">+${add}</span> <span class="d-del">−${del}</span></div>` +
                `<ul class="task-files">${files.map((f) => `<li><code>${esc(f.path)}</code>` +
                    (f.binary ? ` <span class="hint">binary</span>` : ` <span class="d-add">+${f.added}</span> <span class="d-del">−${f.removed}</span>`) +
                    `</li>`).join("")}</ul>` +
                `<button type="button" class="link-btn" data-act="diff">${taskDiffOpen ? "Hide the diff" : "Show the diff"}</button>` +
                (taskDiffOpen ? `<pre class="task-diff">${diffHTML(c.diff || "")}${c.cut ? "\n…(the diff is cut here)" : ""}</pre>` : "");
            if (taskConfirm === "undo") {
                h += `<div class="confirm-delete"><span>Throw away these changes?</span>` +
                    `<button type="button" class="small secondary-btn" data-act="cancel">Cancel</button>` +
                    `<button type="button" class="small danger" data-act="undo-yes">Undo changes</button></div>`;
            } else {
                h += `<div class="task-actions"><button type="button" class="small" data-act="keep"${dis}>Keep</button>` +
                    `<button type="button" class="small secondary-btn" data-act="undo"${dis}>Undo</button>` +
                    `<button type="button" class="small secondary-btn" data-act="ask">Ask for changes</button></div>`;
            }
        } else if (!kept.length) {
            h += `<p class="hint task-sub">No changes yet.</p>`;
        }
        const closeConfirm = `<div class="confirm-delete"><span>Close the task and throw away its branch?</span>` +
            `<button type="button" class="small secondary-btn" data-act="cancel">Cancel</button>` +
            `<button type="button" class="small danger" data-act="close-yes">Close task</button></div>`;
        if (kept.length) {
            h += `<div class="task-sub"><b>Kept:</b> ${kept.length} commit${kept.length > 1 ? "s" : ""} on the branch</div>` +
                `<ul class="task-files">${kept.slice(0, 5).map((k) => `<li><code>${esc(k.slice(0, 7))}</code> ${esc(k.slice(8))}</li>`).join("")}</ul>`;
            if (taskConfirm === "close") {
                h += closeConfirm;
            } else {
                const blocked = dis || (files.length || c.merging ? " disabled" : "");
                h += `<div class="task-actions"><button type="button" class="small" data-act="merge"${blocked}>Merge into ${esc(t.base)}</button>` +
                    `<button type="button" class="small secondary-btn" data-act="push"${blocked}>Push branch</button>` +
                    `<button type="button" class="small danger" data-act="close"${dis}>Close task</button></div>`;
                if (files.length) h += `<p class="hint">Keep or undo the new changes before you merge or push.</p>`;
            }
        } else if (!files.length) {
            // Nothing kept and nothing new: closing is the only thing left
            // (it needs the same confirm as above, or the button did nothing).
            h += taskConfirm === "close"
                ? closeConfirm
                : `<div class="task-actions"><button type="button" class="small danger" data-act="close"${dis}>Close task</button></div>`;
        }
        if (t.busy) h += `<p class="hint">An agent is working in this task. The buttons work again when it finishes.</p>`;
    }
    if (taskNote) h += `<div class="task-msg ${taskNote.startsWith("!") ? "" : "ok"}">${esc(taskNote.replace(/^!/, ""))}</div>`;
    card.innerHTML = h;
}

$("task-card").onclick = async (e) => {
    const b = e.target.closest("button[data-act]");
    if (!b) return;
    const root = $("task-card").dataset.root;
    if (!root || root !== state.thread) return;
    const act = b.dataset.act;
    const redraw = () => loadTask(root);
    switch (act) {
    case "diff":
        taskDiffOpen = !taskDiffOpen;
        return redraw();
    case "ask": {
        const ta = $("thread-composer").querySelector("textarea");
        ta.focus();
        return;
    }
    case "undo":
    case "close":
        taskConfirm = act;
        taskNote = "";
        return redraw();
    case "cancel":
        taskConfirm = "";
        return redraw();
    }
    const run = {keep: go.keepTask, "undo-yes": go.undoTask, merge: go.mergeTask, push: go.pushTask, "close-yes": go.closeTask}[act];
    if (!run) return;
    for (const x of $("task-card").querySelectorAll("button")) x.disabled = true;
    taskConfirm = "";
    try {
        const res = await run(root);
        const t = act === "push" ? res.task : res;
        // Merge and close say it in the card already; push shows git's
        // answer (it often has the pull request link).
        taskNote = {keep: "Kept: committed on the task's branch.", "undo-yes": "Undone.", merge: "",
            push: (res.output || "").trim(), "close-yes": ""}[act];
        if (state.thread === root) renderTask(t);
    } catch (err) {
        taskNote = "!" + errText(err);
        redraw();
    }
};

on("task:update", (ev) => {
    if (ev.data?.rootId && ev.data.rootId === state.thread) loadTask(state.thread);
});

// ---------- archived channels (Settings) ----------

function renderArchived() {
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
        ? list.slice(0, 5).map((x) => `<li><b title="${esc(new Date(x.at).toLocaleString())}">${esc(friendlyWhen(new Date(x.at)))}</b>` +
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
    try {
        ds = await go.devices();
    } catch {
        $("dv-section").classList.add("hidden"); // an older server
        return;
    }
    $("dv-section").classList.remove("hidden");
    $("dv-status").innerHTML = `<span><span class="dot on"></span>${ds.length} ${ds.length === 1 ? "device" : "devices"} paired</span>`;
    $("dv-list").innerHTML = ds.map((d) =>
        `<li><b>${esc(d.name)}</b>` +
        (d.this ? `<span class="dv-this">this device</span>` : `<span title="${esc(new Date(d.createdAt).toLocaleString())}">added ${esc(friendlyWhen(new Date(d.createdAt)))}</span>`) +
        (d.this ? "" : `<button type="button" class="small secondary-btn dv-remove" data-name="${esc(d.name)}">Remove</button>`) +
        `</li>`).join("");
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
    box.innerHTML = `<span>On the new device, open <code>${esc(conn.url || location.origin)}</code> and enter:</span>` +
        `<code class="dv-pin">${esc(pc.code)}</code><span class="dv-left"></span>` +
        `<span>Then the new device shows up in the list above.</span>`;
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
    const b = e.target.closest(".dv-remove");
    if (!b) return;
    const name = b.dataset.name;
    if (!confirm(`Remove "${name}"? It stops working at once and needs a new pairing code to connect again.`)) return;
    try {
        await go.removeDevice(name);
        await loadDevices();
    } catch (err) {
        $("dv-msg").textContent = errText(err);
    }
};

// Once per app start: say so when a newer release is out.
// noteHealth shows a notice when the server finds a problem in itself
// (a broken settings file, an MCP server that didn't start): tap it to
// ask the agent that can diagnose.
// Like the update notice, it stays (other notices and reconnects bring it
// back) until you tap it or close it.
let healthWaiting = null;
async function noteHealth() {
    let problems = [];
    try { problems = (await go.health()) || []; } catch { return; /* an older server */ }
    if (!problems.length) return;
    healthWaiting = problems;
    showHealth();
}

function showHealth() {
    const problems = healthWaiting;
    const first = problems[0];
    const more = problems.length > 1 ? ` (and ${problems.length - 1} more)` : "";
    showBanner(`Something is wrong: ${first.title}${more}. Tap to diagnose.`);
    const b = $("banner");
    b.classList.add("clickable");
    b.onclick = () => {
        healthWaiting = null;
        hideBanner();
        askDiagnose("Gotong found a problem:\n" + problems.map((p) => `${p.title}: ${p.detail}`).join("\n") +
            "\nFind the cause and tell me how to fix it.");
    };
}

// askDiagnose opens the DM of an agent that can diagnose (normally
// @assistant), with text ready to send. avoid: the agent that failed,
// if another one can do it.
async function askDiagnose(text, avoid = "") {
    const can = state.agents.filter((x) => x.canBuildAgents);
    const doctor = can.find((x) => x.handle !== avoid) || can[0];
    if (!doctor) {
        showBanner("No agent can diagnose yet. Turn on \u201cCan build agents\u201d for one (for example @assistant).");
        return;
    }
    await openChannel(`dm-${doctor.handle}`);
    const input = $("composer").querySelector("textarea");
    input.value = text;
    input.dispatchEvent(new Event("input"));
    input.focus();
}

async function noteUpdate() {
    try {
        const v = await go.updateInfo();
        if (v.newer) showBanner(`Gotong ${v.latest} is out. Settings → Version says how to update.`, {info: true});
    } catch { /* an older server: nothing to say */ }
}

async function openSettings() {
    showThemeChoice();
    $("settings-modal").classList.remove("hidden");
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
    });
    loadTeamLimits();
    loadLocalModels();
    loadProjects();
    loadClaudeCode();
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

// ---------- settings: local models ----------

// isLocalID: local/model on the main local server, local@name/model on another.
const isLocalID = (id) => /^local(\/|@[^/]+\/)./.test(String(id || ""));

// One block per server: the main one (local/…) first, then named ones
// (local@name/…), each with its address and what it offers.
function localStatusHTML(st) {
    const ctx = st.contexts || {};
    const tokens = (n) => n.toLocaleString("en-US");
    const model = (m) => `<code>${esc(m)}</code>` + (ctx[m] ? ` <span class="hint">(running, ${tokens(ctx[m])} tokens of context)</span>` : "");
    const small = (st.smallContext || []).map((m) =>
        `<p class="key-error lm-small">${esc(m)} runs with only ${tokens(ctx[m])} tokens of context. Agents with tools need about 16,000; ` +
        `with less, Ollama drops the start of the conversation without telling. Start Ollama with ` +
        `<code>OLLAMA_CONTEXT_LENGTH=16384</code> (or set the context length in the Ollama app's settings), then restart it.</p>`).join("");
    return !st.url ? `<span class="hint">Off.</span>`
        : st.error ? `<span class="key-error">Can't reach it: ${esc(st.error)}</span>`
        : st.models.length ? `<span>${st.models.length} model(s): ${st.models.map(model).join(" ")}</span>${small}`
        : `<span class="hint">Reached, but it has no models yet (for Ollama: <code>ollama pull qwen3:8b</code>).</span>`;
}

function localServerEl(st, first) {
    const el = document.createElement("div");
    el.className = "lm-server";
    el.innerHTML = first
        ? `<div class="lm-head"><b>Main server</b> <span class="hint">models: <code>local/…</code></span></div>`
        : `<div class="lm-head"><label>Name <input class="lm-name" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="e.g. pc2" maxlength="24"/></label>
            <button type="button" class="icon-btn lm-remove" title="Remove this server" aria-label="Remove this server">${icon("close")}</button></div>`;
    el.insertAdjacentHTML("beforeend", `<label>Address <input class="lm-url" autocomplete="off" spellcheck="false"
        placeholder="${first ? "http://127.0.0.1:11434/v1 (empty = off)" : "http://192.168.1.20:11434/v1"}"/></label>
        <div class="lm-status wh-info"${first ? ' id="lm-status"' : ""}></div>`);
    el.querySelector(".lm-url").value = st?.url || "";
    if (!first) {
        el.querySelector(".lm-name").value = st?.name || "";
        el.querySelector(".lm-remove").onclick = () => el.remove();
    }
    el.querySelector(".lm-status").innerHTML = st ? localStatusHTML(st) : `<span class="hint">New: press Save and check.</span>`;
    return el;
}

function showLocalModels(l) {
    // An older server sends only the first server's fields.
    const servers = l.servers?.length ? l.servers : [l];
    const box = $("lm-servers");
    box.innerHTML = "";
    servers.forEach((st, i) => box.appendChild(localServerEl(st, i === 0)));
}

async function loadLocalModels() {
    $("lm-msg").textContent = "";
    try {
        showLocalModels(await go.localModels());
    } catch (err) {
        $("lm-msg").textContent = errText(err);
    }
}

$("lm-add").onclick = () => {
    const box = $("lm-servers");
    if (!box.children.length) box.appendChild(localServerEl(null, true));
    const el = localServerEl(null, false);
    box.appendChild(el);
    el.querySelector(".lm-name").focus();
};

$("lm-save").onclick = async () => {
    const msg = $("lm-msg");
    msg.classList.remove("ok");
    msg.textContent = "Checking…";
    const servers = [...$("lm-servers").querySelectorAll(".lm-server")].map((el) => ({
        name: el.querySelector(".lm-name")?.value.trim().toLowerCase() || "",
        url: el.querySelector(".lm-url").value.trim(),
    })).filter((s, i) => i === 0 || s.name || s.url);
    try {
        // An older server has only one address.
        const l = servers.length > 1 || go.hasLocalServers !== false
            ? await go.setLocalServers(servers).catch((err) => {
                if (servers.length > 1 || !/unknown method|not found/i.test(errText(err))) throw err;
                go.hasLocalServers = false;
                return go.setLocalModels(servers[0]?.url || "");
            })
            : await go.setLocalModels(servers[0]?.url || "");
        showLocalModels(l);
        const list = l.servers?.length ? l.servers : [l];
        const on = list.filter((s) => s.url);
        const down = on.filter((s) => s.error);
        msg.textContent = !on.length ? "Local models are off." : down.length ? "Saved, but a server didn't answer (see above)." : "Saved.";
        if (on.length && !down.length) msg.classList.add("ok");
        forgetModels(); // the pickers list the local models next time
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("cn-test").onclick = async () => {
    const msg = $("cn-msg");
    msg.classList.remove("ok");
    msg.textContent = "Testing…";
    const code = $("cn-token").value.trim();
    try {
        // A pairing code works once, so Test only checks a device token (or the saved one).
        msg.textContent = await go.testConnection($("cn-url").value, code.startsWith("gts_") ? code : "");
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("cn-save").onclick = async () => {
    $("cn-msg").textContent = "Connecting…";
    const code = $("cn-token").value.trim();
    try {
        if (code) await local("Pair", $("cn-url").value, code);
        else await go.setConnection($("cn-url").value, "");
        location.reload();
    } catch (err) {
        $("cn-msg").textContent = errText(err);
    }
};

$("cn-forget").onclick = async () => {
    if (!confirm("Disconnect from this server? You need a new pairing code to connect again.")) return;
    try {
        await local("Disconnect");
        location.reload();
    } catch (err) {
        $("cn-msg").textContent = errText(err);
    }
};

$("ce-retry").onclick = () => location.reload();
$("ce-settings").onclick = () => { $("conn-error").classList.add("hidden"); openSettings(); };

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
        ? `<span><span class="dot on"></span>Web search is on · ${s.searches} of ${s.freeLimit.toLocaleString()} free searches used in ${esc(month)}</span>`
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

// ---------- web app: push notifications ----------

const pushAPI = {
    status: (endpoint) => call("PushStatus", endpoint),
    subscribe: (sub, name, asks, replies) => call("PushSubscribe", sub, name, asks, replies),
    unsubscribe: (endpoint) => call("PushUnsubscribe", endpoint),
    test: (endpoint) => call("PushTest", endpoint),
};

function pushSupported() {
    return window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
}

// swReady is the service worker's registration, or an error after a few
// seconds (it never starts in some in-app browsers or without HTTPS).
function swReady() {
    return Promise.race([
        navigator.serviceWorker.ready,
        new Promise((_, reject) => setTimeout(() => reject(new Error(
            "the app's service worker is not running in this browser; open Gotong from the Home Screen app or in Safari/Chrome over HTTPS")), 4000)),
    ]);
}

async function currentPushSub() {
    const reg = await swReady();
    return reg.pushManager.getSubscription();
}

function npMessage(text, ok = false) {
    $("np-msg").textContent = text;
    $("np-msg").classList.toggle("ok", ok);
}

async function loadPush() {
    npMessage("");
    const on = $("np-on"), off = $("np-off"), test = $("np-test");
    if (!pushSupported()) {
        $("np-status").innerHTML = `<span class="hint">This browser can't get notifications here${window.isSecureContext ? "" : " (it needs HTTPS)"}.` +
            ` On iPhone, add Gotong to the Home Screen and open it from there.</span>`;
        for (const b of [on, off, test]) b.classList.add("hidden");
        return;
    }
    try {
        const sub = await currentPushSub();
        const st = await pushAPI.status(sub?.endpoint || "");
        const active = !!sub && st.subscribed;
        if (active) {
            $("np-asks").checked = st.asks;
            $("np-replies").checked = st.replies;
        }
        $("np-status").innerHTML = active
            ? `<span><span class="dot on"></span>On for this device · ${st.devices} device(s) get notifications</span>`
            : Notification.permission === "denied"
                ? `<span class="key-error">Notifications are blocked for Gotong in this browser's settings.</span>`
                : `<span><span class="dot off"></span>Off for this device</span>`;
        on.textContent = active ? "Save" : "Turn on";
        on.classList.remove("hidden");
        off.classList.toggle("hidden", !active);
        test.classList.toggle("hidden", !active);
    } catch (err) {
        $("np-status").innerHTML = `<span class="hint">Notifications can't be set up here: ${esc(errText(err))}.</span>`;
        for (const b of [on, off, test]) b.classList.add("hidden");
    }
}

function b64ToBytes(b64) {
    const s = atob(b64.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((b64.length + 3) % 4));
    return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

function pushDeviceName() {
    const ua = navigator.userAgent;
    return /iPhone/.test(ua) ? "iPhone" : /iPad/.test(ua) ? "iPad" : /Android/.test(ua) ? "Android phone"
        : /Mac/.test(ua) ? "Mac browser" : /Windows/.test(ua) ? "Windows browser" : "Browser";
}

$("np-on").onclick = async () => {
    npMessage("Turning on…");
    try {
        // Must come straight from the tap (iOS asks only then).
        const perm = await Notification.requestPermission();
        if (perm !== "granted") {
            npMessage("Notifications were not allowed. Allow them for Gotong in this browser's settings.");
            return;
        }
        let sub = await currentPushSub();
        const st = await pushAPI.status(sub?.endpoint || "");
        if (!sub) {
            const reg = await swReady();
            sub = await reg.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: b64ToBytes(st.publicKey)});
        }
        await pushAPI.subscribe(sub.toJSON(), pushDeviceName(), $("np-asks").checked, $("np-replies").checked);
        await loadPush();
        npMessage("Notifications are on. Try Send a test.", true);
    } catch (err) {
        npMessage(errText(err));
    }
};

$("np-off").onclick = async () => {
    try {
        const sub = await currentPushSub();
        if (sub) {
            await pushAPI.unsubscribe(sub.endpoint);
            await sub.unsubscribe();
        }
        await loadPush();
        npMessage("Notifications are off for this device.", true);
    } catch (err) {
        npMessage(errText(err));
    }
};

$("np-test").onclick = async () => {
    try {
        const sub = await currentPushSub();
        await pushAPI.test(sub?.endpoint || "");
        npMessage("Sent. It should appear in a few seconds.", true);
    } catch (err) {
        npMessage(errText(err));
    }
};

// ---------- web app: log out, phone menu ----------

$("web-logout").onclick = () => {
    webToken?.clear();
    location.reload();
};

// On narrow screens the sidebar is a slide-out menu.
const closeNav = () => document.body.classList.remove("nav-open");
$("nav-btn").onclick = () => document.body.classList.toggle("nav-open");
$("nav-scrim").onclick = closeNav;
document.querySelector(".sidebar").addEventListener("click", (e) => {
    // The tool lists and the archived fold open and close in place: keep the menu open.
    if (e.target.closest("#tools, #mcp-errors, .archived-toggle")) return;
    if (e.target.closest("li, .nav a, .brand button, h2 button")) closeNav();
});

fillIcons();

// ---------- tools: MCP servers ----------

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

// ---------- skills ----------

let skills = [];
let editingSkill = null; // id, "" for new

$("skills-btn").onclick = () => openSkills();
$("skill-close").onclick = () => $("skill-modal").classList.add("hidden");

on("chat:skills", (ev) => {
    skills = ev.data || [];
    renderSkillsSide();
    if (!$("skill-modal").classList.contains("hidden")) renderSkillList();
});

async function loadSkills() {
    try {
        skills = (await go.skills()) || [];
    } catch { skills = []; }
    renderSkillsSide();
}

function renderSkillsSide() {
    $("skills-side").innerHTML = skills.length
        ? skills.map((k) => `<li data-id="${esc(k.id)}" title="${esc(k.description)}">${esc(k.name)}</li>`).join("")
        : `<li class="hint empty">None yet</li>`;
    for (const li of $("skills-side").querySelectorAll("li[data-id]")) li.onclick = () => openSkills(li.dataset.id);
}

async function openSkills(id) {
    $("skill-modal").classList.remove("hidden");
    await loadSkills();
    editSkill(id ?? skills[0]?.id ?? "");
}

function renderSkillList() {
    $("skill-list").innerHTML = skills.map((k) =>
        `<li data-id="${esc(k.id)}" class="${k.id === editingSkill ? "active" : ""}">${icon("skill")}${esc(k.name)}${k.warnings?.length ? `<span class="warn-mark" title="Has warnings">${icon("warning")}</span>` : ""}</li>`).join("") +
        `<li data-id="" class="new ${editingSkill === "" ? "active" : ""}">+ New skill</li>`;
    for (const li of $("skill-list").querySelectorAll("li")) li.onclick = () => editSkill(li.dataset.id);
}

function showSkillWarnings(warnings, imported) {
    const box = $("sf-warn");
    box.classList.toggle("hidden", !warnings?.length);
    if (!warnings?.length) return;
    box.innerHTML = `${icon("warning")} <b>Read this skill before you use it.</b>
        ${imported ? `<span class="hint">No agent gets it until you tick one below.</span>` : ""}
        <ul>${warnings.map((w) => `<li>${esc(w)}</li>`).join("")}</ul>`;
}

function fillSkillForm(k, agents) {
    showSkillWarnings(k.warnings, false);
    const fs = k.files || [];
    $("sf-files").classList.toggle("hidden", !fs.length);
    $("sf-files").innerHTML = fs.length ? `Comes with ${fs.length} file(s) the agent can read: ` +
        fs.map((f) => `<code>${esc(f.path)}</code>`).join(", ") : "";
    $("sf-name").value = k.name || "";
    $("sf-desc").value = k.description || "";
    $("sf-instr").value = k.instructions || "";
    $("sf-agents").innerHTML = state.agents.map((a) =>
        `<label class="check"><input type="checkbox" value="${esc(a.handle)}" ${agents.includes(a.handle) ? "checked" : ""}/> @${esc(a.handle)}</label>`).join("");
}

function editSkill(id) {
    editingSkill = id;
    renderSkillList();
    const k = skills.find((x) => x.id === id) || {agents: state.agents.map((a) => a.handle)};
    fillSkillForm(k, k.agents || []);
    $("sf-error").textContent = "";
    $("sf-delete").classList.toggle("hidden", id === "");
    $("sf-copy").classList.toggle("hidden", id === "");
}

const skillAgents = () => [...$("sf-agents").querySelectorAll("input:checked")].map((i) => i.value);
const skillFromForm = () => ({
    ...(skills.find((x) => x.id === editingSkill) || {}),
    id: editingSkill || "",
    name: $("sf-name").value, description: $("sf-desc").value, instructions: $("sf-instr").value,
});

$("skill-form").onsubmit = async (e) => {
    e.preventDefault();
    try {
        const v = await go.saveSkill(skillFromForm(), editingSkill === "", skillAgents());
        await loadSkills();
        editSkill(v.id);
        $("sf-error").textContent = v.warnings?.length ? "Saved, with warnings (see above)." : "Saved.";
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};

$("sf-import").onchange = async (e) => {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    try {
        const k = await go.parseSkill(await file.text());
        if (!k.name) k.name = file.name.replace(/\.(md|markdown)$/i, "").replace(/^skill$/i, "").toLowerCase();
        editingSkill = skills.find((x) => x.name === k.name)?.id ?? "";
        renderSkillList();
        const risky = (k.warnings || []).length > 0;
        fillSkillForm(k, risky ? [] : skillAgents().length ? skillAgents() : state.agents.map((a) => a.handle));
        showSkillWarnings(k.warnings, true);
        $("sf-delete").classList.toggle("hidden", editingSkill === "");
        $("sf-error").textContent = risky
            ? `Loaded ${file.name}. It has warnings: read it carefully before you save it or give it to agents.`
            : `Loaded ${file.name}. Check it, then Save.`;
    } catch (err) {
        $("sf-error").textContent = `${file.name}: ${errText(err)}`;
    }
};

$("sf-copy").onclick = async () => {
    try {
        await navigator.clipboard.writeText(await go.skillMarkdown(skillFromForm()));
        $("sf-error").textContent = "Copied as SKILL.md.";
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};

$("sf-delete").onclick = async () => {
    const btn = $("sf-delete");
    if (btn.dataset.armed !== editingSkill) {
        btn.dataset.armed = editingSkill;
        btn.textContent = "Click again to delete";
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = "Delete"; }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = "Delete";
    try {
        await go.deleteSkill(editingSkill);
        await loadSkills();
        editSkill(skills[0]?.id ?? "");
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};

fillIcons();
