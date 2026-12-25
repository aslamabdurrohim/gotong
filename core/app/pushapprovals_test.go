package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
)

func TestPushApprovalButtons(t *testing.T) {
	a := &App{push: newPushState(t.TempDir())}
	sent := make(chan notification, 10)
	a.push.send = func(_ context.Context, d PushDevice, payload []byte) error {
		var n notification
		json.Unmarshal(payload, &n)
		sent <- n
		return nil
	}
	if _, err := a.PushSubscribe(testSub(t, "https://web.push.apple.com/abc"), "Mac", true, false); err != nil {
		t.Fatal(err)
	}
	// A device that only wants replies gets no approval pushes.
	if _, err := a.PushSubscribe(testSub(t, "https://fcm.googleapis.com/fcm/send/x"), "Android", false, true); err != nil {
		t.Fatal(err)
	}
	emit := a.pushEmitter(service.EmitterFunc(func(string, any) {}))
	wait := func() notification {
		t.Helper()
		select {
		case n := <-sent:
			return n
		case <-time.After(time.Second):
			t.Fatal("no notification")
		}
		return notification{}
	}

	emit.Emit(service.EvApproval, service.ApprovalRequest{ID: "ap1", ChannelID: "main", Agent: "dev", Tool: "github__create_issue", Args: `{"title":"Fix login"}`})
	n := wait()
	if n.Title != "@dev wants to use create issue (github)" || n.Body != `{"title":"Fix login"}` || n.Tag != "approval-ap1" {
		t.Fatalf("notification = %+v", n)
	}
	if len(n.Actions) != 2 || n.Actions[0].Action != "allow" || n.Decide == nil || n.Decide.ID != "ap1" || len(n.Decide.Token) != 64 {
		t.Fatalf("buttons = %+v %+v", n.Actions, n.Decide)
	}
	select {
	case extra := <-sent:
		t.Fatalf("a replies-only device got it: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}

	// The key answers only its card, only once.
	if err := a.pushDecide("ap2", n.Decide.Token, true); err == nil || !strings.Contains(err.Error(), "no longer works") {
		t.Errorf("other card: %v", err)
	}
	if err := a.pushDecide("ap1", strings.Repeat("0", 64), true); err == nil {
		t.Error("a made-up key worked")
	}
	// A right key reaches the service (which says the card is not waiting:
	// this test has no running agent).
	a.Service = newApprovalTestService(t)
	if err := a.pushDecide("ap1", n.Decide.Token, true); err == nil || !strings.Contains(err.Error(), "no longer waiting") {
		t.Errorf("right key: %v", err)
	}
	if err := a.pushDecide("ap1", n.Decide.Token, true); err == nil || !strings.Contains(err.Error(), "no longer works") {
		t.Errorf("used twice: %v", err)
	}

	// A long input: only Deny, and the body says to open Gotong.
	emit.Emit(service.EvApproval, service.ApprovalRequest{ID: "ap3", ChannelID: "main", Agent: "dev", Tool: "builtin__write_file", Args: strings.Repeat("x", pushApproveMax+1)})
	n = wait()
	if len(n.Actions) != 1 || n.Actions[0].Action != "deny" || !strings.Contains(n.Body, "open Gotong") {
		t.Errorf("long = %+v", n)
	}
	// Answered in the app: the key ends and the notification is replaced quietly.
	emit.Emit(service.EvApprovalDone, service.ApprovalDone{ID: "ap3", Allowed: true, Reason: "user"})
	done := wait()
	if done.Tag != "approval-ap3" || done.Body != "Allowed." || !done.Silent || done.Decide != nil {
		t.Errorf("done = %+v", done)
	}
	if err := a.pushDecide("ap3", n.Decide.Token, false); err == nil {
		t.Error("a key worked after the card was answered")
	}
	// A card that got no push gets no "done" push either.
	emit.Emit(service.EvApprovalDone, service.ApprovalDone{ID: "never", Reason: "timeout"})
	select {
	case extra := <-sent:
		t.Errorf("done for a card never pushed: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}

	// The HTTP side: POST only, JSON, 403 for a bad key.
	rec := httptest.NewRecorder()
	a.PushDecide(rec, httptest.NewRequest(http.MethodGet, "/v1/push/decide", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	a.PushDecide(rec, httptest.NewRequest(http.MethodPost, "/v1/push/decide", strings.NewReader(`{"id":"ap1","token":"nope","allow":true}`)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "no longer works") {
		t.Errorf("bad key = %d %s", rec.Code, rec.Body)
	}
}

func newApprovalTestService(t *testing.T) *service.Service {
	svc, _, _ := builderSvc(t)
	return svc
}
