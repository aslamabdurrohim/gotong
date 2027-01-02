// Search messages.

import {t} from "./i18n.js";
import {$, go, state} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {channelLabel, renderSidebar} from "./sidebar.js";
import {closeThread, openChannel, openThread, showChannelState} from "./channels.js";
import {messageEl} from "./messages.js";
import {esc} from "./markdown.js";
import {closeNav} from "./webapp.js";

// The magnifier opens the search field. It closes again with the magnifier
// or Escape, and by itself when you leave it empty.
function showSearch(open) {
    $("search-form").classList.toggle("hidden", !open);
    $("search-btn").setAttribute("aria-expanded", String(open));
    if (open) $("search-input").focus();
    else $("search-input").value = "";
}
$("search-btn").onmousedown = (e) => e.preventDefault(); // keep the focus, or the field closes before the click
$("search-btn").onclick = () => showSearch($("search-form").classList.contains("hidden"));
$("search-input").onblur = () => { if (!$("search-input").value.trim()) showSearch(false); };
$("search-input").onkeydown = (e) => {
    if (e.key !== "Escape") return;
    showSearch(false);
    $("search-btn").focus();
};

$("search-form").onsubmit = async (e) => {
    e.preventDefault();
    const q = $("search-input").value.trim();
    if (!q) return;
    closeNav();
    closeThread();
    state.current = null; // leaving the channel view
    renderSidebar();
    showChannelState(null);
    $("chat-title").textContent = t("search.title", {q});
    $("chat-hint").textContent = "";
    const list = $("messages");
    list.innerHTML = "";
    let hits = [];
    try {
        hits = (await go.search(q)) || [];
    } catch (err) {
        return showBanner(errText(err));
    }
    if (!hits.length) list.innerHTML = `<div class="hint">${esc(t("search.none"))}</div>`;
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    for (const m of hits) {
        const c = state.channels.find((x) => x.id === m.channelId);
        const el = messageEl(m, false);
        el.classList.add("search-hit");
        el.querySelector(".meta").insertAdjacentHTML("beforeend",
            `<span class="where">${esc(c ? channelLabel(c) : m.channelId)}${m.threadRootId ? " · thread" : ""}</span>`);
        highlight(el.querySelector(".body"), words);
        el.onclick = async () => {
            await openChannel(m.channelId);
            if (m.threadRootId) openThread(m.threadRootId);
        };
        list.appendChild(el);
    }
};

// Wrap matches of any word in <mark>, touching only text (never tags).
function highlight(root, words) {
    if (!words.length) return;
    const re = new RegExp(`(${words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "gi");
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    for (const node of nodes) {
        if (!re.test(node.nodeValue)) continue;
        re.lastIndex = 0;
        const span = document.createElement("span");
        span.innerHTML = esc(node.nodeValue).replace(re, "<mark>$1</mark>");
        node.replaceWith(span);
    }
}
