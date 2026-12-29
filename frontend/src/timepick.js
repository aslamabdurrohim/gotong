// A small menu to pick when: in 1 hour, in 3 hours, tomorrow at 9:00, or a
// time you choose. Used by "Remind me" and "Send later".

import {t} from "./i18n.js";
import {esc} from "./markdown.js";

let open = null;

function close(result) {
    if (!open) return;
    const {el, resolve} = open;
    open = null;
    el.remove();
    resolve(result);
}

function tomorrowAt9() {
    const d = new Date();
    d.setDate(d.getDate() + 1);
    d.setHours(9, 0, 0, 0);
    return d;
}

// localValue is a Date as a datetime-local input wants it.
function localValue(d) {
    const p = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

// pickTime shows the menu next to anchor and resolves to a Date, or null
// when closed without a choice.
export function pickTime(anchor, title) {
    close(null);
    return new Promise((resolve) => {
        const el = document.createElement("div");
        el.className = "time-picker";
        el.setAttribute("role", "menu");
        const soon = new Date(Date.now() + 60 * 60 * 1000);
        el.innerHTML = `<b>${title}</b>` +
            `<button type="button" role="menuitem" data-in="60">${esc(t("timepick.in_1h"))}</button>` +
            `<button type="button" role="menuitem" data-in="180">${esc(t("timepick.in_3h"))}</button>` +
            `<button type="button" role="menuitem" data-tomorrow="1">${esc(t("timepick.tomorrow"))}</button>` +
            `<label>${esc(t("timepick.pick"))} <input type="datetime-local" class="time-pick-input" value="${localValue(soon)}"/></label>` +
            `<button type="button" class="small time-pick-ok">${esc(t("timepick.set"))}</button>`;
        el.onclick = (e) => {
            const b = e.target.closest("button");
            if (!b) return;
            if (b.dataset.in) return close(new Date(Date.now() + Number(b.dataset.in) * 60 * 1000));
            if (b.dataset.tomorrow) return close(tomorrowAt9());
            const v = el.querySelector(".time-pick-input").value;
            if (v) close(new Date(v));
        };
        document.body.appendChild(el);
        const a = anchor.getBoundingClientRect();
        const w = el.offsetWidth, h = el.offsetHeight;
        el.style.left = `${Math.max(8, Math.min(a.right - w, innerWidth - w - 8))}px`;
        el.style.top = `${a.bottom + 4 + h > innerHeight ? Math.max(8, a.top - h - 4) : a.bottom + 4}px`;
        open = {el, resolve};
    });
}

document.addEventListener("mousedown", (e) => {
    if (open && !e.composedPath().includes(open.el) && !e.target.closest?.("[data-time-anchor]")) close(null);
});
document.addEventListener("keydown", (e) => { if (e.key === "Escape") close(null); });
