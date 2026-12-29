// The agent editor: settings, Telegram, notes, activity, knowledge files.

import {locale} from "./i18n.js";
import {groupTools, icon, toolName} from "./icons.js";
import {attachModelPicker} from "./modelpicker.js";
import {$, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {botIcon, COLORS, readOnlyServers, serverOf} from "./sidebar.js";
import {openChannel, openThread} from "./channels.js";
import {defaultPolicy, setLimitFields, SWITCH_TOOLS} from "./runs.js";
import {shortWhen} from "./messages.js";
import {esc} from "./markdown.js";
import {isLocalID} from "./localmodels.js";

// showMsg writes the line under the editor's buttons: green for a success
// ("Saved."), red for a problem.
function showMsg(text, ok = false) {
    const el = $("af-error");
    el.textContent = text;
    el.classList.toggle("ok", ok && !!text);
}

// openAgentDraft opens the agent editor filled with an agent's proposal,
// so you can change it before saving yourself.
let draftExtra = {}; // draft fields the editor has no input for (skills)
export async function openAgentDraft(ag, isNew, by) {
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
    $("af-thinking").value = ag.thinking || "";
    fillHandOff(ag.handle || "", ag.handOff || "");
    $("af-tools").checked = !!ag.useTools;
    setAccess(ag.access || "");
    $("af-fallbacks").value = (ag.fallbacks || []).join(", ");
    renderPolicies(ag.toolPolicy || {});
    if (isNew && (ag.skills || []).length) draftExtra = {skills: ag.skills};
    showModelInfo();
    showMsg(`Draft from @${by}. Check it, then Save.`);
}

// "Help me write this": open a DM with an agent that can build agents,
// with a message about the agent you are editing.
$("af-help").onclick = async () => {
    const builder = state.agents.find((x) => x.canBuildAgents && x.handle !== editing);
    if (!builder) {
        // Right under the button: the form's own message line is far below,
        // off the screen on a phone.
        $("af-help-msg").textContent = state.agents.some((x) => x.canBuildAgents)
            ? `@${editing} can build agents, but an agent can't change itself. Edit it here, or turn on \u201cCan build agents\u201d for another agent (make one with + New agent) and ask that one.`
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

// ---------- agent editor ----------

let editing = null; // handle being edited, or "" for a new agent
let modelsLoaded = false;
let modelsPromise = null; // the model list, loaded once (see forgetModels)

export function loadModels() {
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
    attachModelPicker($("pdf-model"), {load: loadModels, only: (m) => m.pdfs}),
];

// forgetModels makes the pickers load the list again (local models changed).
export function forgetModels() {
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

// openAgentEditorAt opens the editor on one agent (the setup check's Open).
export function openAgentEditorAt(handle) {
    openAgentEditor();
    editAgent(handle);
}

// fillHandOff lists the agents this one can hand off to (not itself).
function fillHandOff(self, current) {
    const others = state.agents.map((a) => a.handle).filter((h) => h !== self);
    if (current && !others.includes(current)) others.push(current);
    $("af-handoff").innerHTML = `<option value="">No one (the reply ends here)</option>` +
        others.map((h) => `<option value="${esc(h)}">@${esc(h)}</option>`).join("");
    $("af-handoff").value = current;
}

export function renderAgentList() {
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
    $("af-thinking").value = a.thinking || "";
    fillHandOff(a.handle || "", a.handOff || "");
    $("af-tools").checked = !!a.useTools;
    setAccess(a.access || "");
    $("af-build").checked = !!a.canBuildAgents;
    $("af-aboutme").checked = !a.skipAboutMe;
    $("af-alltools").checked = !!a.allTools;
    loadTelegram(handle);
    $("af-fallbacks").value = (a.fallbacks || []).join(", ");
    draftExtra = {};
    renderNotes(handle);
    renderDocs(handle);
    $("af-delete").classList.toggle("hidden", handle === "");
    $("af-activity").classList.toggle("hidden", handle === "");
    showMsg("");
    $("af-help-msg").textContent = "";
    renderPolicies(a.toolPolicy || {}, {newAgent: handle === ""});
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

// The agent's tools, one accordion section per group (Built-in, then each
// MCP server). Each tool has a checkbox (off: the agent doesn't get it at all;
// stored as "deny") and, when on, Run without asking / Ask me first. A server
// also has "New tools from this server" ("<server>__*"), for tools it adds
// later. New agents start with every MCP server off: pick what they need.
const PERMS = [["auto", "Run without asking"], ["ask", "Ask me first"]];
const permSelect = (key, cur, label, extra = "", withDeny = false) =>
    `<select data-tool="${esc(key)}" aria-label="${esc(label)}"${extra}>` +
    [...PERMS, ...(withDeny ? [["deny", "Don't use"]] : [])]
        .map(([v, text]) => `<option value="${v}" ${cur === v ? "selected" : ""}>${text}</option>`).join("") +
    `</select>`;

// The permission level (agent.Access): "ask", "" (standard) or "full".
function getAccess() {
    return document.querySelector('input[name="af-access"]:checked')?.value || "";
}

function setAccess(level) {
    const radio = document.querySelector(`input[name="af-access"][value="${level}"]`) ||
        document.querySelector('input[name="af-access"][value=""]');
    radio.checked = true;
    showAccess();
}

// showAccess shows the levels when the agent can use tools. At Ask first
// and Full access the level decides how every tool runs, so the per-tool
// Auto/Ask choices are hidden; ticking which tools it has stays.
function showAccess() {
    const tools = $("af-tools").checked;
    $("af-access").classList.toggle("hidden", !tools);
    $("af-policies").classList.toggle("level-set", getAccess() !== "");
}
for (const r of document.querySelectorAll('input[name="af-access"]')) r.onchange = showAccess;

function renderPolicies(policy, {newAgent = false} = {}) {
    const box = $("af-policies");
    box.classList.toggle("hidden", !$("af-tools").checked || !state.tools.length);
    const open = new Set([...box.querySelectorAll("details[open]")].map((d) => d.dataset.src));
    box.innerHTML = groupTools(state.tools.filter((t) => !SWITCH_TOOLS.includes(t))).map(([source, ids]) => {
        const builtin = ids[0].startsWith("builtin__");
        const wild = builtin ? "" : ids[0].slice(0, ids[0].indexOf("__")) + "__*";
        const wildCur = wild ? (policy[wild] || (newAgent ? "deny" : "ask")) : "";
        const ro = !builtin && readOnlyServers.has(serverOf(ids[0])) ? ' <span class="ro-label">read-only</span>' : "";
        const rows = ids.map((t) => {
            const cur = policy[t] || (wild && policy[wild]) || (wildCur === "deny" ? "deny" : defaultPolicy(t));
            const on = cur !== "deny";
            const perm = on ? cur : defaultPolicy(t);
            return `<div class="pol${on ? "" : " off"}"><label class="check"><input type="checkbox" data-use="${esc(t)}"${on ? " checked" : ""}/>` +
                `<span title="${esc(t)}">${esc(toolName(t))}</span></label>${permSelect(t, perm, toolName(t), on ? "" : " disabled")}</div>`;
        }).join("");
        const all = `<div class="pol pol-all"><label class="check"><input type="checkbox" data-group-use/> Use all</label>` +
            `<select data-all aria-label="Permission for all tools of ${esc(source)}"><option value="" disabled selected>Set all to…</option>` +
            PERMS.map(([v, text]) => `<option value="${v}">${text}</option>`).join("") + `</select></div>`;
        const newRow = wild ? `<div class="pol pol-new"><span>New tools from this server</span>` +
            permSelect(wild, wildCur, "New tools from " + source, ' data-wild="1"', true) + `</div>` : "";
        return `<details class="pol-group" data-src="${esc(source)}"${open.has(source) ? " open" : ""}>` +
            `<summary><span class="pol-source">${esc(source)}${ro}</span><span class="pol-count"></span></summary>` +
            all + newRow + rows + `</details>`;
    }).join("");
    for (const g of box.querySelectorAll("details.pol-group")) wireGroup(g);
}

// wireGroup keeps a section's count, "Use all" and selects in step.
function wireGroup(g) {
    const uses = [...g.querySelectorAll("input[data-use]")];
    const groupUse = g.querySelector("input[data-group-use]");
    const update = () => {
        const n = uses.filter((u) => u.checked).length;
        g.querySelector(".pol-count").textContent = `${n} of ${uses.length} on`;
        groupUse.checked = n === uses.length;
        groupUse.indeterminate = n > 0 && n < uses.length;
        for (const u of uses) {
            const row = u.closest(".pol");
            row.classList.toggle("off", !u.checked);
            row.querySelector("select").disabled = !u.checked;
        }
    };
    for (const u of uses) u.onchange = update;
    const wild = g.querySelector("select[data-wild]");
    groupUse.onchange = () => {
        for (const u of uses) u.checked = groupUse.checked;
        // All off: new tools from this server stay off too; all on: they come too.
        if (wild) wild.value = groupUse.checked ? (wild.value === "deny" ? "ask" : wild.value) : "deny";
        update();
    };
    // "Set all to…": the permission of every tool that is on, then back to "Set all to…".
    const all = g.querySelector("select[data-all]");
    all.onchange = () => {
        if (!all.value) return;
        for (const u of uses) if (u.checked) u.closest(".pol").querySelector("select").value = all.value;
        all.value = "";
    };
    update();
}

$("af-tools").onchange = () => {
    $("af-policies").classList.toggle("hidden", !$("af-tools").checked || !state.tools.length);
    showAccess();
};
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
        const use = $("af-policies").querySelector(`input[data-use="${CSS.escape(t)}"]`);
        const value = use && !use.checked ? "deny" : sel.value; // off: the agent doesn't get it
        const def = defaultPolicy(t);
        // With a server setting, each tool keeps its own value explicitly,
        // so it doesn't follow the server's setting by accident.
        const wild = t.startsWith("builtin__") ? "" : t.slice(0, t.indexOf("__")) + "__*";
        if (value !== def || wilds[wild]) policy[t] = value;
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
        thinking: $("af-thinking").value,
        handOff: $("af-handoff").value,
        useTools: $("af-tools").checked,
        access: getAccess(),
        canBuildAgents: $("af-build").checked,
        skipAboutMe: !$("af-aboutme").checked,
        allTools: $("af-alltools").checked,
        toolPolicy: policy,
        fallbacks: $("af-fallbacks").value.split(",").map((x) => x.trim()).filter(Boolean),
        color: $("af-colors").querySelector("input:checked")?.value || old.color || "",
    };
    showMsg("");
    try {
        const saved = await go.saveAgent(agent, isNew);
        editing = saved.handle;
        renderAgentList();
        renderNotes(saved.handle);
        renderDocs(saved.handle);
        $("af-handle").disabled = true;
        $("af-delete").classList.remove("hidden");
        showMsg("Saved.", true);
    } catch (err) {
        showMsg(errText(err));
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
        showMsg(errText(err));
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
        showMsg(errText(err));
    }
    $("af-notes").innerHTML = notes.length
        ? notes.map((n) => `<li><span>${esc(n.text)}</span><button type="button" data-id="${esc(n.id)}" title="Forget" aria-label="Forget">${icon("close")}</button></li>`).join("")
        : `<li><span class="hint">No notes yet. The agent can save some with its remember tool.</span></li>`;
    for (const b of $("af-notes").querySelectorAll("button")) {
        b.onclick = async () => {
            await go.deleteNote(handle, b.dataset.id).catch((err) => (showMsg(errText(err))));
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
        showMsg(errText(err));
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
                showMsg(errText(err));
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
        showMsg(errText(err));
    }
};

// ---------- an agent's activity ----------

$("af-activity").onclick = () => editing && openActivity(editing);
$("activity-close").onclick = () => $("activity-modal").classList.add("hidden");

const LIMIT_WORDS = {steps: "its step limit", cost: "its cost limit", time: "its time limit", repeat: "a repeated tool call"};

export async function openActivity(handle) {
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

// ---------- knowledge files ----------

async function renderDocs(handle) {
    $("af-docs-box").classList.toggle("hidden", !handle);
    if (!handle) return;
    let docs = [];
    try {
        docs = (await go.documents(handle)) || [];
    } catch (err) {
        showMsg(errText(err));
    }
    $("af-docs").innerHTML = docs.length
        ? docs.map((d) => `<li><span class="doc">${icon("file")}${esc(d.name)} <small class="hint">${d.size.toLocaleString(locale())} characters</small></span>
            <button type="button" data-id="${esc(d.id)}" title="Remove" aria-label="Remove">${icon("close")}</button></li>`).join("")
        : `<li><span class="hint">No files yet.</span></li>`;
    for (const b of $("af-docs").querySelectorAll("button")) {
        b.onclick = async () => {
            await go.deleteDocument(b.dataset.id).catch((err) => (showMsg(errText(err))));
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
            showMsg(`${file.name}: ${errText(err)}`);
        }
    }
    e.target.value = "";
    renderDocs(handle);
};
