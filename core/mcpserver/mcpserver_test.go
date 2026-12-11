package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// echoLLM answers with what it got last.
type echoLLM struct{}

func (echoLLM) StreamChat(_ context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	last := req.Messages[len(req.Messages)-1]
	return &llm.Result{Content: fmt.Sprintf("%s got: %s", req.Model, last.Content)}, nil
}

type nopEmitter struct{}

func (nopEmitter) Emit(string, any) {}

func TestMCPServer(t *testing.T) {
	svc, err := service.New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Name: "Assistant", Model: "A", SystemPrompt: "You are @assistant.\nMore."},
		{Handle: "writer", Model: "W"},
	}, "assistant", nopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.WaitBackground()
	h := Handler(func() (*service.Service, error) { return svc, nil }, "test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(WithDevice(r.Context(), "laptop")))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tl, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range tl.Tools {
		names = append(names, x.Name)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "ask_agent,list_agents,list_channels,read_messages,send_message" {
		t.Errorf("tools = %v", names)
	}

	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String(), res.IsError
	}

	if out, _ := call("list_channels", nil); !strings.Contains(out, "#main (id main)") || !strings.Contains(out, "DM with @writer (id dm-writer)") {
		t.Errorf("channels: %s", out)
	}
	if out, _ := call("list_agents", nil); !strings.Contains(out, "@assistant (Assistant), model A. You are @assistant.") || strings.Contains(out, "More.") {
		t.Errorf("agents: %s", out)
	}

	// ask_agent: in the agent's DM, waits for the reply.
	out, isErr := call("ask_agent", map[string]any{"agent": "@writer", "text": "write a haiku"})
	if isErr || !strings.Contains(out, "@writer") || !strings.Contains(out, "W got:") || !strings.Contains(out, "thread_id") {
		t.Errorf("ask: %v %s", isErr, out)
	}
	hist, _ := svc.History(service.DMChannelID("writer"))
	if len(hist) < 1 || hist[0].AuthorType != "webhook" || hist[0].Author != "mcp laptop" {
		t.Errorf("dm history: %+v", hist)
	}
	if _, isErr := call("ask_agent", map[string]any{"agent": "nobody", "text": "x"}); !isErr {
		t.Error("unknown agent: no error")
	}

	// send_message does not wait; read_messages shows it.
	if out, isErr := call("send_message", map[string]any{"channel": "#main", "text": "hello team"}); isErr || !strings.Contains(out, "Answering: @assistant") {
		t.Errorf("send: %v %s", isErr, out)
	}
	if _, isErr := call("send_message", map[string]any{"channel": "nope", "text": "x"}); !isErr {
		t.Error("unknown channel: no error")
	}
	svc.WaitBackground()
	out, _ = call("read_messages", map[string]any{"channel": "main", "limit": 2})
	if !strings.Contains(out, "mcp laptop") || !strings.Contains(out, "hello team") || !strings.Contains(out, "@assistant (id") {
		t.Errorf("read: %s", out)
	}
}
