package service

import (
	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// BuildContext is buildContext without a summary, files or pins (for tests).
func BuildContext(a agent.Agent, otherHandles []string, isDM bool, notes []store.Note, history []Message) []llm.Message {
	return buildContext(a, otherHandles, isDM, notes, history, store.Summary{}, nil, nil)
}
