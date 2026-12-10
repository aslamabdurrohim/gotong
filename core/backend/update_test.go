package backend

import (
	"context"
	"errors"
	"testing"
)

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		newer bool
	}{
		{"v0.12.0", "v0.11.0", true}, {"v1.0.0", "v0.99.9", true}, {"v0.11.1", "v0.11.0", true},
		{"v0.11.0", "v0.11.0", false}, {"v0.10.0", "v0.11.0", false}, {"v0.12.0", "4bc8abc", false}, {"junk", "v0.1.0", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.newer {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
	for v, ok := range map[string]bool{"v1.2.3": true, "1.2.3": false, "v1.2": false, "aa07ac5": false, "dev": false, "v1.2.x": false} {
		if isReleaseTag(v) != ok {
			t.Errorf("isReleaseTag(%q) != %v", v, ok)
		}
	}
}

func TestUpdateInfo(t *testing.T) {
	calls := 0
	tag := "v0.12.0"
	b := &Backend{Version: "v0.11.0"}
	b.update.fetch = func(context.Context) (string, string, error) {
		calls++
		return tag, "https://github.com/aslamabdurrohim/gotong/releases/tag/" + tag, nil
	}
	info := b.UpdateInfo()
	if !info.Release || !info.Newer || info.Latest != "v0.12.0" || info.Current != "v0.11.0" {
		t.Fatalf("info = %+v", info)
	}
	b.UpdateInfo()
	if calls != 1 {
		t.Errorf("checked %d times in a day", calls)
	}
	// A build from main is never "older": it only shows the latest release.
	b2 := &Backend{Version: "aa07ac5"}
	b2.update.fetch = b.update.fetch
	if info := b2.UpdateInfo(); info.Release || info.Newer || info.Latest != "v0.12.0" {
		t.Errorf("main build: %+v", info)
	}
	// A failed check says so and is tried again later.
	b3 := &Backend{Version: "v0.11.0"}
	b3.update.fetch = func(context.Context) (string, string, error) { return "", "", errors.New("offline") }
	if info := b3.UpdateInfo(); info.Error == "" || info.Newer {
		t.Errorf("failed check: %+v", info)
	}
	// Checks can be turned off.
	t.Setenv("GOTONG_NO_UPDATE_CHECK", "1")
	b4 := &Backend{Version: "v0.11.0"}
	b4.update.fetch = func(context.Context) (string, string, error) { t.Error("checked while off"); return "", "", nil }
	if info := b4.UpdateInfo(); !info.Off {
		t.Errorf("off: %+v", info)
	}
}
