import {Call, Events} from "@wailsio/runtime";

// Bound Go methods (see chatservice.go). Calling by name avoids depending
// on the generated bindings folder.
const call = (method, ...args) => Call.ByName(`main.ChatService.${method}`, ...args);
const go = {
    status: () => call("Status"),
    setKey: (key) => call("SetAPIKey", key),
    createChannel: (name, agent) => call("CreateChannel", name, agent),
    history: (channelId) => call("History", channelId),
    thread: (rootId) => call("Thread", rootId),
    send: (channelId, threadRootId, text) => call("Send", channelId, threadRootId, text),
    cancel: (runId) => call("Cancel", runId),
};

const $ = (id) => document.getElementById(id);

const state = {
    agents: [],
    channels: [],      // [{id, kind, name, dmAgent, defaultAgent}]
    current: null,     // channel id shown in the middle
    thread: null,      // root message id shown in the thread panel
    unread: new Set(), // channel ids with new messages
    runs: new Map(),   // runId -> {channelId, threadRootId, el, body, text, tools}
    cost: 0,
};

// ---------- startup ----------

async function init() {
    const st = await go.status();
    if (st.needsKey) return showKeyForm();
    if (!st.ready) return showBanner(`Not ready: ${st.error}`);
    showReady(st);
}

function showReady(st) {
    $("key-setup").classList.add("hidden");
    $("banner").classList.add("hidden");
    state.agents = st.agents || [];
    state.channels = st.channels || [];
    renderTools(st);
    renderAgentSelect();
    openChannel(state.channels.find((c) => c.kind === "channel")?.id || state.channels[0]?.id);
}

function showKeyForm() {
    $("key-setup").classList.remove("hidden");
    $("key-input").focus();
    $("key-form").onsubmit = async (e) => {
        e.preventDefault();
        const key = $("key-input").value.trim();
        if (!key) return;
        $("key-error").textContent = "";
        try {
            const st = await go.setKey(key);
            $("key-input").value = "";
            if (st.ready) showReady(st);
            else $("key-error").textContent = st.error || "Could not start.";
        } catch (err) {
            $("key-error").textContent = errText(err);
        }
    };
}

function showBanner(text) {
    const b = $("banner");
    b.textContent = text;
    b.classList.remove("hidden");
}

function errText(err) {
    return String(err?.message || err);
}

// ---------- sidebar ----------

function channelLabel(c) {
    return c.kind === "dm" ? `@${c.dmAgent}` : `# ${c.name}`;
}

function renderSidebar() {
    const item = (c) => {
        const cls = [c.id === state.current ? "active" : "", state.unread.has(c.id) ? "unread" : ""].join(" ");
        return `<li class="${cls}" data-id="${esc(c.id)}">${esc(channelLabel(c))}</li>`;
    };
    $("channels").innerHTML = state.channels.filter((c) => c.kind === "channel").map(item).join("");
    $("dms").innerHTML = state.channels.filter((c) => c.kind === "dm").map(item).join("");
    for (const li of document.querySelectorAll(".nav li")) {
        li.onclick = () => openChannel(li.dataset.id);
    }
}

function renderTools(st) {
    $("tools").innerHTML = (st.info.tools || []).map((t) => `<li>${esc(t)}</li>`).join("");
    $("mcp-errors").innerHTML = Object.entries(st.info.mcpErrors || {})
        .map(([k, v]) => `<li title="${esc(v)}">⚠ ${esc(k)}: ${esc(v)}</li>`).join("");
    $("config-dir").textContent = `Config: ${st.info.configDir}`;
}

function renderAgentSelect() {
    $("new-channel-agent").innerHTML = `<option value="">No default agent</option>` +
        state.agents.map((a) => `<option value="${esc(a.handle)}">Default: @${esc(a.handle)}</option>`).join("");
}

$("new-channel-btn").onclick = () => {
    $("new-channel-form").classList.toggle("hidden");
    $("new-channel-name").focus();
};
$("new-channel-cancel").onclick = () => $("new-channel-form").classList.add("hidden");
$("new-channel-form").onsubmit = async (e) => {
    e.preventDefault();
    $("new-channel-error").textContent = "";
    try {
        const c = await go.createChannel($("new-channel-name").value, $("new-channel-agent").value);
        $("new-channel-name").value = "";
        $("new-channel-form").classList.add("hidden");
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

async function openChannel(id) {
    if (!id) return;
    state.current = id;
    state.unread.delete(id);
    closeThread();
    renderSidebar();

    const c = state.channels.find((x) => x.id === id);
    $("chat-title").textContent = channelLabel(c);
    $("chat-hint").textContent = c.kind === "dm"
        ? "direct chat"
        : c.defaultAgent ? `@${c.defaultAgent} answers when nobody is mentioned` : "@mention an agent to get an answer";
    $("composer").querySelector("textarea").placeholder =
        c.kind === "dm" ? `Message @${c.dmAgent}` : `Message #${c.name} — use @handle to ask a specific agent`;

    const list = $("messages");
    list.innerHTML = "";
    try {
        for (const m of (await go.history(id)) || []) list.appendChild(messageEl(m, true));
    } catch (err) {
        showBanner(errText(err));
    }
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
            if (i === 0) list.insertAdjacentHTML("beforeend", `<div class="divider">${msgs.length - 1} replies</div>`);
        });
    } catch (err) {
        showBanner(errText(err));
    }
    for (const run of state.runs.values()) {
        if (run.threadRootId === rootId) list.appendChild(run.el);
    }
    scrollDown(list);
    $("thread-composer").querySelector("textarea").focus();
}

function closeThread() {
    state.thread = null;
    $("thread").classList.add("hidden");
    $("app").classList.remove("with-thread");
}

$("thread-close").onclick = closeThread;

// ---------- where does a message belong? ----------

// Returns the list element a message/run should be shown in, or null if
// it is not visible right now.
function targetList(channelId, threadRootId) {
    if (threadRootId) return state.thread === threadRootId ? $("thread-messages") : null;
    return channelId === state.current ? $("messages") : null;
}

// Thread replies update the "N replies" link on their root message.
function bumpReplies(rootId, by = 1) {
    const root = $("messages").querySelector(`.msg[data-id="${CSS.escape(rootId)}"]`);
    if (!root) return;
    const n = Number(root.dataset.replies || 0) + by;
    root.dataset.replies = n;
    root.querySelector(".replies").textContent = n === 1 ? "1 reply" : `${n} replies`;
    root.querySelector(".replies").classList.remove("hidden");
}

function markUnread(channelId) {
    if (channelId === state.current) return;
    state.unread.add(channelId);
    renderSidebar();
}

// ---------- events from Go ----------

Events.On("chat:channel", (ev) => addChannel(ev.data));

Events.On("chat:message", (ev) => {
    const m = ev.data;
    if (m.authorType !== "user") return; // agent replies arrive with run:end
    const list = targetList(m.channelId, m.threadRootId);
    if (list) {
        list.appendChild(messageEl(m, !m.threadRootId));
        scrollDown(list);
    }
    if (m.threadRootId) bumpReplies(m.threadRootId);
    else if (!list) markUnread(m.channelId);
});

Events.On("run:start", (ev) => {
    const r = ev.data;
    const el = messageEl({authorType: "agent", author: r.agent, text: "", status: "running"}, false);
    const stop = document.createElement("button");
    stop.className = "stop";
    stop.textContent = "Stop";
    stop.onclick = () => go.cancel(r.runId);
    el.querySelector(".meta").appendChild(stop);
    const run = {channelId: r.channelId, threadRootId: r.threadRootId || "", el, body: el.querySelector(".body"), text: "", tools: new Map()};
    state.runs.set(r.runId, run);
    const list = targetList(run.channelId, run.threadRootId);
    if (list) {
        list.appendChild(el);
        scrollDown(list);
    }
});

Events.On("run:delta", (ev) => {
    const run = state.runs.get(ev.data.runId);
    if (!run || !ev.data.text) return;
    run.text += ev.data.text;
    run.body.innerHTML = render(run.text) + '<span class="cursor">▍</span>';
    scrollIfShown(run);
});

Events.On("run:tool", (ev) => {
    const t = ev.data;
    const run = state.runs.get(t.runId);
    if (!run) return;
    let card = run.tools.get(t.callId);
    if (!card) {
        card = document.createElement("details");
        run.el.insertBefore(card, run.body);
        run.tools.set(t.callId, card);
    }
    const label = t.phase === "start" ? "running…" : (t.isError ? "error" : "done");
    card.className = `tool ${t.phase === "end" ? (t.isError ? "err" : "ok") : ""}`;
    card.innerHTML = `<summary>🔧 ${esc(t.tool)} — ${label}</summary>
        <pre>args: ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}`;
    scrollIfShown(run);
});

Events.On("run:end", (ev) => {
    const e = ev.data;
    const run = state.runs.get(e.runId);
    if (!run) return;
    state.runs.delete(e.runId);
    run.el.querySelector(".stop")?.remove();
    run.el.classList.remove("running");
    run.body.innerHTML = render(e.message ? e.message.text : run.text);
    if (e.message) run.el.dataset.id = e.message.id;
    if (e.status !== "done") {
        run.el.classList.add(e.status);
        if (e.error) run.body.innerHTML += `<div class="error">${esc(e.error)}</div>`;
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
        if (!targetList(run.channelId, "")) markUnread(run.channelId);
    }
    scrollIfShown(run);
});

function scrollIfShown(run) {
    const list = targetList(run.channelId, run.threadRootId);
    if (list && run.el.parentElement === list) scrollDown(list);
}

// ---------- message elements ----------

// topLevel: show "Reply" / "N replies" links that open the thread panel.
function messageEl(m, topLevel) {
    const el = document.createElement("div");
    const status = m.status && m.status !== "done" ? m.status : "";
    el.className = `msg ${m.authorType} ${status}`;
    if (m.id) el.dataset.id = m.id;
    const who = m.authorType === "user" ? "you" : `@${m.author}`;
    el.innerHTML = `<div class="meta"><b>${esc(who)}</b></div><div class="body">${render(m.text || "")}</div>`;
    if (topLevel && m.id) addThreadLinks(el, m);
    return el;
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

// Tiny, safe markdown: code blocks, inline code, bold, @mentions. Everything
// is HTML-escaped first.
function render(text) {
    const parts = esc(text).split(/```/);
    return parts.map((p, i) => {
        if (i % 2 === 1) return `<pre><code>${p.replace(/^[a-zA-Z0-9_-]*\n/, "")}</code></pre>`;
        return p
            .replace(/`([^`]+)`/g, "<code>$1</code>")
            .replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
            .replace(/(^|\s)@([a-zA-Z0-9_-]+)/g, '$1<span class="mention">@$2</span>')
            .replace(/\n/g, "<br>");
    }).join("");
}

function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) =>
        ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
}

// ---------- composers + @mention autocomplete ----------

setupComposer($("composer"), (text) => go.send(state.current, "", text));
setupComposer($("thread-composer"), (text) => go.send(state.current, state.thread, text));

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

    form.addEventListener("submit", async (e) => {
        e.preventDefault();
        const text = input.value.trim();
        if (!text || !state.current) return;
        input.value = "";
        autoGrow();
        hideMenu();
        try {
            await send(text);
        } catch (err) {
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
            `<div data-handle="${esc(a.handle)}" class="${i === 0 ? "sel" : ""}"><b>@${esc(a.handle)}</b> ${esc(a.name || "")}</div>`).join("");
        menu.querySelectorAll("div").forEach((d) =>
            d.addEventListener("mousedown", (ev) => { ev.preventDefault(); complete(d.dataset.handle); }));
        menu.classList.remove("hidden");
    });
}

init().catch((err) => showBanner(errText(err)));
