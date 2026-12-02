// Gotong web app service worker: lets the app open from the home screen and
// shows the last loaded UI when the server can't be reached. API calls
// (/v1/...) are never cached.
const CACHE = "gotong-ui-v1";

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("fetch", (e) => {
    const url = new URL(e.request.url);
    if (e.request.method !== "GET" || url.origin !== location.origin
        || url.pathname.startsWith("/v1/") || url.pathname === "/healthz") return;
    // Network first, so updates show at once; the cache is only a fallback.
    e.respondWith(
        fetch(e.request).then((res) => {
            if (res.ok) {
                const copy = res.clone();
                caches.open(CACHE).then((c) => c.put(e.request, copy));
            }
            return res;
        }).catch(() => caches.match(e.request).then((hit) => hit || caches.match("/")))
    );
});
