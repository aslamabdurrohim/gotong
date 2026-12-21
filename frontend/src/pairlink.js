// Pairing links: <server address>/#pair=ABCD-EFGH opens the web app with
// the pairing code filled in.
//
// The code goes after "#" on purpose: browsers never send that part to the
// server, to proxies or in the Referer header, so it stays on the device that
// opens the link. The app takes it out of the address bar at once, keeps it
// only in memory, and never pairs by itself: the person still taps Connect
// and sees which server they are connecting to.
//
// Like a one-time door code written on a note: the note only opens the door
// once, for ten minutes, and you still turn the handle yourself.

// The server's code alphabet (no 0/O, 1/I), shown as XXXX-XXXX.
const CODE = "[A-HJ-NP-Z2-9]{4}-?[A-HJ-NP-Z2-9]{4}";
const CODE_RE = new RegExp(`^${CODE}$`);
const LINK_RE = new RegExp(`^(https?://[^\\s/#?]+)/?#pair=(${CODE})$`, "i");

// formatCode shows a code as XXXX-XXXX.
function formatCode(code) {
    const c = code.toUpperCase().replace("-", "");
    return c.slice(0, 4) + "-" + c.slice(4);
}

// pairLink makes the link for a code on the server at base.
export function pairLink(base, code) {
    return base.replace(/\/+$/, "") + "/#pair=" + formatCode(code);
}

// takePairLink reads a pairing code from this page's address and removes it
// from the address bar (and the history entry). Anything that is not exactly
// one well-formed code is dropped and ignored.
export function takePairLink() {
    const m = /^#pair=(.*)$/.exec(location.hash || "");
    if (!m) return "";
    try {
        history.replaceState(null, "", location.pathname + location.search);
    } catch {
        location.hash = ""; // older browsers: at least clear the code
    }
    const code = decodeURIComponent(m[1]).trim().toUpperCase();
    return CODE_RE.test(code) ? formatCode(code) : "";
}

// parsePairLink splits a pasted link into the server address and the code
// ("" when the text is not a pairing link). The desktop app uses it, since it
// has a separate address field.
export function parsePairLink(text) {
    const m = LINK_RE.exec(String(text || "").trim());
    return m ? {url: m[1], code: formatCode(m[2])} : null;
}

// onlyHere tells if an address works only on the computer itself.
export function onlyHere(base) {
    try {
        const h = new URL(base).hostname;
        return h === "localhost" || h === "::1" || h === "[::1]" || /^127\./.test(h);
    } catch {
        return false;
    }
}
