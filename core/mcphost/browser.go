package mcphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The browser from "Connect an app" (a ServerConfig with SafeBrowser) gets
// extra checks before each tool call, because web pages are untrusted text
// that may try to give the agent orders:
//   - it opens only public web addresses: not this computer, the home
//     network or the tailnet (where Gotong itself and the user's other
//     servers are);
//   - it saves no files where the agent chose (no "filename"), and can't
//     upload files or run its own Playwright code.
//
// This is a check on what the agent asks for, not a wall: a public page can
// still redirect, or its scripts can call a local address. That is why the
// browser also has no logins (a fresh profile each time).

// browserRefused lists tools the safe browser never runs.
var browserRefused = map[string]string{
	"browser_file_upload":     "the browser can't upload files from the server",
	"browser_run_code_unsafe": "the browser can't run its own Playwright code",
}

// LookupIP resolves a host name; tests replace it.
var LookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// checkBrowserCall says why a call to the safe browser is refused ("" when
// it may run).
func checkBrowserCall(ctx context.Context, tool string, args json.RawMessage) string {
	if why, ok := browserRefused[tool]; ok {
		return why
	}
	if len(args) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return "" // the server itself will refuse it
	}
	if f, ok := m["filename"].(string); ok && f != "" {
		return "the browser doesn't save files by name: leave out \"filename\", and the result comes back in the reply"
	}
	if u, ok := m["url"].(string); ok && u != "" {
		if err := CheckPublicURL(ctx, u); err != nil {
			return err.Error()
		}
	}
	return ""
}

// Previews are the pages of coding tasks (start_preview) on this computer,
// like "http://127.0.0.1:41234". The browser may open these local
// addresses, and only while they run.
var previews = struct {
	sync.Mutex
	origins map[string]bool
}{origins: map[string]bool{}}

// AllowPreview lets the browser open origin ("http://127.0.0.1:41234").
func AllowPreview(origin string) {
	previews.Lock()
	previews.origins[origin] = true
	previews.Unlock()
}

// ForgetPreview stops allowing origin.
func ForgetPreview(origin string) {
	previews.Lock()
	delete(previews.origins, origin)
	previews.Unlock()
}

func isPreview(u *url.URL) bool {
	previews.Lock()
	defer previews.Unlock()
	return u.Scheme == "http" && previews.origins["http://"+strings.ToLower(u.Host)]
}

// CheckPublicURL accepts only http(s) addresses on the public internet (and
// about:blank), and the pages of running previews (AllowPreview). A host
// name must resolve to public addresses only.
func CheckPublicURL(ctx context.Context, raw string) error {
	if raw == "about:blank" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("not a web address: %q", raw)
	}
	if isPreview(u) {
		return nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("the browser only opens http and https addresses, not %q", u.Scheme+":")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return fmt.Errorf("no host in %q", raw)
	}
	local := fmt.Errorf("the browser doesn't open addresses on this computer, the home network or the tailnet (%s)", host)
	if ip, err := netip.ParseAddr(host); err == nil {
		if !PublicIP(ip) {
			return local
		}
		return nil
	}
	if !strings.Contains(host, ".") {
		return local // "localhost", a machine name on the home network
	}
	for _, s := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".ts.net"} {
		if strings.HasSuffix(host, s) {
			return local
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := LookupIP(ctx, host)
	if err != nil {
		return fmt.Errorf("can't find %s: %v", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("can't find %s", host)
	}
	for _, ip := range ips {
		if !PublicIP(ip) {
			return local
		}
	}
	return nil
}

// tailnet is Tailscale's address range (100.64.0.0/10, shared address space).
var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// PublicIP reports whether ip is on the public internet.
func PublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	switch {
	case !ip.IsValid(), ip.IsLoopback(), ip.IsPrivate(), ip.IsUnspecified(),
		ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsInterfaceLocalMulticast(),
		ip.IsMulticast(), tailnet.Contains(ip):
		return false
	case ip.Is4() && ip.As4()[0] == 0: // 0.0.0.0/8
		return false
	}
	return true
}

// browserDir is the safe browser's working folder: Playwright saves its
// files (screenshots it was not asked to name) there, not in Gotong's folder.
func browserDir() (string, error) {
	d := filepath.Join(os.TempDir(), "gotong-browser")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", errors.New("can't make the browser's folder: " + err.Error())
	}
	return d, nil
}
