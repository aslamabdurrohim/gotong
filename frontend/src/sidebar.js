// The sidebar: channels, "Needs you", tools and the new-channel dialog.

import {t} from "./i18n.js";
import {groupTools, icon, toolName} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {openChannel, openThread} from "./channels.js";
import {esc, setMentionColor} from "./markdown.js";
import {linkHands, markAsks} from "./hands.js";
import {closeNav} from "./webapp.js";
import {renderMemberPicker, pickedMembers} from "./members.js";

// The MCP server a tool comes from: "repo-go-ro__go_vet" → "repo-go-ro".
export const serverOf = (tool) => tool.slice(0, tool.indexOf("__"));

// Servers started with "-readonly" in their args (gotools -readonly),
// loaded from go.mcpServers, so the tool lists can say "read-only".
export const readOnlyServers = new Set();
let lastRenderSt = null;
export async function loadReadOnly() {
    try {
        const servers = await go.mcpServers() || [];
        readOnlyServers.clear();
        for (const s of servers) {
            if ((s.config?.args || []).includes("-readonly")) readOnlyServers.add(s.name);
        }
    } catch { /* keep the old set */ }
    if (lastRenderSt) renderTools(lastRenderSt);
}

// ---------- sidebar ----------

// Bot icons: one bot, in the agent's color. Agents that no longer exist
// get a grey one.
export const COLORS = ["blue", "green", "amber", "pink", "teal", "orange", "purple", "red", "sky", "lime"];

export function agentColor(handle) {
    const c = state.agents.find((a) => a.handle === handle)?.color;
    return COLORS.includes(c) ? c : "none";
}

setMentionColor((handle) => `c-${agentColor(handle)}`);

// You: a person, never a bot.
export function youIcon() {
    return `<span class="bot human" aria-hidden="true">${icon("person")}</span>`;
}

export const YOU_RE = /(^|[^\w@])@you\b/i;

export function botIcon(handle) {
    return `<span class="bot c-${agentColor(handle)}" aria-hidden="true">${icon("agents")}</span>`;
}

// After an agent's color changes, repaint what is already on screen.
export function recolorMessages() {
    for (const el of document.querySelectorAll(".msg.agent[data-author]")) {
        const cls = `c-${agentColor(el.dataset.author)}`;
        el.className = el.className.replace(/\bc-[a-z]+\b/g, "").trim() + " " + cls;
        el.querySelector(".meta .bot")?.setAttribute("class", `bot ${cls}`);
    }
    for (const el of document.querySelectorAll(".msg .mention:not(.you)")) {
        el.className = `mention c-${agentColor(el.textContent.slice(1).toLowerCase())}`;
    }
    for (const id of ["messages", "thread-messages"]) linkHands($(id));
    const c = state.channels.find((x) => x.id === state.current);
    if (c?.kind === "dm") $("chat-title").innerHTML = botIcon(c.dmAgent) + esc(channelLabel(c));
}

// ---------- "Needs you": agent replies that mention @you ----------

export async function loadAsks() {
    try {
        state.asks = (await go.needsYou()) || [];
    } catch {
        state.asks = [];
    }
    renderAsks();
}

// plainText drops the markdown that render() would format (code fences,
// backticks, bold, links, headings, quotes) for one-line previews.
export function plainText(text) {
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
        // A reminder you set ("Remind me about this") is not an agent.
        const who = a.agent === "reminder" ? `${icon("routine")}<b>${esc(t("sidebar.reminder"))}</b>` : `${botIcon(a.agent)}<b>@${esc(a.agent)}</b>`;
        const text = a.agent === "reminder" ? a.text.replace(/^Reminder: /, "") : a.text;
        return `<li data-id="${esc(a.id)}" title="${esc(text)}"><span class="ask-text">` +
            `${who} <span class="ask-where">${esc(where)}</span><br>${esc(plainText(text))}</span>` +
            `<button class="icon-btn ask-done" title="Done (close without answering)">${icon("close")}</button></li>`;
    }).join("");
    renderSidebar();
    markAsks();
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

// ---------- channels, tools and the new-channel dialog ----------

export function channelLabel(c) {
    return c.kind === "dm" ? `@${c.dmAgent}` : `# ${c.name}`;
}

export function renderSidebar() {
    const item = (c) => {
        const n = state.unread.get(c.id) || 0;
        const cls = [c.id === state.current ? "active" : "", n ? "unread" : "",
            state.asks.some((a) => a.channelId === c.id) ? "needs-you" : ""].join(" ");
        const bot = c.kind === "dm" ? botIcon(c.dmAgent) : "";
        const badge = n ? `<span class="unread-count" title="${n} new">${n > 99 ? "99+" : n}</span>` : "";
        return `<li class="${cls}" data-id="${esc(c.id)}">${bot}<span class="nav-label">${esc(channelLabel(c))}</span>${badge}</li>`;
    };
    // Archived channels are listed in Settings, not here.
    $("channels").innerHTML = state.channels.filter((c) => c.kind === "channel" && !c.archived).map(item).join("");
    const live = new Set(state.agents.map((a) => a.handle));
    $("dms").innerHTML = state.channels.filter((c) => c.kind === "dm" && live.has(c.dmAgent)).map(item).join("");
    for (const li of document.querySelectorAll(".nav li[data-id]")) {
        li.onclick = () => openChannel(li.dataset.id);
    }
    markWorking();
    // "What did I miss?" shows while agents' replies wait unread.
    let unread = 0;
    for (const n of state.unread.values()) unread += n;
    $("catchup-btn").classList.toggle("hidden", unread === 0);
    $("catchup-count").textContent = unread > 99 ? "99+" : String(unread);
}

// markWorking says which agents are working now, next to their name. It
// changes only that word, so a tap on the list is never lost to a redraw.
export function markWorking() {
    const busy = new Set([...state.runs.values()].map((r) => r.agent));
    for (const li of $("dms").querySelectorAll("li[data-id]")) {
        const works = busy.has(li.dataset.id.replace(/^dm-/, ""));
        const tag = li.querySelector(".working");
        if (works && !tag) li.querySelector(".nav-label").insertAdjacentHTML("afterend", `<small class="working">${esc(t("sidebar.working"))}</small>`);
        if (!works) tag?.remove();
    }
}

// Scheduled, Skills and Tools are folded at the bottom of the menu; which
// ones are open is kept on this device.
const FOLDS_KEY = "gotong.folds";
function openFolds() {
    try {
        return new Set(JSON.parse(localStorage.getItem(FOLDS_KEY) || "[]"));
    } catch {
        return new Set();
    }
}
for (const b of document.querySelectorAll(".fold-btn")) {
    const id = b.getAttribute("aria-controls");
    const show = (open) => {
        b.setAttribute("aria-expanded", String(open));
        $(id).classList.toggle("hidden", !open);
    };
    show(openFolds().has(id));
    b.onclick = () => {
        const open = b.getAttribute("aria-expanded") !== "true";
        show(open);
        const all = openFolds();
        if (open) all.add(id); else all.delete(id);
        try { localStorage.setItem(FOLDS_KEY, JSON.stringify([...all])); } catch { /* no storage: until the page reloads */ }
        if (open) $(id).scrollIntoView({block: "nearest"});
    };
}

// The sidebar shows one line per tool source ("Built-in · 13"); tap it to
// see the tools. Which ones are open is kept while the app runs.
const openToolGroups = new Set();
export function renderTools(st) {
    lastRenderSt = st;
    $("fold-tools-count").textContent = (st.info.tools || []).length || "";
    $("tools").innerHTML = groupTools(st.info.tools || []).map(([source, ids]) =>
        `<li class="tool-group"><details data-src="${esc(source)}"${openToolGroups.has(source) ? " open" : ""}>` +
        `<summary><span class="tool-source">${esc(source)}</span>${readOnlyServers.has(serverOf(ids[0])) ? `<span class="ro-label">${esc(t("sidebar.read_only"))}</span>` : ""}<span class="tool-count">${ids.length}</span></summary><ul>` +
        ids.map((t) => `<li title="${esc(t)}">${esc(toolName(t))}</li>`).join("") + `</ul></details></li>`).join("");
    for (const d of $("tools").querySelectorAll("details")) {
        d.ontoggle = () => (d.open ? openToolGroups.add(d.dataset.src) : openToolGroups.delete(d.dataset.src));
    }
    $("mcp-errors").innerHTML = Object.entries(st.info.mcpErrors || {})
        .map(([k, v]) => `<li title="${esc(v)}">${icon("warning")}<span>${esc(t("sidebar.could_not_start", {name: k, error: v}))}</span></li>`).join("");
    if (st.info.configDir) state.configDir = st.info.configDir;
}

export function renderAgentSelect() {
    const def = $("new-channel-agent").value;
    $("new-channel-agent").innerHTML = `<option value="">${esc(t("sidebar.no_default_agent"))}</option>` +
        state.agents.map((a) => `<option value="${esc(a.handle)}">@${esc(a.handle)}</option>`).join("");
    if (state.agents.some((a) => a.handle === def)) $("new-channel-agent").value = def;
    renderMemberPicker();
}

const closeChannelDialog = () => $("channel-modal").classList.add("hidden");
$("new-channel-btn").onclick = () => {
    $("new-channel-name").value = "";
    $("new-channel-agent").value = "";
    $("new-channel-members").innerHTML = "";
    renderMemberPicker();
    $("new-channel-error").textContent = "";
    $("channel-modal").classList.remove("hidden");
    $("new-channel-name").focus();
};
$("new-channel-agent").onchange = renderMemberPicker;
$("new-channel-cancel").onclick = closeChannelDialog;
$("new-channel-close").onclick = closeChannelDialog;
$("channel-modal").addEventListener("keydown", (e) => { if (e.key === "Escape") closeChannelDialog(); });
$("new-channel-form").onsubmit = async (e) => {
    e.preventDefault();
    $("new-channel-error").textContent = "";
    try {
        const name = $("new-channel-name").value, def = $("new-channel-agent").value;
        const members = pickedMembers().filter((h) => h !== def);
        // No members picked: the old call, which an older server knows too.
        const c = members.length ? await go.createChannelWith(name, def, members) : await go.createChannel(name, def);
        closeChannelDialog();
        addChannel(c);
        openChannel(c.id);
    } catch (err) {
        $("new-channel-error").textContent = errText(err);
    }
};

export function addChannel(c) {
    if (!state.channels.some((x) => x.id === c.id)) state.channels.push(c);
    renderSidebar();
}
