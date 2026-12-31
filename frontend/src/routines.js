// Routines (scheduled agent jobs).

import {t} from "./i18n.js";
import {icon} from "./icons.js";
import {$, conn, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {channelLabel} from "./sidebar.js";
import {friendlyWhen} from "./messages.js";
import {esc} from "./markdown.js";

export let routines = [];
// tr is t where a function names its parameter t.
const tr = t;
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
    $("fold-scheduled-count").textContent = list.length || "";
    $("routines-side").innerHTML = list.length
        ? list.map((r) => `<li data-id="${esc(r.id)}" title="${esc(r.name)}">${icon(r.enabled ? "routine" : "pause")}<span>${esc(r.name)}</span>` +
            `${routineState(r)}</li>`).join("")
        : `<li class="empty">${esc(t("common.none_yet"))}</li>`;
    for (const li of $("routines-side").querySelectorAll("li[data-id]")) li.onclick = () => openRoutines(li.dataset.id);
}

on("chat:routines", (ev) => {
    routines = ev.data || [];
    renderRoutinesSide(routines);
    if (!$("routine-modal").classList.contains("hidden")) {
        renderRoutineList();
        const r = routines.find((x) => x.id === editingRoutine);
        if (r?.watch) $("rf-watch-state").textContent = watchState(r.watch); // a check just ran
    }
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
        `<li data-id="" class="new ${editingRoutine === "" ? "active" : ""}">${esc(t("routine.new"))}</li>` +
        `<li data-id="" data-template="digest" class="new">${esc(t("routine.new_digest"))}</li>`;
    for (const li of $("routine-list").querySelectorAll("li")) {
        li.onclick = () => (li.dataset.template ? editRoutine("", DIGEST()) : editRoutine(li.dataset.id));
    }
    const r = routines.find((x) => x.id === editingRoutine);
    $("rf-when").textContent = r ? routineWhen(r) : "";
}

// A one-time task that has run is "done", not "paused".
const routineDone = (r) => !r.enabled && /^once /.test(r.schedule || "") && r.lastRun && !r.lastRun.startsWith("0001");
const routineState = (r) => (r.enabled ? "" : ` <small class="hint">${esc(t(routineDone(r) ? "routine.done" : "routine.paused"))}</small>`);

function routineWhen(r) {
    const fmt = (x) => (x && !x.startsWith("0001") ? friendlyWhen(new Date(x)) : t("routine.never"));
    const next = r.enabled ? fmt(r.nextRun) : t(routineDone(r) ? "routine.none_ran_once" : "routine.off");
    return t(r.watch ? "routine.when_check" : "routine.when_run", {next, last: fmt(r.lastRun)});
}

// ---------- watchers: "When something new appears" ----------

const kind = () => document.querySelector('input[name="rf-kind"]:checked')?.value || "schedule";
const words = (s) => s.split(",").map((w) => w.trim()).filter(Boolean);

function showKind() {
    $("rf-watch").classList.toggle("hidden", kind() !== "watch");
    const src = $("rf-source").value;
    $("rf-src-tool").classList.toggle("hidden", src !== "");
    $("rf-src-feed").classList.toggle("hidden", src !== "feed");
    $("rf-src-command").classList.toggle("hidden", src !== "command");
    $("rf-src-email").classList.toggle("hidden", src !== "email");
    // "Just tell me" needs no prompt: nothing is asked of an agent.
    $("rf-prompt").required = !(kind() === "watch" && $("rf-then").value === "tell");
}
$("rf-then").onchange = showKind;
$("rf-source").onchange = showKind;
for (const el of document.querySelectorAll('input[name="rf-kind"]')) el.onchange = showKind;

// The tools a watcher can call: those of connected apps (MCP servers),
// not Gotong's built-in tools.
function fillTools(current) {
    const names = state.tools.filter((t) => t.includes("__") && !t.startsWith("builtin__"));
    if (current && !names.includes(current)) names.unshift(current);
    $("rf-tool").innerHTML = names.length
        ? names.map((t) => `<option value="${esc(t)}">${esc(t)}</option>`).join("")
        : `<option value="">${esc(tr("routine.connect_app"))}</option>`;
    if (current) $("rf-tool").value = current;
}

function fillWatch(r) {
    const w = r.watch;
    document.querySelector(`input[name="rf-kind"][value="${w ? "watch" : "schedule"}"]`).checked = true;
    fillTools(w?.tool || "");
    $("rf-source").value = w?.source || "";
    $("rf-url").value = w?.url || "";
    $("rf-command").value = w?.command || "";
    $("rf-cmd-args").value = (w?.commandArgs || []).join("\n");
    $("rf-mail-host").value = w?.mail?.host || "";
    $("rf-mail-port").value = w?.mail?.port || "";
    $("rf-mail-user").value = w?.mail?.user || "";
    $("rf-mail-folder").value = w?.mail?.folder || "";
    $("rf-mail-pass").value = "";
    showMailSaved();
    $("rf-args").value = w?.args ? JSON.stringify(w.args, null, 2) : "";
    $("rf-cond").value = w?.when || "new";
    $("rf-include").value = (w?.include || []).join(", ");
    $("rf-exclude").value = (w?.exclude || []).join(", ");
    $("rf-ask").value = w?.ask || "";
    $("rf-then").value = w?.then || "";
    $("rf-check-msg").textContent = "";
    $("rf-check-items").innerHTML = "";
    $("rf-watch-state").textContent = w ? watchState(w) : "";
    showKind();
}

function watchState(w) {
    if (!w.lastCheck || w.lastCheck.startsWith("0001")) return t("watch.not_checked");
    const when = friendlyWhen(new Date(w.lastCheck));
    if (w.lastError) return t("watch.failed", {when, n: w.fails, error: w.lastError});
    if (!w.primed) return t("watch.checked", {when});
    if (!w.lastNew) return t("watch.nothing_new", {when});
    if (w.then === "tell" && w.lastAsk !== "no") return t("watch.posted", {when, n: w.lastNew});
    if (w.lastAsk === "no") return t("watch.model_no", {when, n: w.lastNew});
    const note = w.lastAsk && w.lastAsk !== "yes" ? ` (${w.lastAsk})` : "";
    return t("watch.sent", {when, n: w.lastNew, note});
}

async function watchWithPassword() {
    const w = watchFromForm();
    await saveMailPassword(w);
    return w;
}

// watchFromForm is the watch to save, or null for a plain scheduled task.
// Bad JSON throws, so Save shows the error.
function watchFromForm() {
    if (kind() !== "watch") return null;
    const text = $("rf-args").value.trim();
    let args = null;
    if (text && !$("rf-source").value) {
        try { args = JSON.parse(text); } catch { throw new Error(t("watch.args_json", {example: '{"state": "open"}'})); }
    }
    const source = $("rf-source").value;
    const lines = $("rf-cmd-args").value.split("\n").map((l) => l.trim()).filter(Boolean);
    return {source, tool: source ? "" : $("rf-tool").value, args: source ? null : args,
        url: source === "feed" ? $("rf-url").value.trim() : "",
        command: source === "command" ? $("rf-command").value.trim() : "",
        commandArgs: source === "command" ? lines : [],
        mail: source === "email" ? {host: $("rf-mail-host").value.trim(), port: Number($("rf-mail-port").value) || 0,
            user: $("rf-mail-user").value.trim(), folder: $("rf-mail-folder").value.trim()} : null,
        when: $("rf-cond").value,
        include: words($("rf-include").value), exclude: words($("rf-exclude").value), ask: $("rf-ask").value.trim(), then: $("rf-then").value};
}

// An email watcher's password goes to the server's secrets store when you
// type one (Save or Check now); it is never shown again.
async function saveMailPassword(w) {
    const pw = $("rf-mail-pass").value;
    if (w?.source !== "email" || !pw) return;
    await go.setWatchMailPassword(w.mail.host, w.mail.user, pw);
    $("rf-mail-pass").value = "";
    showMailSaved();
}

async function showMailSaved() {
    const host = $("rf-mail-host").value.trim(), user = $("rf-mail-user").value.trim();
    let saved = false;
    if (host && user) try { saved = await go.hasWatchMailPassword(host, user); } catch { /* older server */ }
    $("rf-mail-saved").textContent = saved ? t("watch.password_saved") : "";
}
$("rf-mail-user").onchange = showMailSaved;
$("rf-mail-host").onchange = showMailSaved;

$("rf-check").onclick = async () => {
    const msg = $("rf-check-msg"), list = $("rf-check-items");
    list.innerHTML = "";
    let w;
    try { w = watchFromForm(); } catch (err) { msg.textContent = errText(err); return; }
    msg.textContent = t("conn.checking");
    try {
        await saveMailPassword(w);
        const p = await go.checkWatch(w, editingRoutine);
        const found = p.total > p.items.length ? t("watch.found_some", {n: p.total, shown: p.items.length}) : t("watch.found", {n: p.total});
        msg.textContent = found + " " + (p.new < 0 ? t("watch.first_check") : t("watch.would_wake", {n: p.new}));
        list.innerHTML = p.items.map((it) => `<li>${esc(it.text)}</li>`).join("");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

// DIGEST is a ready-made task: a short summary each morning of what the
// agents did, what went wrong and what waits for you (recent_activity).
const DIGEST = () => ({
    name: t("routine.digest_name"),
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
    fillWatch(r);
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
            watch: await watchWithPassword(),
        });
        routines = (await go.routines()) || [];
        editRoutine(saved.id);
        $("rf-error").textContent = t("common.saved");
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
    $("rf-link-new").textContent = t(r.hasLink || token ? "routine.new_link" : "routine.make_link");
    $("rf-link-remove").classList.toggle("hidden", !(r.hasLink || token));
    if (!token) {
        $("rf-link").innerHTML = r.hasLink
            ? `<span>${esc(t("routine.has_link"))}</span>`
            : `<span class="hint">${esc(t("routine.no_link"))}</span>`;
        return;
    }
    const base = conn.url || "";
    const url = `${base || `<${t("routine.your_address")}>`}/v1/hook/${token}`;
    const example = `curl -X POST ${url} \\\n  -d 'Build 142 failed on main'`;
    $("rf-link").innerHTML = `
        <span>${t("routine.copy_now")}</span>
        <span><code id="rf-link-url">${esc(url)}</code> <button type="button" id="rf-link-copy" class="small">${esc(t("common.copy"))}</button></span>
        ${base ? "" : `<span class="key-error">${esc(t("routine.turn_on_webhook"))}</span>`}
        <span class="hint">${esc(t("routine.example"))}</span><pre>${esc(example)}</pre>
        <span class="hint">${esc(t("routine.keep_secret"))}</span>`;
    $("rf-link-copy").onclick = () => navigator.clipboard.writeText(url)
        .then(() => ($("rf-error").textContent = t("routine.link_copied")))
        .catch(() => ($("rf-error").textContent = t("routine.select_link")));
}

$("rf-link-new").onclick = async () => {
    const r = routines.find((x) => x.id === editingRoutine);
    if (!r) return;
    if (r.hasLink && !confirm(t("routine.confirm_new_link"))) return;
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
    if (!r || !confirm(t("routine.confirm_remove_link"))) return;
    try {
        await go.removeRoutineLink(r.id);
        await showRoutineLink({...r, hasLink: false}, "");
        $("rf-error").textContent = t("routine.link_removed");
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

$("rf-run").onclick = async () => {
    try {
        await go.runRoutine(editingRoutine);
        const r = routines.find((x) => x.id === editingRoutine);
        $("rf-error").textContent = r?.watch
            ? t("routine.checked")
            : t("routine.started");
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};

$("rf-delete").onclick = async () => {
    const btn = $("rf-delete");
    if (btn.dataset.armed !== editingRoutine) {
        btn.dataset.armed = editingRoutine;
        btn.textContent = t("common.click_again_delete");
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = t("common.delete"); }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = t("common.delete");
    try {
        await go.deleteRoutine(editingRoutine);
        routines = (await go.routines()) || [];
        editRoutine(routines[0]?.id ?? "");
    } catch (err) {
        $("rf-error").textContent = errText(err);
    }
};
