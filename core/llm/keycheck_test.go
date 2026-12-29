package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckKey(t *testing.T) {
	credits := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":401,"message":"No auth credentials found"}}`))
			return
		}
		switch r.URL.Path {
		case "/key":
			w.Write([]byte(`{"data":{"label":"x","usage":1.5,"limit":10,"limit_remaining":8.5,"is_free_tier":false}}`))
		case "/credits":
			if !credits {
				w.WriteHeader(403)
				return
			}
			w.Write([]byte(`{"data":{"total_credits":20,"total_usage":19.25}}`))
		}
	}))
	defer srv.Close()

	c := &Client{APIKey: "good", BaseURL: srv.URL}
	k, err := c.CheckKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if k.Usage != 1.5 || *k.Limit != 10 || *k.LimitRemaining != 8.5 || k.CreditsLeft == nil || *k.CreditsLeft != 0.75 || k.CreditsTotal != 20 || k.CreditsUsed != 19.25 {
		t.Errorf("info = %+v", k)
	}
	// /credits refused: the key still works, credits unknown.
	credits = false
	k, err = c.CheckKey(context.Background())
	if err != nil || k.CreditsLeft != nil {
		t.Errorf("no credits: %+v %v", k, err)
	}
	// A wrong key, and no key.
	var api *APIError
	if _, err := (&Client{APIKey: "bad", BaseURL: srv.URL}).CheckKey(context.Background()); !errors.As(err, &api) || api.Status != 401 {
		t.Errorf("bad key: %v", err)
	}
	if _, err := (&Client{BaseURL: srv.URL}).CheckKey(context.Background()); !errors.As(err, &api) || api.Status != 401 {
		t.Errorf("no key: %v", err)
	}
}
