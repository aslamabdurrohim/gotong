// What a reply cost, and the "Paused by" card when a limit stopped the
// work: one card for every limit, with its numbers and the next step.

import {t} from "./i18n.js";
import {go} from "./core.js";
import {icon} from "./icons.js";
import {esc} from "./markdown.js";
import {errText, showBanner} from "./notices.js";

// costText is a dollar amount short enough for a chat line: "$0.42",
// "$0.0042", or "<$0.0001" for a tiny one.
export function costText(usd) {
    if (!usd) return "$0";
    if (usd < 0.0001) return "<$0.0001";
    return "$" + usd.toFixed(usd < 0.01 ? 4 : 2);
}

// usageChip is the cost under an agent's reply. Tap it for the steps and
// the model. Empty when nothing is known (very old replies).
export function usageChip(m) {
    if (!m.costUsd && !m.steps) return "";
    const local = String(m.model || "").startsWith("local/");
    const cost = !m.costUsd && local ? t("cost.local") : costText(m.costUsd);
    const more = [m.steps ? t(m.steps === 1 ? "cost.step" : "cost.steps", {n: m.steps}) : "", m.model || ""].filter(Boolean).join(" · ");
    return `<button type="button" class="usage" aria-expanded="false" title="${esc(more)}" data-more="${esc(more)}">` +
        `<span class="usage-cost">${esc(cost)}</span><span class="usage-more"></span></button>`;
}

// addUsage puts the cost chip next to the reply's time (so it stays on the
// name's line on a phone) and makes it open and close its details.
export function addUsage(el, m) {
    const chip = usageChip(m);
    if (!chip || el.querySelector("button.usage")) return;
    const at = el.querySelector(".meta .msg-time") || el.querySelector(".meta .who");
    if (at) at.insertAdjacentHTML("afterend", chip); else el.querySelector(".meta")?.insertAdjacentHTML("beforeend", chip);
    wireUsage(el);
}

// wireUsage makes the chip open and close its details.
function wireUsage(el) {
    const b = el.querySelector("button.usage");
    if (!b) return;
    b.onclick = () => {
        const open = b.getAttribute("aria-expanded") !== "true";
        b.setAttribute("aria-expanded", String(open));
        b.querySelector(".usage-more").textContent = open && b.dataset.more ? ` · ${b.dataset.more}` : "";
    };
}

// The limits an agent sets for itself (agent editor), and the ones in
// Settings → Usage.
const AGENT_LIMITS = ["steps", "cost", "time", "repeat"];
const TEAM_LIMITS = ["chain_cost", "hops", "monthly"];

// pauseNumbers says how far the work got, in the limit's own unit.
function pauseNumbers(p) {
    const n = (x) => Math.round(x * 10) / 10;
    const usd = (x) => costText(x);
    const cost = p.cost ? ` · ${usd(p.cost)}` : "";
    switch (p.by) {
    case "steps": return t("pause.n_steps", {n: n(p.spent), cap: n(p.cap)}) + cost;
    case "time": return t("pause.n_minutes", {n: n(p.spent), cap: n(p.cap)}) + cost;
    case "repeat": return t("pause.n_repeats", {n: n(p.cap)}) + cost;
    case "cost": case "goal_budget": return t("pause.n_dollars", {n: usd(p.spent), cap: usd(p.cap)});
    case "chain_cost": return t("pause.n_dollars", {n: usd(p.spent), cap: usd(p.cap)}) + " · " + t("pause.did_not_answer", {agent: p.agent});
    case "monthly": return t("pause.n_month", {n: usd(p.spent), cap: usd(p.cap)}) + " · " + t("pause.did_not_answer", {agent: p.agent});
    case "provider_monthly": return `${p.provider} · ` + t("pause.n_month", {n: usd(p.spent), cap: usd(p.cap)}) + " · " + t("pause.did_not_answer", {agent: p.agent});
    case "hops": return t("pause.n_hops", {cap: n(p.cap)}) + " · " + t("pause.did_not_start", {agent: p.agent});
    case "goal_rounds": return t("pause.n_rounds", {n: n(p.spent), cap: n(p.cap)}) + cost;
    }
    return "";
}

// pauseOf is the message's Pause, or one made from its Limit (replies from
// before the Pause was kept).
export function pauseOf(m) {
    if (m.pause?.by) return m.pause;
    if (m.authorType === "agent" && m.limit) return {by: m.limit, agent: m.author};
    return null;
}

// addPause adds the "Paused by" card to a message that has a Pause.
export function addPause(el, m) {
    const p = pauseOf(m);
    if (!p || el.querySelector(".pause-card")) return;
    el.classList.add("limited");
    const name = t(`pause.by_${p.by}`);
    const card = document.createElement("div");
    card.className = "pause-card";
    card.setAttribute("role", "status");
    const nums = p.spent || p.cap ? pauseNumbers(p) : "";
    card.innerHTML = `<div class="pause-head">${icon("pause")}<b>${esc(t("pause.paused_by", {limit: name}))}</b></div>` +
        (nums ? `<div class="pause-nums">${esc(nums)}</div>` : "") + `<div class="pause-btns"></div>`;
    const btns = card.querySelector(".pause-btns");
    const agent = p.agent || m.author;
    if (AGENT_LIMITS.includes(p.by) || ["chain_cost", "hops"].includes(p.by)) {
        const again = AGENT_LIMITS.includes(p.by);
        btns.appendChild(button("continue small", t(again ? "message.continue" : "pause.ask_agent", {agent}),
            () => go.send(m.channelId, m.threadRootId || "", again ? `@${agent} Continue where you stopped.` : `@${agent} Please go on with the work above.`),
            t("message.continue_title", {agent})));
    }
    if (AGENT_LIMITS.includes(p.by) && agent) {
        btns.appendChild(button("small secondary-btn pause-change", t("pause.change_limits"), async () => {
            const ed = await import("./agenteditor.js");
            ed.openAgentEditorAt(agent);
            document.getElementById("af-limits")?.scrollIntoView({block: "center"});
        }));
    } else if (p.by === "provider_monthly") {
        btns.appendChild(button("small secondary-btn pause-change", t("pause.change_limit"), async () => {
            const s = await import("./settings.js");
            s.openSettings("pv-section");
        }));
    } else if (TEAM_LIMITS.includes(p.by)) {
        btns.appendChild(button("small secondary-btn pause-change", t("pause.change_limit"), async () => {
            const s = await import("./settings.js");
            s.openSettings("tl-section");
        }));
    }
    if (!btns.children.length) btns.remove();
    const links = el.querySelector(".thread-links");
    if (links) el.insertBefore(card, links); else el.appendChild(card);
}

// button makes a card button. A send button disappears once it worked.
function button(cls, text, act, title) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = cls;
    b.textContent = text;
    if (title) b.title = title;
    b.onclick = async () => {
        b.disabled = true;
        try {
            await act();
            if (b.classList.contains("continue")) b.remove(); else b.disabled = false;
        } catch (err) {
            b.disabled = false;
            showBanner(errText(err));
        }
    };
    return b;
}

// NOTICE_IN_CARD: notices whose words the card says in full, so the plain
// (English) text is not shown under it.
export const NOTICE_IN_CARD = ["chain_cost", "hops", "monthly"];
