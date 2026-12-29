// Settings → Models: Codex and the other coding agents that, like Claude
// Code, take coding jobs in a task's folder. One small form per
// program; the server says which ones exist (CodingAgents).

import {t} from "./i18n.js";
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
        ? `<p class="hint">${esc(t("ca.no_shell", {name: a.name}))}</p>`
        : a.sandboxed
        ? `<p class="hint">${esc(t("ca.sandboxed", {name: a.name}))}</p>`
        : `<label class="check"><input type="checkbox" data-f="shell"/><span>${esc(t("ca.allow_shell"))}</span></label>
            ${a.shellNote ? `<p class="hint">${esc(a.shellNote)}</p>` : ""}`;
    return `<div class="ca-item" data-id="${id}">
        <b>${esc(a.name)}</b>
        <p class="hint">${t("ca.about", {name: esc(a.name), tool: `<code>${id}</code>`})}</p>
        <div class="ca-status wh-info"></div>
        <p class="hint">${esc(t("ca.sign_in", {how: a.login}))}</p>
        <label class="check"><input type="checkbox" data-f="on"/><span>${esc(t("ca.let_use", {name: a.name}))}</span></label>
        <div class="sub-fields ca-opts">
            <label>${esc(t("ca.program"))} <input data-f="cmd" placeholder="${esc(t("ca.program_hint", {id}))}" autocomplete="off" spellcheck="false"/></label>
            <label>${esc(t("preview.model"))} <input data-f="model" placeholder="${esc(t("ca.model_hint", {name: a.name, example: a.modelHint}))}" autocomplete="off" spellcheck="false"/></label>
            ${shell}
            <label>${esc(t("ca.time_limit"))} <input data-f="min" type="number" min="1" max="60" inputmode="numeric" placeholder="20"/></label>
        </div>
        <div class="row"><span class="key-error ca-msg"></span>
            <button type="button" class="small ca-save">${esc(t("common.save"))}</button></div>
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
            ? `<span><span class="dot off"></span>${esc(t("routine.off_cap"))}</span>`
            : c.problem
                ? `<span class="key-error">${esc(c.problem)}</span>`
                : `<span><span class="dot on"></span>${esc(c.model ? t("cc.on_model", {version: c.version || a.id, model: c.model}) : t("cc.on", {version: c.version || a.id}))}</span>`;
    };
    show(a);
    f("on").onchange = showOpts;
    const save = box.querySelector(".ca-save");
    const msg = box.querySelector(".ca-msg");
    save.onclick = async () => {
        msg.classList.remove("ok");
        msg.textContent = f("on").checked ? t("conn.checking") : "";
        save.disabled = true;
        try {
            show(await go.setCodingAgent(a.id, {
                enabled: f("on").checked, command: f("cmd").value.trim(), model: f("model").value.trim(),
                minutes: Number(f("min").value || 0), allowShell: !!f("shell")?.checked,
            }));
            msg.textContent = t("common.saved");
            msg.classList.add("ok");
        } catch (err) {
            msg.textContent = errText(err);
        } finally {
            save.disabled = false;
        }
    };
}
