package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestWeeklyReviewSetting(t *testing.T) {
	var prompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Content any } `json:"messages"`
		}
		json.Unmarshal(b, &req)
		prompt, _ = req.Messages[len(req.Messages)-1].Content.(string)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"- Raise its step limit."}}],"usage":{"cost":0.0002}}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	svc, _, _ := builderSvc(t)
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}, Service: svc}

	if st := a.WeeklyReview(); st.On || st.Last != "" || st.Model == "" {
		t.Fatalf("start = %+v", st)
	}
	st, err := a.SetWeeklyReview(true)
	if err != nil || !st.On {
		t.Fatalf("on = %+v %v", st, err)
	}
	// Turned on mid-week: the first review is next Monday, not now.
	last, err := time.Parse(time.RFC3339, st.Last)
	if err != nil || time.Since(last) > time.Minute {
		t.Errorf("last = %q", st.Last)
	}
	if next, err := time.Parse(time.RFC3339, st.Next); err != nil || !next.After(time.Now()) || next.Weekday() != time.Monday || next.Hour() != 9 {
		t.Errorf("next = %q", st.Next)
	}
	a.reviewDone(time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local))
	if got := a.WeeklyReview().Last; !strings.HasPrefix(got, "2026-12-21T09:00:00") {
		t.Errorf("saved last = %q", got)
	}
	if st, _ := a.SetWeeklyReview(false); st.On {
		t.Error("still on")
	}

	text, model, usage, err := a.reviewAgent(context.Background(), "writer", "Agent @writer\n3 failed")
	if err != nil || text != "- Raise its step limit." || model == "" || usage.Cost != 0.0002 {
		t.Errorf("review = %q %q %+v %v", text, model, usage, err)
	}
	if !strings.Contains(prompt, "<week>\nAgent @writer\n3 failed\n</week>") || !strings.Contains(prompt, "@writer:") {
		t.Errorf("prompt = %q", prompt)
	}
	// Review now with no work yet.
	if _, err := a.ReviewNow(context.Background()); err == nil {
		t.Error("reviewed with no work")
	}
}
