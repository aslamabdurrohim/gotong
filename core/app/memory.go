package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// addMemoryTools adds remember / forget_note to the built-in tools. Notes
// belong to the agent that calls the tool, and are added to its
// instructions on every run (see buildContext in core/service/context.go).
func addMemoryTools(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "remember",
			Description: "Save a short note you should remember in future conversations " +
				"(a preference, a fact about the user, how they like work done). Keep it to one sentence.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"note":{"type":"string","description":"The note, one short sentence"}},"required":["note"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Note string `json:"note"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle, err := memoryCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			n, err := s.AddNoteBy(handle, in.Note, "agent")
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Saved note %s.", n.ID), nil
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "forget_note",
			Description: "Delete one of your saved notes by its id (shown in your instructions as [id]).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle, err := memoryCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			if err := s.DeleteNoteBy(handle, in.ID, "agent"); err != nil {
				return "", fmt.Errorf("note %s: %w", in.ID, err)
			}
			return "Deleted.", nil
		},
	})
}

func memoryCaller(ctx context.Context, svc func() *service.Service) (*service.Service, string, error) {
	s := svc()
	handle := agent.AgentFrom(ctx)
	if s == nil || handle == "" {
		return nil, "", errors.New("memory is only available to agents")
	}
	return s, handle, nil
}
