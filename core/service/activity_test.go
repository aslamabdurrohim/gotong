package service

import (
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestActivity(t *testing.T) {
	svc, rec := newSvc(t)
	if _, err := svc.Send(MainChannelID, "", "@writer hello"); err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	now := time.Now()
	// An older failed run yesterday and one 9 days ago (outside the view).
	svc.st.AddRun(t.Context(), store.Run{ID: "r-old", Agent: "writer", ChannelID: MainChannelID, Model: "m", Status: "failed",
		Error: "model said no", CostUSD: 0.01, StartedAt: now.AddDate(0, 0, -1), FinishedAt: now.AddDate(0, 0, -1).Add(time.Second)})
	svc.st.AddRun(t.Context(), store.Run{ID: "r-gone", Agent: "writer", ChannelID: MainChannelID, Model: "m", Status: "done",
		StartedAt: now.AddDate(0, 0, -9), FinishedAt: now.AddDate(0, 0, -9)})

	a, err := svc.Activity("@Writer", now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Today.Runs != 1 || a.Week.Runs != 2 || a.Week.Failed != 1 || len(a.Runs) != 2 {
		t.Fatalf("activity = %+v", a)
	}
	first := a.Runs[0]
	if first.Status != "done" || first.MessageID == "" || first.Channel != "#main" || first.Steps == 0 {
		t.Errorf("newest run = %+v", first)
	}
	if a.Runs[1].Error != "model said no" {
		t.Errorf("failed run = %+v", a.Runs[1])
	}
	if _, err := svc.Activity("nobody", now); err == nil {
		t.Error("unknown agent")
	}
}
