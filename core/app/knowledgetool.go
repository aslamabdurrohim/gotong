package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// addKnowledgeTool adds search_knowledge to the built-in tools. It searches
// the knowledge files of the agent that calls it.
func addKnowledgeTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "search_knowledge",
			Description: "Search your knowledge files (documents the user gave you). Use a few key words.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Key words to look for"}},"required":["query"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle := svc(), agent.AgentFrom(ctx)
			if s == nil || handle == "" {
				return "", errors.New("knowledge search is only available to agents")
			}
			hits, err := s.SearchDocuments(handle, in.Query)
			if err != nil {
				return "", err
			}
			if len(hits) == 0 {
				return "No matches in your knowledge files. Try other or fewer words.", nil
			}
			var b strings.Builder
			for i, h := range hits {
				agent.LinksFrom(ctx).AddFrom(h.Text) // the user's own file
				fmt.Fprintf(&b, "[%d] from %s:\n%s\n\n", i+1, h.Name, h.Text)
			}
			return strings.TrimSpace(b.String()), nil
		},
	})
}
