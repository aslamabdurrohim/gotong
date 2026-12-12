package telegram

import (
	"strings"
	"testing"
)

func TestToHTML(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Hello **world** and *you*", "Hello <b>world</b> and <i>you</i>"},
		{"a < b & c > d", "a &lt; b &amp; c &gt; d"},
		{"Run `go test ./...` now, not `<b>`", "Run <code>go test ./...</code> now, not <code>&lt;b&gt;</code>"},
		{"See [the docs](https://example.com/a?b=1&c=2)", `See <a href="https://example.com/a?b=1&amp;c=2">the docs</a>`},
		{"[bad](javascript:alert(1))", "[bad](javascript:alert(1))"},
		{"## Summary", "<b>Summary</b>"},
		{"- one\n- two", "• one\n• two"},
		{"```go\nif a < b {\n}\n```", "<pre>if a &lt; b {\n}</pre>"},
		{"| A | B |\n|---|---|\n| 1 | 2 |", "<pre>| A | B |\n| 1 | 2 |</pre>"},
		{"snake_case_name stays", "snake_case_name stays"},
		{"```\nnot closed", "<pre>not closed</pre>"},
	} {
		if got := ToHTML(c.in); got != c.want {
			t.Errorf("ToHTML(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if got := StripHTML(ToHTML("**a** & `b`")); got != "a & b" {
		t.Errorf("StripHTML = %q", got)
	}
}

func TestSplit(t *testing.T) {
	if p := Split("short"); len(p) != 1 || p[0] != "short" {
		t.Fatalf("short: %q", p)
	}
	long := strings.Repeat("line of text\n", 600) // ~7.8k
	parts := Split(long)
	if len(parts) < 3 {
		t.Fatalf("parts = %d", len(parts))
	}
	for _, p := range parts {
		if len(ToHTML(p)) > MaxText {
			t.Errorf("a part is %d long", len(ToHTML(p)))
		}
	}
	if strings.Join(parts, "\n") != strings.TrimSuffix(long, "\n")+"\n" && strings.Join(parts, "\n") != long {
		t.Errorf("text lost when joined")
	}
	// A code block cut in two is closed and opened again.
	code := "```go\n" + strings.Repeat("x := 1\n", 800) + "```\nafter"
	parts = Split(code)
	for i, p := range parts {
		if strings.Count(p, "```")%2 != 0 {
			t.Errorf("part %d has an open code block", i)
		}
		if i > 0 && i < len(parts)-1 && !strings.HasPrefix(p, "```go") {
			t.Errorf("part %d doesn't reopen the block", i)
		}
	}
	// One huge line, with multi-byte letters, is cut without breaking them.
	parts = Split(strings.Repeat("é", 5000))
	for _, p := range parts {
		if !strings.HasPrefix(p, "é") || len(p) > chunkLimit {
			t.Errorf("bad cut: %d bytes", len(p))
		}
	}
}
