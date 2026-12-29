// i18n: the app's words in English or Bahasa Indonesia, chosen per device
// (Settings → General → Appearance).
//
// The words live in translation files, one per language:
//   frontend/src/locales/en.json   English (every key is here)
//   frontend/src/locales/id.json   Bahasa Indonesia
// A file is groups of key → text, like {"settings": {"general": "General"}};
// the key is "settings.general". A {name} in a text is filled in by the code.
// A key missing in id.json shows its English. To add a language, add a file
// here and a choice in Settings.
//
// In the page: data-i18n="key" (the element's text), data-i18n-html="key"
// (text with <b>, <code> or <a> from our own files), and
// data-i18n-title / data-i18n-placeholder / data-i18n-aria-label. They are
// filled when the app starts and whenever the app adds such an element. In
// the code: t("key", {name: value}).

import en from "./locales/en.json";
import id from "./locales/id.json";

const FILES = {en, id};
const KEY = "gotong.lang";
const ATTRS = ["title", "placeholder", "aria-label"];

// langChoice is what the user picked: "system", "en" or "id".
export function langChoice() {
    try {
        const v = localStorage.getItem(KEY);
        if (v in FILES) return v;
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

// locale is for dates and numbers: Indonesian formats in Indonesian, the
// device's own otherwise.
export function locale() {
    return lang() === "id" ? "id-ID" : undefined;
}

// flat turns {"a": {"b": "x"}} into {"a.b": "x"}.
export function flat(obj, prefix = "", out = {}) {
    for (const [k, v] of Object.entries(obj)) {
        if (v && typeof v === "object") flat(v, `${prefix}${k}.`, out);
        else out[prefix + k] = String(v);
    }
    return out;
}

const base = flat(en);
let words = null;
function current() {
    if (!words) words = lang() === "en" ? base : {...base, ...flat(FILES[lang()])};
    return words;
}

// t gives the text of a key in the current language, with {name} parts
// filled from vars. An unknown key shows as itself, so a typo is easy to see.
export function t(key, vars) {
    const text = current()[key] ?? key;
    return text.replace(/\{([a-z]\w*)\}/gi, (all, n) => (vars && n in vars ? String(vars[n]) : all));
}

const SELECTOR = ["[data-i18n]", "[data-i18n-html]", ...ATTRS.map((a) => `[data-i18n-${a}]`)].join(", ");

// applyI18n fills every data-i18n* element in root (and root itself).
export function applyI18n(root = document) {
    const els = [...root.querySelectorAll(SELECTOR)];
    if (root.nodeType === 1 && root.matches(SELECTOR)) els.unshift(root);
    for (const el of els) {
        if (el.dataset.i18n) setText(el, t(el.dataset.i18n));
        if (el.dataset.i18nHtml) el.innerHTML = t(el.dataset.i18nHtml); // our own files only
        for (const a of ATTRS) {
            const k = el.getAttribute(`data-i18n-${a}`);
            if (k) el.setAttribute(a, t(k));
        }
    }
}

// setText sets an element's own text and keeps its icon or other children.
function setText(el, text) {
    if (!el.children.length) {
        el.textContent = text;
        return;
    }
    const node = [...el.childNodes].find((n) => n.nodeType === 3 && n.nodeValue.trim());
    if (node) node.nodeValue = text;
    else el.append(text);
}

// startI18n fills the page and every data-i18n element the app adds later.
export function startI18n() {
    document.documentElement.lang = lang();
    applyI18n(document);
    new MutationObserver((records) => {
        for (const r of records) for (const n of r.addedNodes) if (n.nodeType === 1) applyI18n(n);
    }).observe(document.body, {childList: true, subtree: true});
}
