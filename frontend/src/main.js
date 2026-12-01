import {Call, Events} from "@wailsio/runtime";

// Bound Go methods (see chatservice.go). Calling by name avoids depending
// on the generated bindings folder.
const go = {
    status: () => Call.ByName("main.ChatService.Status"),
    send: (text) => Call.ByName("main.ChatService.Send", text),
    cancel: (runId) => Call.ByName("main.ChatService.Cancel", runId),
    setKey: (key) => Call.ByName("main.ChatService.SetAPIKey", key),
};

const $ = (id) => document.getElementById(id);
const messagesEl = $("messages");
const input = $("input");
const menu = $("mention-menu");

let agents = [];          // [{handle, name, model, ...}]
const runs = new Map();   // runId -> {el, body, text, tools: Map}
let totalCost = 0;

// ---------- startup ----------

async function init() {
    const st = await go.status();
    if (st.needsKey) {
        showKeyForm();
        return;
    }
    if (!st.ready) {
        showBanner(`Not ready: ${st.error}`);
        return;
    }
    showReady(st);
}

function showReady(st) {
    $("key-setup").classList.add("hidden");
    $("banner").classList.add("hidden");
    agents = st.agents || [];
    renderSidebar(st);
    for (const m of st.history || []) addMessage(m);
    input.focus();
}

// First run: ask for the OpenRouter key and save it in the config folder.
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
            $("key-error").textContent = String(err.message || err);
        }
    };
}

function renderSidebar(st) {
    $("agents").innerHTML = agents.map((a) =>
        `<li data-handle="${esc(a.handle)}"><span class="avatar">${esc(a.handle[0].toUpperCase())}</span>
         <span><b>@${esc(a.handle)}</b><small>${esc(a.model)}</small></span></li>`).join("");
    $("agents").querySelectorAll("li").forEach((li) =>
        li.addEventListener("click", () => insertMention(li.dataset.handle)));

    $("tools").innerHTML = (st.info.tools || []).map((t) => `<li>${esc(t)}</li>`).join("");
    $("mcp-errors").innerHTML = Object.entries(st.info.mcpErrors || {})
        .map(([k, v]) => `<li title="${esc(v)}">⚠ ${esc(k)}: ${esc(v)}</li>`).join("");
    $("config-dir").textContent = `Config: ${st.info.configDir}`;
}

function showBanner(text) {
    const b = $("banner");
    b.textContent = text;
    b.classList.remove("hidden");
}

// ---------- events from Go ----------

Events.On("chat:message", (ev) => {
    const m = ev.data;
    if (m.authorType === "user") addMessage(m);
});

Events.On("run:start", (ev) => {
    const r = ev.data;
    const el = addMessage({authorType: "agent", author: r.agent, text: "", status: "running"});
    const stop = document.createElement("button");
    stop.className = "stop";
    stop.textContent = "Stop";
    stop.onclick = () => go.cancel(r.runId);
    el.querySelector(".meta").appendChild(stop);
    runs.set(r.runId, {el, body: el.querySelector(".body"), text: "", tools: new Map()});
});

Events.On("run:delta", (ev) => {
    const run = runs.get(ev.data.runId);
    if (!run || !ev.data.text) return;
    run.text += ev.data.text;
    run.body.innerHTML = render(run.text) + '<span class="cursor">▍</span>';
    scrollDown();
});

Events.On("run:tool", (ev) => {
    const t = ev.data;
    const run = runs.get(t.runId);
    if (!run) return;
    let card = run.tools.get(t.callId);
    if (!card) {
        card = document.createElement("details");
        card.className = "tool";
        run.el.insertBefore(card, run.body);
        run.tools.set(t.callId, card);
    }
    const state = t.phase === "start" ? "running…" : (t.isError ? "error" : "done");
    card.className = `tool ${t.phase === "end" ? (t.isError ? "err" : "ok") : ""}`;
    card.innerHTML = `<summary>🔧 ${esc(t.tool)} — ${state}</summary>
        <pre>args: ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}`;
    scrollDown();
});

Events.On("run:end", (ev) => {
    const e = ev.data;
    const run = runs.get(e.runId);
    if (!run) return;
    runs.delete(e.runId);
    run.el.querySelector(".stop")?.remove();
    run.el.classList.remove("running");
    const text = e.message ? e.message.text : run.text;
    run.body.innerHTML = render(text);
    if (e.status !== "done") {
        run.el.classList.add(e.status);
        if (e.error) run.body.innerHTML += `<div class="error">${esc(e.error)}</div>`;
    }
    const u = e.usage || {};
    totalCost += u.cost || 0;
    run.el.querySelector(".meta").insertAdjacentHTML("beforeend",
        `<span class="usage">${e.steps} step(s) · ${u.total_tokens || 0} tok · $${(u.cost || 0).toFixed(5)}</span>`);
    $("cost").textContent = `session $${totalCost.toFixed(4)}`;
    scrollDown();
});

// ---------- messages ----------

function addMessage(m) {
    const el = document.createElement("div");
    el.className = `msg ${m.authorType} ${m.status === "running" ? "running" : ""} ${m.status && m.status !== "done" && m.status !== "running" ? m.status : ""}`;
    const who = m.authorType === "user" ? "you" : `@${m.author}`;
    el.innerHTML = `<div class="meta"><b>${esc(who)}</b></div><div class="body">${render(m.text || "")}</div>`;
    messagesEl.appendChild(el);
    scrollDown();
    return el;
}

function scrollDown() {
    messagesEl.scrollTop = messagesEl.scrollHeight;
}

// Tiny, safe markdown: code blocks, inline code, bold, @mentions. Everything
// is HTML-escaped first. Phase 1 can switch to a real markdown library.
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

// ---------- composer + @mention autocomplete ----------

$("composer").addEventListener("submit", async (e) => {
    e.preventDefault();
    const text = input.value.trim();
    if (!text) return;
    input.value = "";
    autoGrow();
    hideMenu();
    try {
        await go.send(text);
    } catch (err) {
        showBanner(String(err.message || err));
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
            completeMention(items[Math.max(i, 0)].dataset.handle);
            return;
        }
        if (e.key === "Escape") {
            hideMenu();
            return;
        }
    }
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        $("composer").requestSubmit();
    }
});

input.addEventListener("input", () => {
    autoGrow();
    const q = currentMentionQuery();
    if (q === null) return hideMenu();
    const matches = agents.filter((a) => a.handle.startsWith(q.toLowerCase()));
    if (!matches.length) return hideMenu();
    menu.innerHTML = matches.map((a, i) =>
        `<div data-handle="${esc(a.handle)}" class="${i === 0 ? "sel" : ""}"><b>@${esc(a.handle)}</b> ${esc(a.name || "")}</div>`).join("");
    menu.querySelectorAll("div").forEach((d) =>
        d.addEventListener("mousedown", (ev) => { ev.preventDefault(); completeMention(d.dataset.handle); }));
    menu.classList.remove("hidden");
});

// Returns the text after "@" if the cursor is inside a mention, else null.
function currentMentionQuery() {
    const before = input.value.slice(0, input.selectionStart);
    const m = before.match(/(?:^|\s)@([a-zA-Z0-9_-]*)$/);
    return m ? m[1] : null;
}

function completeMention(handle) {
    const pos = input.selectionStart;
    const before = input.value.slice(0, pos).replace(/@([a-zA-Z0-9_-]*)$/, `@${handle} `);
    input.value = before + input.value.slice(pos);
    input.selectionStart = input.selectionEnd = before.length;
    hideMenu();
    input.focus();
}

function insertMention(handle) {
    const sep = input.value && !input.value.endsWith(" ") ? " " : "";
    input.value += `${sep}@${handle} `;
    input.focus();
}

function hideMenu() {
    menu.classList.add("hidden");
}

function autoGrow() {
    input.style.height = "auto";
    input.style.height = Math.min(input.scrollHeight, 200) + "px";
}

init().catch((err) => showBanner(String(err.message || err)));
