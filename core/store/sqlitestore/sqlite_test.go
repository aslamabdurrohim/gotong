package sqlitestore

import (
	"context"
	"errors"
	"path/filepath"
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
