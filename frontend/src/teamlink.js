// Team links: the team file packed into a link (#team=…). The team is in
// the part after #, which browsers never send to a server, so the link can
// be opened on any Gotong: the app shows the team, and nothing is imported
// until you press Import. Pasting the link into Import team works too.
//
// Format: #team=1.<base64url of the file, deflate-raw> ("0." = not packed,
// for a browser without CompressionStream).

// MaxLinkLength: longer links break in chat apps; send the file instead.
export const MaxLinkLength = 60000;

const LINK_RE = /[#&]team=([01])\.([A-Za-z0-9_-]+)/;

function toB64url(bytes) {
    let s = "";
    for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function fromB64url(s) {
    const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
}

async function through(bytes, stream) {
    return new Uint8Array(await new Response(new Blob([bytes]).stream().pipeThrough(stream)).arrayBuffer());
}

// teamLink packs a team file into a link on this app's address.
export async function teamLink(text) {
    const raw = new TextEncoder().encode(text);
    let code;
    if (typeof CompressionStream === "function") {
        code = "1." + toB64url(await through(raw, new CompressionStream("deflate-raw")));
    } else {
        code = "0." + toB64url(raw);
    }
    return `${location.origin}${location.pathname}#team=${code}`;
}

// isTeamLink: the text is (or holds) a team link.
export function isTeamLink(text) {
    return LINK_RE.test(String(text || "").trim());
}

// readTeamLink unpacks the team file from a link (throws on a bad link).
export async function readTeamLink(text) {
    const m = LINK_RE.exec(String(text || "").trim());
    if (!m) throw new Error("This is not a team link.");
    let bytes;
    try {
        bytes = fromB64url(m[2]);
        if (m[1] === "1") {
            if (typeof DecompressionStream !== "function") throw new Error("This browser can't open packed team links; ask for the team file.");
            bytes = await through(bytes, new DecompressionStream("deflate-raw"));
        }
    } catch (err) {
        if (/browser can't/.test(err.message)) throw err;
        throw new Error("The team link is broken or cut off. Ask for the link again, or for the team file.");
    }
    return new TextDecoder().decode(bytes);
}

// takeTeamLink reads a team link from this page's address and removes it
// from the address bar, so a reload doesn't open it again. "" = none.
export function takeTeamLink() {
    const h = location.hash || "";
    if (!/^#team=/.test(h)) return "";
    try {
        history.replaceState(null, "", location.pathname + location.search);
    } catch {
        location.hash = "";
    }
    return h;
}
