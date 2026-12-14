// Package web gives agents read-only access to the public web: a search
// client (Tavily) and a page fetcher that turns HTML into markdown.
//
// The fetcher only talks to public internet addresses. Like a mail room that
// refuses parcels addressed to the building's own offices, it will not
// connect to localhost, private networks or the Tailscale network, even when
// a public page redirects there or a name resolves there.
package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Limits for one page.
const (
	MaxPageBytes = 3 << 20 // bytes read from the network
	MaxRedirects = 5
	FetchTimeout = 20 * time.Second
	CacheTTL     = 15 * time.Minute
	cacheSize    = 64
)

// ErrBlockedAddress is returned for URLs that point at this machine or a
// private network.
var ErrBlockedAddress = errors.New("this address is private or local, and web tools may only open public sites")

// Page is a fetched page as markdown.
type Page struct {
	URL      string // final URL after redirects
	Title    string
	Markdown string
}

// Fetcher downloads pages. The zero value is ready to use.
type Fetcher struct {
	// AllowPrivate turns off the address guard. Only tests set it.
	AllowPrivate bool
	UserAgent    string

	once   sync.Once
	client *http.Client

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	page Page
	at   time.Time
}

// blockedPrefixes are networks the fetcher never connects to.
var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8",         // "this" network
		"10.0.0.0/8",        // private
		"100.64.0.0/10",     // carrier-grade NAT, used by Tailscale
		"127.0.0.0/8",       // loopback
		"169.254.0.0/16",    // link-local (cloud metadata lives here)
		"172.16.0.0/12",     // private
		"192.0.0.0/24",      // IETF protocol assignments
		"192.168.0.0/16",    // private
		"198.18.0.0/15",     // benchmarking
		"224.0.0.0/4",       // multicast
		"240.0.0.0/4",       // reserved, broadcast
		"::/128", "::1/128", // unspecified, loopback
		"fc00::/7",       // unique local, includes Tailscale's fd7a:115c:a1e0::/48
		"fe80::/10",      // link-local
		"ff00::/8",       // multicast
		"64:ff9b::/96",   // NAT64, can reach private IPv4
		"64:ff9b:1::/48", // local-use NAT64 (RFC 8215), can reach private IPv4
		"::/96",          // IPv4-compatible (old), can carry a private IPv4
		"2002::/16",      // 6to4, can carry a private IPv4
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// PublicAddr reports whether ip is a public internet address.
func PublicAddr(ip netip.Addr) bool {
	// An address with a zone (fe80::1%eth0) is never public, and
	// netip.Prefix.Contains says false for every zoned address, so without
	// this check ::1%lo or fd7a:...%x would pass as public.
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsValid() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func (f *Fetcher) httpClient() *http.Client {
	f.once.Do(func() {
		d := &net.Dialer{Timeout: 10 * time.Second}
		if !f.AllowPrivate {
			// Checked on the address actually dialled, after DNS: a name that
			// resolves to a private address (or changes to one) is refused.
			d.Control = func(_, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				ip, err := netip.ParseAddr(host)
				if err != nil || !PublicAddr(ip) {
					return ErrBlockedAddress
				}
				return nil
			}
		}
		tr := &http.Transport{
			Proxy:                 nil, // a proxy would hide the real destination from the guard
			DialContext:           d.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConns:          10,
			IdleConnTimeout:       60 * time.Second,
		}
		f.client = &http.Client{
			Transport: tr,
			Timeout:   FetchTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= MaxRedirects {
					return fmt.Errorf("too many redirects")
				}
				return checkURL(req.URL, f.AllowPrivate)
			},
		}
	})
	return f.client
}

// checkURL rejects non-web schemes and obviously local hosts before any
// connection (the dialer checks the resolved address too).
func checkURL(u *url.URL, allowPrivate bool) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http and https links can be opened")
	}
	if u.User != nil {
		return fmt.Errorf("links with a user name or password are not opened")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return fmt.Errorf("the link has no host")
	}
	if allowPrivate {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".ts.net") || !strings.Contains(host, ".") && net.ParseIP(host) == nil {
		return ErrBlockedAddress
	}
	if ip, err := netip.ParseAddr(host); err == nil && !PublicAddr(ip) {
		return ErrBlockedAddress
	}
	return nil
}

// Fetch downloads a page and converts it to markdown. Results are cached
// for CacheTTL.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return Page{}, fmt.Errorf("invalid link: %v", err)
	}
	if u.Scheme == "" { // "example.com/page"
		if u, err = url.Parse("https://" + strings.TrimSpace(rawURL)); err != nil {
			return Page{}, fmt.Errorf("invalid link: %v", err)
		}
	}
	u.Fragment = ""
	if err := checkURL(u, f.AllowPrivate); err != nil {
		return Page{}, err
	}
	key := u.String()
	if p, ok := f.fromCache(key); ok {
		return p, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
	if err != nil {
		return Page{}, err
	}
	ua := f.UserAgent
	if ua == "" {
		ua = "Mozilla/5.0 (compatible; Gotong/1.0; personal AI assistant)"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,application/json;q=0.8,*/*;q=0.1")
	resp, err := f.httpClient().Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return Page{}, ErrBlockedAddress
		}
		return Page{}, fmt.Errorf("could not open the page: %v", unwrapURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return Page{}, fmt.Errorf("the site answered %s", resp.Status)
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	kind := pageKind(ct)
	if kind == "" {
		return Page{}, fmt.Errorf("this link is a %s file, not a web page; only HTML and text pages can be read", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPageBytes+1))
	if err != nil {
		return Page{}, fmt.Errorf("could not read the page: %v", err)
	}
	if len(body) > MaxPageBytes {
		body = body[:MaxPageBytes]
	}
	page := Page{URL: resp.Request.URL.String()}
	text := decodeText(body, resp.Header.Get("Content-Type"))
	if kind == "html" {
		page.Title, page.Markdown = ToMarkdown(text, resp.Request.URL)
	} else {
		page.Markdown = strings.TrimSpace(text)
	}
	f.toCache(key, page)
	return page, nil
}

func pageKind(ct string) string {
	switch {
	case ct == "text/html" || ct == "application/xhtml+xml" || ct == "":
		return "html"
	case strings.HasPrefix(ct, "text/") || ct == "application/json" || strings.HasSuffix(ct, "+json") ||
		ct == "application/xml" || strings.HasSuffix(ct, "+xml"):
		return "text"
	}
	return ""
}

// decodeText handles UTF-8 (the common case) and Latin-1 pages.
func decodeText(b []byte, contentType string) string {
	_, params, _ := mime.ParseMediaType(contentType)
	cs := strings.ToLower(params["charset"])
	if cs == "iso-8859-1" || cs == "latin1" || cs == "windows-1252" {
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return string(r)
	}
	return strings.ToValidUTF8(string(b), "�")
}

func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (f *Fetcher) fromCache(key string) (Page, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.cache[key]
	if !ok || time.Since(c.at) > CacheTTL {
		return Page{}, false
	}
	return c.page, true
}

func (f *Fetcher) toCache(key string, p Page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil {
		f.cache = map[string]cached{}
	}
	if len(f.cache) >= cacheSize {
		for k, c := range f.cache { // drop expired entries, or the oldest
			if time.Since(c.at) > CacheTTL {
				delete(f.cache, k)
			}
		}
		for len(f.cache) >= cacheSize {
			var oldK string
			var oldT time.Time
			for k, c := range f.cache {
				if oldK == "" || c.at.Before(oldT) {
					oldK, oldT = k, c.at
				}
			}
			delete(f.cache, oldK)
		}
	}
	f.cache[key] = cached{page: p, at: time.Now()}
}
