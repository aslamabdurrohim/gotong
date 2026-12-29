// Settings → Weekly review: a cheap model reviews each agent's week.

import {locale} from "./i18n.js";
import {$, go} from "./core.js";
import {errText} from "./notices.js";

function showNext(r) {
    const when = (t) => new Date(t).toLocaleString(locale(), {weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit"});
    $("review-last").textContent = r.on && r.next ? `Next review: ${when(r.next)}` : "";
}

export async function loadReviewSettings() {
    const sec = $("review-section");
    $("review-msg").textContent = "";
    let r;
    try {
        r = await go.weeklyReview();
    } catch {
        sec.classList.add("hidden"); // an older server
        return;
    }
    sec.classList.remove("hidden");
    $("review-on").checked = r.on;
    $("review-model").textContent = r.model;
    showNext(r);
}

$("review-on").onchange = async () => {
    const msg = $("review-msg");
    msg.classList.remove("ok");
    try {
        const r = await go.setWeeklyReview($("review-on").checked);
        showNext(r);
        msg.textContent = r.on ? "On. The first review comes next Monday." : "Off.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("review-now").onclick = async () => {
    const msg = $("review-msg");
    const btn = $("review-now");
    msg.classList.remove("ok");
    msg.textContent = "Reviewing… (about a minute)";
    btn.disabled = true;
    try {
        await go.reviewNow();
        msg.textContent = "Posted in #main.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    } finally {
        btn.disabled = false;
    }
};
