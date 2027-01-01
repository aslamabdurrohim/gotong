// Fast checks of the message renderer, without a browser:
//   cd frontend && node --test
// Agents' and tools' text becomes HTML here, so most cases are about
// escaping.
import {test} from "node:test";
import assert from "node:assert/strict";
import {esc, mdBlocks, setMentionColor} from "../src/markdown.js";

test("esc escapes the five HTML characters", () => {
    assert.equal(esc(`<a href="x" title='y'>&</a>`), "&lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;&amp;&lt;/a&gt;");
    assert.equal(esc(null), "");
    assert.equal(esc(5), "5");
});

test("HTML in text is shown, never run", () => {
    for (const src of ["<script>alert(1)</script>", "<img src=x onerror=alert(1)>", "**<b onclick=x>bold</b>**",
        "| a | b |\n|---|---|\n| <svg onload=x> | ok |", "# <iframe src=x>", "- <a href=javascript:x>y</a>"]) {
        const html = mdBlocks(src);
        assert.doesNotMatch(html, /<(script|img|svg|iframe|b onclick|a href=javascript)/i, src);
    }
});

test("links: only http, https and mailto, with the address escaped", () => {
    const ok = mdBlocks("[Docs](https://example.com/a?b=1&c=2)");
    assert.match(ok, /<a href="https:\/\/example\.com\/a\?b=1&amp;c=2" target="_blank" rel="noopener noreferrer"/);
    assert.match(ok, />Docs<\/a>/);
    assert.match(mdBlocks("write to [us](mailto:sam@example.com)"), /href="mailto:sam@example\.com"/);
    for (const src of ["[x](javascript:alert(1))", "[x](data:text/html,<script>)", "[x](vbscript:y)"]) {
        assert.doesNotMatch(mdBlocks(src), /<a /, src);
    }
    // A quote can't end the href and start an attribute.
    assert.doesNotMatch(mdBlocks(`[x](https://e.com/"onmouseover="alert(1))`), /"onmouseover/);
    // A bare address becomes a short link.
    assert.match(mdBlocks("see https://www.example.com/docs/page"), />example\.com\/docs\/page<\/a>/);
});

test("code is not formatted", () => {
    assert.match(mdBlocks("`**not bold** <b>`"), /<code>\*\*not bold\*\* &lt;b&gt;<\/code>/);
});

test("bold, italic, strike, headings, lists", () => {
    assert.match(mdBlocks("**b** *i* ~~s~~"), /<b>b<\/b> <i>i<\/i> <s>s<\/s>/);
    assert.match(mdBlocks("# Title"), /role="heading" aria-level="3">Title</);
    assert.match(mdBlocks("- one\n- two"), /<li>one<\/li><li>two<\/li>/);
});

test("mentions get their agent's color; @you its own", () => {
    setMentionColor((h) => `c-${h}`);
    assert.match(mdBlocks("ask @writer now"), /<span class="mention c-writer">@writer<\/span>/);
    assert.match(mdBlocks("@you look"), /<span class="mention you">@you<\/span>/);
    setMentionColor(() => "");
});

test("the renderer's own markers in the text do nothing", () => {
    // Links are held aside as \u0000<n>\u0000 while the rest is formatted.
    const html = mdBlocks("a \u00000\u0000 b \u00007\u0000 c https://example.com");
    assert.doesNotMatch(html, /undefined/);
    assert.equal((html.match(/<a /g) || []).length, 1);
});
