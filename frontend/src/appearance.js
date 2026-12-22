// Light, dark or system theme, and what the Enter key does.

import {enterChoice, setEnterChoice} from "./keys.js";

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
    // The phone's status bar and the browser's bar follow the page.
    const bg = getComputedStyle(document.documentElement).getPropertyValue("--bg").trim();
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", bg || "#18181b");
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
for (const r of document.querySelectorAll('input[name="theme"]')) {
    r.onchange = () => r.checked && setTheme(r.value);
}
export function showThemeChoice() {
    const c = themeChoice();
    for (const r of document.querySelectorAll('input[name="theme"]')) r.checked = r.value === c;
    const k = enterChoice();
    for (const r of document.querySelectorAll('input[name="enter-key"]')) r.checked = r.value === k;
}
for (const r of document.querySelectorAll('input[name="enter-key"]')) {
    r.onchange = () => r.checked && setEnterChoice(r.value);
}
