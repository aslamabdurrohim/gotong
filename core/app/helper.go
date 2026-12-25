package app

import (
	"context"
	"errors"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// helperAsk is the service's Helper: one small job on the helper model
// (Settings → Web search's reading model), like "What did I miss?".
func (a *App) helperAsk(ctx context.Context, system, user string) (string, string, llm.Usage, error) {
	if a.LLM == nil {
		return "", "", llm.Usage{}, errors.New("no model client yet")
	}
	model := a.helperModel(ctx)
	res, err := a.LLM.StreamChat(ctx, llm.Request{
		Model: model,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: system},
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
	text := strings.TrimSpace(res.Content)
	if text == "" {
		return "", model, usage, errors.New("the model gave no answer")
	}
	return text, model, usage, nil
}
