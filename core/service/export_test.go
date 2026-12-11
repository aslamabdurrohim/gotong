package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestExportChannel(t *testing.T) {
	ctx := context.Background()
	st := store.NewMem()
	wib := time.FixedZone("WIB", 7*3600)
	at := func(min int) time.Time { return time.Date(2026, 12, 11, 2, min, 0, 0, time.UTC) } // 09:xx in WIB
	ptr := func(t time.Time) *time.Time { return &t }

	if err := st.CreateChannel(ctx, store.Channel{ID: "c1", Kind: store.KindChannel, Name: "launch", Project: "gotong"}); err != nil {
		t.Fatal(err)
	}
	add := func(m store.Message) {
		t.Helper()
		m.ChannelID = "c1"
		if m.Status == "" {
			m.Status = "done"
		}
		if err := st.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	// A message from you with a thread under it.
	add(store.Message{ID: "m1", AuthorType: "user", Author: "you", Text: "Plan for **Friday**:\n\n- check the build\n", CreatedAt: at(0)})
	add(store.Message{ID: "r1", ThreadRootID: "m1", AuthorType: "agent", Author: "assistant", Text: "Build is green.\n\nNext: tests.", CreatedAt: at(1)})
	add(store.Message{ID: "r2", ThreadRootID: "m1", AuthorType: "user", Author: "you", Text: "Thanks", CreatedAt: at(2),
		Files: []store.FileRef{{ID: "f2", Name: "log.txt", Type: "text/plain", Size: 900}}})
	// An agent reply with a file and reactions, pinned.
	add(store.Message{ID: "m2", AuthorType: "agent", Author: "assistant", Text: "Here is the report.", CreatedAt: at(3),
		Files:     []store.FileRef{{ID: "f1", Name: "report.pdf", Type: "application/pdf", Size: 12800}, {ID: "f3", Name: "big.png", Type: "image/png", Size: 3 << 20}},
		Reactions: []string{"👍", "✅"}, PinnedAt: ptr(at(10))})
	// An edited message, and a deleted one (the store empties its text).
	add(store.Message{ID: "m3", AuthorType: "user", Author: "you", Text: "Ship it on Monday", CreatedAt: at(4), EditedAt: ptr(at(5))})
	add(store.Message{ID: "m4", AuthorType: "user", Author: "you", Text: "secret plan", CreatedAt: at(6), Reactions: []string{"👀"}})
	if err := st.DeleteMessage(ctx, "m4"); err != nil {
		t.Fatal(err)
	}
	// A scheduled task's post.
	add(store.Message{ID: "m5", AuthorType: "routine", Author: "Daily report", Text: "All good.", CreatedAt: at(7)})

	got, err := exportChannel(ctx, st, "c1", at(30), wib)
	if err != nil {
		t.Fatal(err)
	}
	want := `# #launch

Exported on 2026-12-11 09:30 WIB

Project: gotong

---

**@you** · 2026-12-11 09:00

Plan for **Friday**:

- check the build

> **@assistant** · 2026-12-11 09:01
>
> Build is green.
>
> Next: tests.

> **@you** · 2026-12-11 09:02
>
> Thanks
>
> Files:
> - log.txt (900 bytes)

---

**@assistant** · 2026-12-11 09:03 (pinned)

Here is the report.

Files:
- report.pdf (13 KB)
- big.png (3.0 MB)

Reactions: 👍 ✅

---

**@you** · 2026-12-11 09:04 (edited)

Ship it on Monday

---

**@you** · 2026-12-11 09:06

This message was deleted.

---

**Daily report** · 2026-12-11 09:07

All good.
`
	if got != want {
		t.Errorf("export:\n%s\n--- want:\n%s", got, want)
	}
	if strings.Contains(got, "secret plan") {
		t.Error("a deleted message's old text is in the export")
	}
}

func TestExportChannelDMAndEmpty(t *testing.T) {
	ctx := context.Background()
	st := store.NewMem()
	if err := st.CreateChannel(ctx, store.Channel{ID: "dm-dev", Kind: store.KindDM, Name: "dev", DMAgent: "dev", Archived: false}); err != nil {
		t.Fatal(err)
	}
	got, err := exportChannel(ctx, st, "dm-dev", time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	want := "# @dev (direct message)\n\nExported on 2026-01-02 03:04 UTC\n\nNo messages yet.\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// All messages are in the export, not only the newest page the app shows.
func TestExportChannelAllMessages(t *testing.T) {
	ctx := context.Background()
	st := store.NewMem()
	if err := st.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "long", Archived: true}); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 450; i++ {
		m := store.Message{ID: fmt.Sprintf("m%d", i), ChannelID: "c", AuthorType: "user", Author: "you",
			Text: fmt.Sprintf("note %d", i), Status: "done", CreatedAt: start.Add(time.Duration(i) * time.Minute)}
		if err := st.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := exportChannel(ctx, st, "c", start, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n---\n"); n != 450 {
		t.Errorf("%d messages in the export, want 450", n)
	}
	if first, last := strings.Index(got, "note 0\n"), strings.Index(got, "note 449\n"); first < 0 || last < first {
		t.Errorf("first at %d, last at %d: want oldest first", first, last)
	}
}

func TestExportChannelErrors(t *testing.T) {
	ctx := context.Background()
	st := store.NewMem()
	if _, err := exportChannel(ctx, st, "nope", time.Now(), time.UTC); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("missing channel: %v", err)
	}

	if err := st.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "huge"}); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 1<<20)
	for i := 0; i < 9; i++ {
		m := store.Message{ID: fmt.Sprintf("m%d", i), ChannelID: "c", AuthorType: "user", Author: "you", Text: big, Status: "done", CreatedAt: time.Now()}
		if err := st.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	_, err := exportChannel(ctx, st, "c", time.Now(), time.UTC)
	if err == nil || !strings.Contains(err.Error(), "too big to export at once") {
		t.Errorf("9 MB channel: %v", err)
	}
}

// The Service method reads the channel from its own store.
func TestServiceExportChannel(t *testing.T) {
	svc, _ := newSvc(t)
	got, err := svc.ExportChannel(MainChannelID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "# #main\n\nExported on ") {
		t.Errorf("export starts %q", got[:min(len(got), 40)])
	}
}
