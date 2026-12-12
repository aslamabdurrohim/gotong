package app

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// Every model call sends the whole tool list, so its size is paid on every
// step of every reply. This logs each built-in tool's size (go test -v) and
// keeps the total under a budget, so new tools stay short.
func TestBuiltinToolSizes(t *testing.T) {
	t.Setenv("GOTONG_HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")
	old := Keychain
	Keychain = &secrets.Mem{}
	t.Cleanup(func() { Keychain = old })
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveLocalURL(dir, "http://127.0.0.1:1/v1"); err != nil {
		t.Fatal(err)
	}
	a, err := Start(context.Background(), service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ts, err := a.host.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type size struct {
		name string
		n    int
	}
	var sizes []size
	total := 0
	for _, tl := range ts {
		b, _ := json.Marshal(llm.Tool{Type: "function", Function: llm.ToolFunction{Name: tl.Name, Description: tl.Description, Parameters: tl.InputSchema}})
		sizes = append(sizes, size{tl.Name, len(b)})
		total += len(b)
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i].n > sizes[j].n })
	for _, s := range sizes {
		t.Logf("%6d bytes  %s", s.n, s.name)
	}
	t.Logf("%d built-in tools, %d bytes (about %d tokens)", len(ts), total, total/4)
	if total > 64<<10 {
		t.Errorf("built-in tools are %d bytes; keep descriptions short", total)
	}
}
