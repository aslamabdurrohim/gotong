package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

type okLLM struct{}

func (okLLM) StreamChat(context.Context, llm.Request, func(llm.Delta)) (*llm.Result, error) {
	return &llm.Result{Content: "on it"}, nil
}

func TestHandler(t *testing.T) {
	ends := make(chan struct{}, 4)
	svc, err := service.New(&agent.Runner{LLM: okLLM{}}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "m"}, {Handle: "ops", Model: "m"}}, "assistant",
		service.EmitterFunc(func(ev string, _ any) {
			if ev == service.EvRunEnd {
				ends <- struct{}{}
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	svc.CreateChannel("alerts", "")
	h := Handler(svc, "secret")

	post := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/message", strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := post("", `{"text":"x"}`); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", w.Code)
	}
	if w := post("wrong", `{"text":"x"}`); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", w.Code)
	}
	if w := post("secret", `{"text":"  "}`); w.Code != http.StatusBadRequest {
		t.Errorf("empty text: %d", w.Code)
	}
	if w := post("secret", `{"channel":"nope","text":"x"}`); w.Code != http.StatusNotFound {
		t.Errorf("unknown channel: %d", w.Code)
	}
	if w := post("secret", strings.Repeat("x", MaxBody+10)); w.Code != http.StatusBadRequest {
		t.Errorf("huge body: %d", w.Code)
	}

	w := post("secret", `{"channel":"#Alerts","agent":"ops","text":"disk is 95% full","from":"monitor"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var res Response
	json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Agents) != 1 || res.Agents[0] != "ops" || res.MessageID == "" {
		t.Fatalf("response = %+v", res)
	}
	select {
	case <-ends:
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not run")
	}
	hist, _ := svc.History(res.ChannelID)
	if len(hist) != 2 || hist[0].AuthorType != "webhook" || hist[0].Author != "monitor" {
		t.Errorf("history = %+v", hist)
	}

	r := httptest.NewRequest(http.MethodGet, "/v1/message", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", rec.Code)
	}
}

func TestServerListensOnLocalhostOnly(t *testing.T) {
	svc, _ := service.New(&agent.Runner{LLM: okLLM{}}, store.NewMem(), []agent.Agent{{Handle: "a", Model: "m"}}, "a", nil)
	var s Server
	if err := s.Start(svc, 0, ""); err == nil {
		t.Error("starting without a token should fail")
	}
	port := 47000 + int(time.Now().UnixNano()%900)
	if err := s.Start(svc, port, "tok"); err != nil {
		t.Skipf("port busy: %v", err)
	}
	defer s.Stop()
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/message", port), "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if ok, p := s.Running(); !ok || p != port {
		t.Errorf("running = %v %d", ok, p)
	}
	s.Stop()
	if ok, _ := s.Running(); ok {
		t.Error("still running after Stop")
	}
	tok, _ := NewToken()
	if !strings.HasPrefix(tok, "gtk_") || len(tok) != 52 {
		t.Errorf("token = %q", tok)
	}
}

func TestHookHandler(t *testing.T) {
	ends := make(chan struct{}, 4)
	svc, err := service.New(&agent.Runner{LLM: okLLM{}}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "m"}}, "assistant",
		service.EmitterFunc(func(ev string, _ any) {
			if ev == service.EvRunEnd {
				ends <- struct{}{}
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.SaveRoutine(service.Routine{Name: "Deploy", Agent: "assistant", Prompt: "Check the deploy.", Schedule: "daily 08:00"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.NewRoutineLink(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(svc, "secret")
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := do(http.MethodGet, "/v1/hook/"+token, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", w.Code)
	}
	if w := do(http.MethodPost, "/v1/hook/grl_wrong", "x"); w.Code != http.StatusNotFound {
		t.Errorf("wrong token: %d", w.Code)
	}
	if w := do(http.MethodPost, "/v1/hook/"+token, strings.Repeat("x", MaxBody+1)); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big body: %d", w.Code)
	}
	w := do(http.MethodPost, "/v1/hook/"+token, `{"status":"failed"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	var run service.LinkRun
	json.NewDecoder(w.Body).Decode(&run)
	if run.Routine != "Deploy" || run.MessageID == "" {
		t.Errorf("response = %+v", run)
	}
	select {
	case <-ends:
	case <-time.After(5 * time.Second):
		t.Fatal("the routine's agent did not run")
	}
	if w := do(http.MethodPost, "/v1/hook/"+token, ""); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("too soon: %d", w.Code)
	}
}
