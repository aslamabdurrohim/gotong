// Gotong web app service worker: lets the app open from the home screen and
// shows the last loaded UI when the server can't be reached. API calls
// (/v1/...) are never cached.
const CACHE = "gotong-ui-v1";
const MAX_ENTRIES = 30; // old builds' files are dropped, oldest first

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil((async () => {
    for (const name of await caches.keys()) {
        if (name !== CACHE) await caches.delete(name);
    }
    await self.clients.claim();
})()));

async function remember(req, res) {
    const c = await caches.open(CACHE);
    await c.put(req, res);
    const keys = await c.keys(); // oldest first
    for (const old of keys.slice(0, Math.max(0, keys.length - MAX_ENTRIES))) await c.delete(old);
}

self.addEventListener("fetch", (e) => {
    const url = new URL(e.request.url);
    if (e.request.method !== "GET" || url.origin !== location.origin
        || url.pathname.startsWith("/v1/") || url.pathname === "/healthz") return;
    // Network first, so updates show at once; the cache is only a fallback.
    e.respondWith(
        fetch(e.request).then((res) => {
            if (res.ok) remember(e.request, res.clone());
            return res;
        }).catch(() => caches.match(e.request).then((hit) => hit || caches.match("/")))
    );
});
