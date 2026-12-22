// What the Enter key does when you write a message: a choice on this device
// (Settings → Appearance). "send" (the default): Enter sends, Shift+Enter
// is a new line. "newline": Enter is a new line, Ctrl+Enter or ⌘+Enter sends.

const KEY = "gotong.enter";

export function enterChoice() {
    try {
        return localStorage.getItem(KEY) === "newline" ? "newline" : "send";
    } catch {
        return "send";
    }
}

export function setEnterChoice(choice) {
    try {
        if (choice === "newline") localStorage.setItem(KEY, "newline");
        else localStorage.removeItem(KEY);
    } catch {
        // No storage: the default stays.
    }
}

// isSendKey reports whether a keydown in a message box should send it.
// Never while an input method (Chinese, Japanese …) is still composing.
export function isSendKey(e) {
    if (e.key !== "Enter" || e.isComposing || e.keyCode === 229) return false;
    if (e.metaKey || e.ctrlKey) return true;
    return enterChoice() === "send" && !e.shiftKey && !e.altKey;
}
