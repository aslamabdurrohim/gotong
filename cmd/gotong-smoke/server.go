package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// waitFor reads events until one named name matches ok, or times out.
func waitFor(evs <-chan api.RemoteEvent, name string, ok func(json.RawMessage) bool) (json.RawMessage, error) {
	deadline := time.After(stepTimeout)
	for {
		select {
		case ev, open := <-evs:
			if !open {
				return nil, fmt.Errorf("event stream closed while waiting for %s", name)
			}
			if ev.Name == name && (ok == nil || ok(ev.Data)) {
				return ev.Data, nil
			}
		case <-deadline:
			return nil, fmt.Errorf("timed out waiting for %s", name)
		}
	}
}

func endOf(runID string) func(json.RawMessage) bool {
	return func(d json.RawMessage) bool {
		var e service.RunEnd
		return json.Unmarshal(d, &e) == nil && (runID == "" || e.RunID == runID)
	}
}

func decodeEnd(d json.RawMessage) (service.RunEnd, error) {
	var e service.RunEnd
	if err := json.Unmarshal(d, &e); err != nil {
		return e, err
	}
	if e.Status != "done" {
		return e, fmt.Errorf("run %s: %s %s", e.RunID, e.Status, e.Error)
	}
	return e, nil
}

// serverScenarios runs the same core behind gotong-server's HTTP API with
// two devices ("laptop" and "phone"), like Remote mode will.
func serverScenarios() {
	fmt.Println("\n-- server mode (HTTP API + events, two devices)")
	home, err := os.MkdirTemp("", "gotong-smoke-server-*")
	if err != nil {
		check("server start", err)
		return
	}
	defer os.RemoveAll(home)
	os.Setenv("GOTONG_HOME", home)
	if err := writeTestAgents(home); err != nil {
		check("server start", err)
		return
	}

	h := &hub.Hub{}
	b := &backend.Backend{}
	b.Start(context.Background(), h)
	defer b.Close()
	if st := b.Status(); !st.Ready {
		check("server start", fmt.Errorf("core not ready: %s", st.Error))
		return
	}
	tokens := &api.Tokens{Path: filepath.Join(home, "devices.json")}
	laptopTok, _ := tokens.Add("laptop")
	phoneTok, _ := tokens.Add("phone")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		check("server start", err)
		return
	}
	srv := &http.Server{Handler: (&api.Server{Target: b, Hub: h, Tokens: tokens, Version: "smoke"}).Handler()}
	go srv.Serve(ln)
	defer srv.Close()
	url := "http://" + ln.Addr().String()
	laptop := &api.Client{URL: url, Token: laptopTok}
	phone := &api.Client{URL: url, Token: phoneTok}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	check("server: health, bad token refused, hidden methods blocked", func() error {
		if ready, _, err := (&api.Client{URL: url}).Health(ctx); err != nil || !ready {
			return fmt.Errorf("health ready=%v (%v)", ready, err)
		}
		var se *api.StatusError
		err := (&api.Client{URL: url, Token: "gts_wrong"}).Call(ctx, "History", nil, service.MainChannelID)
		if !asStatus(err, &se) || se.Code != 401 {
			return fmt.Errorf("bad token: %v", err)
		}
		err = laptop.Call(ctx, "SetAPIKey", nil, "sk-or-x")
		if !asStatus(err, &se) || se.Code != 404 {
			return fmt.Errorf("SetAPIKey reachable: %v", err)
		}
		var st backend.Status
		if err := laptop.Call(ctx, "Status", &st); err != nil || !st.Ready || len(st.Agents) == 0 {
			return fmt.Errorf("status ready=%v agents=%d (%v)", st.Ready, len(st.Agents), err)
		}
		return nil
	}())

	lapEvs, err1 := laptop.Events(ctx)
	phoneEvs, err2 := phone.Events(ctx)
	if err1 != nil || err2 != nil {
		check("server: event streams", fmt.Errorf("%v %v", err1, err2))
		return
	}

	check("server: both devices see the reply, history matches", func() error {
		var res service.SendResult
		if err := laptop.Call(ctx, "Send", &res, service.MainChannelID, "", "@assistant say hello in three words"); err != nil {
			return err
		}
		var ids [2]string
		for i, evs := range []<-chan api.RemoteEvent{lapEvs, phoneEvs} {
			d, err := waitFor(evs, service.EvRunEnd, endOf(""))
			if err != nil {
				return err
			}
			e, err := decodeEnd(d)
			if err != nil {
				return err
			}
			ids[i] = e.Message.ID
		}
		if ids[0] != ids[1] {
			return fmt.Errorf("devices saw different replies %v", ids)
		}
		var hist []service.Message
		if err := phone.Call(ctx, "History", &hist, service.MainChannelID); err != nil {
			return err
		}
		if len(hist) < 2 || hist[len(hist)-1].ID != ids[0] {
			return fmt.Errorf("phone history (%d messages) misses the reply", len(hist))
		}
		return nil
	}())

	check("server: approval answered on the phone unblocks the laptop's run", func() error {
		a := agent.Agent{Handle: "asker", Model: config.DefaultModel(), UseTools: true,
			SystemPrompt: "Always use the current_time tool to answer time questions.",
			ToolPolicy:   map[string]string{"builtin__current_time": agent.PolicyAsk}}
		if err := laptop.Call(ctx, "SaveAgent", nil, a, true); err != nil {
			return err
		}
		var res service.SendResult
		if err := laptop.Call(ctx, "Send", &res, service.MainChannelID, "", "@asker what time is it?"); err != nil {
			return err
		}
		d, err := waitFor(phoneEvs, service.EvApproval, nil)
		if err != nil {
			return fmt.Errorf("%v (the model may not have tried the tool)", err)
		}
		var req service.ApprovalRequest
		json.Unmarshal(d, &req)
		if err := phone.Call(ctx, "ResolveApproval", nil, req.ID, false, false); err != nil {
			return err
		}
		if d, err = waitFor(lapEvs, service.EvApprovalDone, nil); err != nil {
			return err
		}
		var done service.ApprovalDone
		json.Unmarshal(d, &done)
		if done.Allowed || done.ID != req.ID {
			return fmt.Errorf("approval done = %+v", done)
		}
		d, err = waitFor(lapEvs, service.EvRunEnd, endOf(req.RunID))
		if err != nil {
			return err
		}
		_, err = decodeEnd(d)
		return err
	}())

	check("server: routine over RPC (save, run now)", func() error {
		var r service.Routine
		err := phone.Call(ctx, "SaveRoutine", &r, service.Routine{Name: "Server routine", Agent: "writer",
			ChannelID: service.MainChannelID, Schedule: "daily 08:00", Prompt: "Say good night in three words.", Enabled: true})
		if err != nil {
			return err
		}
		if err := phone.Call(ctx, "RunRoutine", nil, r.ID); err != nil {
			return err
		}
		d, err := waitFor(lapEvs, service.EvRunEnd, endOf(""))
		if err != nil {
			return err
		}
		e, err := decodeEnd(d)
		if err == nil && e.Message.Author != "writer" {
			err = fmt.Errorf("answered by @%s", e.Message.Author)
		}
		return err
	}())

	check("server: webhook with a device token", func() error {
		body := `{"channel":"main","agent":"writer","from":"smoke","text":"Reply with just the word ok."}`
		req, _ := http.NewRequestWithContext(ctx, "POST", url+"/v1/message", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+phoneTok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != http.StatusAccepted {
			return fmt.Errorf("status %d", res.StatusCode)
		}
		d, err := waitFor(lapEvs, service.EvRunEnd, endOf(""))
		if err != nil {
			return err
		}
		_, err = decodeEnd(d)
		return err
	}())

	check("server: revoked device is locked out", func() error {
		if err := tokens.Revoke("phone"); err != nil {
			return err
		}
		var se *api.StatusError
		if err := phone.Call(ctx, "History", nil, service.MainChannelID); !asStatus(err, &se) || se.Code != 401 {
			return fmt.Errorf("phone still works: %v", err)
		}
		return laptop.Call(ctx, "History", nil, service.MainChannelID)
	}())
}

func asStatus(err error, target **api.StatusError) bool {
	se, ok := err.(*api.StatusError)
	if ok {
		*target = se
	}
	return ok
}
