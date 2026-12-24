package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestSetupCheck(t *testing.T) {
	credits := `{"data":{"total_credits":10,"total_usage":9.6}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":401,"message":"User not found."}}`))
			return
		}
		switch r.URL.Path {
		case "/key":
			w.Write([]byte(`{"data":{"usage":3.2,"limit":null,"limit_remaining":null}}`))
		case "/credits":
			w.Write([]byte(credits))
		case "/models":
			if r.URL.Query().Get("supported_parameters") == "tools" {
				w.Write([]byte(`{"data":[{"id":"good/tools","name":"Tools"}]}`))
				return
			}
			w.Write([]byte(`{"data":[{"id":"good/tools","name":"Tools"},{"id":"good/chat","name":"Chat only"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	svc, err := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "good/tools", UseTools: true},
		{Handle: "gone", Model: "old/model"},
		{Handle: "notools", Model: "good/chat", UseTools: true},
		{Handle: "plain", Model: "good/chat", Fallbacks: []string{"old/fallback"}},
	}, "assistant", service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "good"}, Service: svc}
	byID := func(cs []SetupCheck) map[string]SetupCheck {
		m := map[string]SetupCheck{}
		for _, c := range cs {
			m[c.ID] = c
		}
		return m
	}

	cs := a.RunSetupCheck(context.Background())
	m := byID(cs)
	if k := m["openrouter-key"]; k.Status != doctor.Warn || !strings.Contains(k.Detail, "$0.40 of credit") || k.Where != "keys" {
		t.Errorf("key = %+v", k)
	}
	if c := m["agent:gone"]; c.Status != doctor.Problem || !strings.Contains(c.Detail, "old/model is not on OpenRouter") || c.Where != "agent:gone" {
		t.Errorf("gone = %+v", c)
	}
	if c := m["agent:notools"]; c.Status != doctor.Warn || !strings.Contains(c.Detail, "can't use tools") {
		t.Errorf("notools = %+v", c)
	}
	if c := m["agent:plain"]; c.Status != doctor.Warn || !strings.Contains(c.Detail, "old/fallback") {
		t.Errorf("plain = %+v", c)
	}
	if _, ok := m["agent:assistant"]; ok {
		t.Error("a fine agent got a line of its own")
	}
	// Problems first, then warnings, then what works.
	rank := map[doctor.Status]int{doctor.Problem: 0, doctor.Warn: 1, doctor.OK: 2}
	for i := 1; i < len(cs); i++ {
		if rank[cs[i].Status] < rank[cs[i-1].Status] {
			t.Fatalf("not sorted at %d: %+v", i, cs)
		}
	}

	// Enough credit: the key line is OK and says how much is left.
	credits = `{"data":{"total_credits":10,"total_usage":2}}`
	if k := byID(a.RunSetupCheck(context.Background()))["openrouter-key"]; k.Status != doctor.OK || !strings.Contains(k.Detail, "Credit left: $8.00") {
		t.Errorf("key ok = %+v", k)
	}
	// A wrong key: a problem, and the agents' models are not judged.
	a.LLM.APIKey = "bad"
	m = byID(a.RunSetupCheck(context.Background()))
	if k := m["openrouter-key"]; k.Status != doctor.Problem || !strings.Contains(k.Detail, "refused the key") {
		t.Errorf("bad key = %+v", k)
	}
	if _, ok := m["agent:gone"]; ok {
		t.Error("models judged without a working model list")
	}
	// No key at all.
	a.LLM.APIKey = ""
	if k := byID(a.RunSetupCheck(context.Background()))["openrouter-key"]; k.Status != doctor.Problem || !strings.Contains(k.Detail, "No key") {
		t.Errorf("no key = %+v", k)
	}
}
