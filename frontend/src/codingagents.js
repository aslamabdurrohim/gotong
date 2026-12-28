// Settings → Models: Codex and the other coding agents that, like Claude
// Code, take coding jobs in a task's folder. One small form per
// program; the server says which ones exist (CodingAgents).

import {$, go} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";

export async function loadCodingAgents() {
    let list;
    try {
        list = await go.codingAgents();
    } catch {
        // An older server has no other coding agents: hide the section.
        $("ca-section").classList.add("hidden");
        return;
    }
    $("ca-list").innerHTML = (list || []).map(itemHTML).join("");
    for (const a of list || []) wire(a);
    $("ca-section").classList.toggle("hidden", !(list || []).length);
}

function itemHTML(a) {
    const id = esc(a.id);
    const shell = a.noShell
        ? `<p class="hint">It only reads and edits files in the task's folder and runs no commands, so the agent
            runs the checks itself afterwards. Gotong checks ${esc(a.name)}'s own settings before each job.</p>`
        : a.sandboxed
        ? `<p class="hint">Its commands (builds, tests, git) always run in ${esc(a.name)}'s own sandbox: no network,
            writes only in the task's folder, and Gotong's data folder and your keys can't be read.</p>`
        : `<label class="check"><input type="checkbox" data-f="shell"/><span>Also let it run commands (builds, tests, git) in the task's folder</span></label>
            ${a.shellNote ? `<p class="hint">${esc(a.shellNote)}</p>` : ""}`;
    return `<div class="ca-item" data-id="${id}">
        <b>${esc(a.name)}</b>
        <p class="hint">Agents in coding tasks can hand a job to ${esc(a.name)} with the <code>${id}</code> tool. It runs on
            the server, on your own ${esc(a.name)} account, in the task's own folder, and asks you before it runs unless
            you change that in the agent's tool settings.</p>
        <div class="ca-status wh-info"></div>
        <p class="hint">To sign in: ${esc(a.login)}.</p>
        <label class="check"><input type="checkbox" data-f="on"/><span>Let agents use ${esc(a.name)}</span></label>
        <div class="sub-fields ca-opts">
            <label>Program <input data-f="cmd" placeholder="${id} (or its full path, from: which ${id})" autocomplete="off" spellcheck="false"/></label>
            <label>Model <input data-f="model" placeholder="empty: ${esc(a.name)}'s default (e.g. ${esc(a.modelHint)})" autocomplete="off" spellcheck="false"/></label>
            ${shell}
            <label>Time limit per job (minutes) <input data-f="min" type="number" min="1" max="60" inputmode="numeric" placeholder="20"/></label>
        </div>
        <div class="row"><span class="key-error ca-msg"></span>
            <button type="button" class="small ca-save">Save</button></div>
        <hr/>
    </div>`;
}

function wire(a) {
    const box = $("ca-list").querySelector(`.ca-item[data-id="${CSS.escape(a.id)}"]`);
    const f = (name) => box.querySelector(`[data-f="${name}"]`);
    const showOpts = () => box.querySelector(".ca-opts").classList.toggle("hidden", !f("on").checked);
    const show = (c) => {
        f("on").checked = !!c.enabled;
        f("cmd").value = c.command && c.command !== a.id ? c.command : "";
        f("model").value = c.model || "";
        f("min").value = c.minutes || 20;
        if (f("shell")) f("shell").checked = !!c.allowShell;
        showOpts();
        box.querySelector(".ca-status").innerHTML = !c.enabled
            ? `<span><span class="dot off"></span>Off</span>`
            : c.problem
                ? `<span class="key-error">${esc(c.problem)}</span>`
                : `<span><span class="dot on"></span>On: ${esc(c.version || a.id)}${c.model ? `, model ${esc(c.model)}` : ""}</span>`;
    };
    show(a);
    f("on").onchange = showOpts;
    const save = box.querySelector(".ca-save");
    const msg = box.querySelector(".ca-msg");
    save.onclick = async () => {
        msg.classList.remove("ok");
        msg.textContent = f("on").checked ? "Checking…" : "";
        save.disabled = true;
        try {
            show(await go.setCodingAgent(a.id, {
                enabled: f("on").checked, command: f("cmd").value.trim(), model: f("model").value.trim(),
                minutes: Number(f("min").value || 0), allowShell: !!f("shell")?.checked,
            }));
            msg.textContent = "Saved.";
            msg.classList.add("ok");
        } catch (err) {
            msg.textContent = errText(err);
        } finally {
            save.disabled = false;
        }
    };
}
