package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

func fixCall(fix string) llm.ToolCall {
	var c llm.ToolCall
	c.Function.Name = agent.ToolFixIssue
	b, _ := json.Marshal(map[string]string{"fix": fix})
	c.Function.Arguments = string(b)
	return c
}

func TestDiagnoseAndFixChecks(t *testing.T) {
	old := Keychain
	Keychain = &secrets.Mem{} // never the real keychain
	t.Cleanup(func() { Keychain = old })
	a, _ := testApp(t)
	os.Chmod(a.dir, 0o700)
	if err := os.WriteFile(filepath.Join(a.dir, "settings.json"), []byte(`{"maxHops":4}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doctor.SaveLastGood(a.dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(a.dir, "settings.json"), []byte(`{"maxHops":4,,}`), 0o600)

	var settings *doctor.Finding
	for _, f := range a.Diagnose() {
		if f.ID == "server" {
			t.Error("the running server checked itself over HTTP")
		}
		if f.ID == "settings-json" {
			f := f
			settings = &f
		}
	}
	if settings == nil || settings.Status != doctor.Problem || settings.Fix == nil || settings.Fix.ID != "restore:settings.json" {
		t.Fatalf("settings finding: %+v", settings)
	}
	found := false
	for _, f := range a.Health() {
		if f.Status != doctor.Problem {
			t.Errorf("Health lists a non-problem: %+v", f)
		}
		found = found || f.ID == "settings-json"
	}
	if !found {
		t.Error("Health misses the broken settings.json")
	}

	// Only repairs diagnose offers now; the card says what it does.
	if _, err := a.checkFix(json.RawMessage(`{"fix":"restore:settings.json"}`)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"restore:devices.json", "rm -rf /", "undo", ""} {
		if _, err := a.checkFix(json.RawMessage(`{"fix":` + strconvQuote(bad) + `}`)); err == nil || !strings.Contains(err.Error(), "restore:settings.json") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if d := a.describeCall(fixCall("restore:settings.json")); !strings.Contains(d, "Put back the last settings.json") {
		t.Errorf("detail %q", d)
	}
	if d := a.describeCall(fixCall("nope")); d != "" {
		t.Errorf("detail for an unknown repair: %q", d)
	}

	// After a repair, undo is offered, and settings are read again.
	if _, err := doctor.Apply(a.doctorEnv(), "restore:settings.json"); err != nil {
		t.Fatal(err)
	}
	a.reloadSettings()
	if a.settings.MaxHops != 4 {
		t.Errorf("settings not read again: %+v", a.settings)
	}
	if d := a.describeCall(fixCall("undo")); !strings.Contains(d, "Undo the last repair") {
		t.Errorf("undo detail %q", d)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestInAppMessage(t *testing.T) {
	m := inAppMessage("settings.json was put back from the last good copy. The file before is saved in X. Restart the server to use it; if it fails to start, the old file is put back by itself. Undo: gotong-server doctor -undo",
		doctor.Fix{ID: "restore:settings.json"})
	if strings.Contains(m, "Restart the server") || !strings.Contains(m, "no restart needed") || !strings.Contains(m, "Undo:") {
		t.Errorf("settings: %q", m)
	}
	m = inAppMessage("mcp.json was moved aside. Restart the server to use it; if it fails to start, the old file is put back by itself.", doctor.Fix{ID: "aside:mcp.json"})
	if !strings.Contains(m, "after its next restart") {
		t.Errorf("mcp: %q", m)
	}
	m = inAppMessage(`Put back the files from before "aside:mcp.json" (t). Restart the server to use it.`, doctor.Fix{ID: "undo", Change: "Put back mcp.json as they were"})
	if !strings.Contains(m, "after its next restart") || strings.Contains(m, "Restart the server to use it") {
		t.Errorf("undo: %q", m)
	}
}

// A failed MCP server: diagnose offers to turn it off; the repair writes
// mcp.json and stops trying it now (its error goes away at once).
func TestFixTurnsFailedMCPServerOff(t *testing.T) {
	old := Keychain
	Keychain = &secrets.Mem{}
	t.Cleanup(func() { Keychain = old })
	a, _ := testApp(t)
	os.Chmod(a.dir, 0o700)
	os.WriteFile(filepath.Join(a.dir, "mcp.json"), []byte(`{"mcpServers":{"broken":{"command":"/no/such/program"}}}`), 0o600)
	a.pool.Fail("broken", os.ErrNotExist)
	var fix *doctor.Fix
	for _, f := range a.Diagnose() {
		if f.ID == "mcp-server:broken" {
			fix = f.Fix
		}
	}
	if fix == nil || fix.ID != "mcp-off:broken" {
		t.Fatalf("fix = %+v", fix)
	}
	if _, err := a.checkFix(json.RawMessage(`{"fix":"mcp-off:broken"}`)); err != nil {
		t.Fatal(err)
	}
	msg, err := doctor.Apply(a.doctorEnv(), "mcp-off:broken")
	if err != nil {
		t.Fatal(err)
	}
	a.mcpTurnedOff("broken")
	if b, _ := os.ReadFile(filepath.Join(a.dir, "mcp.json")); !strings.Contains(string(b), `"disabled": true`) {
		t.Errorf("mcp.json = %s", b)
	}
	if _, failing := a.pool.ErrorsCopy()["broken"]; failing {
		t.Error("the server's error stayed")
	}
	if got := inAppMessage(msg, *fix); !strings.Contains(got, "no restart needed") {
		t.Errorf("message = %q", got)
	}
}
