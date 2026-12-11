package app

import (
	"context"
	"errors"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// summarizeConversation is the service's Summarizer: the helper model (the
// one that reads long web pages, Settings → Web) folds new messages of a
// long conversation into its running summary.
func (a *App) summarizeConversation(ctx context.Context, previous string, lines []string) (string, string, llm.Usage, error) {
	if a.LLM == nil {
		return "", "", llm.Usage{}, errors.New("no model client yet")
	}
	model := a.helperModel(ctx)
	prev := strings.TrimSpace(previous)
	if prev == "" {
		prev = "(none yet)"
	}
	user := "Previous summary:\n" + prev + "\n\nNew messages, oldest first:\n<messages>\n" +
		strings.Join(lines, "\n") + "\n</messages>"
	res, err := a.LLM.StreamChat(ctx, llm.Request{
		Model: model,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: service.SummaryPrompt},
			{Role: llm.RoleUser, Content: user},
		},
	}, nil)
	var usage llm.Usage
	if res != nil {
		usage = res.Usage
	}
	if err != nil {
		return "", model, usage, err
	}
	return strings.TrimSpace(res.Content), model, usage, nil
}
