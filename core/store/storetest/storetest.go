// Package storetest holds the tests every store.Store must pass: the
// SQLite store (the real one) and the in-memory store that most service
// tests use. Both run the same cases, so they can't drift apart.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Run runs every case on a new store from open.
func Run(t *testing.T, open func(t *testing.T) store.Store) {
	cases := []struct {
		name string
		fn   func(*testing.T, store.Store)
	}{
		{"MessageNeedsChannel", messageNeedsChannel},
		{"ChannelsKeepInsertOrder", channelsKeepInsertOrder},
		{"EmptyListsAreNotNil", emptyListsAreNotNil},
		{"SearchUsageNotes", searchUsageNotes},
		{"RoutinesAndDocuments", routinesAndDocuments},
		{"SetDefaultAgent", setDefaultAgent},
		{"MessageToolLog", messageToolLog},
		{"Summaries", summaries},
		{"MessageFiles", messageFiles},
		{"EditAndDeleteMessage", editAndDeleteMessage},
		{"DeleteUnsentFiles", deleteUnsentFiles},
		{"DeleteChannel", deleteChannel},
		{"ReactionsAndPins", reactionsAndPins},
		{"FileInChannel", fileInChannel},
		{"TasksAndChannelProject", tasksAndChannelProject},
		{"ListMessagesBigLimit", listMessagesBigLimit},
		{"MessagesWithFiles", messagesWithFiles},
		{"SkillFiles", skillFiles},
		{"Timers", timers},
		{"SearchFindsWordStarts", searchFindsWordStarts},
		{"DefaultLimits", defaultLimits},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.fn(t, open(t)) })
	}
}

func messageNeedsChannel(t *testing.T, db store.Store) {
	var err error
	err = db.AddMessage(context.Background(), store.Message{ID: "m", ChannelID: "missing", AuthorType: "user", Author: "you", Text: "x", Status: "done"})
	if err == nil {
		t.Error("expected a foreign key error")
	}
}

func channelsKeepInsertOrder(t *testing.T, db store.Store) {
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

func emptyListsAreNotNil(t *testing.T, db store.Store) {
	ctx := context.Background()
	chs, _ := db.ListChannels(ctx)
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "c", CreatedAt: time.Now()})
	msgs, _ := db.ListMessages(ctx, "c", 10)
	if chs == nil || msgs == nil {
		t.Errorf("channels nil=%v messages nil=%v", chs == nil, msgs == nil)
	}
}

func searchUsageNotes(t *testing.T, db store.Store) {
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

func routinesAndDocuments(t *testing.T, db store.Store) {
	var err error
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

func setDefaultAgent(t *testing.T, db store.Store) {
	ctx := context.Background()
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

// An agent reply keeps its tool calls; other messages have none.
func messageToolLog(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func summaries(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func messageFiles(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func editAndDeleteMessage(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func deleteUnsentFiles(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func deleteChannel(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func reactionsAndPins(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func fileInChannel(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func tasksAndChannelProject(t *testing.T, db store.Store) {
	ctx := context.Background()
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
func listMessagesBigLimit(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func messagesWithFiles(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func skillFiles(t *testing.T, db store.Store) {
	ctx := context.Background()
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

func timers(t *testing.T, db store.Store) {
	ctx := context.Background()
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

// Search finds the start of words, every word must be there, and
// punctuation in the query is ignored (SQLite full-text search).
func searchFindsWordStarts(t *testing.T, db store.Store) {
	ctx := context.Background()
	now := time.UnixMilli(1_700_000_000_000)
	if err := db.CreateChannel(ctx, store.Channel{ID: "c1", Kind: store.KindChannel, Name: "main", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Coffee is ready", "An offer for tea", "Tea time"} {
		m := store.Message{ID: fmt.Sprintf("m%d", i), ChannelID: "c1", AuthorType: "user", Author: "you", Text: text, CreatedAt: now.Add(time.Duration(i) * time.Second)}
		if err := db.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(q string) string {
		ms, err := db.Search(ctx, q, 0)
		if err != nil {
			t.Fatal(q, err)
		}
		var out []string
		for _, m := range ms {
			out = append(out, m.ID)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for q, want := range map[string]string{
		"of":        "m1",    // "offer", not "coffee"
		"cof":       "m0",    // a word start
		"tea?":      "m1,m2", // punctuation ignored
		"tea offer": "m1",    // every word
		"?!":        "",      // only punctuation: nothing
	} {
		if got := ids(q); got != want {
			t.Errorf("Search(%q) = %q, want %q", q, got, want)
		}
	}
}

// A limit of 0 means the store's default: 50 search results, 5 knowledge
// chunks (ListMessages' 200 is in ListMessagesBigLimit).
func defaultLimits(t *testing.T, db store.Store) {
	ctx := context.Background()
	now := time.UnixMilli(1_700_000_000_000)
	if err := db.CreateChannel(ctx, store.Channel{ID: "c1", Kind: store.KindChannel, Name: "main", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		m := store.Message{ID: fmt.Sprintf("m%02d", i), ChannelID: "c1", AuthorType: "user", Author: "you", Text: "apple pie", CreatedAt: now.Add(time.Duration(i) * time.Second)}
		if err := db.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if ms, err := db.Search(ctx, "apple", 0); err != nil || len(ms) != 50 {
		t.Errorf("Search limit 0 = %d, %v; want 50", len(ms), err)
	}
	chunks := make([]string, 8)
	for i := range chunks {
		chunks[i] = fmt.Sprintf("apple fact %d", i)
	}
	if err := db.AddDocument(ctx, store.Document{ID: "d1", Agent: "a", Name: "apples.md", CreatedAt: now}, chunks); err != nil {
		t.Fatal(err)
	}
	if hits, err := db.SearchDocuments(ctx, "a", "apple", 0); err != nil || len(hits) != 5 {
		t.Errorf("SearchDocuments limit 0 = %d, %v; want 5", len(hits), err)
	}
}
