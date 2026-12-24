// Projects, Claude Code, and a coding task's card.

import {$, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {coChannel, setChannel, showChannelState} from "./channels.js";
import {esc} from "./markdown.js";

// ---------- projects (Settings) and a channel's project ----------

let projectList = []; // [{name, dir, base}]
let projEditing = null; // name of the project being changed ("" for a new one)

export async function loadProjects() {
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

export async function loadClaudeCode() {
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
        `<code>${esc(p.dir)}</code><span class="hint">base: ${esc(p.base)}</span>` +
        (p.preview ? `<span class="hint">preview: <code>${esc(p.preview)}</code></span>` : "") + `</div>` +
        `<button type="button" class="small" data-act="edit">Edit</button>` +
        `<button type="button" class="small danger" data-act="delete">Remove</button></li>`).join("")
        : `<li class="hint">No projects yet.</li>`;
}

function openProjectForm(p) {
    projEditing = p ? p.name : "";
    $("pj-name").value = p?.name || "";
    $("pj-dir").value = p?.dir || "";
    $("pj-base").value = p?.base || "";
    $("pj-preview").value = p?.preview || "";
    $("pj-preview-setup").value = p?.previewSetup || "";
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
            preview: $("pj-preview").value.trim(), previewSetup: $("pj-preview-setup").value.trim(),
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

export async function fillProjectSelect(c) {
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

export function hideTask() {
    taskSeq++;
    $("task-card").classList.add("hidden");
    $("task-card").innerHTML = "";
    taskDiffOpen = false;
    taskConfirm = "";
    taskNote = "";
}

export async function loadTask(rootId) {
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
