package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Update check: once a day the server asks GitHub for the latest release, so
// the app can say when a newer one is out. Like a shop window: the server
// only looks; updating is still done by you (install.sh).

// ReleasesURL is where the latest release is read.
const ReleasesURL = "https://api.github.com/repos/aslamabdurrohim/gotong/releases/latest"

// updateEvery is how long a check is reused.
const updateEvery = 24 * time.Hour

// UpdateInfo is what the app shows about versions.
type UpdateInfo struct {
	Current string `json:"current"` // this server's version: a release tag (v0.11.0) or a commit
	Release bool   `json:"release"` // Current is a release tag
	Latest  string `json:"latest,omitempty"`
	URL     string `json:"url,omitempty"` // the latest release's page
	Newer   bool   `json:"newer"`         // Latest is newer than Current
	Off     bool   `json:"off,omitempty"` // checks are turned off (GOTONG_NO_UPDATE_CHECK=1)
	Error   string `json:"error,omitempty"`
}

type updateCache struct {
	mu   sync.Mutex
	at   time.Time
	info UpdateInfo
	// fetch reads the latest release (tests replace it).
	fetch func(ctx context.Context) (tag, url string, err error)
}

// UpdateInfo tells whether a newer release is out (checked at most once a day).
func (c *Backend) UpdateInfo() UpdateInfo {
	c.update.mu.Lock()
	defer c.update.mu.Unlock()
	info := UpdateInfo{Current: c.Version, Release: isReleaseTag(c.Version)}
	if info.Current == "" {
		info.Current = "dev"
	}
	if os.Getenv("GOTONG_NO_UPDATE_CHECK") == "1" {
		info.Off = true
		return info
	}
	if time.Since(c.update.at) < updateEvery && c.update.info.Current == info.Current {
		return c.update.info
	}
	fetch := c.update.fetch
	if fetch == nil {
		fetch = latestRelease
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tag, url, err := fetch(ctx)
	if err != nil {
		info.Error = "could not check for updates: " + err.Error()
		c.update.at = time.Now().Add(-updateEvery + time.Hour) // try again in an hour
		c.update.info = info
		return info
	}
	info.Latest, info.URL = tag, url
	info.Newer = info.Release && newerVersion(tag, info.Current)
	c.update.at, c.update.info = time.Now(), info
	return info
}

func latestRelease(ctx context.Context) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ReleasesURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var out struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", "", err
	}
	if !isReleaseTag(out.TagName) {
		return "", "", fmt.Errorf("unexpected release tag %q", out.TagName)
	}
	if !strings.HasPrefix(out.HTMLURL, "https://github.com/") {
		out.HTMLURL = "https://github.com/aslamabdurrohim/gotong/releases"
	}
	return out.TagName, out.HTMLURL, nil
}

// isReleaseTag: v1.2.3 (a build from main is a commit like 4bc8abc).
func isReleaseTag(v string) bool { _, ok := parseVersion(v); return ok }

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if !strings.HasPrefix(v, "v") || len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// newerVersion reports whether a is a later release than b.
func newerVersion(a, b string) bool {
	x, ok1 := parseVersion(a)
	y, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}
