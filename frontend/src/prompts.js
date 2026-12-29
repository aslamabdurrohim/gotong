// Quick prompts: your saved prompts. Settings → Quick prompts edits them;
// the message box lists them when you type "/" (composer.js).

import {t} from "./i18n.js";
import {$, go, state} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";
import {icon} from "./icons.js";

// loadQuickPrompts keeps the list for the message box.
export async function loadQuickPrompts() {
    try {
        state.quickPrompts = (await go.quickPrompts()) || [];
    } catch {
        state.quickPrompts = []; // an older server
    }
}

function row(p = {name: "", text: ""}) {
    return `<li><input class="prompt-name" placeholder="name, like summary" autocomplete="off" spellcheck="false" value="${esc(p.name)}" aria-label="Name"/>` +
        `<button type="button" class="icon-btn prompt-remove" title="Remove" aria-label="Remove">${icon("close")}</button>` +
        `<textarea class="prompt-text" rows="3" placeholder="The prompt, like: Sum up this channel in 5 short points." aria-label="Prompt">${esc(p.text)}</textarea></li>`;
}

export async function loadPromptSettings() {
    const sec = $("prompts-section");
    $("prompts-msg").textContent = "";
    try {
        state.quickPrompts = (await go.quickPrompts()) || [];
    } catch {
        sec.classList.add("hidden"); // an older server
        return;
    }
    sec.classList.remove("hidden");
    $("prompts-list").innerHTML = state.quickPrompts.map(row).join("");
}

$("prompts-add").onclick = () => {
    $("prompts-list").insertAdjacentHTML("beforeend", row());
    $("prompts-list").lastElementChild.querySelector(".prompt-name").focus();
};

$("prompts-list").onclick = (e) => {
    if (e.target.closest(".prompt-remove")) e.target.closest("li").remove();
};

$("prompts-save").onclick = async () => {
    const msg = $("prompts-msg");
    msg.classList.remove("ok");
    const list = [...$("prompts-list").querySelectorAll("li")].map((li) => ({
        name: li.querySelector(".prompt-name").value, text: li.querySelector(".prompt-text").value,
    })).filter((p) => p.name.trim() || p.text.trim());
    try {
        state.quickPrompts = (await go.setQuickPrompts(list)) || [];
        $("prompts-list").innerHTML = state.quickPrompts.map(row).join("");
        msg.textContent = t(state.quickPrompts.length ? "prompts.saved" : "common.saved");
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};
