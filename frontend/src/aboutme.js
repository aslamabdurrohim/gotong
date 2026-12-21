// Settings → About me: one text about you that every agent reads (unless
// its "Reads About me" switch is off). Agents can suggest changes on a card.

import {$, go} from "./core.js";
import {errText} from "./notices.js";

const MAX = 4000; // service.MaxAboutMe

function showCount() {
    const n = [...$("about-text").value.trim()].length;
    $("about-count").textContent = n ? `${n} / ${MAX}` : "";
    $("about-count").classList.toggle("key-error", n > MAX);
}

export async function loadAboutMe() {
    $("about-msg").textContent = "";
    try {
        $("about-text").value = await go.aboutMe();
    } catch (err) {
        $("about-msg").textContent = errText(err);
    }
    showCount();
}

$("about-text").addEventListener("input", () => {
    $("about-msg").textContent = "";
    showCount();
});

$("about-save").onclick = async () => {
    $("about-msg").classList.remove("ok");
    try {
        $("about-text").value = await go.setAboutMe($("about-text").value);
        $("about-msg").textContent = "Saved. Agents use it from their next reply.";
        $("about-msg").classList.add("ok");
    } catch (err) {
        $("about-msg").textContent = errText(err);
    }
    showCount();
};
