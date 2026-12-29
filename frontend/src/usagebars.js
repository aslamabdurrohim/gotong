// Usage bars under OpenRouter (Settings → Models), like a phone's data
// plan: this month in Gotong against the monthly limit, and the OpenRouter
// account's credits and the key's own limit.

import {locale, t} from "./i18n.js";
import {$, go} from "./core.js";
import {icon} from "./icons.js";
import {esc} from "./markdown.js";

const money = (x) => `$${(x || 0).toFixed(2)}`;

// resetText: "Resets tomorrow", "Resets in 12 days".
function resetText(iso) {
    const days = Math.ceil((new Date(iso) - new Date()) / 86400000);
    return days <= 1 ? t("usagebar.resets_tomorrow") : t("usagebar.resets_in", {n: days});
}

// barHTML is one row: a label with a note, the bar, and "% used".
function barHTML(id, label, note, used, total, detail) {
    const pct = total > 0 ? Math.min(100, Math.round((used / total) * 100)) : 0;
    const level = pct >= 100 ? "full" : pct >= 80 ? "high" : "";
    return `<div class="ub-row" data-bar="${id}">` +
        `<div class="ub-label"><span>${esc(label)}</span><small>${esc(note)}</small></div>` +
        `<div class="ub-bar ${level}" role="progressbar" aria-label="${esc(label)}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${pct}">` +
        `<span style="width:${pct}%"></span></div>` +
        `<div class="ub-pct">${esc(t("usagebar.pct_used", {n: pct}))}</div>` +
        `<small class="ub-detail">${esc(detail)}</small></div>`;
}

function render(u) {
    let h = `<div class="ub-head"><b>${esc(t("usagebar.title"))}</b>` +
        `<small class="hint ub-time">${esc(t("usagebar.updated", {time: new Date().toLocaleTimeString(locale(), {hour: "2-digit", minute: "2-digit"})}))}</small>` +
        `<button type="button" class="icon-btn ub-refresh" title="${esc(t("usagebar.refresh"))}" aria-label="${esc(t("usagebar.refresh"))}">${icon("refresh")}</button></div>`;
    if (u.monthlyCapUsd > 0) {
        h += barHTML("month", t("usagebar.month"), resetText(u.resetsAt), u.monthSpentUsd, u.monthlyCapUsd,
            t("usagebar.of", {used: money(u.monthSpentUsd), total: money(u.monthlyCapUsd)}));
    } else {
        h += `<div class="ub-row ub-nolimit" data-bar="month"><div class="ub-label"><span>${esc(t("usagebar.month"))}</span>` +
            `<small>${esc(resetText(u.resetsAt))}</small></div>` +
            `<div class="ub-free">${esc(t("usagebar.no_limit", {used: money(u.monthSpentUsd)}))} ` +
            `<button type="button" class="small ub-set">${esc(t("usagebar.set_limit"))}</button></div></div>`;
    }
    if (u.creditsTotal != null) {
        const left = u.creditsTotal - u.creditsUsed;
        h += barHTML("credits", t("usagebar.credits"), t("usagebar.left", {left: money(left)}), u.creditsUsed, u.creditsTotal,
            t("usagebar.of", {used: money(u.creditsUsed), total: money(u.creditsTotal)}));
    }
    if (u.keyLimit != null) {
        h += barHTML("key", t("usagebar.key"), t("usagebar.left", {left: money(u.keyLimit - u.keyUsed)}), u.keyUsed, u.keyLimit,
            t("usagebar.of", {used: money(u.keyUsed), total: money(u.keyLimit)}));
    }
    if (u.error) h += `<small class="key-error">${esc(t("usagebar.failed", {error: u.error}))}</small>`;
    else if (!u.hasKey) h += `<small class="hint">${esc(t("usagebar.no_key"))}</small>`;
    const box = $("or-usage");
    box.innerHTML = h;
    box.classList.remove("hidden");
    box.querySelector(".ub-refresh").onclick = () => loadUsageBars();
    const set = box.querySelector(".ub-set");
    if (set) set.onclick = async () => (await import("./settings.js")).openSettings("tl-section");
}

// loadUsageBars asks the server (which asks OpenRouter) and draws the bars.
export async function loadUsageBars() {
    const box = $("or-usage");
    box.setAttribute("aria-busy", "true");
    box.querySelector(".ub-refresh")?.setAttribute("disabled", "");
    if (!box.children.length) {
        box.innerHTML = `<small class="hint">${esc(t("common.loading"))}</small>`;
        box.classList.remove("hidden");
    }
    try {
        render(await go.openRouterUsage());
    } catch {
        box.classList.add("hidden"); // an older server: no bars
    } finally {
        box.removeAttribute("aria-busy");
    }
}
