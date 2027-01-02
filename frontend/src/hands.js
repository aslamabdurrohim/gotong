// Handoff lines: when an agent passes work to the next one, a line joins
// their icons, in the color of the agent that takes over. A reply that waits
// for your answer has a yellow line down to the question, with Answer.

import {t} from "./i18n.js";
import {$, state} from "./core.js";
import {agentColor, youIcon} from "./sidebar.js";
import {openThread} from "./channels.js";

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
        if (waits) addAskCard(el, root.id === "messages");
        else removeAskCard(el);
    }
    if (atEnd) root.scrollTop = root.scrollHeight;
}

// addAskCard puts the question for you in a yellow card: the part of the
// reply from the paragraph that says @you to the end. What the agent wrote
// before it stays as it is. In a channel the card has the Answer button; in
// a thread the message box is right there.
function addAskCard(el, withAnswer) {
    if (el.querySelector(".ask-card")) return;
    const bodies = el.querySelectorAll(":scope > .body:not(.step-text)");
    const body = bodies[bodies.length - 1];
    if (!body) return;
    const blocks = [...body.childNodes];
    const at = blocks.findIndex((b) => b.nodeType === 1 && !b.matches("blockquote") && b.querySelector(".mention.you"));
    const card = document.createElement("div");
    card.className = "ask-card";
    card.innerHTML = youIcon();
    card.append(...blocks.slice(Math.max(at, 0)));
    body.append(card);
    if (withAnswer) {
        const b = document.createElement("button");
        b.type = "button";
        b.className = "ask-answer";
        b.textContent = t("message.answer");
        b.onclick = () => openThread(el.dataset.id);
        card.append(b);
    }
    el.append(line("none", "to-you"));
    askSizes.observe(el);
}

function removeAskCard(el) {
    const card = el.querySelector(".ask-card");
    if (!card) return;
    card.querySelector(".ask-answer")?.remove();
    card.querySelector(":scope > .bot")?.remove();
    card.replaceWith(...card.childNodes);
    el.querySelector(".hand-line.to-you")?.remove();
    askSizes.unobserve(el);
}

// The line from the agent to you ends at the top of the card, wherever the
// text above it wraps.
const askSizes = new ResizeObserver((entries) => {
    for (const {target} of entries) {
        const card = target.querySelector(".ask-card"), to = target.querySelector(".hand-line.to-you");
        if (card && to) to.style.height = `${card.getBoundingClientRect().top - to.getBoundingClientRect().top}px`;
    }
});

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
