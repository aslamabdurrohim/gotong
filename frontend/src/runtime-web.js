// Web runtime (phone / browser): the same API as the Wails bridge, backed by
// gotong-server's HTTP API (POST /v1/rpc/<Method>, GET /v1/events).
import {t} from "./i18n.js";

export const platform = "web";
export const openURL = (url) => window.open(url, "_blank", "noopener");

const TOKEN_KEY = "gotong.token";
// COOKIE in place of a token: this browser signed in, and its session is an
// HttpOnly cookie the page can't read (the browser sends it by itself).
export const COOKIE = "cookie";
// authHeader is the token's header; none for the cookie.
const authHeader = (tok) => tok && tok !== COOKIE ? {"Authorization": `Bearer ${tok}`} : {};
export const token = {
    get: () => { try { return localStorage.getItem(TOKEN_KEY) || ""; } catch { return ""; } },
    set: (t) => { try { localStorage.setItem(TOKEN_KEY, t); } catch { /* private mode */ } },
    clear: () => { try { localStorage.removeItem(TOKEN_KEY); } catch { /* ignore */ } },
};

// Desktop-only methods; on the web they are answered here or refused.
const LOCAL = {
    Connection: () => ({mode: "web", url: location.origin, error: token.get() ? "" : t("conn.no_token")}),
    RemoteState: () => ({up: streamUp}),
    DefaultModel: undefined, // goes to the server
};
const NOT_HERE = new Set(["SetAPIKey", "SetTavilyKey",
    "SetConnection", "TestConnection", "RemoteCall"]);

// unreachable is the error when the server can't be reached at all. Its
// code lets callers tell it apart without reading the (translated) words.
const unreachable = () => Object.assign(new Error(t("conn.unreachable")), {code: "unreachable"});
// cutOff is the error when the server answered but the answer didn't arrive
// whole (the phone lost its signal half-way).
const cutOff = () => Object.assign(new Error(t("conn.cut_off")), {code: "cut_off"});
// serverError is a failed call: the server's own words (English) when it
// sent some, else the HTTP status.
const serverError = (body, res) => new Error(body.error || t("conn.server_status", {status: res.status}));

export async function rpc(method, args, tok = token.get()) {
    let res;
    try {
        res = await fetch(`/v1/rpc/${method}`, {
            method: "POST",
            headers: {...authHeader(tok), "Content-Type": "application/json"},
            body: JSON.stringify(args),
        });
    } catch {
        throw unreachable();
    }
    let body = null;
    try { body = await res.json(); } catch { /* not JSON, or cut off */ }
    if (res.status === 401) {
        emit("conn:state", {up: false, fatal: true, error: t("conn.token_refused_short")});
    }
    if (!res.ok) throw serverError(body || {}, res);
    if (!body) throw cutOff();
    return body.result;
}

// pair trades a one-time pairing code (from the server's setup page or
// "gotong-server pair") for this device's own token.
export async function pair(code, device) {
    let res;
    try {
        res = await fetch("/v1/pair", {
            method: "POST",
            headers: {"Content-Type": "application/json"},
            body: JSON.stringify({code, device}),
        });
    } catch {
        throw unreachable();
    }
    let body = {};
    try { body = await res.json(); } catch { /* not JSON */ }
    if (!res.ok) throw serverError(body, res);
    return body.token;
}

// signInOn asks whether this server has accounts (then the sign-in form shows).
export async function signInOn() {
    try {
        const res = await fetch("/v1/login");
        return res.ok && (await res.json()).enabled === true;
    } catch {
        return false;
    }
}

// signIn trades a username, password and (with 2FA) a code for a session
// cookie. An error with need = "code" asks for the code.
export async function signIn(username, password, code, device) {
    let res;
    try {
        res = await fetch("/v1/login", {
            method: "POST",
            headers: {"Content-Type": "application/json"},
            body: JSON.stringify({username, password, code, device, cookie: true}),
        });
    } catch {
        throw unreachable();
    }
    let body = {};
    try { body = await res.json(); } catch { /* not JSON */ }
    if (!res.ok) throw Object.assign(serverError(body, res), {need: body.need || ""});
    token.set(COOKIE);
    return body.device;
}

// signOut ends this browser's session on the server (the cookie too).
export async function signOut() {
    try {
        await fetch("/v1/logout", {method: "POST", headers: authHeader(token.get())});
    } catch { /* offline: the token is forgotten here anyway */ }
    token.clear();
}

export const Call = {
    ByName(fqn, ...args) {
        const method = fqn.split(".").pop();
        if (LOCAL[method]) return Promise.resolve(LOCAL[method]());
        if (NOT_HERE.has(method)) return Promise.reject(new Error(t("conn.not_in_web")));
        return rpc(method, args);
    },
};

// ---- events ----
const handlers = new Map();
let streamUp = false;
let streaming = false;

function emit(name, data) {
    for (const fn of handlers.get(name) || []) {
        try { fn({name, data}); } catch (err) { console.error(name, err); }
    }
}

export const Events = {
    On(name, fn) {
        if (!handlers.has(name)) handlers.set(name, []);
        handlers.get(name).push(fn);
        if (!streaming && token.get()) startStream();
        return () => handlers.set(name, handlers.get(name).filter((f) => f !== fn));
    },
};

// startStream keeps GET /v1/events open (fetch, so the token can go in a
// header), reconnecting with back-off, and reports "conn:state" like the
// desktop app's Go relay does.
let wake = null;      // ends the back-off wait early
let abort = null;     // aborts the current stream
let lastSeen = 0;     // time of the last data or ping from the server

async function startStream() {
    streaming = true;
    let wait = 1000;
    for (;;) {
        try {
            abort = new AbortController();
            const res = await fetch("/v1/events", {headers: authHeader(token.get()), signal: abort.signal});
            if (res.status === 401) {
                streamUp = false;
                emit("conn:state", {up: false, fatal: true, error: t("conn.token_refused_short")});
                streaming = false;
                return;
            }
            if (!res.ok || !res.body) throw new Error(t("conn.server_status", {status: res.status}));
            const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
            let buf = "";
            for (;;) {
                const {value, done} = await reader.read();
                if (done) break;
                lastSeen = Date.now();
                buf += value;
                let i;
                while ((i = buf.indexOf("\n\n")) >= 0) {
                    const block = buf.slice(0, i);
                    buf = buf.slice(i + 2);
                    let name = "", data = "";
                    for (const line of block.split("\n")) {
                        if (line.startsWith("event: ")) name = line.slice(7);
                        else if (line.startsWith("data: ")) data += line.slice(6);
                    }
                    if (!name) continue;
                    if (name === "server:hello") {
                        wait = 1000;
                        streamUp = true;
                        emit("conn:state", {up: true});
                        checkForUpdate();
                        continue;
                    }
                    try { emit(name, JSON.parse(data)); } catch (err) { console.error(err); }
                }
            }
            throw new Error(t("conn.lost"));
        } catch (err) {
            streamUp = false;
            emit("conn:state", {up: false, error: String(err.message || err)});
        }
        await new Promise((r) => { wake = r; setTimeout(r, wait); });
        wake = null;
        wait = Math.min(wait * 2, 15000);
    }
}

// checkForUpdate tells the page when the server has a newer web app than
// the one running (the server was updated while the page stayed open, as
// a Home Screen app does for days). Each build has its own script name.
async function checkForUpdate() {
    const mine = document.querySelector("script[type=module][src]")?.getAttribute("src");
    if (!mine) return;
    try {
        const res = await fetch("/", {cache: "no-store"});
        if (res.ok && !(await res.text()).includes(mine)) emit("app:update", {});
    } catch { /* offline: try at the next connect */ }
}

// Phones pause pages in the background, which can leave a dead stream.
// When the page is shown again or the network comes back: reconnect at once
// if the stream is down or has been silent longer than two pings.
function revive() {
    if (!streaming || document.visibilityState !== "visible") return;
    if (!streamUp && wake) return wake();
    if (streamUp && Date.now() - lastSeen > 55000 && abort) abort.abort();
}
window.addEventListener("online", revive);
document.addEventListener("visibilitychange", revive);

if ("serviceWorker" in navigator && window.isSecureContext) {
    navigator.serviceWorker.register("/sw.js").catch((err) => console.warn("service worker:", err));
}
