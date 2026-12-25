// Settings → Weekly review: a cheap model reviews each agent's week.

import {$, go} from "./core.js";
import {errText} from "./notices.js";

function showLast(last) {
    $("review-last").textContent = last ? `Last review: ${new Date(last).toLocaleString()}` : "";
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
    showLast(r.on ? r.last : "");
}

$("review-on").onchange = async () => {
    const msg = $("review-msg");
    msg.classList.remove("ok");
    try {
        const r = await go.setWeeklyReview($("review-on").checked);
        showLast(r.on ? r.last : "");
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
