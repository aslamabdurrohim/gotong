// i18n: the app's text in English (as written in the code) or Bahasa
// Indonesia. The language is chosen per device (Settings → General).
//
// How it works: the English text itself is the key. In Indonesian, the page
// is translated when it loads, and a watcher translates every piece of the
// screen the app adds or changes later, so most code needs no changes:
//   - a whole element whose content is text with inline tags (<b>, <code>, <a>…)
//     is looked up as one sentence (its HTML, spaces squeezed);
//   - otherwise each text node is looked up on its own;
//   - title, placeholder and aria-label attributes too;
//   - keys with {name} parts match text with any value there ("{n} of {m}").
// Text people or agents wrote is never translated: message bodies (.body),
// code, text boxes and anything inside [data-no-i18n].
// For text that never reaches the screen as written (window titles, notices
// built from parts), call t("English {x}", {x}) directly.
// UI tests can set window.__i18nMissing (a Set) before the page loads: then
// text without a translation is collected there, also in English (where
// nothing on the page is changed).

import {ID} from "./i18n-id.js";

const KEY = "gotong.lang";
const SKIP = "[data-no-i18n], .body, code, pre, textarea, script, style, [contenteditable]";
const INLINE = new Set(["B", "STRONG", "EM", "I", "CODE", "KBD", "A", "BR", "SMALL", "MARK"]);
const ATTRS = ["title", "placeholder", "aria-label"];

// choice is what the user picked: "system", "en" or "id".
export function langChoice() {
    try {
        const v = localStorage.getItem(KEY);
        if (v === "en" || v === "id") return v;
    } catch { /* storage can be off */ }
    return "system";
}

// lang is the language in use: "en" or "id".
export function lang() {
    const c = langChoice();
    if (c !== "system") return c;
    const nav = (navigator.languages && navigator.languages[0]) || navigator.language || "en";
    return /^(id|in)\b/i.test(nav) ? "id" : "en";
}

// setLang saves the choice and reloads, so every part of the app starts in
// the new language.
export function setLang(choice) {
    try {
        if (choice === "system") localStorage.removeItem(KEY); else localStorage.setItem(KEY, choice);
    } catch { /* storage can be off */ }
    location.reload();
}

const squeeze = (s) => s.replace(/\s+/g, " ").trim();
let dry = false;      // only collect missing text, change nothing
let dict = null;      // exact keys → text
let patterns = [];    // keys with {name}: [regex, names, text]

function load() {
    if (dict) return;
    dict = new Map();
    for (const [k, v] of Object.entries(ID)) {
        const key = squeeze(k);
        if (!/\{[a-z]\w*\}/i.test(key)) {
            dict.set(key, v);
            continue;
        }
        const names = [];
        const src = key.split(/(\{[a-z]\w*\})/i).map((part) => {
            const m = part.match(/^\{([a-z]\w*)\}$/i);
            if (!m) return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
            names.push(m[1]);
            return "(.+?)";
        }).join("");
        patterns.push([new RegExp(`^${src}$`, "s"), names, v]);
    }
}

function fill(text, vars) {
    return text.replace(/\{([a-z]\w*)\}/gi, (all, n) => (vars && n in vars ? String(vars[n]) : all));
}

// lookup finds the translation of one squeezed English text, or "".
function lookup(key) {
    load();
    const hit = dict.get(key);
    if (hit !== undefined) return hit;
    for (const [re, names, text] of patterns) {
        const m = key.match(re);
        if (!m) continue;
        const vars = {};
        names.forEach((n, i) => (vars[n] = m[i + 1]));
        return fill(text, vars);
    }
    return "";
}

// t translates English text (with {name} parts filled from vars). In English
// it only fills the parts.
export function t(text, vars) {
    if (lang() !== "id") return fill(text, vars);
    load();
    const key = squeeze(text);
    const hit = dict.get(key);
    if (hit !== undefined) return fill(hit, vars);
    if (window.__i18nMissing) window.__i18nMissing.add(key);
    return fill(text, vars);
}

const hasWords = (s) => /[A-Za-z]{2}/.test(s);

function note(key) {
    if (window.__i18nMissing && hasWords(key)) window.__i18nMissing.add(key);
}

// What this file wrote last, so its own changes aren't looked up again.
const mineText = new WeakMap();
const mineHTML = new WeakMap();
const mineAttr = new WeakMap();

function translateText(node) {
    const raw = node.nodeValue;
    if (mineText.get(node) === raw) return;
    const key = squeeze(raw);
    if (!key || !hasWords(key)) return;
    const tr = lookup(key);
    if (!tr) return note(key);
    if (tr === key || dry) return;
    const lead = raw.match(/^\s*/)[0];
    const trail = raw.match(/\s*$/)[0];
    node.nodeValue = lead + tr + trail;
    mineText.set(node, node.nodeValue);
}

function translateAttrs(el) {
    let mine = mineAttr.get(el);
    for (const a of ATTRS) {
        const v = el.getAttribute(a);
        if (!v || !hasWords(v) || (mine && mine[a] === v)) continue;
        const tr = lookup(squeeze(v));
        if (tr) {
            if (tr !== v && !dry) {
                el.setAttribute(a, tr);
                if (!mine) mineAttr.set(el, (mine = {}));
                mine[a] = tr;
            }
        } else {
            note(squeeze(v));
        }
    }
}

// A sentence element: text with only inline tags (no IDs, so no code holds
// on to its parts), translated as one piece.
function isSentence(el) {
    let words = false;
    for (const c of el.childNodes) {
        if (c.nodeType === 3) {
            if (hasWords(c.nodeValue)) words = true;
        } else if (c.nodeType === 1) {
            if (!INLINE.has(c.tagName) || c.id || c.querySelector("[id]") || c.children.length) return false;
        }
    }
    return words && el.children.length > 0;
}

function skipped(el) {
    return el.closest(SKIP) !== null;
}

// translateTree translates an element and everything in it.
export function translateTree(root) {
    if ((lang() !== "id" && !dry) || !root) return;
    if (root.nodeType === 3) {
        const p = root.parentElement;
        if (p && !skipped(p) && mineHTML.get(p) !== p.innerHTML) translateText(root);
        return;
    }
    if (root.nodeType !== 1 || skipped(root)) return;
    walk(root);
}

function walk(el) {
    if (el.matches(SKIP)) return;
    translateAttrs(el);
    if (mineHTML.get(el) === el.innerHTML) return;
    if (isSentence(el)) {
        const key = squeeze(el.innerHTML);
        const tr = lookup(key);
        if (tr) {
            if (tr !== key && !dry) el.innerHTML = tr;
            mineHTML.set(el, el.innerHTML);
            return;
        }
        note(key);
    }
    for (const c of [...el.childNodes]) {
        if (c.nodeType === 3) translateText(c);
        else if (c.nodeType === 1) walk(c);
    }
}

// startI18n translates the page and keeps translating what changes.
export function startI18n() {
    document.documentElement.lang = lang();
    if (lang() !== "id") {
        if (!window.__i18nMissing) return;
        dry = true;
    }
    translateTree(document.body);
    if (!dry) document.title = t(document.title);
    new MutationObserver((records) => {
        for (const r of records) {
            if (r.type === "childList") {
                for (const n of r.addedNodes) translateTree(n);
                // A sentence element whose words changed: look at it whole.
                const p = r.target.nodeType === 1 ? r.target : null;
                if (p && !skipped(p) && isSentence(p)) translateTree(p);
            } else if (r.type === "characterData") {
                translateTree(r.target);
            } else if (r.type === "attributes" && r.target.nodeType === 1 && !skipped(r.target)) {
                translateAttrs(r.target);
            }
        }
    }).observe(document.body, {
        childList: true, subtree: true, characterData: true,
        attributes: true, attributeFilter: ATTRS,
    });
}
