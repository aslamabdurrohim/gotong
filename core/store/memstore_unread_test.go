package store

import (
	"context"
	"testing"
	"time"
)

func TestMemUnreadCounts(t *testing.T) {
	ctx := context.Background()
	db := NewMem()
	now := time.Now()
	for _, id := range []string{"c", "d"} {
		if err := db.CreateChannel(ctx, Channel{ID: id, Kind: KindChannel, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, ch, authorType, root, status string, at time.Time) {
		if err := db.AddMessage(ctx, Message{ID: id, ChannelID: ch, ThreadRootID: root, AuthorType: authorType, Author: "x", Text: "t", Status: status, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	add("u1", "c", "user", "", "done", now.Add(time.Second))
	add("a1", "c", "agent", "", "done", now.Add(2*time.Second))
	add("a2", "c", "agent", "u1", "done", now.Add(3*time.Second)) // a thread reply counts too
	add("a3", "c", "agent", "", StatusDeleted, now.Add(4*time.Second))
	add("a4", "d", "agent", "", "done", now.Add(5*time.Second))
	got, err := db.UnreadCounts(ctx)
	if err != nil || got["c"] != 2 || got["d"] != 1 || len(got) != 2 {
		t.Fatalf("unread = %v, %v", got, err)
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
}
