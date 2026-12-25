// Opening channels and threads, unread counts, channel options (archive, delete).

import {$, go, on, state} from "./core.js";
import {errText, hideBanner, showBanner} from "./notices.js";
import {loadGroup} from "./tggroup.js";
import {
    addChannel, botIcon, channelLabel, loadAsks, recolorMessages, renderAgentSelect, renderSidebar,
} from "./sidebar.js";
import {
    aboutMeApprovalCard, AGENT_CHANGE_TOOLS, agentApprovalCard, DETAIL_CARDS, detailApprovalCard, SKILL_ROUTINE_TOOLS,
    specApprovalCard, syncRuns, toolApprovalCard, updateDock, watchApproval,
} from "./runs.js";
import {foldSteered, loadPins, messageEl, scrollDown} from "./messages.js";
import {esc} from "./markdown.js";
import {saveDownload, savedText, textToB64} from "./composer.js";
import {renderAgentList} from "./agenteditor.js";
import {renderArchived} from "./settings.js";
import {repaintMentions} from "./mentionfield.js";
import {fillProjectSelect, hideTask, loadTask} from "./projects.js";

// ---------- channel view ----------

let openSeq = 0; // only the newest openChannel draws its messages

export async function openChannel(id) {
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
    foldSteered(list);
    scrollDown(list);
    $("composer").querySelector("textarea").focus();
}

// ---------- thread view ----------

export async function openThread(rootId) {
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
    foldSteered(list);
    scrollDown(list);
    loadTask(rootId);
    $("thread-composer").querySelector("textarea").focus();
}

export function closeThread() {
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
export function reportViewing(again = false) {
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
export function targetList(channelId, threadRootId) {
    if (threadRootId) return state.thread === threadRootId ? $("thread-messages") : null;
    return channelId === state.current ? $("messages") : null;
}

const repliesText = (n) => (n === 1 ? "1 reply" : `${n} replies`);

// Thread replies update the "N replies" link on their root message, and
// the count at the top of the thread panel when that thread is open.
export function bumpReplies(rootId, by = 1) {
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
export function markUnread(channelId) {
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

export async function loadUnread() {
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

on("chat:channel", (ev) => addChannel(ev.data));

// ---------- archive and delete channels ----------

export const isArchived = (id) => !!state.channels.find((c) => c.id === id)?.archived;

// showChannelState fits the screen to the open channel: the options button
// (every channel and DM can be exported), and no composer in an archived
// channel.
export function showChannelState(c) {
    const archived = !!c?.archived;
    $("channel-opts-btn").classList.toggle("hidden", !c);
    $("composer").classList.toggle("hidden", archived);
    $("thread-composer").classList.toggle("hidden", archived);
    $("archived-bar").classList.toggle("hidden", !archived);
    $("chat-hint").classList.toggle("hidden", archived);
}

export function setChannel(c) {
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

export let coChannel = null;
const closeChannelOpts = () => {
    coChannel = null;
    $("channel-opts-modal").classList.add("hidden");
};

// canManage: #main and DMs can't be archived, deleted or get a project;
// they only get Export.
const canManage = (c) => c.kind === "channel" && c.id !== "main";

export function fillChannelOpts(c) {
    coChannel = c;
    $("co-title").textContent = c.kind === "dm" ? `@${c.name}` : `#${c.name}`;
    $("co-manage").classList.toggle("hidden", !canManage(c));
    $("co-archive-title").textContent = c.archived ? "Unarchive channel" : "Archive channel";
    $("co-archive-hint").textContent = c.archived
        ? "Shows the channel in the list again, so you and agents can write in it."
        : "Hides the channel from the list and makes it read-only. Messages stay and search still finds them. You can unarchive it any time.";
    $("co-archive").textContent = c.archived ? "Unarchive" : "Archive";
    if (canManage(c)) fillProjectSelect(c);
    loadGroup(c);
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

export async function setArchived(c, archived, msgEl) {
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
    repaintMentions();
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
export function addApprovalCard(run, a) {
    if ($(`approval-${a.id}`)) return;
    const card = a.tool === "builtin__update_about_me" ? aboutMeApprovalCard(a)
        : DETAIL_CARDS[a.tool] ? detailApprovalCard(a, DETAIL_CARDS[a.tool])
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
