// Mentions in the message box look like mentions: a textarea can't colour
// parts of its text, so a copy of the text sits behind it (the "mirror")
// with each @agent wrapped in a highlight. The textarea's own text is
// transparent; only its caret and selection show. Both use the same font,
// padding and wrapping, so the letters line up exactly.

import {state} from "./core.js";
import {agentColor} from "./sidebar.js";

const fields = new Set(); // repaint functions of the message boxes

function escape(s) {
    return s.replace(/[&<>]/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;"}[c]));
}

// paint returns the mirror's HTML: known agents and @you highlighted.
export function paintMentions(text, handles) {
    return escape(text).replace(/(^|[^\w@])@([A-Za-z0-9_-]+)/g, (all, pre, h) => {
        const k = h.toLowerCase();
        if (k === "you") return `${pre}<span class="field-mention you">@${h}</span>`;
        return handles.has(k) ? `${pre}<span class="field-mention c-${agentColor(k)}">@${h}</span>` : all;
    });
}

// mirrorMentions wraps a message box so its mentions are highlighted.
export function mirrorMentions(input) {
    const wrap = document.createElement("div");
    wrap.className = "input-wrap";
    const mirror = document.createElement("div");
    mirror.className = "input-mirror";
    mirror.setAttribute("aria-hidden", "true");
    input.replaceWith(wrap);
    wrap.append(mirror, input);
    input.classList.add("mirrored");

    const repaint = () => {
        const handles = new Set((state.agents || []).map((a) => a.handle.toLowerCase()));
        // The extra space keeps a last empty line as tall as in the textarea.
        mirror.innerHTML = paintMentions(input.value, handles) + " ";
        mirror.scrollTop = input.scrollTop;
    };
    // Code sets the text too (sending clears it, a voice note adds to it):
    // catch every change, not only typing.
    const own = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value");
    Object.defineProperty(input, "value", {
        configurable: true,
        get() { return own.get.call(this); },
        set(v) { own.set.call(this, v); repaint(); },
    });
    input.addEventListener("input", repaint);
    input.addEventListener("scroll", () => { mirror.scrollTop = input.scrollTop; });
    fields.add(repaint);
    repaint();
}

// repaintMentions updates every box (the agent list changed).
export function repaintMentions() {
    for (const f of fields) f();
}
