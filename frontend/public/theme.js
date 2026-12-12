// Runs before the page is drawn, so it never flashes the wrong colours.
// "light" or "dark" is a choice saved on this device (Settings →
// Appearance); without one the page follows the system (style.css).
try {
    const t = localStorage.getItem("gotong.theme");
    if (t === "light" || t === "dark") document.documentElement.dataset.theme = t;
} catch {
    // No storage (private mode): follow the system.
}
