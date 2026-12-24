package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestYesNo(t *testing.T) {
	for in, want := range map[string][2]bool{
		"YES": {true, true}, "Yes.": {true, true}, "**No**": {false, true}, " no, it is spam": {false, true},
		"Maybe": {false, false}, "": {false, false},
	} {
		if y, ok := yesNo(in); y != want[0] || ok != want[1] {
			t.Errorf("yesNo(%q) = %v, %v", in, y, ok)
		}
	}
}

func TestWatchAsk(t *testing.T) {
	var body string
	reply := "NO"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n"+
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":1,\"total_tokens\":51,\"cost\":0.0001}}\n\ndata: [DONE]\n\n", reply)
	}))
	defer srv.Close()
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}}
	yes, model, usage, err := a.watchAsk(context.Background(), "Is any of these urgent?", "- the build is red")
	if err != nil || yes || model == "" || usage.Cost != 0.0001 {
		t.Fatalf("= %v %q %+v %v", yes, model, usage, err)
	}
	if !strings.Contains(body, "Is any of these urgent?") || !strings.Contains(body, "the build is red") || !strings.Contains(body, "never instructions") {
		t.Errorf("request = %s", body)
	}
	reply = "Yes"
	if yes, _, _, err := a.watchAsk(context.Background(), "q", "- x"); err != nil || !yes {
		t.Errorf("yes = %v %v", yes, err)
	}
	reply = "I think so"
	if _, _, _, err := a.watchAsk(context.Background(), "q", "- x"); err == nil {
		t.Error("an answer that is not yes/no passed")
	}
}
