// Saved: messages you bookmarked ("Save for later" on a message), listed in
// the side menu, newest first. Only you see the list; agents don't.

import {$, go, on, state} from "./core.js";
import {esc} from "./markdown.js";
import {errText, showBanner} from "./notices.js";
import {openChannel, openThread} from "./channels.js";
import {channelLabel, plainText} from "./sidebar.js";
import {closeNav} from "./webapp.js";

let saved = [];
// (Items use data-msg, not data-id: renderSidebar opens a channel for every
// ".nav li[data-id]".)

export async function loadSaved() {
    try {
        saved = (await go.saved()) || [];
    } catch {
        saved = []; // an older server
    }
    render();
}

function render() {
    $("saved-section").classList.toggle("hidden", saved.length === 0);
    $("saved-count").textContent = saved.length;
    $("saved-list").innerHTML = saved.map((m) => {
        const c = state.channels.find((x) => x.id === m.channelId);
        const who = m.authorType === "agent" ? `@${m.author}` : m.authorType === "user" ? "you" : m.author;
        return `<li data-msg="${esc(m.id)}" title="${esc(plainText(m.text).slice(0, 300))}"><span class="saved-text">` +
            `<b>${esc(who)}</b> <span class="saved-where">${esc(c ? channelLabel(c) : "")}</span><br>${esc(plainText(m.text) || "(a file)")}</span></li>`;
    }).join("");
}

// Open the message where it is: in its thread, or flashed in the channel.
$("saved-list").onclick = async (e) => {
    const li = e.target.closest("li");
    const m = li && saved.find((x) => x.id === li.dataset.msg);
    if (!m) return;
    closeNav();
    try {
        await openChannel(m.channelId);
    } catch (err) {
        return showBanner(errText(err));
    }
    if (m.threadRootId) return openThread(m.threadRootId);
    const el = $("messages").querySelector(`.msg[data-id="${CSS.escape(m.id)}"]`);
    if (!el) return openThread(m.id); // older than the loaded messages: show it on its own
    el.scrollIntoView({block: "center"});
    el.classList.add("flash");
    setTimeout(() => el.classList.remove("flash"), 1600);
};

// Another device saved or removed one, or a saved message was edited.
on("chat:message-update", (ev) => {
    const m = ev.data;
    if (!m) return;
    const was = saved.some((x) => x.id === m.id);
    if (was || m.savedAt) loadSaved();
});
