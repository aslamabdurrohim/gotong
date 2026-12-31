// Handoff lines: when an agent passes work to the next one, a line joins
// their icons, in the color of the agent that takes over. A reply that waits
// for your answer has a yellow line down to its Answer button.

import {t} from "./i18n.js";
import {$, state} from "./core.js";
import {agentColor, youIcon} from "./sidebar.js";

const LISTS = ["messages", "thread-messages"];

// mentionsIn lists the handles an element mentions (not inside code or quotes).
function mentionsIn(el) {
    return [...el.querySelectorAll(".body .mention")].filter((x) => !x.closest("blockquote"))
        .map((x) => x.textContent.slice(1).toLowerCase());
}

function line(color, cls) {
    const s = document.createElement("span");
    s.className = `hand-line ${cls || ""} c-${color}`;
    s.setAttribute("aria-hidden", "true"); // the words say it: "@dev please build …"
    return s;
}

// linkHands draws the lines of one message list. Only neighbours are joined:
// the reply that mentions an agent, and that agent's reply right after it.
// Notices in between (like "@pm hands off to @dev.") don't break the line.
export function linkHands(list) {
    for (const s of list.querySelectorAll(".hand-line:not(.to-you)")) s.remove();
    let from = null; // the last agent reply
    let between = []; // notices after it
    for (const el of list.children) {
        if (el.classList.contains("folded")) continue;
        if (!el.classList.contains("msg")) { // the "2 replies" divider of a thread
            from = null;
            continue;
        }
        if (el.classList.contains("system")) {
            between.push(el);
            continue;
        }
        const to = el.dataset.author; // agents only
        if (to && from && from.dataset.author !== to) {
            const passed = mentionsIn(from).includes(to)
                || between.some((n) => { const [a, b] = mentionsIn(n); return a === from.dataset.author && b === to; });
            if (passed) {
                from.append(line(agentColor(to)));
                for (const n of between) n.append(line(agentColor(to), "through"));
            }
        }
        from = to ? el : null;
        between = [];
    }
}

// markAsks shows which replies still wait for your answer: only those are
// yellow and have an Answer button. An answered one looks like any reply.
export function markAsks() {
    for (const id of LISTS) markAsksIn($(id));
}

function markAsksIn(root) {
    // The Answer button makes a message taller: a list that shows its newest
    // message keeps showing all of it.
    const atEnd = root.scrollHeight - root.scrollTop - root.clientHeight < 4;
    const open = new Set(state.asks.map((a) => a.id));
    for (const el of root.querySelectorAll(".msg.asks-you")) {
        const waits = open.has(el.dataset.id);
        el.classList.toggle("ask-open", waits);
        const reply = el.querySelector(".thread-links .reply");
        if (reply) reply.textContent = t(waits ? "message.answer" : "composer.reply_in_thread");
        el.querySelector(".hand-line.to-you")?.remove();
        el.querySelector(".hand-you")?.remove();
        if (waits && reply) {
            const you = document.createElement("span");
            you.className = "hand-you";
            you.setAttribute("aria-hidden", "true");
            you.innerHTML = youIcon();
            reply.parentElement.append(you);
            el.append(line("none", "to-you"));
        }
    }
    if (atEnd) root.scrollTop = root.scrollHeight;
}

// Messages come, go and are redrawn in many places: watch the two lists
// instead of calling linkHands from each of them.
export function watchHands() {
    for (const id of LISTS) {
        const list = $(id);
        new MutationObserver(() => {
            linkHands(list);
            markAsksIn(list);
        }).observe(list, {childList: true});
    }
}
