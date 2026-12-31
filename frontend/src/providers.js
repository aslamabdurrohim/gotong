// Settings → Models → Providers: the providers you added (each with your
// name for it and its own key), and "Add provider" with the list of the
// providers Gotong supports. A provider can be added more than once, like
// "OpenRouter Work" and "OpenRouter Private": spending is counted for each.
// Keys go to the server and never come back.

import {t} from "./i18n.js";
import {$, go} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";
import {loadUsageBars} from "./usagebars.js";

let catalog = [];
let list = [];
let adding = null; // the provider being added

const money = (x) => `$${(x || 0).toFixed(2)}`;

function msg(id, text, ok = false) {
    $(id).textContent = text;
    $(id).classList.toggle("ok", ok);
}

// loadProviders draws the list; called when Settings opens.
export async function loadProviders() {
    msg("pv-msg", "");
    closeForm();
    $("pv-catalog").classList.add("hidden");
    try {
        [catalog, list] = await Promise.all([go.providerCatalog(), go.providers()]);
    } catch (err) {
        catalog = list = [];
        $("pv-list").innerHTML = `<p class="hint">${esc(t("providers.update_server"))}</p>`;
        $("pv-add").classList.add("hidden");
        return;
    }
    $("pv-add").classList.remove("hidden");
    render();
    loadUsageBars();
}

function statusLine(p) {
    if (!p.hasKey) return `<span class="dot off"></span>${esc(t("providers.no_key"))}`;
    const parts = [];
    if (p.error) parts.push(t("providers.list_failed", {error: p.error}));
    else parts.push(p.models === 1 ? t("providers.one_model") : t("providers.n_models", {n: p.models}));
    parts.push(p.monthlyCapUsd ? t("providers.spent_of", {amount: money(p.monthSpentUsd), cap: money(p.monthlyCapUsd)})
        : t("providers.spent", {amount: money(p.monthSpentUsd)}));
    if (p.agents.length) parts.push(p.agents.length === 1 ? t("providers.one_agent") : t("providers.n_agents", {n: p.agents.length}));
    return `<span class="dot ${p.error ? "warn" : "on"}"></span>${esc(parts.join(" · "))}`;
}

function render() {
    if (!list.length) {
        $("pv-list").innerHTML = `<p class="hint">${esc(t("providers.none"))}</p>`;
        return;
    }
    $("pv-list").innerHTML = list.map((p) => `<div class="pv-row" data-id="${esc(p.id)}">
        <div class="pv-head"><b class="pv-name">${esc(p.name)}</b><small class="pv-kind">${esc(p.providerName || p.provider)}</small></div>
        <div class="pv-status">${statusLine(p)}</div>
        ${p.fromEnv ? `<small class="hint">${esc(t("providers.from_env", {name: "OPENROUTER_API_KEY"}))}</small>` : ""}
        <div class="pv-credits"></div>
        <div class="pv-edit hidden"></div>
        <div class="row pv-actions"><span class="pv-rowmsg key-error"></span>
            <button type="button" class="small pv-rename">${esc(t("providers.rename"))}</button>
            <button type="button" class="small pv-limit">${esc(t("providers.limit"))}</button>
            ${p.fromEnv ? "" : `<button type="button" class="small pv-key">${esc(t("providers.replace_key"))}</button>
            <button type="button" class="small danger pv-remove">${esc(t("providers.remove"))}</button>`}</div>
    </div>`).join("");
    for (const row of $("pv-list").querySelectorAll(".pv-row")) wireRow(row, list.find((p) => p.id === row.dataset.id));
    // The first OpenRouter key's credits are in the bars above; the others
    // show theirs in their row.
    for (const p of list) {
        if (p.provider !== "openrouter" || !p.hasKey || p.id === "openrouter") continue;
        go.providerUsage(p.id).then((u) => {
            if (u.creditsTotal == null) return;
            const box = $("pv-list").querySelector(`.pv-row[data-id="${CSS.escape(p.id)}"] .pv-credits`);
            if (box) box.innerHTML = `<small class="hint">${esc(t("providers.credits", {left: money(u.creditsTotal - u.creditsUsed), total: money(u.creditsTotal)}))}</small>`;
        }).catch(() => {});
    }
}

// wireRow sets up a row's Rename, Replace key and Remove buttons. Each
// opens a small form in the row; Remove asks again there.
function wireRow(row, p) {
    const edit = row.querySelector(".pv-edit");
    const rowMsg = (text, ok = false) => {
        const m = row.querySelector(".pv-rowmsg");
        m.textContent = text;
        m.classList.toggle("ok", ok);
    };
    const open = (html, onSave, saveLabel) => {
        edit.innerHTML = html + `<div class="row"><button type="button" class="small pv-edit-cancel">${esc(t("providers.cancel"))}</button>` +
            `<button type="button" class="small pv-edit-save${saveLabel === "remove" ? " danger" : ""}">${esc(t(saveLabel === "remove" ? "providers.remove" : "providers.save"))}</button></div>`;
        edit.classList.remove("hidden");
        rowMsg("");
        edit.querySelector("input")?.focus();
        edit.querySelector(".pv-edit-cancel").onclick = () => edit.classList.add("hidden");
        edit.querySelector(".pv-edit-save").onclick = async (e) => {
            e.target.disabled = true;
            try {
                await onSave(edit.querySelector("input")?.value || "");
            } catch (err) {
                rowMsg(errText(err));
            } finally {
                e.target.disabled = false;
            }
        };
    };
    row.querySelector(".pv-rename").onclick = () => open(
        `<label>${esc(t("providers.name"))} <input class="pv-edit-name" maxlength="40" value="${esc(p.name)}"/></label>`,
        async (name) => {
            await go.renameProvider(p.id, name);
            await loadProviders();
            msg("pv-msg", t("providers.renamed"), true);
        });
    row.querySelector(".pv-limit").onclick = () => open(
        `<label>${esc(t("providers.limit_label"))} <input class="pv-edit-limit" type="number" min="0" step="1" inputmode="decimal" value="${p.monthlyCapUsd || 0}"/></label>`,
        async (v) => {
            await go.setProviderLimit(p.id, Number(v || 0));
            await loadProviders();
            msg("pv-msg", t("providers.renamed"), true);
        });
    row.querySelector(".pv-key")?.addEventListener("click", () => open(
        `<label>${esc(t("providers.new_key"))} <input class="pv-edit-key" type="password" autocomplete="off" spellcheck="false"/></label>`,
        async (key) => {
            if (!key.trim()) return rowMsg(t("providers.enter_key"));
            rowMsg(t("providers.checking", {provider: p.providerName}));
            await go.setProviderKey(p.id, key);
            await loadProviders();
            msg("pv-msg", t("providers.key_replaced"), true);
        }));
    row.querySelector(".pv-remove")?.addEventListener("click", () => open(
        `<p class="pv-confirm">${esc(p.agents.length
            ? t(p.agents.length === 1 ? "providers.remove_used_one" : "providers.remove_used", {name: p.name, n: p.agents.length, agents: p.agents.map((h) => "@" + h).join(", ")})
            : t("providers.remove_confirm", {name: p.name}))}</p>`,
        async () => {
            await go.removeProvider(p.id);
            await loadProviders();
            msg("pv-msg", t("providers.removed"), true);
        }, "remove"));
}

// ---------- adding ----------

$("pv-add").onclick = () => {
    closeForm();
    const box = $("pv-catalog");
    if (!box.classList.contains("hidden")) return box.classList.add("hidden");
    box.innerHTML = `<b>${esc(t("providers.pick"))}</b>` + catalog.map((c) =>
        `<button type="button" class="pv-cat" role="listitem" data-p="${esc(c.id)}"><span>${esc(c.name)}</span></button>`).join("") +
        `<button type="button" class="pv-cat" role="listitem" data-p="local"><span>${esc(t("providers.local_server"))}</span><small>${esc(t("providers.local_note"))}</small></button>`;
    box.classList.remove("hidden");
    for (const b of box.querySelectorAll(".pv-cat")) b.onclick = () => startAdd(b.dataset.p);
};

// freeName is the provider's name, or "Name 2", "Name 3" when taken.
function freeName(base) {
    const taken = new Set(list.map((p) => p.name.toLowerCase()));
    if (!taken.has(base.toLowerCase())) return base;
    for (let n = 2; ; n++) if (!taken.has(`${base} ${n}`.toLowerCase())) return `${base} ${n}`;
}

async function startAdd(id) {
    $("pv-catalog").classList.add("hidden");
    if (id === "local") { // local servers keep their own section
        const {showSection} = await import("./settings.js");
        showSection("lm-section", true);
        return;
    }
    adding = catalog.find((c) => c.id === id);
    if (!adding) return;
    $("pv-form-title").textContent = t("providers.add_title", {provider: adding.name});
    $("pv-name").value = freeName(adding.name.replace(/ \(.*\)$/, ""));
    $("pv-key").value = "";
    $("pv-key").placeholder = adding.keyHint || "";
    $("pv-url").value = "";
    $("pv-urlrow").classList.toggle("hidden", !adding.needsUrl);
    $("pv-keyhint").innerHTML = adding.keyUrl
        ? t("providers.get_key", {link: `<a href="${esc(adding.keyUrl)}" target="_blank" rel="noopener">${esc(adding.keyUrl.replace(/^https:\/\//, ""))}</a>`})
        : "";
    msg("pv-form-msg", "");
    $("pv-form").classList.remove("hidden");
    $("pv-key").focus();
}

function closeForm() {
    adding = null;
    $("pv-form").classList.add("hidden");
}

$("pv-cancel").onclick = closeForm;

$("pv-save").onclick = async () => {
    if (!adding) return;
    const key = $("pv-key").value.trim();
    if (!key) return msg("pv-form-msg", t("providers.enter_key"));
    msg("pv-form-msg", t("providers.checking", {provider: adding.name}));
    $("pv-save").disabled = true;
    try {
        await go.addProvider(adding.id, $("pv-name").value, key, $("pv-url").value.trim());
        $("pv-key").value = "";
        await loadProviders();
        msg("pv-msg", t("providers.added"), true);
    } catch (err) {
        msg("pv-form-msg", errText(err));
    } finally {
        $("pv-save").disabled = false;
    }
};
