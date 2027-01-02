// Agent runs: the approval dock, approval cards and live replies.

import {addPause, addUsage, costText} from "./pause.js";
import {t} from "./i18n.js";
import {icon, toolName, toolSource} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {askDiagnose, errText, showBanner} from "./notices.js";
import {channelLabel, markWorking, YOU_RE} from "./sidebar.js";
import {addApprovalCard, bumpReplies, isArchived, markUnread, targetList} from "./channels.js";
import {
    addEndReact, addMsgActions, addThreadLinks, foldSteered, messageEl, render, scrollDown,
    steerStepHTML, timeHTML, toolPicsHTML,
} from "./messages.js";
import {wireFiles} from "./composer.js";
import {markAsks} from "./hands.js";
import {esc} from "./markdown.js";
import {loadModels, openAgentDraft} from "./agenteditor.js";
import {routines} from "./routines.js";
import {isLocalID} from "./localmodels.js";
import {skills} from "./skills.js";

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

export function watchApproval(card) {
    offscreen.add(card); // until the observer says otherwise
    cardSeen?.observe(card);
    updateDock();
}

export function updateDock() {
    const dock = $("approval-dock");
    const waiting = [...offscreen].filter((c) => c.isConnected && !c.classList.contains("done"));
    for (const c of offscreen) if (!c.isConnected || c.classList.contains("done")) { offscreen.delete(c); cardSeen?.unobserve(c); }
    if (!waiting.length) {
        dock.classList.add("hidden");
        return;
    }
    const first = waiting[0];
    const what = waiting.length === 1
        ? t("approval.waiting_one", {agent: `<b>@${esc(first.dataset.agent || "?")}</b>`, tool: `<b>${esc(toolName(first.dataset.tool || ""))}</b>`})
        : t("approval.waiting_many", {n: `<b>${waiting.length}</b>`});
    dock.innerHTML = `${icon("approval")}<span>${what}</span><button type="button" class="small">${esc(t("pins.show"))}</button>`;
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
        showBanner(t("approval.other_channel", {agent: a.agent, tool: a.tool}));
    }
    if (!targetList(a.channelId, a.threadRootId || "")) markUnread(a.channelId);
});

// Tools whose card shows the server's description of the change (detail)
// and asks every time, so there are no "Always" buttons.
export const DETAIL_CARDS = {
    "builtin__fix_issue": {cls: "fix-approval", head: "approval.repair_head", yes: t("approval.repair"), arg: "fix",
        hint: t("approval.repair_hint")},
    "builtin__install_skills": {cls: "install-approval", head: "approval.install_head", yes: t("approval.install"), arg: "source",
        hint: esc(t("approval.install_hint"))},
};

export function detailApprovalCard(a, kind) {
    let what = "";
    try { what = JSON.parse(a.args || "{}")[kind.arg] || ""; } catch { /* shown raw below */ }
    const card = document.createElement("div");
    card.className = `approval ${kind.cls}`;
    card.id = `approval-${a.id}`;
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${t(kind.head, {agent: `<b>@${esc(a.agent)}</b>`})}</span></div>
        <p class="fix-detail"></p>
        <p class="hint">${kind.hint}</p>
        <div class="buttons">
            <button class="allow" data-allow="1">${esc(kind.yes)}</button>
            <button class="deny" data-allow="0">${esc(t("approval.deny"))}</button>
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

// update_about_me: the old and the new About me text, side by side on a
// wide screen. It asks every time, so there are no "Always" buttons.
export function aboutMeApprovalCard(a) {
    let text = "";
    try { text = JSON.parse(a.args || "{}").text || ""; } catch { text = a.args || ""; }
    const card = document.createElement("div");
    card.className = "approval about-approval";
    card.id = `approval-${a.id}`;
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${t("approval.about_head", {agent: `<b>@${esc(a.agent)}</b>`})}</span></div>
        <div class="about-diff">
            <div><small class="hint">${esc(t("approval.now"))}</small><p class="about-old"></p></div>
            <div><small class="hint">${esc(t("approval.new"))}</small><p class="about-new"></p></div>
        </div>
        <p class="hint">${esc(t("approval.about_hint"))}</p>
        <div class="buttons">
            <button class="allow" data-allow="1">${esc(t("approval.save_change"))}</button>
            <button class="deny" data-allow="0">${esc(t("approval.deny"))}</button>
        </div>`;
    card.querySelector(".about-old").textContent = a.detail || t("approval.empty");
    card.querySelector(".about-new").textContent = text;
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

// A link the agent wrote itself: opening it sends the address out, so the
// card shows all of it. It asks per link, so there are no "Always" buttons.
export function linkApprovalCard(a) {
    const card = document.createElement("div");
    card.className = "approval link-approval";
    card.id = `approval-${a.id}`;
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${t("approval.link_head", {agent: `<b>@${esc(a.agent)}</b>`})}</span></div>
        <pre>${esc(a.madeUpLink)}</pre>
        <p class="hint">${esc(t("approval.link_hint"))}</p>
        <div class="buttons">
            <button class="allow" data-allow="1">${esc(t("approval.allow_once"))}</button>
            <button class="deny" data-allow="0">${esc(t("approval.deny"))}</button>
        </div>`;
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

export function toolApprovalCard(a) {
    const card = document.createElement("div");
    card.className = "approval";
    card.id = `approval-${a.id}`;
    const src = toolSource(a.tool);
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${t("approval.use_head", {agent: `<b>@${esc(a.agent)}</b>`, tool: `<b title="${esc(a.tool)}">${esc(toolName(a.tool))}</b>`})}${src ? ` <span class="hint">(${esc(src)})</span>` : ""}</span></div>
        <pre>${esc(a.args || "{}")}</pre>${a.askFirst ? `<div class="hint">${esc(t("approval.ask_first_note", {agent: a.agent}))}</div>` : ""}
        <div class="buttons">
            <button class="allow" data-allow="1">${esc(t("approval.allow_once"))}</button>
            ${a.askFirst ? "" : `<button data-allow="1" data-always="1">${esc(t("approval.always_allow"))}</button>`}
            <button class="deny" data-allow="0">${esc(t("approval.deny"))}</button>
            <button data-allow="0" data-always="1">${esc(t("approval.always_deny"))}</button>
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
export const BUILDER_TOOLS = ["builtin__agent_design_guide", "builtin__list_models", "builtin__list_agents",
    "builtin__list_tools", "builtin__create_agent", "builtin__update_agent",
    "builtin__list_skills", "builtin__create_skill", "builtin__update_skill",
    "builtin__list_routines", "builtin__create_routine", "builtin__update_routine",
    "builtin__diagnose", "builtin__fix_issue", "builtin__install_skills"];

// Tools that a switch in the agent editor controls, not the per-tool list.
export const SWITCH_TOOLS = [...BUILDER_TOOLS, "builtin__update_about_me"];
export const SKILL_ROUTINE_TOOLS = ["builtin__create_skill", "builtin__update_skill", "builtin__create_routine", "builtin__update_routine"];
export const AGENT_CHANGE_TOOLS = ["builtin__create_agent", "builtin__update_agent"];
// Built-in tools that ask first unless set otherwise; keep in sync with
// askFirstBuiltins in core/agent/agent.go.
const ASK_FIRST_BUILTINS = ["builtin__run_go", "builtin__claude_code", "builtin__write_file",
    "builtin__edit_file", "builtin__delete_file", "builtin__remember"];
export const defaultPolicy = (t) => t.startsWith("builtin__") && !ASK_FIRST_BUILTINS.includes(t) ? "auto" : "ask";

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

// tr is t inside functions that name a tool t.
const tr = t;
// rowLabel shows a preview row's label (the rows are keyed in English).
const ROW_KEYS = {"Agent": "agent", "Model": "model", "Backup models": "backup_models", "Tools": "tools", "Skills": "skills", "Limits per reply": "limits", "Temperature": "temperature", "Instructions": "instructions", "Name": "name", "When to use": "when_to_use", "Used by": "used_by", "Posts in": "posts_in", "Runs": "runs", "On": "on", "Prompt": "prompt"};
const rowLabel = (label) => (ROW_KEYS[label] ? tr(`preview.${ROW_KEYS[label]}`) : label);

function modelText(id) {
    const m = (state.models || []).find((x) => x.id === id);
    if (!id) return "";
    if (!m) return id;
    return isLocalID(id) ? tr("preview.local_model", {id}) : tr("preview.model_price", {id, in: m.promptPerM.toFixed(2), out: m.completionPerM.toFixed(2)});
}

function agentRows(ag) {
    const mcp = Object.entries(ag.toolPolicy || {}).filter(([t, p]) => !t.startsWith("builtin__") && !t.endsWith("__*") && p !== "deny")
        .map(([t, p]) => toolName(t) + (p === "auto" ? tr("preview.runs_without_asking") : ""));
    return [
        ["Agent", `@${ag.handle || "?"}${ag.name ? " · " + ag.name : ""}`],
        ["Model", modelText(ag.model)],
        ["Backup models", (ag.fallbacks || []).join(", ") || tr("preview.none")],
        ["Tools", !ag.useTools ? tr("preview.no_tools") : mcp.length ? tr("preview.tools_ask", {tools: mcp.join(", ")}) : tr("preview.builtin_only")],
        ["Skills", (ag.skills || []).join(", ") || tr("preview.none")],
        ["Limits per reply", limitsText(ag)],
        ["Temperature", ag.temperature ?? tr("agent.model_default")],
        ["Instructions", ag.systemPrompt || ""],
    ];
}

// limitsText describes an agent's limits for one reply in a line.
function limitsText(ag) {
    const parts = [tr("preview.steps", {n: ag.maxSteps || 8})];
    if (ag.maxCostUsd > 0) parts.push(`$${ag.maxCostUsd}`);
    if (ag.maxMinutes > 0) parts.push(tr("preview.minutes", {n: ag.maxMinutes}));
    const r = ag.repeatLimit || 0;
    parts.push(r < 0 ? tr("preview.no_repeat_limit") : tr("preview.repeat_limit", {n: (r || 3) + 2}));
    return parts.join(", ");
}

export function setLimitFields(ag) {
    $("af-steps").value = ag.maxSteps || "";
    $("af-cost").value = ag.maxCostUsd || "";
    $("af-minutes").value = ag.maxMinutes || "";
    const r = String(ag.repeatLimit || 0);
    const sel = $("af-repeat");
    if (![...sel.options].some((o) => o.value === r)) sel.add(new Option(tr("preview.stop_after", {n: Number(r) + 2}), r));
    sel.value = r;
}

// A create/update card: a readable preview instead of raw JSON, with
// Create / Open in editor / Deny. These tools ask every time, so there is
// no "Always allow".
export function agentApprovalCard(a) {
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
            return `<dt>${esc(rowLabel(label))}</dt><dd>${o}${v}</dd>`;
        }).join("");
        card.querySelector(".agent-preview").innerHTML = rows || `<dt></dt><dd>${esc(tr("preview.no_changes"))}</dd>`;
    };
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${isNew ? tr("approval.create_agent", {agent: `<b>@${esc(a.agent)}</b>`})
            : tr("approval.change_agent", {agent: `<b>@${esc(a.agent)}</b>`, target: `<b>@${esc(handle)}</b>`})}</span></div>
        <dl class="agent-preview"></dl>
        ${a.args && !Object.keys(spec).length ? `<pre>${esc(a.args)}</pre>` : ""}
        <div class="buttons">
            <button class="allow" data-act="allow">${esc(tr(isNew ? "approval.create" : "approval.save_changes"))}</button>
            <button data-act="edit">${esc(tr("approval.open_in_editor"))}</button>
            <button class="deny" data-act="deny">${esc(tr("approval.deny"))}</button>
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
export function specApprovalCard(a) {
    let spec = {};
    try { spec = JSON.parse(a.args || "{}"); } catch { /* raw text below */ }
    const isSkill = a.tool.includes("_skill");
    const isNew = a.tool.includes("__create_");

    const target = isSkill ? spec.name : spec.routine;
    const handles = (xs) => (xs || []).map((h) => "@" + String(h).replace(/^@/, "")).join(", ") || tr("preview.no_agent");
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
        ["On", spec.enabled === undefined ? (isNew ? tr("preview.yes") : undefined) : spec.enabled ? tr("preview.yes") : tr("preview.paused")],
        ["Prompt", spec.prompt],
    ];
    const long = ["Instructions", "Prompt"];
    const shown = rows.filter(([, v]) => v !== undefined && v !== null);
    // For a change: the value it had, when this app knows it.
    const cur = isNew ? null : isSkill ? skills.find((k) => k.name === String(target || "").toLowerCase())
        : routines.find((r) => r.id === target || r.name.toLowerCase() === String(target || "").toLowerCase());
    const before = !cur ? {} : isSkill ? {"Name": cur.name, "When to use": cur.description, "Used by": handles(cur.agents), "Instructions": cur.instructions}
        : {"Name": cur.name, "Agent": "@" + cur.agent, "Runs": cur.schedule, "On": cur.enabled ? tr("preview.yes") : tr("preview.paused"), "Prompt": cur.prompt,
            "Posts in": channelLabel(state.channels.find((c) => c.id === cur.channelId) || {kind: "channel", name: cur.channelId}).replace("# ", "#")};
    const oldOf = (k, v) => before[k] === undefined || String(before[k]) === String(v) ? ""
        : long.includes(k) ? `<pre class="old">${esc(String(before[k]))}</pre>` : `<span class="old">${esc(String(before[k]))}</span> → `;
    const card = document.createElement("div");
    card.className = "approval";
    card.id = `approval-${a.id}`;
    const who = `<b>@${esc(a.agent)}</b>`;
    const head = isNew ? tr(isSkill ? "approval.create_skill" : "approval.create_task", {agent: who})
        : tr(isSkill ? "approval.change_skill" : "approval.change_task", {agent: who, target: `<b>${esc(target || "?")}</b>`});
    card.innerHTML = `<div class="approval-head">${icon("approval")}<span>${head}</span></div>
        <dl class="agent-preview">${shown.map(([k, v]) =>
            `<dt>${esc(rowLabel(k))}</dt><dd>${oldOf(k, v)}${long.includes(k) ? `<pre>${esc(String(v))}</pre>` : esc(String(v))}</dd>`).join("") ||
            `<dt></dt><dd>${esc(tr("preview.no_changes"))}</dd>`}</dl>
        ${a.args && !Object.keys(spec).length ? `<pre>${esc(a.args)}</pre>` : ""}
        <div class="buttons">
            <button class="allow" data-act="allow">${esc(tr(isNew ? "approval.create" : "approval.save_changes"))}</button>
            <button class="deny" data-act="deny">${esc(tr("approval.deny"))}</button>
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

on("run:approval-done", (ev) => {
    const d = ev.data;
    const card = $(`approval-${d.id}`);
    if (!card) return;
    card.classList.add("done");
    const key = card.dataset.edited && !d.allowed ? "opened" : {user: d.allowed ? "allowed" : "denied", always: d.allowed ? "always_allowed" : "always_denied",
        timeout: "timeout", cancelled: "cancelled"}[d.reason] || "answered";
    card.querySelector(".buttons").outerHTML = `<div>${esc(tr(`approval.result_${key}`))}</div>`;
    updateDock();
});

// ---------- live replies ----------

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
// The event can come before this app has drawn the message (it draws your
// message when the send returns): try again for a moment.
on("run:steer", (ev) => noteSteer(ev.data || {}, 10));

function noteSteer(ev, tries) {
    let found = false;
    for (const box of [$("messages"), $("thread-messages")]) {
        const el = box.querySelector(`.msg[data-id="${CSS.escape(ev.messageId)}"]`);
        if (!el) continue;
        found = true;
        if (el.querySelector(".steer-note")) continue;
        const note = document.createElement("div");
        note.className = "steer-note";
        note.textContent = t("run.steer_sent", {agent: ev.agent});
        el.querySelector(".body")?.after(note);
    }
    if (!found && tries > 0) setTimeout(() => noteSteer(ev, tries - 1), 200);
}

// THINKING shows that an agent is working while it has written nothing yet
// (before its first words, and after a tool, until it writes again).
// Under it, the model's thinking streams in when it sends it (agent setting
// Thinking), and "Writing <tool>… 3.2 KB" while it writes a big tool call.
const THINKING = '<div class="thinking-box"><span class="thinking" role="status"><span class="think-label" data-i18n="run.thinking">Thinking</span>' +
    '<span class="dots" aria-hidden="true"><span>.</span><span>.</span><span>.</span></span></span>' +
    '<div class="reasoning hidden"></div></div>';

// MAX_REASONING keeps the live thinking box small (the newest part shows).
const MAX_REASONING = 4000;

function kb(n) {
    return n < 1024 ? `${n} bytes` : `${(n / 1024).toFixed(1)} KB`;
}

// showWorking updates the Thinking line of a run that has written nothing
// yet in this step.
function showWorking(run, d) {
    const box = run.body.querySelector(".thinking-box");
    if (!box) return;
    if (d.reasoning) {
        run.reasoning = (run.reasoning + d.reasoning).slice(-MAX_REASONING);
        const r = box.querySelector(".reasoning");
        r.textContent = run.reasoning;
        r.classList.remove("hidden");
        r.scrollTop = r.scrollHeight;
    }
    if (d.writing) {
        box.querySelector(".think-label").textContent = t("run.writing", {tool: toolName(d.writing), size: kb(d.writingBytes || 0)});
    }
}

// startRun draws a working agent (from run:start, or from ActiveRuns
// when this app missed the start).
function startRun(r) {
    const el = messageEl({authorType: "agent", author: r.agent, text: "", status: "running"}, false);
    const stop = document.createElement("button");
    stop.className = "stop";
    stop.textContent = t("run.stop");
    stop.onclick = () => go.cancel(r.runId);
    if (r.research) {
        const tag = document.createElement("span");
        tag.className = "research-tag";
        tag.textContent = t("run.deep_research");
        el.querySelector(".meta").appendChild(tag);
    }
    if (r.goalRound) {
        const tag = document.createElement("span");
        tag.className = "goal-tag";
        tag.textContent = t("run.goal_round", {n: r.goalRound, total: r.goalRounds});
        el.querySelector(".meta").appendChild(tag);
    }
    el.querySelector(".meta .who").insertAdjacentHTML("afterend", `<span class="usage live-cost" title="${esc(t("cost.so_far"))}"></span>`);
    el.querySelector(".meta").appendChild(stop);
    const run = {channelId: r.channelId, threadRootId: r.threadRootId || "", agent: r.agent, el, body: el.querySelector(".body"), text: "", reasoning: "", tools: new Map()};
    run.body.innerHTML = THINKING;
    state.runs.set(r.runId, run);
    markWorking();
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
export function syncRuns(id, active) {
    const live = new Set(active.map((r) => r.runId));
    for (const [runId, run] of state.runs) {
        if (run.channelId === id && !live.has(runId)) {
            run.el.remove();
            state.runs.delete(runId);
        }
    }
    markWorking();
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
    if (!run) return;
    if (!ev.data.text) {
        if (!run.text) showWorking(run, ev.data);
        return;
    }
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

// placeStep puts a tool card (or your steered message) at the current
// point of the work.
function placeStep(run, card) {
    if (run.text.trim()) {
        // Keep the order of the work: the text so far stays above this
        // step, and what the agent writes next goes below it.
        run.body.innerHTML = render(run.text);
        run.body.classList.add("step-text");
        const next = document.createElement("div");
        next.className = "body";
        next.innerHTML = THINKING;
        run.reasoning = "";
        run.body.after(card);
        card.after(next);
        run.body = next;
        run.text = "";
    } else {
        run.el.insertBefore(card, run.body);
        run.body.innerHTML = THINKING; // a fresh Thinking line for the next step
        run.reasoning = "";
    }
}

function drawTool(run, t) {
    let card = run.tools.get(t.callId);
    if (!card && t.kind === "steer") {
        // Your message, read by the agent now: it moves into the reply, at
        // this point of the work.
        const tmp = document.createElement("div");
        tmp.innerHTML = steerStepHTML(t);
        card = tmp.firstElementChild;
        placeStep(run, card);
        run.tools.set(t.callId, card);
        const list = run.el.parentElement;
        if (list) foldSteered(list);
        scrollIfShown(run);
        return;
    }
    if (card && t.kind === "steer") return;
    if (!card) {
        card = document.createElement("details");
        placeStep(run, card);
        run.tools.set(t.callId, card);
    }
    const label = tr(t.phase === "start" ? "tool.running" : t.isError ? "tool.failed" : "tool.done");
    card.className = `tool ${t.phase === "end" ? (t.isError ? "err" : "ok") : ""}`;
    card.innerHTML = `<summary title="${esc(t.tool)}">${icon(t.phase === "start" ? "tool" : t.isError ? "warning" : "check")}<span>${esc(toolName(t.tool))}</span><span class="tool-state">${label}</span></summary>
        <pre>Input: ${esc(t.args || "{}")}</pre>${t.result ? `<pre>${esc(t.result)}</pre>` : ""}`;
    if (t.phase === "end" && t.files?.length && !card.nextElementSibling?.classList.contains("tool-pics")) {
        card.insertAdjacentHTML("afterend", toolPicsHTML(t.files));
        wireFiles(card.nextElementSibling);
    }
    scrollIfShown(run);
}

// run:cost: what a working reply has cost so far.
on("run:cost", (ev) => {
    const run = state.runs.get(ev.data.runId);
    const span = run?.el.querySelector(".live-cost");
    if (span) span.textContent = costText(ev.data.costUsd);
});

on("run:end", (ev) => {
    const e = ev.data;
    const run = state.runs.get(e.runId);
    if (!run) return;
    state.runs.delete(e.runId);
    markWorking();
    run.el.querySelector(".stop")?.remove();
    run.el.querySelector(".research-tag")?.remove(); // a saved reply has no label either
    run.el.querySelector(".goal-tag")?.remove();
    run.el.classList.remove("running");
    run.body.innerHTML = render(e.message ? e.message.text : run.text);
    if (e.message && YOU_RE.test(e.message.text || "")) run.el.classList.add("asks-you");
    if (e.message) {
        run.el.dataset.id = e.message.id;
        if (!run.el.querySelector(".msg-time")) run.el.querySelector(".meta .who")?.insertAdjacentHTML("afterend", timeHTML(e.message.createdAt));
        // Now it has an ID: React and Pin.
        if (!run.el.querySelector(".msg-actions") && !isArchived(e.message.channelId)) addMsgActions(run.el, e.message);
    }
    run.el.querySelector(".live-cost")?.remove();
    if (e.message) addPause(run.el, e.message);
    if (e.status !== "done") {
        run.el.classList.add(e.status);
        if (e.error) run.body.innerHTML += `<div class="error">${esc(e.error)}</div>`;
        if (e.status === "failed" && e.error && state.agents.some((x) => x.canBuildAgents)) {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "diagnose-btn";
            btn.textContent = t("run.diagnose");
            btn.onclick = () => askDiagnose(`@${run.agent} stopped with this error:\n${e.error}\nFind the cause and tell me how to fix it.`, run.agent);
            run.body.appendChild(btn);
        }
    }
    const u = e.usage || {};
    state.cost += u.cost || 0;
    // The reply's cost; a failed run without a saved reply uses the run's.
    addUsage(run.el, e.message?.costUsd || e.message?.steps ? e.message : {costUsd: u.cost || 0, steps: e.steps || 0, model: e.message?.model});
    $("cost").textContent = t("run.session_cost", {cost: state.cost.toFixed(4)});

    if (run.threadRootId) {
        if (e.message) bumpReplies(run.threadRootId);
    } else if (e.message) {
        addThreadLinks(run.el, e.message); // a finished top-level reply can start a thread
    }
    // Every agent message counts, thread replies too (like the server).
    if (e.message && e.message.status !== "deleted") markUnread(run.channelId);
    if (e.message && !isArchived(e.message.channelId)) addEndReact(run.el, e.message);
    markAsks();
    scrollIfShown(run);
});

function scrollIfShown(run) {
    const list = targetList(run.channelId, run.threadRootId);
    if (list && run.el.parentElement === list) scrollDown(list);
}
