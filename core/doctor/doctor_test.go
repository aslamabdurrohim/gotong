package doctor

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(t *testing.T) Env {
	t.Helper()
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	now := time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC)
	return Env{Dir: dir, KeySet: func() bool { return true },
		FreeBytes: func(string) (uint64, error) { return 50 << 30, nil },
		LookPath:  func(n string) (string, error) { return "/bin/" + n, nil },
		Now:       func() time.Time { now = now.Add(time.Second); return now }}
}

func find(t *testing.T, fs []Finding, id string) Finding {
	t.Helper()
	for _, f := range fs {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no finding %q in %+v", id, fs)
	return Finding{}
}

func write(t *testing.T, e Env, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.Dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, e Env, name string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(e.Dir, name))
	return string(b)
}

func TestNewFolderIsOK(t *testing.T) {
	e := env(t)
	fs := Run(e)
	if w := Worst(fs); w != OK {
		t.Fatalf("worst %s: %+v", w, fs)
	}
}

// A broken settings.json with a good copy: the fix backs up first, puts the
// good copy back, and can be undone; a failed start reverts it by itself.
func TestRestoreBackupUndoRevert(t *testing.T) {
	e := env(t)
	good := `{"maxHops":6}`
	write(t, e, "settings.json", good)
	write(t, e, "mcp.json", `{"mcpServers":{}}`)
	if err := SaveLastGood(e.Dir); err != nil {
		t.Fatal(err)
	}
	broken := `{"maxHops": 6,,}`
	write(t, e, "settings.json", broken)

	f := find(t, Run(e), "settings-json")
	if f.Status != Problem || f.Fix == nil || f.Fix.ID != "restore:settings.json" {
		t.Fatalf("finding %+v", f)
	}
	if _, err := Apply(e, f.Fix.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(t, e, "settings.json"); got != good {
		t.Fatalf("not put back: %q", got)
	}
	bdirs, _ := Changes(e.Dir)
	if len(bdirs) != 1 {
		t.Fatalf("backups %v", bdirs)
	}
	if b, _ := os.ReadFile(filepath.Join(bdirs[0], "settings.json")); string(b) != broken {
		t.Fatalf("the file before was not backed up: %q", b)
	}
	if c, _ := readChange(bdirs[0]); !c.Pending || c.Fix != "restore:settings.json" {
		t.Fatalf("change %+v", c)
	}

	// The server fails to start: the pending change is put back.
	msg, err := RevertPending(e)
	if err != nil || msg == "" || read(t, e, "settings.json") != broken {
		t.Fatalf("revert: %q %v, file %q", msg, err, read(t, e, "settings.json"))
	}
	if again, _ := RevertPending(e); again != "" {
		t.Fatalf("reverted twice: %q", again)
	}

	// Fix again; this time the start is good and confirms it.
	if _, err := Apply(e, "restore:settings.json"); err != nil {
		t.Fatal(err)
	}
	ConfirmPending(e.Dir)
	if msg, _ := RevertPending(e); msg != "" {
		t.Fatalf("a confirmed change was reverted: %q", msg)
	}
	// The owner can still undo it by hand.
	if _, err := Undo(e); err != nil || read(t, e, "settings.json") != broken {
		t.Fatalf("undo: %v, file %q", err, read(t, e, "settings.json"))
	}
	// And undo the undo (the file before the undo was backed up too).
	if _, err := Undo(e); err != nil || read(t, e, "settings.json") != good {
		t.Fatalf("undo the undo: %v, file %q", err, read(t, e, "settings.json"))
	}
}

func TestAsideWithoutGoodCopy(t *testing.T) {
	e := env(t)
	write(t, e, "mcp.json", `{"mcpServers": [`)
	f := find(t, Run(e), "mcp-json")
	if f.Status != Problem || f.Fix == nil || f.Fix.ID != "aside:mcp.json" {
		t.Fatalf("finding %+v", f)
	}
	if _, err := Apply(e, f.Fix.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.Dir, "mcp.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("mcp.json still there")
	}
	if find(t, Run(e), "mcp-json").Status != OK {
		t.Fatal("still a problem after the fix")
	}
	if _, err := Undo(e); err != nil || read(t, e, "mcp.json") != `{"mcpServers": [` {
		t.Fatalf("undo: %v", err)
	}
}

func TestFolderPermissionsFixAndUndo(t *testing.T) {
	e := env(t)
	os.Chmod(e.Dir, 0o755)
	f := find(t, Run(e), "data-folder")
	if f.Status != Warn || f.Fix == nil || f.Fix.ID != "data-perms" {
		t.Fatalf("finding %+v", f)
	}
	if _, err := Apply(e, "data-perms"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(e.Dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("perms %o", st.Mode().Perm())
	}
	if _, err := Undo(e); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(e.Dir); st.Mode().Perm() != 0o755 {
		t.Fatalf("undo perms %o", st.Mode().Perm())
	}
}

func TestOnlyNamedRepairs(t *testing.T) {
	e := env(t)
	for _, id := range []string{"restore:devices.json", "aside:../x", "rm -rf", "restore:secrets.json"} {
		if _, err := Apply(e, id); err == nil {
			t.Errorf("%q was applied", id)
		}
	}
	if bdirs, _ := Changes(e.Dir); len(bdirs) != 0 {
		t.Errorf("refused repairs left backups: %v", bdirs)
	}
}

func TestOtherChecks(t *testing.T) {
	e := env(t)
	write(t, e, "mcp.json", `{"mcpServers":{"a":{"command":"nope"},"b":{"command":"ok"},"c":{"command":"nope","disabled":true},"d":{"url":"https://x"}}}`)
	e.LookPath = func(n string) (string, error) {
		if n == "nope" {
			return "", errors.New("not found")
		}
		return "/bin/" + n, nil
	}
	e.KeySet = func() bool { return false }
	e.FreeBytes = func(string) (uint64, error) { return 100 << 20, nil }
	write(t, e, "gotong.db", "x")
	e.DBCheck = func(string) error { return errors.New("database disk image is malformed") }
	write(t, e, "agents.json", "{")
	fs := Run(e)
	if f := find(t, fs, "mcp-program:a"); f.Status != Warn {
		t.Errorf("missing program: %+v", f)
	}
	if f := find(t, fs, "mcp-program:b"); f.Status != OK {
		t.Errorf("found program: %+v", f)
	}
	for _, f := range fs {
		if f.ID == "mcp-program:c" || f.ID == "mcp-program:d" {
			t.Errorf("checked a disabled or URL server: %+v", f)
		}
	}
	if f := find(t, fs, "openrouter-key"); f.Status != Problem {
		t.Errorf("key: %+v", f)
	}
	if f := find(t, fs, "disk"); f.Status != Problem || !strings.Contains(f.Detail, "100 MB") {
		t.Errorf("disk: %+v", f)
	}
	if f := find(t, fs, "database"); f.Status != Problem || f.Fix != nil {
		t.Errorf("db: %+v", f)
	}
	if f := find(t, fs, "agents-json"); f.Status != Problem || f.Fix == nil || f.Fix.ID != "aside:agents.json" {
		t.Errorf("a broken agents.json stops the start: %+v", f)
	}
	if f := find(t, fs, "backups"); f.Status != Warn {
		t.Errorf("no backups: %+v", f)
	}
	// Local models on: no key needed.
	write(t, e, "settings.json", `{"localModelsUrl":"http://127.0.0.1:11434/v1"}`)
	if f := find(t, Run(e), "openrouter-key"); f.Status != OK {
		t.Errorf("key with local models: %+v", f)
	}
	if Worst(fs) != Problem {
		t.Error("worst")
	}
}

func TestSaveLastGoodSkipsBrokenFiles(t *testing.T) {
	e := env(t)
	write(t, e, "settings.json", `{"maxHops":3}`)
	SaveLastGood(e.Dir)
	write(t, e, "settings.json", `{bad`)
	SaveLastGood(e.Dir)
	b, _ := os.ReadFile(filepath.Join(e.Dir, LastGoodDir, "settings.json"))
	if string(b) != `{"maxHops":3}` {
		t.Fatalf("last good overwritten with a broken file: %q", b)
	}
}

// -undo again and again switches between the two versions.
func TestUndoTheUndo(t *testing.T) {
	e := env(t)
	write(t, e, "mcp.json", `{"mcpServers":{}}`)
	SaveLastGood(e.Dir)
	write(t, e, "mcp.json", `{bad`)
	if _, err := Apply(e, "restore:mcp.json"); err != nil {
		t.Fatal(err)
	}
	ConfirmPending(e.Dir)
	want := []string{`{bad`, `{"mcpServers":{}}`, `{bad`}
	for i, w := range want {
		if _, err := Undo(e); err != nil {
			t.Fatalf("undo %d: %v", i+1, err)
		}
		if got := read(t, e, "mcp.json"); got != w {
			t.Fatalf("undo %d: %q, want %q", i+1, got, w)
		}
	}
}

func TestAgentsFileRestore(t *testing.T) {
	e := env(t)
	write(t, e, "agents.json", `{"agents":[{"handle":"assistant"}]}`)
	SaveLastGood(e.Dir)
	write(t, e, "agents.json", `{"agents":[`)
	f := find(t, Run(e), "agents-json")
	if f.Status != Problem || f.Fix == nil || f.Fix.ID != "restore:agents.json" {
		t.Fatalf("finding %+v", f)
	}
	if _, err := Apply(e, f.Fix.ID); err != nil {
		t.Fatal(err)
	}
	if find(t, Run(e), "agents-json").Status != OK {
		t.Fatal("still broken")
	}
}

func TestUndoFix(t *testing.T) {
	e := env(t)
	if UndoFix(e.Dir) != nil {
		t.Fatal("undo offered with no change")
	}
	write(t, e, "mcp.json", `{bad`)
	if _, err := Apply(e, "aside:mcp.json"); err != nil {
		t.Fatal(err)
	}
	f := UndoFix(e.Dir)
	if f == nil || f.ID != UndoFixID || !strings.Contains(f.Change, "mcp.json") || !strings.Contains(f.Change, "aside:mcp.json") {
		t.Fatalf("undo fix %+v", f)
	}
}

// An MCP server whose program is missing: turn it off in mcp.json, keep
// every other field, undo puts the file back.
func TestMCPOff(t *testing.T) {
	e := env(t)
	e.LookPath = func(n string) (string, error) {
		if n == "gone-tool" {
			return "", errors.New("not found")
		}
		return "/bin/" + n, nil
	}
	before := `{"mcpServers":{"gone":{"command":"gone-tool","args":["-x"],"headers":{"X":"secret:ref"}},"fine":{"command":"ok-tool"}}}`
	write(t, e, "mcp.json", before)
	f := find(t, Run(e), "mcp-program:gone")
	if f.Status != Warn || f.Fix == nil || f.Fix.ID != "mcp-off:gone" {
		t.Fatalf("finding = %+v", f)
	}
	if find(t, Run(e), "mcp-program:fine").Fix != nil {
		t.Error("a working server got a repair")
	}
	if _, err := Apply(e, "mcp-off:gone"); err != nil {
		t.Fatal(err)
	}
	after := read(t, e, "mcp.json")
	for _, want := range []string{`"disabled": true`, `"-x"`, `"secret:ref"`, `"ok-tool"`} {
		if !strings.Contains(after, want) {
			t.Errorf("mcp.json lost %s: %s", want, after)
		}
	}
	if strings.Count(after, "disabled") != 1 {
		t.Errorf("more than one server turned off: %s", after)
	}
	// Off servers are not checked any more.
	for _, f := range Run(e) {
		if f.ID == "mcp-program:gone" {
			t.Error("an off server is still checked")
		}
	}
	if msg, err := Apply(e, "mcp-off:gone"); err != nil || !strings.Contains(msg, "already off") {
		t.Errorf("again: %q %v", msg, err)
	}
	if _, err := Apply(e, "mcp-off:nobody"); err == nil {
		t.Error("a server that isn't there was turned off")
	}
	if _, err := Undo(e); err != nil {
		t.Fatal(err)
	}
	if read(t, e, "mcp.json") != before {
		t.Errorf("undo: %s", read(t, e, "mcp.json"))
	}
}

func TestDevicesAside(t *testing.T) {
	e := env(t)
	write(t, e, "devices.json", "{broken")
	f := find(t, Run(e), "devices-json")
	if f.Status != Problem || f.Fix == nil || f.Fix.ID != "aside:devices.json" || !strings.Contains(f.Fix.Change, "pair again") {
		t.Fatalf("finding = %+v", f)
	}
	if _, err := Apply(e, "aside:devices.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.Dir, "devices.json")); !errors.Is(err, os.ErrNotExist) {
		t.Error("devices.json is still there")
	}
	if Worst(Run(e)) != OK {
		t.Errorf("after: %+v", Run(e))
	}
	if _, err := Apply(e, "restore:devices.json"); err == nil {
		t.Error("devices.json has no good copy to restore")
	}
}

// A broken database: with the server stopped, put back the newest backup
// that passes the quick check; the broken one is kept, undo puts it back.
func TestDBRestore(t *testing.T) {
	e := env(t)
	stopped := httptestDown(t)
	e.HealthURL = stopped
	write(t, e, "gotong.db", "BROKEN")
	write(t, e, "gotong.db-wal", "WAL")
	e.DBCheck = func(path string) error {
		b, _ := os.ReadFile(path)
		if strings.HasPrefix(string(b), "GOOD") {
			return nil
		}
		return errors.New("database disk image is malformed")
	}
	bk := filepath.Join(e.Dir, "backups")
	os.MkdirAll(bk, 0o700)
	put := func(name, body string, age time.Duration) {
		p := filepath.Join(bk, name)
		os.WriteFile(p, []byte(body), 0o600)
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
	}
	put("gotong-old.db", "GOOD old", 48*time.Hour)
	put("gotong-mid.db", "GOOD mid", 24*time.Hour)
	put("gotong-new.db", "BAD newest", time.Hour) // the newest is broken too

	f := find(t, Run(e), "database")
	if f.Status != Problem || f.Fix == nil || f.Fix.ID != "db-restore:gotong-mid.db" {
		t.Fatalf("finding = %+v", f.Fix)
	}
	// A running server: not offered, and refused.
	run := e
	run.HealthURL = ""
	if find(t, Run(run), "database").Fix != nil {
		t.Error("offered while the server runs")
	}
	if _, err := Apply(run, "db-restore:gotong-mid.db"); err == nil || !strings.Contains(err.Error(), "stop the server") {
		t.Errorf("running: %v", err)
	}
	for _, bad := range []string{"db-restore:../gotong.db", "db-restore:gotong-new.db", "db-restore:other.db"} {
		if _, err := Apply(e, bad); err == nil {
			t.Errorf("%s was applied", bad)
		}
	}
	if _, err := Apply(e, "db-restore:gotong-mid.db"); err != nil {
		t.Fatal(err)
	}
	if read(t, e, "gotong.db") != "GOOD mid" {
		t.Errorf("db = %q", read(t, e, "gotong.db"))
	}
	if _, err := os.Stat(filepath.Join(e.Dir, "gotong.db-wal")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the old WAL file stayed (it belongs to the broken database)")
	}
	if find(t, Run(e), "database").Status != OK {
		t.Error("still broken after the restore")
	}
	if _, err := Undo(e); err != nil {
		t.Fatal(err)
	}
	if read(t, e, "gotong.db") != "BROKEN" || read(t, e, "gotong.db-wal") != "WAL" {
		t.Error("undo didn't put the broken database back")
	}
}

// httptestDown is an address where no server answers.
func httptestDown(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return "http://" + addr + "/healthz"
}
