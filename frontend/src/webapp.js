// The web app: push notifications, log out, phone menu.

import {token as webToken} from "gotong-runtime";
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
            "the app's service worker is not running in this browser; open Gotong from the Home Screen app or in Safari/Chrome over HTTPS")), 4000)),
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
        $("np-status").innerHTML = `<span class="hint">This browser can't get notifications here${window.isSecureContext ? "" : " (it needs HTTPS)"}.` +
            ` On iPhone, add Gotong to the Home Screen and open it from there.</span>`;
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
            ? `<span><span class="dot on"></span>On for this device · ${st.devices} device(s) get notifications</span>`
            : Notification.permission === "denied"
                ? `<span class="key-error">Notifications are blocked for Gotong in this browser's settings.</span>`
                : `<span><span class="dot off"></span>Off for this device</span>`;
        on.textContent = active ? "Save" : "Turn on";
        on.classList.remove("hidden");
        off.classList.toggle("hidden", !active);
        test.classList.toggle("hidden", !active);
    } catch (err) {
        $("np-status").innerHTML = `<span class="hint">Notifications can't be set up here: ${esc(errText(err))}.</span>`;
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
    npMessage("Turning on…");
    try {
        // Must come straight from the tap (iOS asks only then).
        const perm = await Notification.requestPermission();
        if (perm !== "granted") {
            npMessage("Notifications were not allowed. Allow them for Gotong in this browser's settings.");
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
        npMessage("Notifications are on. Try Send a test.", true);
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
        npMessage("Notifications are off for this device.", true);
    } catch (err) {
        npMessage(errText(err));
    }
};

$("np-test").onclick = async () => {
    try {
        const sub = await currentPushSub();
        await pushAPI.test(sub?.endpoint || "");
        npMessage("Sent. It should appear in a few seconds.", true);
    } catch (err) {
        npMessage(errText(err));
    }
};

// ---------- web app: log out, phone menu ----------

// Settings → Devices → this device → Log out.
export function logOut() {
    webToken?.clear();
    location.reload();
}

// On narrow screens the sidebar is a slide-out menu.
export const closeNav = () => document.body.classList.remove("nav-open");
$("nav-btn").onclick = () => document.body.classList.toggle("nav-open");
$("nav-scrim").onclick = closeNav;
document.querySelector(".sidebar").addEventListener("click", (e) => {
    // The tool lists and the archived fold open and close in place: keep the menu open.
    if (e.target.closest("#tools, #mcp-errors, .archived-toggle")) return;
    // Cancelling a reminder keeps the menu open (you may cancel a few).
    if (e.target.closest(".timer-cancel")) return;
    if (e.target.closest("li, .nav a, .brand button, h2 button")) closeNav();
});
