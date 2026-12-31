// Skills.

import {t} from "./i18n.js";
import {icon} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";

export let skills = [];
let editingSkill = null; // id, "" for new

$("skills-btn").onclick = () => openSkills();
$("skill-close").onclick = () => $("skill-modal").classList.add("hidden");

on("chat:skills", (ev) => {
    skills = ev.data || [];
    renderSkillsSide();
    if (!$("skill-modal").classList.contains("hidden")) renderSkillList();
});

export async function loadSkills() {
    try {
        skills = (await go.skills()) || [];
    } catch { skills = []; }
    renderSkillsSide();
}

function renderSkillsSide() {
    $("fold-skills-count").textContent = skills.length || "";
    $("skills-side").innerHTML = skills.length
        ? skills.map((k) => `<li data-id="${esc(k.id)}" title="${esc(k.description)}">${esc(k.name)}</li>`).join("")
        : `<li class="hint empty">${esc(t("common.none_yet"))}</li>`;
    for (const li of $("skills-side").querySelectorAll("li[data-id]")) li.onclick = () => openSkills(li.dataset.id);
}

async function openSkills(id) {
    $("skill-modal").classList.remove("hidden");
    await loadSkills();
    editSkill(id ?? skills[0]?.id ?? "");
}

function renderSkillList() {
    $("skill-list").innerHTML = skills.map((k) =>
        `<li data-id="${esc(k.id)}" class="${k.id === editingSkill ? "active" : ""}">${icon("skill")}${esc(k.name)}${k.warnings?.length ? `<span class="warn-mark" title="${esc(t("skill.has_warnings"))}">${icon("warning")}</span>` : ""}</li>`).join("") +
        `<li data-id="" class="new ${editingSkill === "" ? "active" : ""}">${esc(t("skill.new"))}</li>`;
    for (const li of $("skill-list").querySelectorAll("li")) li.onclick = () => editSkill(li.dataset.id);
}

function showSkillWarnings(warnings, imported) {
    const box = $("sf-warn");
    box.classList.toggle("hidden", !warnings?.length);
    if (!warnings?.length) return;
    box.innerHTML = `${icon("warning")} <b>${esc(t("skill.read_first"))}</b>
        ${imported ? `<span class="hint">${esc(t("skill.no_agent_yet"))}</span>` : ""}
        <ul>${warnings.map((w) => `<li>${esc(w)}</li>`).join("")}</ul>`;
}

function fillSkillForm(k, agents) {
    showSkillWarnings(k.warnings, false);
    const fs = k.files || [];
    $("sf-files").classList.toggle("hidden", !fs.length);
    $("sf-files").innerHTML = fs.length ? esc(t("skill.comes_with", {n: fs.length})) + " " +
        fs.map((f) => `<code>${esc(f.path)}</code>`).join(", ") : "";
    $("sf-name").value = k.name || "";
    $("sf-desc").value = k.description || "";
    $("sf-instr").value = k.instructions || "";
    $("sf-agents").innerHTML = state.agents.map((a) =>
        `<label class="check"><input type="checkbox" value="${esc(a.handle)}" ${agents.includes(a.handle) ? "checked" : ""}/> @${esc(a.handle)}</label>`).join("");
}

function editSkill(id) {
    editingSkill = id;
    renderSkillList();
    const k = skills.find((x) => x.id === id) || {agents: state.agents.map((a) => a.handle)};
    fillSkillForm(k, k.agents || []);
    $("sf-error").textContent = "";
    $("sf-delete").classList.toggle("hidden", id === "");
    $("sf-copy").classList.toggle("hidden", id === "");
}

const skillAgents = () => [...$("sf-agents").querySelectorAll("input:checked")].map((i) => i.value);
const skillFromForm = () => ({
    ...(skills.find((x) => x.id === editingSkill) || {}),
    id: editingSkill || "",
    name: $("sf-name").value, description: $("sf-desc").value, instructions: $("sf-instr").value,
});

$("skill-form").onsubmit = async (e) => {
    e.preventDefault();
    try {
        const v = await go.saveSkill(skillFromForm(), editingSkill === "", skillAgents());
        await loadSkills();
        editSkill(v.id);
        $("sf-error").textContent = t(v.warnings?.length ? "skill.saved_warnings" : "common.saved");
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};

$("sf-import").onchange = async (e) => {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    try {
        const k = await go.parseSkill(await file.text());
        if (!k.name) k.name = file.name.replace(/\.(md|markdown)$/i, "").replace(/^skill$/i, "").toLowerCase();
        editingSkill = skills.find((x) => x.name === k.name)?.id ?? "";
        renderSkillList();
        const risky = (k.warnings || []).length > 0;
        fillSkillForm(k, risky ? [] : skillAgents().length ? skillAgents() : state.agents.map((a) => a.handle));
        showSkillWarnings(k.warnings, true);
        $("sf-delete").classList.toggle("hidden", editingSkill === "");
        $("sf-error").textContent = risky
            ? t("skill.loaded_warnings", {file: file.name})
            : t("skill.loaded", {file: file.name});
    } catch (err) {
        $("sf-error").textContent = `${file.name}: ${errText(err)}`;
    }
};

$("sf-copy").onclick = async () => {
    try {
        await navigator.clipboard.writeText(await go.skillMarkdown(skillFromForm()));
        $("sf-error").textContent = t("skill.copied", {file: "SKILL.md"});
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};

$("sf-delete").onclick = async () => {
    const btn = $("sf-delete");
    if (btn.dataset.armed !== editingSkill) {
        btn.dataset.armed = editingSkill;
        btn.textContent = t("common.click_again_delete");
        setTimeout(() => { btn.dataset.armed = ""; btn.textContent = t("common.delete"); }, 4000);
        return;
    }
    btn.dataset.armed = "";
    btn.textContent = t("common.delete");
    try {
        await go.deleteSkill(editingSkill);
        await loadSkills();
        editSkill(skills[0]?.id ?? "");
    } catch (err) {
        $("sf-error").textContent = errText(err);
    }
};
