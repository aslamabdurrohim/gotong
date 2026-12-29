// Reminders and later: your reminders ("Remind me about this") and
// scheduled messages ("Send later") that haven't happened yet, soonest
// first, in the side menu. Cancel one with its ×.

import {locale, t} from "./i18n.js";
import {$, go, on, state} from "./core.js";
import {esc} from "./markdown.js";
import {icon} from "./icons.js";
import {errText, showBanner} from "./notices.js";
import {channelLabel, plainText} from "./sidebar.js";

let timers = [];
// (Items use data-timer, not data-id: renderSidebar opens a channel for
// every ".nav li[data-id]".)

export async function loadTimers() {
    try {
        timers = (await go.timers()) || [];
    } catch {
        timers = []; // an older server
    }
    render();
}

function when(t) {
    return new Date(t).toLocaleString(locale(), {weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"});
}

const tr = t;

function render() {
    $("timers-section").classList.toggle("hidden", timers.length === 0);
    $("timers-count").textContent = timers.length;
    $("timers-list").innerHTML = timers.map((t) => {
        const c = state.channels.find((x) => x.id === t.channelId);
        const what = esc(tr(t.kind === "send" ? "timers.send" : "timers.remind"));
        return `<li data-timer="${esc(t.id)}" title="${esc(t.text)}"><span class="timer-text"><b>${what}</b> ` +
            `<span class="timer-when">${esc(when(t.dueAt))} · ${esc(c ? channelLabel(c) : "")}</span><br>${esc(plainText(t.text))}</span>` +
            `<button type="button" class="icon-btn timer-cancel" title="${esc(tr("common.cancel"))}" aria-label="${esc(tr("common.cancel"))}">${icon("close")}</button></li>`;
    }).join("");
}

$("timers-list").onclick = async (e) => {
    const b = e.target.closest(".timer-cancel");
    if (!b) return;
    try {
        await go.cancelTimer(b.closest("li").dataset.timer);
    } catch (err) {
        showBanner(errText(err));
    }
};

on("chat:timers", (ev) => {
    timers = ev.data || [];
    render();
});
