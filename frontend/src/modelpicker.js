// A searchable model dropdown for a text input. It opens on focus or click,
// filters by what you type, groups models by provider and shows prices.
// The input stays a normal text field, so any model ID can still be typed.
//
//   attachModelPicker(input, {load, multi, onPick, only})
// only(model) keeps a model in the list (for example: reads PDFs).
//     load():  Promise of [{id, name, contextLength, promptPerM, completionPerM}]
//     multi:   the input holds a comma-separated list (fallbacks); picking
//              replaces the part being typed
//     onPick:  called after a model is picked
import {t} from "./i18n.js";

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));

const isLocal = (m) => /^local(\/|@[^/]+\/)./.test(m.id);
const isClaude = (m) => /^claude\/./.test(m.id); // the user's own Anthropic key
const isFree = (m) => isLocal(m) || (m.promptPerM === 0 && m.completionPerM === 0);
const CHEAP = 1; // USD per million input tokens

const FILTERS = [
    ["all", "picker.all", () => true],
    ["free", "picker.free", isFree],
    ["cheap", "picker.cheap", (m) => isFree(m) || m.promptPerM < CHEAP],
    ["claude", "picker.claude", isClaude],
    ["local", "picker.local", isLocal],
];

function price(m) {
    if (isLocal(m)) return t("picker.local_free");
    if (isFree(m)) return t("picker.free_lower");
    const f = (v) => (v < 0.1 ? v.toFixed(3) : v.toFixed(2)).replace(/\.?0+$/, "") || "0";
    const p = t("picker.price", {in: f(m.promptPerM), out: f(m.completionPerM)});
    return isClaude(m) ? `${t("claude.picker_note")} · ${p}` : p;
}

function context(m) {
    const n = m.contextLength || 0;
    if (!n) return "";
    return n >= 1e6 ? `${+(n / 1e6).toFixed(1)}M ctx` : `${Math.round(n / 1000)}k ctx`;
}

const provider = (m) => (m.id.includes("/") ? m.id.split("/")[0] : t("picker.other"));

let open = null; // the picker that is showing

export function attachModelPicker(input, {load, multi = false, onPick, only} = {}) {
    input.removeAttribute("list");
    input.setAttribute("autocomplete", "off");
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-expanded", "false");

    const panel = document.createElement("div");
    panel.className = "mp-panel hidden";
    panel.setAttribute("role", "listbox");
    document.body.appendChild(panel);

    let models = null; // loaded list
    let error = "";
    let filter = "all";
    let active = 0; // index in shown
    let shown = [];
    let typed = false; // the list filters only after you type
    let picking = false; // pick() is announcing the new value
    let keepSelection = false; // the click that opened the picker must not undo select()

    const query = () => {
        if (!typed) return "";
        const v = input.value;
        return (multi ? v.slice(v.lastIndexOf(",") + 1) : v).trim().toLowerCase();
    };

    // place puts the panel under the input, or above it when there is more
    // room there. On phones the visible area (visualViewport) is smaller
    // than the window while the keyboard is up.
    function place() {
        const r = input.getBoundingClientRect();
        const vv = window.visualViewport;
        const top0 = vv ? vv.offsetTop : 0;
        const bottom0 = top0 + (vv ? vv.height : window.innerHeight);
        const below = bottom0 - r.bottom - 8;
        const above = r.top - top0 - 8;
        const width = Math.min(Math.max(r.width, 320), window.innerWidth - 16);
        panel.style.left = `${Math.max(8, Math.min(r.left, window.innerWidth - width - 8))}px`;
        panel.style.width = `${width}px`;
        panel.style.bottom = "";
        if (below >= 220 || below >= above) {
            panel.style.top = `${r.bottom + 4}px`;
            panel.style.maxHeight = `${Math.max(120, Math.min(360, below))}px`;
        } else {
            const h = Math.max(120, Math.min(360, above));
            panel.style.top = `${r.top - 4 - h}px`;
            panel.style.maxHeight = `${h}px`;
            panel.style.height = `${h}px`;
            return;
        }
        panel.style.height = "";
    }

    function render() {
        const q = query();
        const words = q.split(/\s+/).filter(Boolean);
        const pass = FILTERS.find((f) => f[0] === filter)[2];
        shown = (models || []).filter((m) => pass(m) && (!only || only(m)) &&
            words.every((w) => m.id.toLowerCase().includes(w) || (m.name || "").toLowerCase().includes(w)));
        if (active >= shown.length) active = Math.max(0, shown.length - 1);

        // The Claude chip only shows when the server has an Anthropic key.
        const hasClaude = (models || []).some(isClaude);
        const chips = FILTERS.filter(([key]) => key !== "claude" || hasClaude).map(([key, label]) =>
            `<button type="button" class="mp-chip${key === filter ? " on" : ""}" data-filter="${key}">${esc(t(label, {cheap: CHEAP}))}</button>`).join("");
        let rows = "";
        if (!models) rows = `<div class="mp-note">${esc(error ? t("picker.load_failed", {error}) : t("picker.loading"))}</div>`;
        else if (!shown.length) rows = `<div class="mp-note">${esc(t("picker.no_match"))}</div>`;
        else {
            let last = "";
            shown.forEach((m, i) => {
                const p = provider(m);
                if (p !== last) {
                    rows += `<div class="mp-group">${esc(p)}</div>`;
                    last = p;
                }
                rows += `<div class="mp-row${i === active ? " active" : ""}" role="option" data-i="${i}">
                    <span class="mp-name">${esc(m.name || m.id)}</span>
                    <span class="mp-meta">${esc(price(m))}${context(m) ? ` · ${esc(context(m))}` : ""}${m.thinks ? " · thinks" : ""}${m.pdfs ? esc(t("picker.reads_pdfs")) : ""}</span>
                    <span class="mp-id">${esc(m.id)}</span></div>`;
            });
        }
        const total = (models || []).filter((m) => !only || only(m)).length;
        const count = models ? `<span class="mp-count">${esc(t("picker.count", {n: shown.length, total}))}</span>` : "";
        panel.innerHTML = `<div class="mp-head">${chips}${count}</div><div class="mp-list">${rows}</div>`;
        panel.querySelector(".mp-row.active")?.scrollIntoView({block: "nearest"});
    }

    // current is the model ID now in the field (the last one for a list).
    const current = () => (multi ? input.value.slice(input.value.lastIndexOf(",") + 1) : input.value).trim();

    // pointAtCurrent marks the field's model in the full list.
    function pointAtCurrent() {
        const i = shown.findIndex((m) => m.id === current());
        if (i >= 0) {
            active = i;
            render();
        }
    }

    function show() {
        if (open === api) return;
        if (open) open.hide();
        open = api;
        typed = false;
        active = 0;
        if (!multi) {
            input.select(); // typing replaces the model with a search
            keepSelection = true;
        }
        panel.classList.remove("hidden");
        input.setAttribute("aria-expanded", "true");
        place();
        render();
        pointAtCurrent();
        if (!models) {
            load().then((ms) => {
                models = ms || [];
                error = "";
            }).catch((err) => {
                error = err?.message || String(err);
            }).finally(() => {
                if (open === api) {
                    render();
                    pointAtCurrent();
                }
            });
        }
    }

    function hide() {
        panel.classList.add("hidden");
        input.setAttribute("aria-expanded", "false");
        if (open === api) open = null;
    }

    function pick(m) {
        if (multi) {
            const parts = input.value.split(",").map((s) => s.trim());
            parts[parts.length - 1] = m.id;
            input.value = parts.filter(Boolean).join(", ");
        } else {
            input.value = m.id;
        }
        hide();
        picking = true; // other listeners see the change; ours must not reopen
        input.dispatchEvent(new Event("input", {bubbles: true}));
        picking = false;
        onPick?.(m);
    }

    input.addEventListener("focus", show);
    input.addEventListener("click", show);
    input.addEventListener("mouseup", (e) => {
        if (keepSelection) e.preventDefault();
        keepSelection = false;
    });
    input.addEventListener("input", () => {
        if (picking) return;
        if (open !== api) show(); // (resets the state below)
        typed = true;
        active = 0;
        render();
    });
    input.addEventListener("keydown", (e) => {
        if (open !== api) {
            if (e.key === "ArrowDown") show();
            return;
        }
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            active = Math.max(0, Math.min(shown.length - 1, active + (e.key === "ArrowDown" ? 1 : -1)));
            render();
        } else if (e.key === "Enter" && shown[active] && (typed || active > 0)) {
            e.preventDefault(); // pick instead of submitting the form
            pick(shown[active]);
        } else if (e.key === "Escape") {
            e.stopPropagation();
            hide();
        } else if (e.key === "Tab") {
            hide();
        }
    });

    // mousedown, so the input does not lose focus before the click lands.
    panel.addEventListener("mousedown", (e) => {
        e.preventDefault();
        const chip = e.target.closest("[data-filter]");
        if (chip) {
            filter = chip.dataset.filter;
            active = 0;
            render();
            return;
        }
        const row = e.target.closest(".mp-row");
        if (row) pick(shown[Number(row.dataset.i)]);
    });

    // A press outside closes the list. Use the event's path, not
    // panel.contains(target): tapping a filter redraws the panel, so by now
    // the tapped button may be gone from the page.
    document.addEventListener("mousedown", (e) => {
        if (open === api && e.target !== input && !e.composedPath().includes(panel)) hide();
    });
    window.addEventListener("resize", () => open === api && place());
    window.visualViewport?.addEventListener("resize", () => open === api && place());
    document.addEventListener("scroll", (e) => {
        if (open === api && !panel.contains(e.target)) place();
    }, true);

    const api = {
        hide,
        // reload makes the next opening fetch the list again (e.g. after the
        // local models address changed).
        reload() {
            models = null;
            error = "";
        },
        find: (id) => (models || []).find((m) => m.id === id),
    };
    return api;
}
