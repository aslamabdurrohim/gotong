// Starting the app: pairing, connecting to the server, first load.

import {platform, pair as webPair, rpc as webRpc, token as webToken} from "gotong-runtime";
import {$, conn, go, local, on, setConn, state} from "./core.js";
import {errText, hideBanner, noteHealth, noteUpdate, showBanner} from "./notices.js";
import {noteSetup, setupCheckedHere} from "./setupcheck.js";
import {noteSpeech} from "./speech.js";
import {loadAsks, loadReadOnly, renderAgentSelect, renderSidebar, renderTools} from "./sidebar.js";
import {loadUnread, openChannel, openThread, reportViewing} from "./channels.js";
import {loadRoutineCount} from "./routines.js";
import {openSettings} from "./settings.js";
import {parsePairLink, takePairLink} from "./pairlink.js";
import {loadSkills} from "./skills.js";
import {openToolsAt} from "./mcp.js";
import {loadSaved} from "./saved.js";
import {loadTimers} from "./timers.js";
import {loadQuickPrompts} from "./prompts.js";
import {repaintMentions} from "./mentionfield.js";
import {openTeamLinkFromAddress} from "./team.js";

// A pairing link's code (<address>/#pair=…), taken out of the address bar
// before anything else runs. Kept only here, in memory.
let linkCode = "";

export async function init() {
    linkCode = takePairLink();
    setConn(await go.connection());
    document.body.classList.toggle("web", platform === "web");
    if (conn.mode === "setup" || (conn.mode === "web" && !webToken.get())) return showLogin();
    return initRemote();
}

// initRemote loads everything from the server. "conn:state" events tell
// when the event stream drops and comes back; after a drop the UI reloads,
// since events may have been missed.
async function initRemote() {
    let wasDown = false;
    on("conn:state", async (ev) => {
        const st = ev.data || {};
        $("conn-state").classList.toggle("down", !st.up);
        if (st.fatal && conn.mode === "web") {
            webToken.clear();
            return showLogin(`The server refused this device's token. Enter a new one.`);
        }
        if (st.fatal) return showLogin(`Server: ${st.error}. Enter a new pairing code from the server's setup page.`);
        if (!st.up) {
            wasDown = true;
            return showBanner(`Reconnecting to the server at ${conn.url}… (${st.error || "lost"})`);
        }
        hideBanner();
        reportViewing(true); // a restarted server has forgotten what's on screen
        if (wasDown && state.channels.length) {
            wasDown = false;
            try { refreshAfterReconnect(await go.status()); } catch (err) { showBanner(errText(err)); }
        }
    });
    if (conn.error && conn.mode === "remote") return showLogin(`Server: ${conn.error}. Enter a new pairing code.`);
    try {
        const st = await go.status();
        if (!st.ready) return st.needsKey
            ? showNeedsKey()
            : showConnError(`The server's core is not ready: ${st.error || "check the server"}`);
        showReady(st);
        // An already connected device never swaps its token for a link's.
        if (linkCode) showBanner("This device is already connected, so the pairing link was not used.", {info: true});
        linkCode = "";
        openTeamLinkFromAddress(); // opened with a team link (#team=…)
        // Back from an MCP sign-in (/#tools=<server>): open Tools on it.
        const back = /^#tools=([a-z0-9_-]{1,32})$/.exec(location.hash);
        if (back) {
            history.replaceState(null, "", location.pathname + location.search);
            openToolsAt(back[1]);
        }
        const rs = await local("RemoteState");
        $("conn-state").classList.toggle("down", !rs.up);
    } catch (err) {
        if (conn.mode === "web" && !webToken.get()) return showLogin();
        // The server answered but refused this device's token (removed on
        // the setup page, or from an older server): pair again.
        if (/wrong device token|refused this device|token/i.test(errText(err)) && !/cannot reach/i.test(errText(err))) {
            if (conn.mode === "web") webToken.clear();
            return showLogin("The server did not accept this device's token. Enter a new pairing code from the server's setup page.");
        }
        showConnError(`${errText(err)}. Is gotong-server running, and is Tailscale on?`);
    }
}

// showLogin asks for a pairing code (the desktop app also for the server
// address; a phone or browser is already on the server's address).
function showLogin(message = "") {
    const desktop = conn.mode !== "web";
    $("login").classList.remove("hidden");
    document.body.classList.add("logged-out");
    $("login-error").textContent = message;
    $("login-url").classList.toggle("hidden", !desktop);
    if (desktop && !$("login-url").value) $("login-url").value = conn.url || "";
    $("login-token").placeholder = desktop ? "ABCD-EFGH, or paste a pairing link" : "ABCD-EFGH";
    showLinkNote(desktop);
    (desktop && !$("login-url").value ? $("login-url") : $("login-token")).focus();
    if (desktop) $("login-url").oninput = $("login-token").oninput = (e) => splitPastedLink(e.target);
    $("login-form").onsubmit = async (e) => {
        e.preventDefault();
        const input = $("login-token").value.trim();
        if (!input) return;
        $("login-error").textContent = "Checking…";
        if (desktop) {
            try {
                await local("Pair", $("login-url").value, input);
                location.reload();
            } catch (err) {
                $("login-error").textContent = errText(err);
            }
            return;
        }
        try {
            // A device token (gts_…) still works; normally it's a pairing code.
            const tok = input.startsWith("gts_") ? input : await webPair(input, deviceName());
            await webRpc("DefaultModel", [], tok);
            webToken.set(tok);
            location.reload();
        } catch (err) {
            $("login-error").textContent = /refused|wrong device token/.test(errText(err))
                ? "The server did not accept this token. Make a pairing code instead: on the server computer, run gotong-server setup"
                : errText(err);
        }
    };
}

// showLinkNote fills in a pairing link's code. It never connects by itself:
// the person reads which server this is and taps Connect.
function showLinkNote(desktop) {
    const note = $("login-link");
    note.classList.add("hidden");
    if (!linkCode || desktop) return;
    $("login-token").value = linkCode;
    linkCode = ""; // used once: a failed try doesn't fill it in again
    note.innerHTML = `A pairing link filled in the code. Tap <b>Connect</b> only if you trust this server: <code></code>`;
    note.querySelector("code").textContent = location.origin;
    note.classList.remove("hidden");
}

// splitPastedLink: in the desktop app, a pairing link pasted into either
// field fills both the address and the code.
function splitPastedLink(input) {
    const l = parsePairLink(input.value);
    if (!l) return;
    $("login-url").value = l.url;
    $("login-token").value = l.code;
}

// deviceName names this device on the server's device list.
function deviceName() {
    const ua = navigator.userAgent;
    const kind = /iPhone/.test(ua) ? "iphone" : /iPad/.test(ua) ? "ipad" : /Android/.test(ua) ? "android"
        : /Macintosh/.test(ua) ? "mac-browser" : /Windows/.test(ua) ? "windows-browser" : "browser";
    return kind;
}

function refreshAfterReconnect(st) {
    noteSpeech();
    state.agents = st.agents || [];
    repaintMentions();
    state.tools = st.info.tools || [];
    state.channels = st.channels || [];
    renderTools(st);
    loadReadOnly();
    renderAgentSelect();
    renderSidebar();
    loadAsks();
    loadRoutineCount();
    loadUnread();
    loadSaved();
    loadTimers();
    loadQuickPrompts();
    const thread = state.thread;
    if (state.current) return openChannel(state.current).then(() => thread && openThread(thread));
}

// The refresh button reloads the channel list, the messages and the
// agents working right now (an iPhone home-screen app has no pull to
// refresh, and events can be missed while the phone sleeps).
$("refresh-btn").onclick = async () => {
    const b = $("refresh-btn");
    if (b.disabled) return;
    b.disabled = true;
    b.classList.add("busy");
    try {
        await refreshAfterReconnect(await go.status());
    } catch (err) {
        showBanner(errText(err));
    } finally {
        b.disabled = false;
        b.classList.remove("busy");
    }
};

function showConnError(text, title = "Server not reachable") {
    $("ce-title").textContent = title;
    $("conn-error-text").textContent = text;
    $("ce-key").classList.add("hidden");
    $("conn-error").classList.remove("hidden");
}

// The server runs but its agents wait for an OpenRouter key: take it here.
function showNeedsKey() {
    showConnError("The server is waiting for its OpenRouter key. Enter it here; it is kept on the server.",
        "OpenRouter key needed");
    $("ce-key").classList.remove("hidden");
    $("ce-key-msg").textContent = "";
    $("ce-key-input").value = "";
    $("ce-local-msg").textContent = "";
}

// An older server has no Keys, SaveOpenRouterKey or SaveTavilyKey.
export const oldServer = (err) => /no method/.test(errText(err));

$("ce-key-save").onclick = async () => {
    const key = $("ce-key-input").value.trim();
    if (!key) return void ($("ce-key-msg").textContent = "Enter the key first.");
    $("ce-key-msg").textContent = "Saving…";
    try {
        const st = await go.saveOpenRouterKey(key);
        $("ce-key-input").value = "";
        if (!st.ready) return void ($("ce-key-msg").textContent = st.error || "Saved, but the agents did not start. Check the server.");
        location.reload();
    } catch (err) {
        $("ce-key-msg").textContent = oldServer(err)
            ? "This server is too old to take the key from here. On the server computer, run: gotong-server setup"
            : errText(err);
    }
};

$("ce-local-save").onclick = async () => {
    const url = $("ce-local-input").value.trim();
    if (!url) return void ($("ce-local-msg").textContent = "Enter the address first.");
    $("ce-local-msg").textContent = "Saving…";
    try {
        const st = await go.saveLocalModelsURL(url);
        if (!st.ready) return void ($("ce-local-msg").textContent = st.error || "Saved, but the agents did not start. Check the server.");
        location.reload();
    } catch (err) {
        $("ce-local-msg").textContent = oldServer(err)
            ? "This server is too old to take the address from here. On the server computer, run: gotong-server setup"
            : errText(err);
    }
};

let updateNoted = false;
function showReady(st) {
    loadSkills();
    hideBanner();
    if (!updateNoted) {
        updateNoted = true;
        setTimeout(noteUpdate, 3000);
        // A new device runs the whole setup check once (it includes what
        // the health notice would say); later, only the health notice.
        setTimeout(() => (setupCheckedHere() ? noteHealth() : noteSetup()), 2500);
    }
    state.agents = st.agents || [];
    repaintMentions();
    state.tools = st.info.tools || [];
    state.channels = st.channels || [];
    renderTools(st);
    loadReadOnly();
    renderAgentSelect();
    loadAsks();
    loadRoutineCount();
    openChannel(state.channels.find((c) => c.kind === "channel")?.id || state.channels[0]?.id);
    loadUnread();
    loadSaved();
    loadTimers();
    loadQuickPrompts();
}

$("ce-retry").onclick = () => location.reload();
$("ce-settings").onclick = () => { $("conn-error").classList.add("hidden"); openSettings(); };
