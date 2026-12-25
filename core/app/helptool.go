package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/helpdocs"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// HelpTool is the built-in tool that answers questions about Gotong itself.
const HelpTool = "gotong_help"

// addHelpTool adds gotong_help: it searches Gotong's own docs (built into
// the server), so agents can answer "how do I … in Gotong?".
func addHelpTool(h *tools.FuncHost) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: HelpTool,
			Description: "Look up how Gotong (this app) works: its features, settings, menus and setup. Use it when the user " +
				"asks how to do something in Gotong or what a setting does, then answer in a few clear steps. " +
				"Give key words, like \"remind me message\" or \"Telegram group\".",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"question":{"type":"string","description":"What the user wants to do, in key words"}},"required":["question"]}`),
		},
		Fn: func(_ context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Question string `json:"question"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			hits := helpdocs.Search(in.Question, 4)
			if len(hits) == 0 {
				return "", errors.New("nothing in Gotong's docs matches; try other key words")
			}
			var b strings.Builder
			b.WriteString("From Gotong's docs (best matches first):\n")
			for _, s := range hits {
				text := s.Text
				if len(text) > 2500 {
					text = text[:2500] + "…"
				}
				fmt.Fprintf(&b, "\n### %s (%s)\n%s\n", s.Title, s.File, text)
			}
			return b.String(), nil
		},
	})
}
