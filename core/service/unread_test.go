package service

import (
	"testing"
	"time"
)

func TestUnreadCountsAndMarkRead(t *testing.T) {
	svc, rec := newSvc(t)
	if _, err := svc.Send(MainChannelID, "", "hello"); err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	// Your own message doesn't count; the agent's reply does.
	if got, _ := svc.UnreadCounts(); got[MainChannelID] != 1 {
		t.Fatalf("unread = %v", got)
	}
	time.Sleep(2 * time.Millisecond)
	if err := svc.MarkRead(MainChannelID); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.UnreadCounts(); got[MainChannelID] != 0 {
		t.Errorf("after MarkRead: %v", got)
	}
	if !rec.has(EvRead) {
		t.Error("no chat:read event")
	}
	if err := svc.MarkRead("nope"); err == nil {
		t.Error("no error for an unknown channel")
	}
}
