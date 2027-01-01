package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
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

func TestMessageNeedsChannel(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.AddMessage(context.Background(), store.Message{ID: "m", ChannelID: "missing", AuthorType: "user", Author: "you", Text: "x", Status: "done"})
	if err == nil {
		t.Error("expected a foreign key error")
	}
}

func TestChannelsKeepInsertOrder(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now()
	for _, c := range []store.Channel{
		{ID: "main", Kind: store.KindChannel, Name: "main", CreatedAt: now},
		{ID: "dm-assistant", Kind: store.KindDM, Name: "assistant", DMAgent: "assistant", CreatedAt: now},
	} {
		if err := db.CreateChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	chs, _ := db.ListChannels(ctx)
	if len(chs) != 2 || chs[0].ID != "main" {
		t.Errorf("order = %+v", chs)
	}
}

func TestEmptyListsAreNotNil(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	chs, _ := db.ListChannels(ctx)
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()})
	msgs, _ := db.ListMessages(ctx, "c", 10)
	if chs == nil || msgs == nil {
		t.Errorf("channels nil=%v messages nil=%v", chs == nil, msgs == nil)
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

func TestSearchUsageNotes(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	for i, text := range []string{"Budget for the Jakarta office", "lunch plans", `weird "quotes" AND (stuff)`} {
		db.AddMessage(ctx, store.Message{ID: fmt.Sprint("m", i), ChannelID: "c", AuthorType: "user", Author: "you",
			Text: text, Status: "done", CreatedAt: now.Add(time.Duration(i) * time.Second)})
	}
	hits, err := db.Search(ctx, "jak budg", 10) // prefix match, all words
	if err != nil || len(hits) != 1 || hits[0].ID != "m0" {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if hits, err := db.Search(ctx, `"quotes" AND (`, 10); err != nil || len(hits) != 1 {
		t.Errorf("special characters: %+v, %v", hits, err)
	}
	if hits, _ := db.Search(ctx, "   ", 10); hits == nil || len(hits) != 0 {
		t.Errorf("empty query = %#v", hits)
	}

	db.AddRun(ctx, store.Run{ID: "r1", Agent: "a", Model: "m", PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.01, StartedAt: now, FinishedAt: now})
	db.AddRun(ctx, store.Run{ID: "r2", Agent: "a", Model: "m", PromptTokens: 1, CompletionTokens: 1, CostUSD: 0.02, StartedAt: now, FinishedAt: now})
	db.AddRun(ctx, store.Run{ID: "r3", Agent: "b", Model: "m", CostUSD: 1, StartedAt: now.Add(-48 * time.Hour), FinishedAt: now})
	u, err := db.UsageSince(ctx, now.Add(-time.Hour))
	if err != nil || len(u) != 1 || u[0].Runs != 2 || u[0].Tokens != 17 || u[0].CostUSD < 0.0299 {
		t.Fatalf("usage = %+v, %v", u, err)
	}

	db.AddNote(ctx, store.Note{ID: "n1", Agent: "a", Text: "likes tea", CreatedAt: now})
	db.AddNote(ctx, store.Note{ID: "n2", Agent: "b", Text: "x", CreatedAt: now})
	if err := db.DeleteNote(ctx, "a", "n2"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting another agent's note: %v", err)
	}
	ns, _ := db.ListNotes(ctx, "a")
	if len(ns) != 1 || ns[0].Text != "likes tea" {
		t.Errorf("notes = %+v", ns)
	}
}

func TestRoutinesAndDocuments(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	r := store.Routine{ID: "r1", Name: "brief", Agent: "a", ChannelID: "main", Prompt: "hi", Schedule: "daily 08:00", Enabled: true, NextRun: now, CreatedAt: now}
	db.SaveRoutine(ctx, r)
	r.Enabled = false
	db.SaveRoutine(ctx, r)
	rs, _ := db.ListRoutines(ctx)
	if len(rs) != 1 || rs[0].Enabled || !rs[0].NextRun.Equal(now) {
		t.Fatalf("routines = %+v", rs)
	}
	if err := db.DeleteRoutine(ctx, "r1"); err != nil {
		t.Fatal(err)
	}

	db.AddDocument(ctx, store.Document{ID: "d1", Agent: "a", Name: "prices.md", Size: 40, CreatedAt: now},
		[]string{"Coffee costs 25000 rupiah", "Tea costs 15000 rupiah"})
	db.AddDocument(ctx, store.Document{ID: "d2", Agent: "b", Name: "other.md", CreatedAt: now}, []string{"Coffee is for b"})
	hits, err := db.SearchDocuments(ctx, "a", "coffee", 5)
	if err != nil || len(hits) != 1 || hits[0].Name != "prices.md" || !strings.Contains(hits[0].Text, "25000") {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	// A question in full words finds the right chunk first.
	hits, err = db.SearchDocuments(ctx, "a", "what is the price of tea?", 5)
	if err != nil || len(hits) == 0 || !strings.Contains(hits[0].Text, "Tea") {
		t.Fatalf("sentence query: hits = %+v, %v", hits, err)
	}
	if hits, err := db.SearchDocuments(ctx, "a", `"AND OR NEAR( * ^`, 5); err != nil {
		t.Fatalf("FTS syntax leaked into the query: %v (%v)", err, hits)
	}
	docs, _ := db.ListDocuments(ctx, "a")
	if len(docs) != 1 || docs[0].Chunks != 2 {
		t.Errorf("docs = %+v", docs)
	}
	db.DeleteDocument(ctx, "d1")
	if hits, _ := db.SearchDocuments(ctx, "a", "coffee", 5); len(hits) != 0 {
		t.Errorf("chunks left after delete: %+v", hits)
	}
}

func TestSetDefaultAgent(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.CreateChannel(ctx, store.Channel{ID: "c1", Kind: store.KindChannel, Name: "x", DefaultAgent: "a", CreatedAt: time.Now()})
	if err := db.SetDefaultAgent(ctx, "c1", ""); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetChannel(ctx, "c1"); c.DefaultAgent != "" {
		t.Fatalf("default = %q", c.DefaultAgent)
	}
	if err := db.SetDefaultAgent(ctx, "nope", "a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing channel: %v", err)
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

// An agent reply keeps its tool calls; other messages have none.
func TestMessageToolLog(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	steps := []store.ToolStep{
		{Tool: "gotools__go_test", Args: "{}", Result: "ok  demo 0.1s"},
		{Tool: "files__write_file", Args: `{"path":"a.go"}`, Result: "denied", Failed: true},
	}
	db.AddMessage(ctx, store.Message{ID: "u", ChannelID: "c", AuthorType: "user", Author: "you", Text: "go", Status: "done", CreatedAt: time.Now()})
	if err := db.AddMessage(ctx, store.Message{ID: "a", ChannelID: "c", AuthorType: "agent", Author: "dev", Text: "done", Status: "done",
		CreatedAt: time.Now().Add(time.Second), Tools: steps, Limit: "cost"}); err != nil {
		t.Fatal(err)
	}
	msgs, err := db.ListMessages(ctx, "c", 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("list: %v %d", err, len(msgs))
	}
	if msgs[0].Tools != nil {
		t.Errorf("user message tools = %+v", msgs[0].Tools)
	}
	if len(msgs[1].Tools) != 2 || !reflect.DeepEqual(msgs[1].Tools[1], steps[1]) {
		t.Errorf("agent tools = %+v", msgs[1].Tools)
	}
	if m, _ := db.GetMessage(ctx, "a"); len(m.Tools) != 2 || m.Limit != "cost" {
		t.Errorf("get: %+v %q", m.Tools, m.Limit)
	}
	if msgs[1].Limit != "cost" || msgs[0].Limit != "" {
		t.Errorf("limits = %q %q", msgs[0].Limit, msgs[1].Limit)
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

func TestSummaries(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.GetSummary(ctx, "main"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing summary: %v", err)
	}
	at := time.UnixMilli(1_700_000_000_000)
	for _, text := range []string{"- first", "- second"} {
		if err := db.SaveSummary(ctx, store.Summary{Key: "main", Text: text, UpToID: "m9", UpToAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.GetSummary(ctx, "main")
	if err != nil || got.Text != "- second" || got.UpToID != "m9" || !got.UpToAt.Equal(at) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestMessageFiles(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	f := store.File{FileRef: store.FileRef{ID: "file_1", Name: "photo.png", Type: "image/png", Size: 3}, Data: []byte{1, 0, 2}, CreatedAt: time.Now()}
	if err := db.AddFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetFile(ctx, "file_1")
	if err != nil || got.Name != "photo.png" || string(got.Data) != string(f.Data) || got.Size != 3 {
		t.Fatalf("GetFile = %+v, %v", got, err)
	}
	if _, err := db.GetFile(ctx, "nope"); err != store.ErrNotFound {
		t.Errorf("missing file: %v", err)
	}
	if err := db.AddMessage(ctx, store.Message{ID: "m", ChannelID: "c", AuthorType: "user", Author: "you", Status: "done",
		CreatedAt: time.Now(), Files: []store.FileRef{f.FileRef}}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := db.ListMessages(ctx, "c", 10)
	if len(msgs) != 1 || len(msgs[0].Files) != 1 || msgs[0].Files[0] != f.FileRef || msgs[0].Text != "" {
		t.Errorf("list = %+v", msgs)
	}
	if m, _ := db.GetMessage(ctx, "m"); len(m.Files) != 1 {
		t.Errorf("get = %+v", m.Files)
	}
}

func TestEditAndDeleteMessage(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()})
	f := store.File{FileRef: store.FileRef{ID: "file_1", Name: "a.png", Type: "image/png", Size: 1}, Data: []byte{1}, CreatedAt: time.Now()}
	db.AddFile(ctx, f)
	db.AddMessage(ctx, store.Message{ID: "m", ChannelID: "c", AuthorType: "user", Author: "you", Text: "pineapple pizza", Status: "done",
		CreatedAt: time.Now(), Files: []store.FileRef{f.FileRef}})
	at := time.Now()
	if err := db.EditMessage(ctx, "m", "mango salad", at); err != nil {
		t.Fatal(err)
	}
	m, _ := db.GetMessage(ctx, "m")
	if m.Text != "mango salad" || m.EditedAt == nil || m.EditedAt.UnixMilli() != at.UnixMilli() {
		t.Errorf("edited = %+v", m)
	}
	if hits, _ := db.Search(ctx, "pineapple", 10); len(hits) != 0 {
		t.Errorf("search finds the old text: %+v", hits)
	}
	if hits, _ := db.Search(ctx, "mango", 10); len(hits) != 1 {
		t.Errorf("search misses the new text: %+v", hits)
	}
	if err := db.EditMessage(ctx, "nope", "x", at); err != store.ErrNotFound {
		t.Errorf("edit missing: %v", err)
	}
	if err := db.DeleteFile(ctx, "file_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetFile(ctx, "file_1"); err != store.ErrNotFound {
		t.Errorf("file still there: %v", err)
	}
	if err := db.DeleteMessage(ctx, "m"); err != nil {
		t.Fatal(err)
	}
	m, _ = db.GetMessage(ctx, "m")
	if m.Text != "" || len(m.Files) != 0 || m.Status != store.StatusDeleted {
		t.Errorf("deleted = %+v", m)
	}
	if hits, _ := db.Search(ctx, "mango", 10); len(hits) != 0 {
		t.Errorf("search finds a deleted message: %+v", hits)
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

func TestDeleteUnsentFiles(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()})
	old := time.Now().Add(-48 * time.Hour)
	add := func(id string, at time.Time) store.FileRef {
		f := store.File{FileRef: store.FileRef{ID: id, Name: id + ".txt", Type: "text/plain", Size: 1}, Data: []byte("x"), CreatedAt: at}
		if err := db.AddFile(ctx, f); err != nil {
			t.Fatal(err)
		}
		return f.FileRef
	}
	sent := add("file_sent", old)
	add("file_old", old)
	add("file_new", time.Now())
	add("file_sen", old) // a prefix of another file's id: still unsent
	shot := add("file_shot", old)
	db.AddMessage(ctx, store.Message{ID: "m", ChannelID: "c", AuthorType: "user", Author: "you", Status: "done", CreatedAt: time.Now(), Files: []store.FileRef{sent}})
	// A picture a tool returned, kept on the reply's tool step.
	db.AddMessage(ctx, store.Message{ID: "r", ChannelID: "c", AuthorType: "agent", Author: "assistant", Status: "done", CreatedAt: time.Now(),
		Tools: []store.ToolStep{{Tool: "browser__browser_take_screenshot", Files: []store.FileRef{shot}}}})
	n, err := db.DeleteUnsentFiles(ctx, time.Now().Add(-24*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	for id, want := range map[string]bool{"file_sent": true, "file_new": true, "file_old": false, "file_sen": false, "file_shot": true} {
		if _, err := db.GetFile(ctx, id); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", id, err == nil, want)
		}
	}
}

func TestDeleteChannel(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	for _, id := range []string{"gone", "kept"} {
		if err := db.CreateChannel(ctx, store.Channel{ID: id, Kind: store.KindChannel, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	file := func(id string) store.FileRef {
		f := store.File{FileRef: store.FileRef{ID: id, Name: id + ".txt", Type: "text/plain", Size: 1}, Data: []byte("x"), CreatedAt: now}
		if err := db.AddFile(ctx, f); err != nil {
			t.Fatal(err)
		}
		return f.FileRef
	}
	msg := func(id, ch, root string, files ...store.FileRef) {
		m := store.Message{ID: id, ChannelID: ch, ThreadRootID: root, AuthorType: "user", Author: "you", Text: "word " + id,
			Status: "done", CreatedAt: now, Files: files}
		if err := db.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	msg("m1", "gone", "", file("file_a"), file("file_b"))
	msg("m2", "gone", "m1")
	msg("m3", "kept", "", file("file_c"))
	for _, k := range []string{"gone", "thread:m1", "kept"} {
		if err := db.SaveSummary(ctx, store.Summary{Key: k, Text: "s", UpToID: "m1", UpToAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	db.AddAsk(ctx, store.Ask{ID: "m2", ChannelID: "gone", Agent: "a", Text: "?", CreatedAt: now})
	db.AddAsk(ctx, store.Ask{ID: "m3", ChannelID: "kept", Agent: "a", Text: "?", CreatedAt: now})

	if err := db.SetChannelArchived(ctx, "gone", true); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetChannel(ctx, "gone"); !c.Archived {
		t.Error("not archived")
	}
	if err := db.DeleteChannel(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetChannel(ctx, "gone"); err != store.ErrNotFound {
		t.Errorf("channel: %v", err)
	}
	for id, want := range map[string]bool{"m1": false, "m2": false, "m3": true} {
		if _, err := db.GetMessage(ctx, id); (err == nil) != want {
			t.Errorf("message %s kept = %v", id, err == nil)
		}
	}
	for id, want := range map[string]bool{"file_a": false, "file_b": false, "file_c": true} {
		if _, err := db.GetFile(ctx, id); (err == nil) != want {
			t.Errorf("%s kept = %v", id, err == nil)
		}
	}
	for k, want := range map[string]bool{"gone": false, "thread:m1": false, "kept": true} {
		if _, err := db.GetSummary(ctx, k); (err == nil) != want {
			t.Errorf("summary %s kept = %v", k, err == nil)
		}
	}
	if asks, _ := db.ListAsks(ctx); len(asks) != 1 || asks[0].ChannelID != "kept" {
		t.Errorf("asks = %+v", asks)
	}
	if found, _ := db.Search(ctx, "word", 10); len(found) != 1 {
		t.Errorf("search finds %d messages, want 1", len(found))
	}
	if err := db.DeleteChannel(ctx, "gone"); err != store.ErrNotFound {
		t.Errorf("second delete: %v", err)
	}
}

func TestReactionsAndPins(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	for _, id := range []string{"m1", "m2"} {
		if err := db.AddMessage(ctx, store.Message{ID: id, ChannelID: "c", AuthorType: "user", Author: "you", Text: id, Status: "done", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetReactions(ctx, "m1", []string{"👍", "🎉"}); err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Minute)
	db.SetPinned(ctx, "m2", &now)
	db.SetPinned(ctx, "m1", &later)
	m, _ := db.GetMessage(ctx, "m1")
	if strings.Join(m.Reactions, "") != "👍🎉" || m.PinnedAt == nil {
		t.Errorf("m1 = %+v", m)
	}
	pins, _ := db.ListPinned(ctx, "c")
	if len(pins) != 2 || pins[0].ID != "m2" {
		t.Errorf("pins = %+v", pins)
	}
	db.SetPinned(ctx, "m2", nil)
	db.SetReactions(ctx, "m1", nil)
	m, _ = db.GetMessage(ctx, "m1")
	if len(m.Reactions) != 0 {
		t.Errorf("reactions after clearing: %v", m.Reactions)
	}
	if err := db.DeleteMessage(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if pins, _ := db.ListPinned(ctx, "c"); len(pins) != 0 {
		t.Errorf("a deleted message stays pinned: %+v", pins)
	}
	if err := db.SetReactions(ctx, "nope", []string{"👍"}); err == nil {
		t.Error("no error for an unknown message")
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

func TestFileInChannel(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	db.CreateChannel(ctx, store.Channel{ID: "d", Kind: store.KindChannel, Name: "d", CreatedAt: now})
	db.AddFile(ctx, store.File{FileRef: store.FileRef{ID: "file_1", Name: "a.md", Type: "text/markdown", Size: 1}, Data: []byte("a"), CreatedAt: now})
	if err := db.AddMessage(ctx, store.Message{ID: "m1", ChannelID: "c", AuthorType: "user", Author: "you", Status: "done", CreatedAt: now,
		Files: []store.FileRef{{ID: "file_1", Name: "a.md", Type: "text/markdown", Size: 1}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ch, id string
		want   bool
	}{{"c", "file_1", true}, {"d", "file_1", false}, {"c", "file_12", false}, {"c", "file_", false}} {
		if got, err := db.FileInChannel(ctx, c.ch, c.id); err != nil || got != c.want {
			t.Errorf("%s/%s = %v, %v", c.ch, c.id, got, err)
		}
	}
}

func TestTasksAndChannelProject(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Truncate(time.Millisecond)
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	if err := db.SetChannelProject(ctx, "c", "app"); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetChannel(ctx, "c"); c.Project != "app" {
		t.Errorf("project = %q", c.Project)
	}
	if err := db.SetChannelProject(ctx, "nope", "app"); err == nil {
		t.Error("unknown channel")
	}
	if _, err := db.GetTask(ctx, "m1"); err != store.ErrNotFound {
		t.Errorf("no task: %v", err)
	}
	task := store.Task{RootID: "m1", ChannelID: "c", Project: "app", Title: "Add x", Branch: "gotong/add-x-m1",
		Dir: "/tmp/wt", Status: store.TaskOpen, CreatedAt: now, UpdatedAt: now}
	if err := db.SaveTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	task.Status = store.TaskMerged
	db.SaveTask(ctx, task)
	got, err := db.GetTask(ctx, "m1")
	if err != nil || got != task {
		t.Fatalf("task = %+v, %v", got, err)
	}
	if ts, _ := db.ListTasks(ctx); len(ts) != 1 {
		t.Errorf("list = %d", len(ts))
	}
	if err := db.DeleteChannel(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetTask(ctx, "m1"); err != store.ErrNotFound {
		t.Errorf("task after channel delete: %v", err)
	}
}

// Export to Markdown asks for every message with a very big limit; a limit
// of 0 still means the newest 200.
func TestListMessagesBigLimit(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "long"}); err != nil {
		t.Fatal(err)
	}
	t0 := time.UnixMilli(1_700_000_000_000)
	for i := 0; i < 250; i++ {
		err := db.AddMessage(ctx, store.Message{ID: fmt.Sprintf("m%03d", i), ChannelID: "c", AuthorType: "user",
			Author: "you", Text: "x", Status: "done", CreatedAt: t0.Add(time.Duration(i) * time.Second)})
		if err != nil {
			t.Fatal(err)
		}
	}
	all, err := db.ListMessages(ctx, "c", math.MaxInt32)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 250 || all[0].ID != "m000" || all[249].ID != "m249" {
		t.Errorf("got %d messages, first %s", len(all), all[0].ID)
	}
	if page, _ := db.ListMessages(ctx, "c", 0); len(page) != 200 {
		t.Errorf("limit 0 = %d messages, want 200", len(page))
	}
}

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

func TestMessagesWithFiles(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	for _, id := range []string{"c", "d"} {
		db.CreateChannel(ctx, store.Channel{ID: id, Kind: store.KindChannel, Name: id, CreatedAt: now})
	}
	add := func(id, ch string, at time.Time, files ...string) {
		var refs []store.FileRef
		for _, n := range files {
			refs = append(refs, store.FileRef{ID: "file_" + n, Name: n, Type: "text/plain", Size: 1})
		}
		if err := db.AddMessage(ctx, store.Message{ID: id, ChannelID: ch, AuthorType: "user", Author: "you", Status: "done", CreatedAt: at, Files: refs}); err != nil {
			t.Fatal(err)
		}
	}
	add("m1", "c", now.Add(1*time.Second), "Report.PDF", "a.txt")
	add("m2", "c", now.Add(2*time.Second))
	add("m3", "d", now.Add(3*time.Second), "report-2.md")
	add("m4", "d", now.Add(4*time.Second), "gone.md")
	db.DeleteMessage(ctx, "m4")
	ids := func(q store.FileQuery) string {
		ms, err := db.MessagesWithFiles(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		q    store.FileQuery
		want string
	}{
		{store.FileQuery{}, "m3,m1"},
		{store.FileQuery{Name: "report"}, "m3,m1"},
		{store.FileQuery{Name: "a.TXT"}, "m1"},
		{store.FileQuery{ChannelID: "c"}, "m1"},
		{store.FileQuery{Before: now.Add(3 * time.Second)}, "m1"},
		{store.FileQuery{Limit: 1}, "m3"},
		{store.FileQuery{Name: "nothing"}, ""},
	} {
		if got := ids(c.q); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.q, got, c.want)
		}
	}
}

func TestSkillFiles(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SaveSkill(ctx, store.Skill{ID: "s1", Name: "a", Description: "d", Instructions: "i", CreatedAt: time.Now()})
	files := []store.SkillFile{{Path: "references/b.md", Content: "bé"}, {Path: "a.md", Content: "aaa"}}
	if err := db.SetSkillFiles(ctx, "s1", files); err != nil {
		t.Fatal(err)
	}
	list, _ := db.ListSkillFiles(ctx, "s1")
	if len(list) != 2 || list[0].Path != "a.md" || list[1].Size != 3 || list[0].Content != "" {
		t.Fatalf("list = %+v", list)
	}
	if f, err := db.SkillFile(ctx, "s1", "references/b.md"); err != nil || f.Content != "bé" {
		t.Fatalf("file = %+v, %v", f, err)
	}
	if _, err := db.SkillFile(ctx, "s1", "nope.md"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing file: %v", err)
	}
	db.SetSkillFiles(ctx, "s1", []store.SkillFile{{Path: "c.md", Content: "c"}}) // replaces all
	if list, _ := db.ListSkillFiles(ctx, "s1"); len(list) != 1 || list[0].Path != "c.md" {
		t.Errorf("after replace: %+v", list)
	}
	db.DeleteSkill(ctx, "s1")
	if list, _ := db.ListSkillFiles(ctx, "s1"); len(list) != 0 {
		t.Errorf("files kept after the skill was deleted: %+v", list)
	}
}

func TestTimers(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "gotong.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Truncate(time.Millisecond)
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: now})
	for _, tm := range []store.Timer{
		{ID: "t2", Kind: store.TimerSend, ChannelID: "c", Text: "later", DueAt: now.Add(2 * time.Hour), CreatedAt: now},
		{ID: "t1", Kind: store.TimerRemind, ChannelID: "c", MessageID: "m", Text: "look", DueAt: now.Add(time.Hour), CreatedAt: now},
	} {
		if err := db.AddTimer(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	l, err := db.ListTimers(ctx)
	if err != nil || len(l) != 2 || l[0].ID != "t1" || !l[0].DueAt.Equal(now.Add(time.Hour)) || l[1].Text != "later" {
		t.Fatalf("timers = %+v %v", l, err)
	}
	if err := db.DeleteTimer(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteTimer(ctx, "t1"); err == nil {
		t.Error("deleted twice")
	}
	// Deleting the channel removes its timers.
	if err := db.DeleteChannel(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if l, _ := db.ListTimers(ctx); len(l) != 0 {
		t.Errorf("timers after the channel = %+v", l)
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
