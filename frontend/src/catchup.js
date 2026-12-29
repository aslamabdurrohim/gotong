// "What did I miss?": a short summary of the agents' unread replies in all
// channels, written by the helper model. Nothing is marked read until you
// open a channel or press Mark all as read.

import {t} from "./i18n.js";
import {$, go, state} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";
import {render} from "./messages.js";
import {openChannel} from "./channels.js";
import {renderSidebar} from "./sidebar.js";
import {closeNav} from "./webapp.js";

let shown = []; // the channels in the open summary

$("catchup-btn").onclick = async () => {
    closeNav();
    const sum = $("catchup-summary");
    $("catchup-msg").textContent = "";
    $("catchup-channels").innerHTML = "";
    $("catchup-read").disabled = true;
    sum.classList.add("busy");
    sum.textContent = t("catchup.reading");
    $("catchup-modal").classList.remove("hidden");
    try {
        const c = await go.catchUp();
        shown = c.channels || [];
        sum.classList.remove("busy");
        sum.innerHTML = render(c.summary || "");
        $("catchup-channels").innerHTML = shown.map((ch) =>
            `<li><button type="button" data-id="${esc(ch.id)}">${esc(ch.name)} <span class="count">${ch.unread}</span></button></li>`).join("");
        for (const b of $("catchup-channels").querySelectorAll("button")) {
            b.onclick = () => {
                $("catchup-modal").classList.add("hidden");
                openChannel(b.dataset.id);
            };
        }
        $("catchup-msg").textContent = c.model ? t("catchup.summary_by", {model: c.model}) : "";
        $("catchup-read").disabled = shown.length === 0;
    } catch (err) {
        sum.classList.remove("busy");
        sum.textContent = errText(err);
    }
};

$("catchup-read").onclick = async () => {
    const ids = shown.map((ch) => ch.id);
    try {
        await Promise.all(ids.map((id) => go.markRead(id)));
        for (const id of ids) state.unread.delete(id);
        renderSidebar();
        $("catchup-msg").textContent = t("catchup.marked_read");
        $("catchup-read").disabled = true;
    } catch (err) {
        $("catchup-msg").textContent = errText(err);
    }
};

$("catchup-close").onclick = () => $("catchup-modal").classList.add("hidden");
