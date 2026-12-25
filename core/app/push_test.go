package app

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/push"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func testSub(t *testing.T, endpoint string) push.Subscription {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	rand.Read(auth)
	var s push.Subscription
	s.Endpoint = endpoint
	s.Keys.P256dh = base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	s.Keys.Auth = base64.RawURLEncoding.EncodeToString(auth)
	return s
}

func TestPushNotifiesNewAsksAndReplies(t *testing.T) {
	a := &App{push: newPushState(t.TempDir())}
	sent := make(chan notification, 10)
	a.push.send = func(_ context.Context, d PushDevice, payload []byte) error {
		var n notification
		json.Unmarshal(payload, &n)
		sent <- n
		return nil
	}
	sub := testSub(t, "https://web.push.apple.com/abc")
	st, err := a.PushSubscribe(sub, "iPhone", true, false)
	if err != nil || !st.Subscribed || !st.Asks || st.Replies || st.PublicKey == "" {
		t.Fatalf("subscribe: %+v, %v", st, err)
	}
	if _, err := a.PushSubscribe(testSub(t, "https://evil.example/x"), "x", true, true); err == nil {
		t.Error("unknown push service accepted")
	}
	emit := a.pushEmitter(service.EmitterFunc(func(string, any) {}))
	wait := func() (notification, bool) {
		select {
		case n := <-sent:
			return n, true
		case <-time.After(300 * time.Millisecond):
			return notification{}, false
		}
	}

	ask := store.Ask{ID: "m1", ChannelID: "main", Agent: "pm", Text: "@you Which priority levels do you want?"}
	emit.Emit(service.EvAsks, []store.Ask{ask})
	n, ok := wait()
	if !ok || n.Title != "@pm needs you" || n.Body != "Which priority levels do you want?" {
		t.Fatalf("ask notification = %+v, %v", n, ok)
	}
	emit.Emit(service.EvAsks, []store.Ask{ask}) // same ask again: no second notification
	if _, ok := wait(); ok {
		t.Error("notified the same ask twice")
	}
	reply := service.RunEnd{Status: "done", Message: &service.Message{AuthorType: "agent", Author: "dev", ChannelID: "main", Text: "Done."}}
	emit.Emit(service.EvRunEnd, reply)
	if _, ok := wait(); ok {
		t.Error("reply notified although the device only wants asks")
	}
	if _, err := a.PushSubscribe(sub, "iPhone", true, true); err != nil {
		t.Fatal(err)
	}
	emit.Emit(service.EvRunEnd, reply)
	if n, ok := wait(); !ok || n.Title != "@dev replied" {
		t.Errorf("reply notification = %+v, %v", n, ok)
	}

	// No notification for the conversation that is on screen somewhere.
	a.view = newViewers()
	a.SetViewing("mac-window", "main", "")
	emit.Emit(service.EvRunEnd, reply)
	emit.Emit(service.EvAsks, []store.Ask{{ID: "m2", ChannelID: "main", Agent: "pm", Text: "@you ok?"}})
	if n, ok := wait(); ok {
		t.Errorf("notified while #main is on screen: %+v", n)
	}
	other := service.RunEnd{Status: "done", Message: &service.Message{AuthorType: "agent", Author: "dev", ChannelID: "dm-dev", Text: "Hi."}}
	emit.Emit(service.EvRunEnd, other)
	if _, ok := wait(); !ok {
		t.Error("no notification for a conversation that is not on screen")
	}
	a.SetViewing("mac-window", "", "") // window hidden
	emit.Emit(service.EvRunEnd, reply)
	if _, ok := wait(); !ok {
		t.Error("no notification after the window was hidden")
	}

	// A device that is gone is dropped.
	a.push.send = func(context.Context, PushDevice, []byte) error { return push.ErrGone }
	if err := a.PushTest(sub.Endpoint); err == nil {
		t.Error("test to a gone device reported success")
	}
	if st, _ := a.PushStatus(sub.Endpoint); st.Subscribed || st.Devices != 0 {
		t.Errorf("gone device kept: %+v", st)
	}
}

func TestPushJustTellMeWatcher(t *testing.T) {
	a := &App{push: newPushState(t.TempDir())}
	sent := make(chan notification, 10)
	a.push.send = func(_ context.Context, d PushDevice, payload []byte) error {
		var n notification
		json.Unmarshal(payload, &n)
		sent <- n
		return nil
	}
	if _, err := a.PushSubscribe(testSub(t, "https://web.push.apple.com/abc"), "iPhone", true, false); err != nil {
		t.Fatal(err)
	}
	emit := a.pushEmitter(service.EmitterFunc(func(string, any) {}))
	emit.Emit(service.EvWatchTell, service.WatchTold{Routine: "Releases", ChannelID: "main", Count: 2, First: "release v1.1"})
	select {
	case n := <-sent:
		if n.Title != "Releases: 2 new" || n.Body != "release v1.1" || n.Tag != "watch-Releases" {
			t.Errorf("notification = %+v", n)
		}
	case <-time.After(time.Second):
		t.Fatal("no notification")
	}
}
