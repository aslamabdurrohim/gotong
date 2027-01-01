package service

import (
	"context"
	"errors"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// flakyRuns fails the first AddRun, like a database that is busy for a
// moment.
type flakyRuns struct {
	store.Store
	fails int
}

func (f *flakyRuns) AddRun(ctx context.Context, r store.Run) error {
	if f.fails > 0 {
		f.fails--
		return errors.New("database is locked")
	}
	return f.Store.AddRun(ctx, r)
}

// A run's cost is kept even when the first save fails: the monthly limits
// count runs.
func TestRecordRun_TriesAgain(t *testing.T) {
	st := &flakyRuns{Store: store.NewMem()}
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, st, []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", &recorder{ends: make(chan RunEnd, 8)})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := svc.MonthSpent()
	st.fails = 1
	svc.recordRun(store.Run{ID: "r1", Agent: "assistant", CostUSD: 0.5, StartedAt: svc.clock()})
	after, err := svc.MonthSpent()
	if err != nil || after-before < 0.49 {
		t.Fatalf("spent %v -> %v (%v): the run was lost", before, after, err)
	}
}
