package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
	"github.com/aslamabdurrohim/gotong/core/webhook"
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
				fmt.Fprintf(&b, "[%d] from %s:\n%s\n\n", i+1, h.Name, h.Text)
			}
			return strings.TrimSpace(b.String()), nil
		},
	})
}

// addReadFileTool adds read_file: open a file sent earlier in the channel.
// Only the newest messages carry their files; older ones list them with an
// id in an "[Attached: …]" note.
func addReadFileTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: service.ReadFileTool,
			Description: "Open a file that was sent earlier in this channel (an image, PDF or text file). Older messages " +
				"only list their files as [Attached: name (kind, size, id file_…)]; give that id to see the file. " +
				fmt.Sprintf("At most %d files per reply.", service.MaxFileReads),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The file's id, for example file_123"}},"required":["id"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s := svc()
			if s == nil {
				return "", errors.New("read_file is only available to agents")
			}
			return s.ReadFile(ctx, in.ID)
		},
	})
}

// WebhookStatus is shown in the Settings view.
type WebhookStatus struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Port    int    `json:"port"`
	URL     string `json:"url"`
	Token   string `json:"token"`
	Error   string `json:"error,omitempty"`
}

// Webhook returns the webhook state, including the token (for copying).
func (a *App) Webhook() WebhookStatus {
	st := WebhookStatus{Enabled: a.settings.WebhookEnabled, Port: a.settings.WebhookPort}
	if st.Port == 0 {
		st.Port = webhook.DefaultPort
	}
	st.Running, _ = a.hook.Running()
	st.URL = fmt.Sprintf("http://127.0.0.1:%d/v1/message", st.Port)
	st.Token, _ = Keychain.Get(config.WebhookTokenSecret)
	st.Error = a.hookErr
	return st
}

// SetWebhook turns the webhook on or off and saves the setting.
func (a *App) SetWebhook(enabled bool, port int) (WebhookStatus, error) {
	if port < 0 || port > 65535 {
		return a.Webhook(), errors.New("port must be between 1 and 65535")
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh // keep fields saved by others (e.g. the connection mode)
	}
	a.settings.WebhookEnabled, a.settings.WebhookPort = enabled, port
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	if err != nil {
		return a.Webhook(), err
	}
	return a.Webhook(), a.applyWebhook()
}

// RegenerateWebhookToken makes a new token; the old one stops working.
func (a *App) RegenerateWebhookToken() (WebhookStatus, error) {
	tok, err := webhook.NewToken()
	if err == nil {
		err = Keychain.Set(config.WebhookTokenSecret, tok)
	}
	if err != nil {
		return a.Webhook(), err
	}
	return a.Webhook(), a.applyWebhook()
}

func (a *App) applyWebhook() error {
	a.hookErr = ""
	if !a.settings.WebhookEnabled {
		a.hook.Stop()
		return nil
	}
	tok, err := Keychain.Get(config.WebhookTokenSecret)
	if errors.Is(err, secrets.ErrNotFound) || tok == "" {
		if tok, err = webhook.NewToken(); err == nil {
			err = Keychain.Set(config.WebhookTokenSecret, tok)
		}
	}
	if err == nil {
		err = a.hook.Start(a.Service, a.settings.WebhookPort, tok)
	}
	if err != nil {
		a.hookErr = err.Error()
	}
	return err
}

// addSkillTool adds builtin__use_skill: an agent loads a skill's full
// instructions by name (it only sees names and descriptions until then).
func addSkillTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "use_skill",
			Description: "Load one of your skills by name and get its instructions. Do this before a task that matches a skill's description. " +
				"With file: read one of the files that come with the skill (its instructions list them).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"The skill's name"},` +
				`"file":{"type":"string","description":"Optional: a file of the skill, by its path, e.g. references/steps.md"}},"required":["name"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Name string `json:"name"`
				File string `json:"file"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle := svc(), agent.AgentFrom(ctx)
			if s == nil || handle == "" {
				return "", errors.New("skills are only available to agents")
			}
			if strings.TrimSpace(in.File) != "" {
				return s.LoadSkillFile(handle, in.Name, in.File)
			}
			return s.LoadSkill(handle, in.Name)
		},
	})
}
