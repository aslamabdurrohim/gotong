// Routines (scheduled agent jobs).

import {icon} from "./icons.js";
import {$, conn, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {channelLabel} from "./sidebar.js";
import {friendlyWhen} from "./messages.js";
import {esc} from "./markdown.js";

export let routines = [];
let editingRoutine = null; // id, or "" for new

$("routines-btn").onclick = openRoutines;
$("routine-close").onclick = () => $("routine-modal").classList.add("hidden");
export async function loadRoutineCount() {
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
        `<li data-id="" class="new ${editingRoutine === "" ? "active" : ""}">+ New scheduled task</li>` +
        `<li data-id="" data-template="digest" class="new">+ Morning digest (ready-made)</li>`;
    for (const li of $("routine-list").querySelectorAll("li")) {
        li.onclick = () => (li.dataset.template ? editRoutine("", DIGEST()) : editRoutine(li.dataset.id));
    }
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

// DIGEST is a ready-made task: a short summary each morning of what the
// agents did, what went wrong and what waits for you (recent_activity).
const DIGEST = () => ({
    name: "Morning digest",
    agent: state.agents.some((a) => a.handle === "assistant") ? "assistant" : state.agents[0]?.handle,
    channelId: "main", schedule: "daily 07:30", enabled: true,
    prompt: "Write my morning digest. First call recent_activity for the last 24 hours. Then write a short summary " +
        "(at most 15 lines) with these parts: Done (what the agents finished), Problems (failed or stopped replies, " +
        "and what to do about each), Waiting for me (questions and open coding tasks), and Cost. Leave out a part " +
        "that is empty. Don't ask me anything in it.",
});

function editRoutine(id, template) {
    editingRoutine = id;
    const r = routines.find((x) => x.id === id) || template ||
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
