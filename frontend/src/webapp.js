// The web app: push notifications, log out, phone menu.

import {t} from "./i18n.js";
import {signOut, token as webToken} from "gotong-runtime";
import {$, call} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";

// ---------- web app: push notifications ----------

const pushAPI = {
    status: (endpoint) => call("PushStatus", endpoint),
    subscribe: (sub, name, asks, replies) => call("PushSubscribe", sub, name, asks, replies),
    unsubscribe: (endpoint) => call("PushUnsubscribe", endpoint),
    test: (endpoint) => call("PushTest", endpoint),
};

function pushSupported() {
    return window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
}

// swReady is the service worker's registration, or an error after a few
// seconds (it never starts in some in-app browsers or without HTTPS).
function swReady() {
    return Promise.race([
        navigator.serviceWorker.ready,
        new Promise((_, reject) => setTimeout(() => reject(new Error(
            t("notifications.no_worker"))), 4000)),
    ]);
}

async function currentPushSub() {
    const reg = await swReady();
    return reg.pushManager.getSubscription();
}

function npMessage(text, ok = false) {
    $("np-msg").textContent = text;
    $("np-msg").classList.toggle("ok", ok);
}

export async function loadPush() {
    npMessage("");
    const on = $("np-on"), off = $("np-off"), test = $("np-test");
    if (!pushSupported()) {
        $("np-status").innerHTML = `<span class="hint">${esc(t(window.isSecureContext ? "notifications.unsupported" : "notifications.unsupported_https"))}</span>`;
        for (const b of [on, off, test]) b.classList.add("hidden");
        return;
    }
    try {
        const sub = await currentPushSub();
        const st = await pushAPI.status(sub?.endpoint || "");
        const active = !!sub && st.subscribed;
        if (active) {
            $("np-asks").checked = st.asks;
            $("np-replies").checked = st.replies;
        }
        $("np-status").innerHTML = active
            ? `<span><span class="dot on"></span>${esc(t("notifications.on_here", {n: st.devices}))}</span>`
            : Notification.permission === "denied"
                ? `<span class="key-error">${esc(t("notifications.blocked"))}</span>`
                : `<span><span class="dot off"></span>${esc(t("notifications.off_here"))}</span>`;
        on.textContent = t(active ? "common.save" : "notifications.turn_on");
        on.classList.remove("hidden");
        off.classList.toggle("hidden", !active);
        test.classList.toggle("hidden", !active);
    } catch (err) {
        $("np-status").innerHTML = `<span class="hint">${esc(t("notifications.cant_set_up", {error: errText(err)}))}</span>`;
        for (const b of [on, off, test]) b.classList.add("hidden");
    }
}

export function b64ToBytes(b64) {
    const s = atob(b64.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((b64.length + 3) % 4));
    return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

function pushDeviceName() {
    const ua = navigator.userAgent;
    return /iPhone/.test(ua) ? "iPhone" : /iPad/.test(ua) ? "iPad" : /Android/.test(ua) ? "Android phone"
        : /Mac/.test(ua) ? "Mac browser" : /Windows/.test(ua) ? "Windows browser" : "Browser";
}

$("np-on").onclick = async () => {
    npMessage(t("notifications.turning_on"));
    try {
        // Must come straight from the tap (iOS asks only then).
        const perm = await Notification.requestPermission();
        if (perm !== "granted") {
            npMessage(t("notifications.not_allowed"));
            return;
        }
        let sub = await currentPushSub();
        const st = await pushAPI.status(sub?.endpoint || "");
        if (!sub) {
            const reg = await swReady();
            sub = await reg.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: b64ToBytes(st.publicKey)});
        }
        await pushAPI.subscribe(sub.toJSON(), pushDeviceName(), $("np-asks").checked, $("np-replies").checked);
        await loadPush();
        npMessage(t("notifications.now_on"), true);
    } catch (err) {
        npMessage(errText(err));
    }
};

$("np-off").onclick = async () => {
    try {
        const sub = await currentPushSub();
        if (sub) {
            await pushAPI.unsubscribe(sub.endpoint);
            await sub.unsubscribe();
        }
        await loadPush();
        npMessage(t("notifications.now_off"), true);
    } catch (err) {
        npMessage(errText(err));
    }
};

$("np-test").onclick = async () => {
    try {
        const sub = await currentPushSub();
        await pushAPI.test(sub?.endpoint || "");
        npMessage(t("notifications.test_sent"), true);
    } catch (err) {
        npMessage(errText(err));
    }
};

// ---------- web app: log out, phone menu ----------

// Settings → Devices → this device → Log out. A signed-in browser's
// session also ends on the server (its cookie can't be read from here).
export async function logOut() {
    if (signOut) await signOut();
    else webToken?.clear();
    location.reload();
}

// On narrow screens the sidebar is a slide-out menu.
export const closeNav = () => document.body.classList.remove("nav-open");
$("nav-btn").onclick = () => document.body.classList.toggle("nav-open");
$("nav-scrim").onclick = closeNav;
document.querySelector(".sidebar").addEventListener("click", (e) => {
    // The tool lists and the archived fold open and close in place: keep the menu open.
    if (e.target.closest("#tools, #mcp-errors, .archived-toggle")) return;
    if (e.target.closest(".fold-btn")) return;
    // Cancelling a reminder keeps the menu open (you may cancel a few).
    if (e.target.closest(".timer-cancel")) return;
    if (e.target.closest("li, .nav a, .brand button, h2 button")) closeNav();
});
