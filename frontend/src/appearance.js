// Light, dark or system theme, the app's language, and what the Enter key does.

import {enterChoice, setEnterChoice} from "./keys.js";
import {langChoice, setLang} from "./i18n.js";

// The theme is a choice on this device: "system" (follow the computer or
// phone), "light" or "dark". theme.js sets it before the page is drawn; this
// keeps the browser's bar colour in step and handles the Settings choice.
const lightQuery = matchMedia("(prefers-color-scheme: light)");
function themeChoice() {
    try {
        const t = localStorage.getItem("gotong.theme");
        return t === "light" || t === "dark" ? t : "system";
    } catch {
        return "system";
    }
}
function applyTheme(choice) {
    if (choice === "light" || choice === "dark") document.documentElement.dataset.theme = choice;
    else delete document.documentElement.dataset.theme;
    // The phone's status bar and the browser's bar follow the page. With
    // "system", each theme-color tag keeps its own colour and the phone picks
    // one by its theme (no script needed, so it also works while the app
    // sleeps); a chosen theme puts its colour in both.
    const bg = getComputedStyle(document.documentElement).getPropertyValue("--bg").trim();
    for (const m of document.querySelectorAll('meta[name="theme-color"]')) {
        m.setAttribute("content", choice === "system" ? m.dataset.system : bg || m.dataset.system);
    }
}
function setTheme(choice) {
    try {
        if (choice === "system") localStorage.removeItem("gotong.theme");
        else localStorage.setItem("gotong.theme", choice);
    } catch {
        // No storage: the choice lasts until the page reloads.
    }
    applyTheme(choice);
}
applyTheme(themeChoice());
lightQuery.addEventListener("change", () => applyTheme(themeChoice()));
// A Home Screen app can miss the change while it sleeps: check again when it comes back.
document.addEventListener("visibilitychange", () => document.visibilityState === "visible" && applyTheme(themeChoice()));
for (const r of document.querySelectorAll('input[name="theme"]')) {
    r.onchange = () => r.checked && setTheme(r.value);
}
export function showThemeChoice() {
    const l = langChoice();
    for (const r of document.querySelectorAll('input[name="app-lang"]')) r.checked = r.value === l;
    const c = themeChoice();
    for (const r of document.querySelectorAll('input[name="theme"]')) r.checked = r.value === c;
    const k = enterChoice();
    for (const r of document.querySelectorAll('input[name="enter-key"]')) r.checked = r.value === k;
}
for (const r of document.querySelectorAll('input[name="app-lang"]')) {
    r.onchange = () => r.checked && setLang(r.value);
}
for (const r of document.querySelectorAll('input[name="enter-key"]')) {
    r.onchange = () => r.checked && setEnterChoice(r.value);
}
