// A small markdown renderer for message text.

const MD_LIST = /^(\s*)([-*+]|\d{1,3}[.)])\s+(.*)$/;
const MD_TABLE_SEP = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

// The class that gives a mention its agent's color (sidebar.js knows the
// agents; this file only formats text).
let mentionColor = () => "";
export function setMentionColor(fn) {
    mentionColor = fn;
}

export function mdBlocks(src) {
    const lines = src.split("\n");
    const out = [];
    let para = [];
    const flush = () => {
        if (para.length) out.push(`<p>${para.map(mdInline).join("<br>")}</p>`);
        para = [];
    };
    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        let m;
        if (!line.trim()) {
            flush();
        } else if ((m = line.match(/^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/))) {
            flush();
            // A real heading for screen readers, below the page's own
            // (level 2 sidebar sections): "#" is level 3, "##" level 4, …
            out.push(`<div class="md-h md-h${Math.min(m[1].length, 4)}" role="heading" aria-level="${Math.min(m[1].length + 2, 6)}">${mdInline(m[2])}</div>`);
        } else if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) {
            flush();
            out.push("<hr>");
        } else if (line.trim().startsWith("|") && MD_TABLE_SEP.test(lines[i + 1] || "")) {
            flush();
            const rows = [line];
            i += 2;
            while (i < lines.length && lines[i].trim().startsWith("|")) rows.push(lines[i++]);
            i--;
            out.push(mdTable(rows));
        } else if (/^\s{0,3}>/.test(line)) {
            flush();
            const quote = [];
            while (i < lines.length && /^\s{0,3}>/.test(lines[i])) quote.push(lines[i++].replace(/^\s{0,3}>\s?/, ""));
            i--;
            out.push(`<blockquote>${mdBlocks(quote.join("\n"))}</blockquote>`);
        } else if (MD_LIST.test(line)) {
            flush();
            const items = [];
            while (i < lines.length) {
                const l = lines[i];
                const lm = l.match(MD_LIST);
                if (lm) {
                    items.push({indent: lm[1].replace(/\t/g, "    ").length, ordered: /\d/.test(lm[2]), start: parseInt(lm[2], 10), parts: [lm[3]]});
                } else if (l.trim() && /^\s+/.test(l) && items.length) {
                    items[items.length - 1].parts.push(l.trim()); // a wrapped line of the item above
                } else {
                    break;
                }
                i++;
            }
            i--;
            out.push(mdList(items));
        } else {
            para.push(line);
        }
    }
    flush();
    return out.join("");
}

// mdList nests items by indent (2 or more spaces deeper = one level down).
function mdList(items) {
    let html = "";
    const stack = []; // {indent, tag}
    for (const it of items) {
        while (stack.length && it.indent < stack[stack.length - 1].indent) html += `</li></${stack.pop().tag}>`;
        const tag = it.ordered ? "ol" : "ul";
        let top = stack[stack.length - 1];
        if (top && it.indent < top.indent + 2 && top.tag !== tag) { // "1." list, then "-" list
            html += `</li></${stack.pop().tag}>`;
            top = stack[stack.length - 1]; // the new list opens in the same place
        }
        if (!top || it.indent >= top.indent + 2) {
            html += `<${tag}${it.ordered && it.start > 1 ? ` start="${it.start}"` : ""}>`;
            stack.push({indent: it.indent, tag});
        } else {
            html += "</li>";
        }
        html += `<li>${it.parts.map(mdInline).join("<br>")}`;
    }
    while (stack.length) html += `</li></${stack.pop().tag}>`;
    return html;
}

function mdTable(rows) {
    const cells = (r) => r.trim().replace(/^\||\|$/g, "").split("|").map((c) => mdInline(c.trim()));
    const head = cells(rows[0]);
    const body = rows.slice(1).map(cells);
    return `<div class="md-table"><table><thead><tr>${head.map((c) => `<th>${c}</th>`).join("")}</tr></thead>` +
        `<tbody>${body.map((r) => `<tr>${r.map((c) => `<td>${c}</td>`).join("")}</tr>`).join("")}</tbody></table></div>`;
}

// shortURL shows a long link as host and the start of its path.
function shortURL(url) {
    const s = url.replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, "");
    return s.length > 48 ? s.slice(0, 45) + "…" : s;
}

const mdLink = (url, label) => `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer" title="${esc(url)}">${label}</a>`;

function mdInline(text) {
    // `code` first: nothing inside it is formatted. NUL characters go: links
    // are held aside below as \u0000<n>\u0000, and text must not fake that.
    return String(text).replace(/\u0000/g, "").split("`").map((seg, i, all) => {
        if (i % 2 === 1 && i < all.length - 1) return `<code>${esc(seg)}</code>`;
        const raw = i % 2 === 1 ? "`" + seg : seg; // a lone backtick stays as it is
        const keep = []; // finished links, put back at the end
        const hold = (html) => `\u0000${keep.push(html) - 1}\u0000`;
        let t = raw
            .replace(/\[([^\]\n]+)\]\(\s*((?:https?:\/\/|mailto:)[^\s)]+)\s*\)/g, (_, label, url) => hold(mdLink(url, esc(label))))
            .replace(/(^|[\s(])(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]'])/g, (_, pre, url) => pre + hold(mdLink(url, esc(shortURL(url)))));
        t = esc(t)
            .replace(/\*\*([^*\n]+)\*\*/g, "<b>$1</b>")
            .replace(/__([^_\n]+)__/g, "<b>$1</b>")
            .replace(/(^|[^\w*])\*([^*\s](?:[^*\n]*[^*\s])?)\*(?![\w*])/g, "$1<i>$2</i>")
            .replace(/(^|[^\w])_([^_\s](?:[^_\n]*[^_\s])?)_(?!\w)/g, "$1<i>$2</i>")
            .replace(/~~([^~\n]+)~~/g, "<s>$1</s>")
            .replace(/(^|\s)@([a-zA-Z0-9_-]+)/g, (_, pre, h) =>
                `${pre}<span class="mention ${h.toLowerCase() === "you" ? "you" : mentionColor(h.toLowerCase())}">@${h}</span>`);
        return t.replace(/\u0000(\d+)\u0000/g, (_, n) => keep[Number(n)]);
    }).join("");
}

export function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) =>
        ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
}
