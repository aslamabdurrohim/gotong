package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/store/storetest"
)

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gotong.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.UnixMilli(1_700_000_000_000)

	ch := store.Channel{ID: "c1", Kind: store.KindChannel, Name: "main", DefaultAgent: "assistant", CreatedAt: t0}
	if err := db.CreateChannel(ctx, ch); err != nil {
		t.Fatal(err)
	}
	add := func(id, root string, at int) {
		t.Helper()
		err := db.AddMessage(ctx, store.Message{ID: id, ChannelID: "c1", ThreadRootID: root, AuthorType: "user",
			Author: "you", Text: id, Status: "done", CreatedAt: t0.Add(time.Duration(at) * time.Second)})
		if err != nil {
			t.Fatal(err)
		}
	}
	add("m1", "", 1)
	add("m2", "", 2)
	add("r1", "m1", 3)
	add("r2", "m1", 4)
	add("m3", "", 5)

	msgs, err := db.ListMessages(ctx, "c1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m2" || msgs[1].ID != "m3" {
		t.Fatalf("limit 2 = %+v", msgs)
	}
	all, _ := db.ListMessages(ctx, "c1", 0)
	if len(all) != 3 || all[0].ID != "m1" || all[0].ReplyCount != 2 {
		t.Fatalf("all = %+v", all)
	}
	thread, err := db.ListThread(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(thread) != 3 || thread[0].ID != "m1" || thread[2].ID != "r2" {
		t.Fatalf("thread = %+v", thread)
	}
	if _, err := db.ListThread(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing thread err = %v", err)
	}
	if _, err := db.GetChannel(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing channel err = %v", err)
	}
	db.Close()

	// Reopen: data survives and migrations don't run twice.
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.GetChannel(ctx, "c1")
	if err != nil || got.DefaultAgent != "assistant" || !got.CreatedAt.Equal(t0) {
		t.Fatalf("reopened channel = %+v, %v", got, err)
	}
	if m, _ := db.GetMessage(ctx, "r1"); m.ThreadRootID != "m1" {
		t.Errorf("reopened message = %+v", m)
	}
}

func TestAgents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db.SaveAgent(ctx, agent.Agent{Handle: "b", Model: "m1"})
	db.SaveAgent(ctx, agent.Agent{Handle: "a", Model: "m2", ToolPolicy: map[string]string{"x__y": "deny"}})
	db.SaveAgent(ctx, agent.Agent{Handle: "b", Model: "m3"}) // update keeps position
	as, err := db.ListAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(as) != 2 || as[0].Handle != "b" || as[0].Model != "m3" || as[1].ToolPolicy["x__y"] != "deny" {
		t.Fatalf("agents = %+v", as)
	}
	if err := db.DeleteAgent(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAgent(ctx, "b"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second delete err = %v", err)
	}
	db.Close()
	db, _ = Open(path)
	defer db.Close()
	as, _ = db.ListAgents(ctx)
	if len(as) != 1 || as[0].Handle != "a" {
		t.Errorf("after reopen = %+v", as)
	}
}

func TestBackupAndCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "src.db")
	db, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	ch := store.Channel{ID: "c1", Kind: store.KindChannel, Name: "main", CreatedAt: time.Now()}
	if err := db.CreateChannel(ctx, ch); err != nil {
		t.Fatal(err)
	}
	// Copy while src is still open (its WAL may hold the channel).
	for _, step := range []struct {
		name string
		do   func(dst string) error
	}{
		{"BackupTo", db.BackupTo},
		{"CopyFile", func(dst string) error { return CopyFile(src, dst) }},
	} {
		dst := filepath.Join(dir, step.name+".db")
		if err := step.do(dst); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		cp, err := Open(dst)
		if err != nil {
			t.Fatal(err)
		}
		chs, err := cp.ListChannels(ctx)
		cp.Close()
		if err != nil || len(chs) != 1 || chs[0].Name != "main" {
			t.Fatalf("%s: channels %+v (%v)", step.name, chs, err)
		}
		if err := step.do(dst); err == nil {
			t.Fatalf("%s: overwrote an existing file", step.name)
		}
	}
	db.Close()
	if err := CopyFile(filepath.Join(dir, "missing.db"), filepath.Join(dir, "x.db")); err == nil {
		t.Fatal("copied a missing file")
	}
}

func TestSkills(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	sk := store.Skill{ID: "s1", Name: "notes", Description: "d", Instructions: "i", CreatedAt: time.Now()}
	if err := db.SaveSkill(ctx, sk); err != nil {
		t.Fatal(err)
	}
	sk.Instructions = "changed"
	db.SaveSkill(ctx, sk)
	db.Close()
	db, _ = Open(filepath.Join(dir, "gotong.db")) // survives a restart
	defer db.Close()
	all, err := db.ListSkills(ctx)
	if err != nil || len(all) != 1 || all[0].Instructions != "changed" {
		t.Fatalf("skills %+v (%v)", all, err)
	}
	if err := db.DeleteSkill(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSkill(ctx, "s1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

// Migration 10 lets an existing @assistant build agents, once, and only
// @assistant.
func TestMigration10_AssistantBuilds(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gotong.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"assistant", "dev"} {
		if err := db.SaveAgent(ctx, agent.Agent{Handle: h, Model: "M"}); err != nil {
			t.Fatal(err)
		}
	}
	// Pretend the database is from before migration 10.
	// Later migrations that add columns can't run twice: undo them first.
	for _, q := range append(undoAfter14, "ALTER TABLE messages DROP COLUMN stop_limit", "ALTER TABLE messages DROP COLUMN files", "DROP TABLE files", "ALTER TABLE messages DROP COLUMN edited_at") {
		if _, err := db.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec("PRAGMA user_version = 9"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	as, err := db.ListAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range as {
		if a.CanBuildAgents != (a.Handle == "assistant") {
			t.Errorf("@%s canBuildAgents = %v", a.Handle, a.CanBuildAgents)
		}
	}
}

// An update that changes the database copies it first; an older Gotong
// refuses a newer database.
func TestUpgradeBackupAndNewerDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "gotong.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "backups")); len(entries) != 0 {
		t.Errorf("a new database was backed up: %d files", len(entries))
	}
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()})
	db.AddMessage(ctx, store.Message{ID: "m", ChannelID: "c", AuthorType: "user", Author: "you", Text: "keep me", Status: "done", CreatedAt: time.Now()})
	// Pretend it is from before the last migration, five times: each
	// upgrade makes a copy, and only the newest KeepUpgradeBackups stay.
	for i := 0; i < KeepUpgradeBackups+2; i++ {
		for _, q := range undoLast {
			if _, err := db.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)-1)); err != nil {
			t.Fatal(err)
		}
		db.Close()
		time.Sleep(5 * time.Millisecond) // different modification times
		if db, err = Open(path); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	if len(entries) != KeepUpgradeBackups {
		t.Fatalf("backups = %d, want %d", len(entries), KeepUpgradeBackups)
	}
	name := entries[0].Name()
	want := fmt.Sprintf("before-upgrade-%d-to-%d-", len(migrations)-1, len(migrations))
	if !strings.HasPrefix(name, want) {
		t.Errorf("backup name %q, want prefix %q", name, want)
	}
	// The copy is the database before the upgrade, with the data.
	if v, _ := SchemaVersion(filepath.Join(dir, "backups", name)); v != len(migrations)-1 {
		t.Errorf("backup version = %d", v)
	}
	old, err := Open(filepath.Join(dir, "backups", name)) // (opening it upgrades this copy; that's fine here)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := old.GetMessage(ctx, "m"); err != nil || m.Text != "keep me" {
		t.Errorf("backup data: %+v %v", m, err)
	}
	old.Close()

	// A database from a newer Gotong is refused, unchanged.
	if _, err := db.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, err = Open(path)
	var newer *NewerDatabaseError
	if !errors.As(err, &newer) || newer.Have != len(migrations)+1 {
		t.Fatalf("newer database: %v", err)
	}
	if v, _ := SchemaVersion(path); v != len(migrations)+1 {
		t.Errorf("version changed to %d", v)
	}
}

// undoLast undoes the last migration (25: it only changes data), so a test
// can run it again.
var undoLast = []string{}

// undo24 undoes migration 24.
var undo24 = []string{"ALTER TABLE channels DROP COLUMN members", "ALTER TABLE messages DROP COLUMN not_member"}

// undo23 undoes migration 23.
var undo23 = []string{
	"DROP INDEX runs_message",
	"ALTER TABLE messages DROP COLUMN cost_usd", "ALTER TABLE messages DROP COLUMN model",
	"ALTER TABLE messages DROP COLUMN steps", "ALTER TABLE messages DROP COLUMN pause",
}

// undo22 undoes migration 22.
var undo22 = []string{"DROP TABLE timers"}

// undo21 undoes migration 21.
var undo21 = []string{"DROP INDEX messages_saved", "ALTER TABLE messages DROP COLUMN saved_at"}

// undo20 undoes migration 20.
var undo20 = []string{"DROP TABLE skill_files"}

// undo19 undoes migration 19.
var undo19 = []string{"ALTER TABLE channels DROP COLUMN read_at"}

// undo18 undoes migration 18.
var undo18 = []string{"DROP TABLE tasks", "ALTER TABLE channels DROP COLUMN project"}

// undo17 undoes migration 17.
var undo17 = []string{
	"DROP INDEX runs_agent",
	"ALTER TABLE runs DROP COLUMN error", "ALTER TABLE runs DROP COLUMN stop_limit", "ALTER TABLE runs DROP COLUMN steps",
	"ALTER TABLE runs DROP COLUMN message_id", "ALTER TABLE runs DROP COLUMN thread_root_id",
}

// undoAfter14 undoes migrations 15 to 22.
var undoAfter14 = append(append(append(append(append(append(append(append(append(append([]string(nil), undoLast...), undo24...), undo23...), undo22...), undo21...), undo20...), undo19...), undo18...), undo17...),
	"DROP INDEX messages_pinned", "ALTER TABLE messages DROP COLUMN pinned_at", "ALTER TABLE messages DROP COLUMN reactions")

func TestUnreadCounts(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	for _, id := range []string{"c", "d"} {
		if err := db.CreateChannel(ctx, store.Channel{ID: id, Kind: store.KindChannel, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, ch, authorType, root, status string, at time.Time) {
		if err := db.AddMessage(ctx, store.Message{ID: id, ChannelID: ch, ThreadRootID: root, AuthorType: authorType, Author: "x", Text: "t", Status: status, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	add("u1", "c", "user", "", "done", now.Add(time.Second))
	add("a1", "c", "agent", "", "done", now.Add(2*time.Second))
	add("a2", "c", "agent", "u1", "done", now.Add(3*time.Second)) // a thread reply counts too
	add("a3", "c", "agent", "", store.StatusDeleted, now.Add(4*time.Second))
	add("a4", "d", "agent", "", "done", now.Add(5*time.Second))
	got, err := db.UnreadCounts(ctx)
	if err != nil || got["c"] != 2 || got["d"] != 1 || len(got) != 2 {
		t.Fatalf("unread = %v, %v", got, err)
	}
	if l, err := db.ListUnread(ctx, 1); err != nil || len(l) != 2 || l[0].ID != "a2" || l[1].ID != "a4" {
		t.Errorf("unread, 1 per channel = %+v %v", l, err)
	}
	if l, _ := db.ListUnread(ctx, 10); len(l) != 3 || l[0].ID != "a1" || l[1].ID != "a2" {
		t.Errorf("unread = %+v", l)
	}
	if err := db.MarkRead(ctx, "c", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	db.MarkRead(ctx, "c", now) // never moves back
	if got, _ := db.UnreadCounts(ctx); got["c"] != 1 {
		t.Errorf("after reading up to a1: %v", got)
	}
	db.MarkRead(ctx, "c", now.Add(time.Minute))
	if got, _ := db.UnreadCounts(ctx); got["c"] != 0 || got["d"] != 1 {
		t.Errorf("after reading all of c: %v", got)
	}
	if err := db.MarkRead(ctx, "nope", now); err == nil {
		t.Error("no error for an unknown channel")
	}

	// An upgraded database starts with every channel read.
	for _, q := range undo19 {
		if _, err := db.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec(migrations[18]); err != nil { // 19: read_at
		t.Fatal(err)
	}
	if got, _ := db.UnreadCounts(ctx); len(got) != 0 {
		t.Errorf("after the upgrade: %v", got)
	}
}

// Migration 23: agent replies keep their cost, model and steps (older ones
// get them from their run), and a message can carry a Pause.
func TestMessageCostAndPause(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gotong.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	pause := &store.Pause{By: store.PauseSteps, Spent: 8, Cap: 8, Cost: 0.04, Agent: "a"}
	if err := db.AddMessage(ctx, store.Message{ID: "new", ChannelID: "c", AuthorType: "agent", Author: "a", Text: "x", Status: "done",
		CreatedAt: now, CostUSD: 0.04, Model: "m/x", Steps: 8, Limit: "steps", Pause: pause}); err != nil {
		t.Fatal(err)
	}
	m, err := db.GetMessage(ctx, "new")
	if err != nil || m.CostUSD != 0.04 || m.Model != "m/x" || m.Steps != 8 || m.Pause == nil || *m.Pause != *pause {
		t.Fatalf("read back = %+v (%v)", m, err)
	}

	// An older reply, written before migration 23, gets its run's numbers.
	db.AddMessage(ctx, store.Message{ID: "old", ChannelID: "c", AuthorType: "agent", Author: "a", Text: "y", Status: "done", CreatedAt: now})
	db.AddRun(ctx, store.Run{ID: "r", Agent: "a", ChannelID: "c", Model: "m/y", Status: "done", CostUSD: 0.5, Steps: 3,
		StartedAt: now, FinishedAt: now, MessageID: "old"})
	for _, q := range append(append([]string(nil), undo24...), undo23...) {
		if _, err := db.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)-3)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, err = db.GetMessage(ctx, "old")
	if err != nil || m.CostUSD != 0.5 || m.Model != "m/y" || m.Steps != 3 || m.Pause != nil {
		t.Errorf("old reply after the upgrade = %+v (%v)", m, err)
	}
}

func TestChannelMembersAndNotMember(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gotong.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []store.Channel{
		{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now},
		{ID: "quiet", Kind: store.KindChannel, Name: "quiet", CreatedAt: now},
		{ID: "dm_a", Kind: store.KindDM, Name: "a", DMAgent: "a", CreatedAt: now},
	} {
		if err := db.CreateChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, ch, kind, author string) {
		if err := db.AddMessage(ctx, store.Message{ID: id, ChannelID: ch, AuthorType: kind, Author: author, Text: "x", Status: "done", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	add("1", "c", "agent", "zed")
	add("2", "c", "agent", "amy")
	add("3", "c", "agent", "zed")
	add("4", "c", "user", "you")
	add("5", "dm_a", "agent", "a")

	// A scheduled task whose agent never replied in its channel (25).
	if err := db.SaveRoutine(ctx, store.Routine{ID: "r1", Name: "Daily", Agent: "bob", ChannelID: "quiet", Prompt: "p", Schedule: "daily 09:00", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveRoutine(ctx, store.Routine{ID: "r2", Name: "Also", Agent: "amy", ChannelID: "c", Prompt: "p", Schedule: "daily 09:00", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	// Before migration 24: existing channels get the agents that replied,
	// and (25) the agents of their scheduled tasks.
	for _, q := range undo24 {
		if _, err := db.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)-2)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	want := map[string]string{"c": "[amy zed]", "quiet": "[bob]", "dm_a": "[]"}
	for id, w := range want {
		c, err := db.GetChannel(ctx, id)
		if err != nil || fmt.Sprint(c.Members) != w {
			t.Errorf("%s members = %v (%v), want %s", id, c.Members, err, w)
		}
	}

	if err := db.SetChannelMembers(ctx, "quiet", []string{"amy"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetChannel(ctx, "quiet"); fmt.Sprint(c.Members) != "[amy]" {
		t.Errorf("after set = %v", c.Members)
	}
	if err := db.SetChannelMembers(ctx, "nope", nil); err == nil {
		t.Error("unknown channel: no error")
	}
	if err := db.CreateChannel(ctx, store.Channel{ID: "n", Kind: store.KindChannel, Name: "n", CreatedAt: now, Members: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetChannel(ctx, "n"); fmt.Sprint(c.Members) != "[b]" {
		t.Errorf("created with = %v", c.Members)
	}

	nm := &store.NotMember{Agents: []string{"b"}, By: "amy"}
	if err := db.AddMessage(ctx, store.Message{ID: "n1", ChannelID: "c", AuthorType: "system", Author: "gotong", Text: "t", Status: "done", CreatedAt: now, NotMember: nm}); err != nil {
		t.Fatal(err)
	}
	if m, _ := db.GetMessage(ctx, "n1"); m.NotMember == nil || fmt.Sprint(*m.NotMember) != fmt.Sprint(*nm) {
		t.Errorf("notice = %+v", m.NotMember)
	}
	if err := db.SetNotMember(ctx, "n1", &store.NotMember{Agents: []string{"b"}, By: "amy", Answer: "added"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := db.GetMessage(ctx, "n1"); m.NotMember == nil || m.NotMember.Answer != "added" {
		t.Errorf("answered notice = %+v", m.NotMember)
	}
	if m, _ := db.GetMessage(ctx, "4"); m.NotMember != nil {
		t.Errorf("plain message has %+v", m.NotMember)
	}
}

// TestStore runs the cases every store must pass (core/store/storetest).
func TestStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store {
		db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	})
}

// A slow read (rows still open) doesn't make a write wait, and the readers
// can't write.
func TestReadersDontBlockWrites(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.UnixMilli(1_700_000_000_000)
	if err := db.CreateChannel(ctx, store.Channel{ID: "c1", Kind: store.KindChannel, Name: "main", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.rd.QueryContext(ctx, "SELECT id FROM channels")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rows.Next() // the read is still going
	done := make(chan error, 1)
	go func() {
		done <- db.AddMessage(ctx, store.Message{ID: "m1", ChannelID: "c1", AuthorType: "user", Author: "you", Text: "hi", CreatedAt: now})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the write waited for the read")
	}
	if m, err := db.GetMessage(ctx, "m1"); err != nil || m.Text != "hi" {
		t.Fatalf("a reader doesn't see the write: %+v, %v", m, err)
	}
	if _, err := db.rd.ExecContext(ctx, "DELETE FROM messages"); err == nil {
		t.Fatal("a reader could write")
	}
}
