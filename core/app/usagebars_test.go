package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestOpenRouterUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/key":
			w.Write([]byte(`{"data":{"usage":3,"limit":10,"limit_remaining":7}}`))
		case "/credits":
			w.Write([]byte(`{"data":{"total_credits":20,"total_usage":5}}`))
		}
	}))
	defer srv.Close()

	// No key: Gotong's month only.
	a := &App{dir: t.TempDir(), settings: config.Settings{MonthlyCapUSD: 25}, LLM: &llm.Client{BaseURL: srv.URL}}
	u := a.OpenRouterUsage(context.Background())
	if u.HasKey || u.MonthlyCapUSD != 25 || u.CreditsTotal != nil || u.Error != "" {
		t.Errorf("no key: %+v", u)
	}
	reset, err := time.Parse(time.RFC3339, u.ResetsAt)
	if err != nil || reset.Day() != 1 || !reset.After(time.Now()) || reset.Sub(time.Now()) > 32*24*time.Hour {
		t.Errorf("resets at %q (%v)", u.ResetsAt, err)
	}

	a.LLM.APIKey = "k"
	u = a.OpenRouterUsage(context.Background())
	if !u.HasKey || u.CreditsTotal == nil || *u.CreditsTotal != 20 || *u.CreditsUsed != 5 || *u.KeyLimit != 10 || *u.KeyUsed != 3 {
		t.Errorf("with a key: %+v", u)
	}

	// OpenRouter can't be reached: the month still shows, with the reason.
	srv.Close()
	u = a.OpenRouterUsage(context.Background())
	if u.Error == "" || u.CreditsTotal != nil || u.MonthlyCapUSD != 25 {
		t.Errorf("offline: %+v", u)
	}
}
