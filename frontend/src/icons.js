// Gotong's icon set: thin line icons on a 24×24 grid, drawn with the
// current text colour so they follow the theme (no emoji: their colours and
// styles differ per system and clash with the UI).
const PATHS = {
    usage: "M4 20h16 M7 16v-4 M12 16V7 M17 16v-7",
    settings: "M4 7h9 M17 7h3 M15 5v4 M4 17h3 M11 17h9 M9 15v4",
    person: "M12 4.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 1 0 0-7z M5 20c0-3.6 3.1-6 7-6s7 2.4 7 6",
    agents: "M7 9h10a2 2 0 0 1 2 2v6a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2v-6a2 2 0 0 1 2-2z M12 9V5 M10 4.5h4 M9.5 14h.01 M14.5 14h.01",
    routine: "M12 4a8 8 0 1 0 0 16a8 8 0 1 0 0-16z M12 8v4.5l3 1.5",
    pause: "M9 6v12 M15 6v12",
    translate: "M4 5h8 M8 3v2 M10 5c-.5 3-2.5 5.5-5 7 M6 8c1 1.6 2.5 3 4 3.8 M13 20l3.5-8l3.5 8 M14.2 17.5h4.6",
    bookmark: "M7 4h10a1 1 0 0 1 1 1v15l-6-4l-6 4V5a1 1 0 0 1 1-1z",
    smile: "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0z M8.5 14.5c1 1.2 2.2 1.8 3.5 1.8s2.5-.6 3.5-1.8 M9 9.5h.01 M15 9.5h.01",
    pin: "M9 4h6l-1 5.5 3 2.5H7l3-2.5z M12 12v8",
    copy: "M9 9h10v11H9z M5 15V4h10",
    check: "M5 12.5l4.5 4.5L19 7",
    plus: "M12 5v14 M5 12h14",
    menu: "M4 7h16 M4 12h16 M4 17h16",
    back: "M14.5 5.5L8 12l6.5 6.5",
    close: "M6.5 6.5l11 11 M17.5 6.5l-11 11",
    approval: "M12 3.5l7 3v5c0 4.3-2.9 7.6-7 9-4.1-1.4-7-4.7-7-9v-5z M9 12l2 2 4-4",
    tool: "M14.5 5.5a4 4 0 0 0-4.9 5.2L4.5 15.8a1.8 1.8 0 0 0 2.5 2.5l5.1-5.1a4 4 0 0 0 5.2-4.9l-2.4 2.4-2.4-.6-.6-2.4z",
    file: "M7 3.5h6.5l4.5 4.5v12.5H7z M13.5 3.5V8H18",
    folder: "M3.5 6h6l2 2.5h9V19h-17z",
    image: "M4 5h16v14H4z M4 16l4.5-4.5 4 4 2.5-2.5L20 18 M15.5 8.5h.01",
    edit: "M4.5 19.5h4l10-10-4-4-10 10z M13 7l4 4",
    trash: "M5 7h14 M10 11v6 M14 11v6 M6.5 7l1 13h9l1-13 M9.5 7V4.5h5V7",
    mic: "M12 3.5a2.5 2.5 0 0 0-2.5 2.5v6a2.5 2.5 0 0 0 5 0V6A2.5 2.5 0 0 0 12 3.5z M6.5 11.5a5.5 5.5 0 0 0 11 0 M12 17v3.5",
    stop: "M7 7h10v10H7z",
    speaker: "M4 9.5h3.5L12 5.5v13l-4.5-4H4z M15.5 9a4 4 0 0 1 0 6 M18 6.5a7.5 7.5 0 0 1 0 11",
    attach: "M16.5 7.5l-7.3 7.3a1.8 1.8 0 0 0 2.5 2.5l7.6-7.6a3.6 3.6 0 0 0-5.1-5.1l-7.8 7.8a5.4 5.4 0 0 0 7.6 7.6l6.5-6.5",
    download: "M12 4v11 M7.5 11l4.5 4.5 4.5-4.5 M5 20h14",
    webhook: "M10 13.5a3.5 3.5 0 0 0 5 0l3-3a3.5 3.5 0 0 0-5-5l-1 1 M14 10.5a3.5 3.5 0 0 0-5 0l-3 3a3.5 3.5 0 0 0 5 5l1-1",
    warning: "M12 4l8.5 15h-17z M12 10v4 M12 16.5h.01",
    research: "M4 5h10 M4 9h6 M4 13h4 M15 10a4 4 0 1 0 0 8a4 4 0 1 0 0-8z M18 17l2.5 2.5",
    mode: "M12 3.5l1.9 4.6 4.6 1.9-4.6 1.9L12 16.5l-1.9-4.6L5.5 10l4.6-1.9z M18.5 15.5l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8z",
    goal: "M12 4a8 8 0 1 0 0 16a8 8 0 1 0 0-16z M12 8a4 4 0 1 0 0 8a4 4 0 1 0 0-8z M12 11.5v1",
    reply: "M10 6L4.5 11.5L10 17 M5 11.5h8.5a6 6 0 0 1 6 6V19",
    search: "M11 5a6 6 0 1 0 0 12a6 6 0 1 0 0-12z M15.5 15.5L20 20",
    plug: "M9 3.5v4.5 M15 3.5v4.5 M7 8h10v3a5 5 0 0 1-10 0z M12 16v4.5",
    more: "M5.5 12h.01 M12 12h.01 M18.5 12h.01",
    archive: "M4 5h16v4H4z M5.5 9v10h13V9 M10 13h4",
    refresh: "M19 12a7 7 0 1 1-2.05-4.95 M19 4.5v4h-4",
    skill: "M5 5.5A2.5 2.5 0 0 1 7.5 3H19v14H7.5A2.5 2.5 0 0 0 5 19.5z M5 19.5A2.5 2.5 0 0 0 7.5 22H19v-5 M9 7.5h6 M9 11h4",
};

// icon returns an inline SVG; label makes it readable by screen readers,
// otherwise it is decorative (the button around it has the label).
export function icon(name, label = "") {
    const d = PATHS[name];
    if (!d) return "";
    const a11y = label ? `role="img" aria-label="${label}"` : `aria-hidden="true"`;
    return `<svg class="icon icon-${name}" viewBox="0 0 24 24" ${a11y} fill="none" stroke="currentColor"
        stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="${d}"/></svg>`;
}

// fillIcons puts icons into elements written as <x data-icon="name">.
export function fillIcons(root = document) {
    for (const el of root.querySelectorAll("[data-icon]")) {
        if (!el.querySelector("svg")) el.insertAdjacentHTML("afterbegin", icon(el.dataset.icon));
        if (!el.getAttribute("aria-label") && el.title) el.setAttribute("aria-label", el.title);
    }
}

// ---- tool names ----
// Tools are named "<source>__<tool>" for the model (e.g. "builtin__current_time",
// "proton__send_email"). People see "Current time" from "Built-in".

const words = (s) => s.replace(/[_-]+/g, " ").replace(/([a-z])([A-Z])/g, "$1 $2").trim();
const sentence = (s) => { const w = words(s).toLowerCase(); return w.charAt(0).toUpperCase() + w.slice(1); };

export function toolName(id) {
    const i = String(id).indexOf("__");
    const raw = i >= 0 ? id.slice(i + 2) : id;
    return sentence(raw) || id;
}

export function toolSource(id) {
    const i = String(id).indexOf("__");
    if (i < 0) return "";
    const src = id.slice(0, i);
    if (src === "builtin") return "Built-in";
    return words(src).split(" ").map((w) => (/^(mcp|api|ai|ui|id)$/i.test(w) ? w.toUpperCase() : w.charAt(0).toUpperCase() + w.slice(1))).join(" ");
}

// groupTools sorts tool IDs by source (Built-in first), keeping their order.
export function groupTools(ids) {
    const groups = new Map();
    for (const id of ids) {
        const src = toolSource(id) || "Other";
        if (!groups.has(src)) groups.set(src, []);
        groups.get(src).push(id);
    }
    return [...groups.entries()].sort(([a], [b]) => (a === "Built-in" ? -1 : b === "Built-in" ? 1 : a.localeCompare(b)));
}
