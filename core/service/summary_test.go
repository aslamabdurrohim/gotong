package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestSplitWindow(t *testing.T) {
	// Many short messages: the newest MaxContextMessages.
	var short []Message
	for i := 0; i < 50; i++ {
		short = append(short, Message{ID: fmt.Sprint(i), AuthorType: "user", Text: "hi"})
	}
	w, o := splitWindow(short)
	if len(w) != MaxContextMessages || len(o) != 10 || w[0].ID != "10" {
		t.Errorf("short: window %d older %d first %s", len(w), len(o), w[0].ID)
	}
	// Long messages: the newest RecentFull always, then the text budget.
	var long []Message
	for i := 0; i < 30; i++ {
		long = append(long, Message{ID: fmt.Sprint(i), AuthorType: "agent", Author: "dev", Text: strings.Repeat("x", 9000)})
	}
	w, o = splitWindow(long)
	if len(w) != RecentFull || len(o) != 30-RecentFull {
		t.Errorf("long: window %d older %d", len(w), len(o))
	}
	// Gotong's notices don't count and aren't sent.
	w, _ = splitWindow([]Message{{ID: "a", AuthorType: "system", Text: "notice"}, {ID: "b", AuthorType: "user", Text: "hi"}})
	if len(w) != 1 || w[0].ID != "b" {
		t.Errorf("notices: %+v", w)
	}
}

func TestBuildContextWithSummary(t *testing.T) {
	var hist []Message
	base := time.Unix(1000, 0)
	for i := 0; i < 50; i++ {
		hist = append(hist, Message{ID: fmt.Sprint("m", i), AuthorType: "user", Text: fmt.Sprint("msg ", i), CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}
	sum := store.Summary{Text: "- the user wants a bakery site", UpToID: "m7", UpToAt: base.Add(7 * time.Second)}
	msgs := BuildContextWithSummary(agent.Agent{Handle: "a"}, nil, false, nil, hist, sum)
	note := msgs[1].Content
	if !strings.Contains(note, "Summary of the earlier conversation") || !strings.Contains(note, "bakery site") ||
		!strings.Contains(note, "2 later messages are not in this summary") { // m8, m9
		t.Errorf("note = %q", note)
	}
	if last := msgs[len(msgs)-1].Content; !strings.Contains(last, "msg 49") {
		t.Errorf("last = %q", last)
	}
	// Older messages in the window are cut, the newest stay whole.
	big := strings.Repeat("y", OlderMessageChars+500)
	hist2 := []Message{{ID: "x", AuthorType: "user", Text: big}}
	for i := 0; i < RecentFull; i++ {
		hist2 = append(hist2, Message{ID: fmt.Sprint(i), AuthorType: "user", Text: big})
	}
	msgs = BuildContext(agent.Agent{Handle: "a"}, nil, false, nil, hist2)
	if !strings.Contains(msgs[1].Content, "more bytes") || strings.Contains(msgs[len(msgs)-1].Content, "more bytes") {
		t.Error("older message not cut, or newest cut")
	}
}

type fakeSummarizer struct {
	mu    sync.Mutex
	calls [][]string
	prev  []string
	err   error
}

func (f *fakeSummarizer) fn(_ context.Context, previous string, lines []string) (string, string, llm.Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, lines)
	f.prev = append(f.prev, previous)
	if f.err != nil {
		return "", "cheap", llm.Usage{Cost: 0.001}, f.err
	}
	return fmt.Sprintf("- summary %d (%d messages)", len(f.calls), len(lines)), "cheap", llm.Usage{PromptTokens: 100, CompletionTokens: 20, Cost: 0.001}, nil
}

func (f *fakeSummarizer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// A channel with 60 older messages: after a reply the summary covers the
// part outside the window; the next reply gets it; usage is recorded.
func TestSummary_UpdatedAfterReplyAndUsed(t *testing.T) {
	db := store.NewMem()
	var lastReq llm.Request
	var mu sync.Mutex
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		mu.Lock()
		lastReq = req
		mu.Unlock()
		return &llm.Result{Content: "ok"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, db, []agent.Agent{{Handle: "assistant", Model: "M"}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 60; i++ {
		if err := db.AddMessage(context.Background(), Message{ID: fmt.Sprint("old", i), ChannelID: MainChannelID,
			AuthorType: "user", Author: "you", Text: fmt.Sprint("old message ", i), Status: "done",
			CreatedAt: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	fs := &fakeSummarizer{}
	svc.SetSummarizer(fs.fn)

	svc.Send(MainChannelID, "", "first question")
	ev.waitIdle(t)
	svc.WaitBackground()
	if fs.count() != 1 {
		t.Fatalf("summarizer calls = %d", fs.count())
	}
	if first := fs.calls[0][0]; !strings.Contains(first, "[@user]: old message 0") {
		t.Errorf("first line = %q", first)
	}
	sum, _ := svc.SummaryFor(MainChannelID, "")
	if !strings.HasPrefix(sum.Text, "- summary 1") || sum.UpToID == "" {
		t.Fatalf("summary = %+v", sum)
	}
	usage, _ := db.UsageSince(context.Background(), base)
	found := false
	for _, u := range usage {
		if u.Agent == "gotong" && u.Model == "cheap" {
			found = true
		}
	}
	if !found {
		t.Errorf("summary cost not recorded: %+v", usage)
	}

	// The next reply sees the summary; one more message doesn't make a new one.
	svc.Send(MainChannelID, "", "second question")
	ev.waitIdle(t)
	svc.WaitBackground()
	mu.Lock()
	ctxText := lastReq.Messages[1].Content
	mu.Unlock()
	if !strings.Contains(ctxText, "- summary 1") {
		t.Errorf("context lacks the summary: %q", ctxText)
	}
	if fs.count() != 1 {
		t.Errorf("summarizer called again for 2 new messages: %d", fs.count())
	}
}

// A failing summarizer leaves no summary; agents get the "not shown" note.
func TestSummary_FailureFallsBack(t *testing.T) {
	db := store.NewMem()
	ev := newEvents()
	svc, _ := New(&agent.Runner{LLM: echoLLM{}}, db, []agent.Agent{{Handle: "assistant", Model: "M"}}, "assistant", ev)
	for i := 0; i < 60; i++ {
		_ = db.AddMessage(context.Background(), Message{ID: fmt.Sprint("old", i), ChannelID: MainChannelID,
			AuthorType: "user", Text: "x", Status: "done", CreatedAt: time.Now().Add(time.Duration(i-100) * time.Second)})
	}
	fs := &fakeSummarizer{err: errors.New("model down")}
	svc.SetSummarizer(fs.fn)
	svc.Send(MainChannelID, "", "hi")
	ev.waitIdle(t)
	svc.WaitBackground()
	if sum, _ := svc.SummaryFor(MainChannelID, ""); sum.Text != "" {
		t.Errorf("summary saved after an error: %+v", sum)
	}
	if fs.count() != 1 {
		t.Errorf("calls = %d", fs.count())
	}
}

// Over the monthly limit, no summaries are made.
func TestSummary_RespectsMonthlyLimit(t *testing.T) {
	db := store.NewMem()
	ev := newEvents()
	svc, _ := New(&agent.Runner{LLM: echoLLM{}}, db, []agent.Agent{{Handle: "assistant", Model: "M"}}, "assistant", ev)
	for i := 0; i < 60; i++ {
		_ = db.AddMessage(context.Background(), Message{ID: fmt.Sprint("old", i), ChannelID: MainChannelID,
			AuthorType: "user", Text: "x", Status: "done", CreatedAt: time.Now().Add(time.Duration(i-100) * time.Second)})
	}
	_ = db.AddRun(context.Background(), store.Run{ID: "r", Agent: "assistant", Model: "M", CostUSD: 2, StartedAt: time.Now(), FinishedAt: time.Now()})
	fs := &fakeSummarizer{}
	svc.SetSummarizer(fs.fn)
	svc.SetLimits(Limits{MaxHops: 3, CostCapUSD: 1, ApprovalTimeout: time.Minute, MonthlyCapUSD: 1})
	svc.maybeSummarize(MainChannelID, "", "")
	svc.WaitBackground()
	if fs.count() != 0 {
		t.Errorf("summarized over the monthly limit")
	}
}
