package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestPublicAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.10": false, "172.20.0.1": false,
		"100.101.102.103": false, // Tailscale
		"169.254.169.254": false, // cloud metadata
		"::1":             false, "fd7a:115c:a1e0::1": false, "fe80::1": false,
		"::ffff:127.0.0.1": false, // IPv4-mapped loopback
		"0.0.0.0":          false,
		"::7f00:1":         false, // IPv4-compatible loopback
		"2002:a9fe:a9fe::": false, // 6to4 around 169.254.169.254
		"fd00:ec2::254":    false, // AWS metadata over IPv6
		// Zoned addresses: netip.Prefix.Contains is false for all of them.
		"fe80::1%eth0":        false,
		"::1%lo":              false,
		"fd7a:115c:a1e0::1%x": false,
		"2606:4700::1%x":      false, // a zone never belongs on a public address
		"64:ff9b:1::a00:1":    false, // local-use NAT64 to 10.0.0.1
	} {
		if got := PublicAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("PublicAddr(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestFetchBlocksLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<p>secret</p>")
	}))
	defer srv.Close()
	f := &Fetcher{}
	for _, u := range []string{
		srv.URL, // 127.0.0.1:port
		"http://localhost/", "http://[::1]/", "http://10.0.0.1/", "http://100.100.100.100/",
		"http://myserver/", "https://mac.tail1234.ts.net/", "file:///etc/passwd", "ftp://example.com/",
		"http://user:pass@example.com/", "http://169.254.169.254/latest/meta-data/",
		"http://[::1%25lo]/", "http://[fe80::1%25eth0]:8080/",
	} {
		if _, err := f.Fetch(context.Background(), u); err == nil {
			t.Errorf("Fetch(%s) should be refused", u)
		}
	}
	// A public page that redirects to a private address is refused too.
	if err := checkURL(mustURL("http://127.0.0.1:8787/v1/rpc/History"), false); !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("redirect target: got %v", err)
	}
}

func TestFetchHTML(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, testPage)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page", http.StatusFound)
	})
	mux.HandleFunc("/file.pdf", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF"))
	})
	calls := 0
	mux.HandleFunc("/count", func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = io.WriteString(w, "<p>hello</p>")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	f := &Fetcher{AllowPrivate: true}

	p, err := f.Fetch(context.Background(), srv.URL+"/moved")
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != srv.URL+"/page" || p.Title != "Gotong & friends" {
		t.Fatalf("page = %+v", p)
	}
	for _, want := range []string{"# Main title", "- first item", "[the docs](" + srv.URL + "/docs/start)", "Tom & Jerry", "```\ncode  stays\n```"} {
		if !strings.Contains(p.Markdown, want) {
			t.Errorf("markdown misses %q:\n%s", want, p.Markdown)
		}
	}
	for _, bad := range []string{"alert(", "MENU", "Footer", "color:", "hidden comment"} {
		if strings.Contains(p.Markdown, bad) {
			t.Errorf("markdown should not contain %q:\n%s", bad, p.Markdown)
		}
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/file.pdf"); err == nil || !strings.Contains(err.Error(), "application/pdf") {
		t.Errorf("pdf: got %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := f.Fetch(context.Background(), srv.URL+"/count#part"); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("cache: page fetched %d times, want 1", calls)
	}
}

const testPage = `<!DOCTYPE html><html><head><title>Gotong &amp; friends</title>
<style>body { color: red }</style><script>alert("x")</script></head>
<body><nav><a href="/">MENU</a><nav>nested</nav></nav>
<!-- hidden comment -->
<h1>Main title</h1>
<p>Read <a href="/docs/start">the docs</a> first.   Tom &amp; Jerry.</p>
<ul><li>first item</li><li>second <b>item</b></li></ul>
<pre>code  stays</pre>
<table><tr><th>A</th><th>B</th></tr><tr><td>1</td><td>2</td></tr></table>
<footer>Footer text</footer></body></html>`

func TestTavily(t *testing.T) {
	var got map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tvly-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"results":[{"title":"Grok","url":"https://x.ai/grok","content":"Grok is an AI.","score":0.9}]}`)
	}))
	defer srv.Close()
	tv := &Tavily{Key: "tvly-test", BaseURL: srv.URL}

	rs, err := tv.Search(context.Background(), "what is grok", SearchOptions{Topic: "news", TimeRange: "week", MaxResults: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].URL != "https://x.ai/grok" {
		t.Fatalf("results = %+v", rs)
	}
	if got["search_depth"] != "basic" || got["max_results"] != float64(5) || got["topic"] != "news" || got["time_range"] != "week" {
		t.Errorf("request = %v", got)
	}
	out := FormatResults("what is grok", rs)
	if !strings.Contains(out, "[1] Grok\nhttps://x.ai/grok\nGrok is an AI.") {
		t.Errorf("formatted:\n%s", out)
	}

	status = 432
	if _, err := tv.Search(context.Background(), "q", SearchOptions{}); !errors.Is(err, ErrSearchLimit) {
		t.Errorf("432: got %v", err)
	}
	bad := &Tavily{Key: "wrong", BaseURL: srv.URL}
	if _, err := bad.Search(context.Background(), "q", SearchOptions{}); !errors.Is(err, ErrSearchKey) {
		t.Errorf("401: got %v", err)
	}
	if _, err := tv.Search(context.Background(), "  ", SearchOptions{}); err == nil {
		t.Error("empty query should fail")
	}
}

func TestCut(t *testing.T) {
	if got := Cut("héllo", 2); got != "h" {
		t.Errorf("Cut = %q", got)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}
