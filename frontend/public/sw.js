// Gotong web app service worker: lets the app open from the home screen and
// shows the last loaded UI when the server can't be reached. API calls
// (/v1/...) are never cached.
const CACHE = "gotong-ui-v2";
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

// Push notifications (see core/app/push.go): {title, body, tag, url}.
self.addEventListener("push", (e) => {
    let n = {title: "Gotong", body: ""};
    try {
        n = {...n, ...e.data.json()};
    } catch {
        n.body = e.data ? e.data.text() : "";
    }
    e.waitUntil(self.registration.showNotification(n.title, {
        body: n.body, tag: n.tag || undefined, icon: "/icon-192.png", badge: "/icon-192.png",
        data: {url: n.url || "/"},
    }));
});

// Tapping a notification opens Gotong (or brings an open window forward).
self.addEventListener("notificationclick", (e) => {
    e.notification.close();
    const url = new URL(e.notification.data?.url || "/", self.location.origin).href;
    e.waitUntil((async () => {
        for (const c of await self.clients.matchAll({type: "window", includeUncontrolled: true})) {
            if (new URL(c.url).origin === self.location.origin && "focus" in c) return c.focus();
        }
        return self.clients.openWindow(url);
    })());
});
