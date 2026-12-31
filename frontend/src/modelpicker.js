// A searchable model dropdown for a text input. It opens on focus or click.
// With more than one provider (OpenRouter Work, Anthropic, Local models …)
// you pick the provider first, then its model, so the list stays short;
// typing searches every provider. The input stays a normal text field, so
// any model ID can still be typed.
//
//   attachModelPicker(input, {load, multi, onPick, only})
// only(model) keeps a model in the list (for example: reads PDFs).
//     load():  Promise of [{id, name, contextLength, promptPerM, completionPerM, conn, connName}]
//     multi:   the input holds a comma-separated list (fallbacks); picking
//              replaces the part being typed
//     onPick:  called after a model is picked
import {t} from "./i18n.js";

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));

const isLocal = (m) => /^local(\/|@[^/]+\/)./.test(m.id);
const isFree = (m) => isLocal(m) || (m.promptPerM === 0 && m.completionPerM === 0);
const CHEAP = 1; // USD per million input tokens

const FILTERS = [
    ["all", "picker.all", () => true],
    ["free", "picker.free", isFree],
    ["cheap", "picker.cheap", (m) => isFree(m) || m.promptPerM < CHEAP],
    // Models without a known price are hidden unless this chip is on.
    ["unpriced", "picker.no_price", (m) => !!m.priceUnknown],
];
const shownByDefault = (m) => !m.priceUnknown;

function price(m) {
    if (m.priceUnknown) return t("picker.price_unknown");
    if (isLocal(m)) return t("picker.local_free");
    if (isFree(m)) return t("picker.free_lower");
    const f = (v) => (v < 0.1 ? v.toFixed(3) : v.toFixed(2)).replace(/\.?0+$/, "") || "0";
    return t("picker.price", {in: f(m.promptPerM), out: f(m.completionPerM)});
}

function context(m) {
    const n = m.contextLength || 0;
    if (!n) return "";
    return n >= 1e6 ? `${+(n / 1e6).toFixed(1)}M ctx` : `${Math.round(n / 1000)}k ctx`;
}

// ownID drops the connection part ("openrouter@work/openai/gpt-5.6" →
// "openai/gpt-5.6"), so models group by who made them.
const ownID = (m) => m.id.replace(/^[a-z]+@[^/]+\//, "");
const maker = (m) => (ownID(m).includes("/") ? ownID(m).split("/")[0] : ""); // "" = no group heading
const connOf = (m) => m.conn || "";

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
    let shown = []; // models, or providers in the first step ({conn, name, n})
    let step = ""; // "providers", a provider's conn, or "" (no providers: one list)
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

    // providers lists who serves the models, in the server's order.
    function providers() {
        const out = [];
        for (const m of models || []) {
            if (only && !only(m)) continue;
            const c = connOf(m);
            let p = out.find((x) => x.conn === c);
            if (!p) out.push(p = {conn: c, name: m.connName || c || t("picker.other"), n: 0, unpriced: 0});
            if (shownByDefault(m)) p.n++;
            else p.unpriced++;
        }
        return out;
    }

    // startStep opens the field's own provider, or the providers to pick
    // from (none to pick when there is only one).
    function startStep() {
        const ps = providers();
        const cur = (models || []).find((m) => m.id === current());
        if (ps.length < 2 || !ps.every((p) => p.conn)) step = "";
        else step = cur ? connOf(cur) : "providers";
    }

    function render() {
        const q = query();
        const words = q.split(/\s+/).filter(Boolean);
        const pass = FILTERS.find((f) => f[0] === filter)[2];
        const searching = words.length > 0;
        const ps = providers();
        const inConn = !searching && step && step !== "providers";
        // A provider whose models all lack a price (an "Other" server) shows them.
        const onlyUnpriced = inConn && !(models || []).some((m) => connOf(m) === step && shownByDefault(m));
        const priceRule = (m) => filter === "unpriced" || onlyUnpriced || shownByDefault(m);
        if (!searching && step === "providers") {
            shown = ps;
        } else {
            shown = (models || []).filter((m) => (onlyUnpriced || pass(m)) && priceRule(m) && (!only || only(m)) && (!inConn || connOf(m) === step) &&
                words.every((w) => m.id.toLowerCase().includes(w) || (m.name || "").toLowerCase().includes(w)));
        }
        if (active >= shown.length) active = Math.max(0, shown.length - 1);

        // The "no price" chip only shows where such models are.
        const hasUnpriced = !onlyUnpriced && (models || []).some((m) => m.priceUnknown && (!only || only(m)) && (!inConn || connOf(m) === step));
        const chips = FILTERS.filter(([key]) => key !== "unpriced" || hasUnpriced).map(([key, label]) =>
            `<button type="button" class="mp-chip${key === filter ? " on" : ""}" data-filter="${key}">${esc(t(label, {cheap: CHEAP}))}</button>`).join("");
        let rows = "";
        let head = "";
        if (!models) rows = `<div class="mp-note">${esc(error ? t("picker.load_failed", {error}) : t("picker.loading"))}</div>`;
        else if (!searching && step === "providers") {
            head = `<span class="mp-title">${esc(t("picker.pick_provider"))}</span>`;
            rows = ps.map((p, i) => `<div class="mp-row mp-conn${i === active ? " active" : ""}" role="option" data-i="${i}">` +
                `<span class="mp-name">${esc(p.name)}</span><span class="mp-meta">${esc(p.n ? (p.n === 1 ? t("picker.one_model") : t("picker.n_models", {n: p.n})) : t("picker.n_unpriced", {n: p.unpriced}))}</span></div>`).join("");
        } else if (!shown.length) rows = `<div class="mp-note">${esc(t("picker.no_match"))}</div>`;
        else {
            let last = "";
            const many = ps.length > 1;
            shown.forEach((m, i) => {
                // Searching all providers: say whose list each group is.
                const p = searching && many ? [m.connName || connOf(m), maker(m)].filter(Boolean).join(" · ") : maker(m);
                if (p && p !== last) {
                    rows += `<div class="mp-group">${esc(p)}</div>`;
                    last = p;
                }
                rows += `<div class="mp-row${i === active ? " active" : ""}" role="option" data-i="${i}">
                    <span class="mp-name">${esc(m.name || m.id)}</span>
                    <span class="mp-meta">${esc(price(m))}${context(m) ? ` · ${esc(context(m))}` : ""}${m.thinks ? " · thinks" : ""}${m.pdfs ? esc(t("picker.reads_pdfs")) : ""}</span>
                    <span class="mp-id">${esc(m.id)}</span></div>`;
            });
        }
        if ((models && step !== "providers") || searching) {
            const total = (models || []).filter((m) => (!only || only(m)) && (!inConn || connOf(m) === step) && priceRule(m)).length;
            const count = models ? `<span class="mp-count">${esc(t("picker.count", {n: shown.length, total}))}</span>` : "";
            const back = inConn ? `<button type="button" class="mp-back" aria-label="${esc(t("picker.all_providers"))}">‹ ${esc(t("picker.all_providers"))}</button>` +
                `<span class="mp-title">${esc(ps.find((p) => p.conn === step)?.name || "")}</span>` : "";
            head = (back ? `<div class="mp-step">${back}</div>` : "") + chips + count;
        }
        panel.innerHTML = `<div class="mp-head">${head}</div><div class="mp-list">${rows}</div>`;
        panel.querySelector(".mp-row.active")?.scrollIntoView({block: "nearest"});
    }

    // current is the model ID now in the field (the last one for a list).
    const current = () => (multi ? input.value.slice(input.value.lastIndexOf(",") + 1) : input.value).trim();

    // pointAtCurrent marks the field's model in the full list.
    function pointAtCurrent() {
        if (step === "providers") return;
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
        startStep();
        render();
        pointAtCurrent();
        if (!models) {
            load().then((ms) => {
                models = ms || [];
                error = "";
                startStep();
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

    // openConn shows one provider's models.
    function openConn(conn) {
        step = conn;
        active = 0;
        render();
        pointAtCurrent();
    }

    function pick(m) {
        if (m.n !== undefined && m.conn !== undefined && !m.id) return openConn(m.conn); // a provider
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
        // An emptied field starts again from the providers.
        const ps = providers();
        if (!query() && ps.length > 1 && ps.every((p) => p.conn)) step = "providers";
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
        } else if (e.key === "Enter" && shown[active] && (typed || active > 0 || step === "providers")) {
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
        if (e.target.closest(".mp-back")) {
            step = "providers";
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
