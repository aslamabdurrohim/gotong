package mcphost

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCheckPublicURL(t *testing.T) {
	old := LookupIP
	t.Cleanup(func() { LookupIP = old })
	LookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "example.com":
			return []netip.Addr{netip.MustParseAddr("93.184.215.14")}, nil
		case "sneaky.example":
			// A public name that points at this computer.
			return []netip.Addr{netip.MustParseAddr("93.184.215.14"), netip.MustParseAddr("127.0.0.1")}, nil
		}
		return nil, nil
	}
	ctx := context.Background()
	for _, ok := range []string{"https://example.com/a?b=1", "http://example.com", "about:blank", "https://8.8.8.8/", "https://[2606:4700::1111]/"} {
		if err := CheckPublicURL(ctx, ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://localhost:3000", "http://LOCALHOST.", "http://127.0.0.1", "http://[::1]/", "http://0.0.0.0:80",
		"http://10.1.2.3", "http://192.168.1.1/admin", "http://172.16.0.1", "http://169.254.169.254/latest/meta-data",
		"http://100.101.102.103", "http://[fd7a:115c:a1e0::1]", "http://[::ffff:127.0.0.1]/",
		"http://mac.tail1234.ts.net", "http://printer.local", "http://router.lan", "http://myserver", "http://app.localhost",
		"http://sneaky.example", "http://unknown.example", "file:///etc/passwd", "javascript:alert(1)", "chrome://settings", "ftp://example.com",
	} {
		if err := CheckPublicURL(ctx, bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestCheckBrowserCall(t *testing.T) {
	ctx := context.Background()
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	for tool, args := range map[string]json.RawMessage{
		"browser_snapshot":        nil,
		"browser_click":           raw(map[string]string{"target": "e5"}),
		"browser_take_screenshot": raw(map[string]any{"fullPage": true, "filename": ""}),
		"browser_navigate":        raw(map[string]string{"url": "https://8.8.8.8/"}),
	} {
		if why := checkBrowserCall(ctx, tool, args); why != "" {
			t.Errorf("%s refused: %s", tool, why)
		}
	}
	for tool, c := range map[string]struct {
		args json.RawMessage
		want string
	}{
		"browser_file_upload":     {raw(map[string]any{"paths": []string{"/etc/hosts"}}), "upload"},
		"browser_run_code_unsafe": {raw(map[string]string{"code": "x"}), "Playwright code"},
		"browser_snapshot":        {raw(map[string]string{"filename": "/tmp/x.md"}), "filename"},
		"browser_tabs":            {raw(map[string]string{"action": "new", "url": "http://127.0.0.1:9"}), "this computer"},
	} {
		if why := checkBrowserCall(ctx, tool, c.args); !strings.Contains(why, c.want) {
			t.Errorf("%s: %q", tool, why)
		}
	}
}

func TestFlattenPictures(t *testing.T) {
	png := []byte("\x89PNG fake")
	res := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "shot taken"},
		&mcp.ImageContent{MIMEType: "image/png", Data: png},
		&mcp.ImageContent{MIMEType: "image/svg+xml", Data: []byte("<svg/>")},
		&mcp.ImageContent{MIMEType: "image/jpeg", Data: make([]byte, MaxToolImageBytes+1)},
		&mcp.ImageContent{MIMEType: "image/png", Data: png},
		&mcp.ImageContent{MIMEType: "image/png", Data: png},
		&mcp.ImageContent{MIMEType: "image/png", Data: png}, // the 4th picture
	}}
	text, images := flatten(res)
	if len(images) != MaxToolImages || images[0].MIME != "image/png" || string(images[0].Data) != string(png) {
		t.Fatalf("images = %d %+v", len(images), images)
	}
	for _, want := range []string{"shot taken", "[picture 1: image/png", "Gotong shows PNG", "larger than 4 MB", "at most 3 pictures"} {
		if !strings.Contains(text, want) {
			t.Errorf("text misses %q:\n%s", want, text)
		}
	}
}

func TestCheckPublicURL_Preview(t *testing.T) {
	ctx := context.Background()
	if CheckPublicURL(ctx, "http://127.0.0.1:41234/about") == nil {
		t.Fatal("a local address before the preview runs")
	}
	AllowPreview("http://127.0.0.1:41234")
	defer ForgetPreview("http://127.0.0.1:41234")
	if err := CheckPublicURL(ctx, "http://127.0.0.1:41234/about?x=1"); err != nil {
		t.Errorf("the preview: %v", err)
	}
	for _, bad := range []string{"http://127.0.0.1:41235/", "http://127.0.0.1/", "https://127.0.0.1:41234/", "http://localhost:41234/"} { // localhost: allowed separately
		if CheckPublicURL(ctx, bad) == nil {
			t.Errorf("%s accepted (only the preview's own address)", bad)
		}
	}
	ForgetPreview("http://127.0.0.1:41234")
	if CheckPublicURL(ctx, "http://127.0.0.1:41234/") == nil {
		t.Error("a stopped preview still opens")
	}
}
