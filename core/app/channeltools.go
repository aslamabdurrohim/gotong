package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
	"github.com/aslamabdurrohim/gotong/core/webhook"
)

// Channel tools: an agent reads another channel, searches all messages, and
// posts in a channel (asks first). Other agents' DMs stay private.

const (
	readChannelMax   = 50   // messages per read_channel call
	readMessageMax   = 1500 // characters of one message in a read
	searchMessageMax = 20   // hits per search_messages call
)

func (a *App) addChannelTools(h *tools.FuncHost, svc func() *service.Service) {
	get := func(ctx context.Context) (*service.Service, string, error) {
		s := svc()
		if s == nil {
			return nil, "", errors.New("not ready")
		}
		handle := agent.AgentFrom(ctx)
		if handle == "" {
			return nil, "", errors.New("only agents can use this")
		}
		return s, handle, nil
	}
	channel := func(s *service.Service, handle, name string) (service.Channel, error) {
		id, err := webhook.ResolveChannel(s, name)
		if err != nil {
			return service.Channel{}, fmt.Errorf("%v; list_channels shows the names", err)
		}
		chs, err := s.Channels()
		if err != nil {
			return service.Channel{}, err
		}
		for _, c := range chs {
			if c.ID == id {
				return c, service.CanAgentSee(c, handle)
			}
		}
		return service.Channel{}, fmt.Errorf("no channel %q", name)
	}

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "list_channels",
			Description: "List the channels (name, topic, and the agent that answers there without an @mention).",
			InputSchema: tools.EmptySchema,
		},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			s, handle, err := get(ctx)
			if err != nil {
				return "", err
			}
			chs, err := s.Channels()
			if err != nil {
				return "", err
			}
			var b strings.Builder
			for _, c := range chs {
				if c.Archived || service.CanAgentSee(c, handle) != nil {
					continue
				}
				if c.Kind == store.KindDM {
					fmt.Fprintf(&b, "your DM with the user (channel %s)\n", c.ID)
					continue
				}
				fmt.Fprintf(&b, "#%s", c.Name)
				if c.Topic != "" {
					fmt.Fprintf(&b, ": %s", c.Topic)
				}
				if c.DefaultAgent != "" {
					fmt.Fprintf(&b, " (@%s answers there)", c.DefaultAgent)
				}
				b.WriteString("\n")
			}
			if b.Len() == 0 {
				return "No channels.", nil
			}
			return strings.TrimSpace(b.String()), nil
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "read_channel",
			Description: fmt.Sprintf("Read the newest messages of a channel, or of one thread, oldest first (at most %d). "+
				"Each message shows its time, who wrote it and its id (give the id as thread_id to read its thread).", readChannelMax),
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"channel":{"type":"string","description":"channel name, like main (empty: main)"},` +
				`"thread_id":{"type":"string","description":"a message id: read that message's thread"},` +
				`"limit":{"type":"integer","description":"how many of the newest messages (default 20)"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Channel  string `json:"channel"`
				ThreadID string `json:"thread_id"`
				Limit    int    `json:"limit"`
			}
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
			}
			s, handle, err := get(ctx)
			if err != nil {
				return "", err
			}
			ch, err := channel(s, handle, in.Channel)
			if err != nil {
				return "", err
			}
			var list []service.Message
			if in.ThreadID != "" {
				list, err = s.Thread(in.ThreadID)
				if err == nil && len(list) > 0 && list[0].ChannelID != ch.ID {
					err = errors.New("that thread is in another channel")
				}
			} else {
				list, err = s.History(ch.ID)
			}
			if err != nil {
				return "", err
			}
			n := in.Limit
			if n <= 0 {
				n = 20
			}
			n = min(n, readChannelMax)
			if len(list) > n {
				list = list[len(list)-n:]
			}
			if len(list) == 0 {
				return "No messages.", nil
			}
			var b strings.Builder
			for _, m := range list {
				writeAgentMessage(&b, m, readMessageMax)
			}
			return strings.TrimSpace(b.String()), nil
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "search_messages",
			Description: fmt.Sprintf("Find messages in all channels that contain words (at most %d, newest first), with their channel and id.", searchMessageMax),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"words to find"}},"required":["query"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Query string }
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Query) == "" {
				return "", errors.New("query is empty")
			}
			s, handle, err := get(ctx)
			if err != nil {
				return "", err
			}
			hits, err := s.Search(in.Query)
			if err != nil {
				return "", err
			}
			chs, err := s.Channels()
			if err != nil {
				return "", err
			}
			names := map[string]string{}
			for _, c := range chs {
				if service.CanAgentSee(c, handle) != nil {
					continue
				}
				names[c.ID] = "#" + c.Name
				if c.Kind == store.KindDM {
					names[c.ID] = "your DM"
				}
			}
			var b strings.Builder
			n := 0
			for _, m := range hits {
				where, ok := names[m.ChannelID]
				if !ok || n >= searchMessageMax {
					continue
				}
				n++
				b.WriteString(where)
				if m.ThreadRootID != "" {
					fmt.Fprintf(&b, ", thread %s", m.ThreadRootID)
				}
				b.WriteString(": ")
				writeAgentMessage(&b, m, 400)
			}
			if n == 0 {
				return "Nothing found.", nil
			}
			return strings.TrimSpace(b.String()), nil
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "recent_activity",
			Description: "What happened lately in Gotong: replies the agents finished, failed or stopped (and why), " +
				"questions waiting for the user, open coding tasks, and the cost. Use it for a daily digest or a status report.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"hours":{"type":"integer","description":"how far back (default 24, at most 168)"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Hours int }
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
			}
			s, handle, err := get(ctx)
			if err != nil {
				return "", err
			}
			return s.Digest(time.Now(), in.Hours, handle)
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "post_to_channel",
			Description: "Post a message in another channel (or a thread there) as yourself. It starts no agent, " +
				"even with an @mention: to hand work to an agent, mention it in your reply instead. The user approves each post.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"channel":{"type":"string","description":"channel name, like main"},` +
				`"text":{"type":"string","description":"the message (Markdown)"},` +
				`"thread_id":{"type":"string","description":"a message id: post in its thread"}},"required":["channel","text"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Channel  string `json:"channel"`
				Text     string `json:"text"`
				ThreadID string `json:"thread_id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle, err := get(ctx)
			if err != nil {
				return "", err
			}
			ch, err := channel(s, handle, in.Channel)
			if err != nil {
				return "", err
			}
			m, err := s.PostAs(handle, ch.ID, in.ThreadID, in.Text)
			if err != nil {
				return "", err
			}
			where := "#" + ch.Name
			if ch.Kind == store.KindDM {
				where = "your DM with the user"
			}
			return fmt.Sprintf("Posted in %s (message id %s).", where, m.ID), nil
		},
	})
}

// writeAgentMessage writes one message for an agent to read.
func writeAgentMessage(b *strings.Builder, m service.Message, max int) {
	who := m.Author
	switch m.AuthorType {
	case "agent":
		who = "@" + m.Author
	case "user":
		who = "the user"
	case "routine":
		who = "scheduled task " + m.Author
	case "system":
		who = "Gotong"
	}
	t := m.Text
	if m.Status == store.StatusDeleted {
		t = "(deleted)"
	}
	if len(t) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(t[cut]) {
			cut--
		}
		t = t[:cut] + fmt.Sprintf(" … (%d more characters)", len(t)-cut)
	}
	for _, f := range m.Files {
		t += fmt.Sprintf(" [file: %s]", f.Name)
	}
	fmt.Fprintf(b, "[%s] %s (id %s): %s\n\n", m.CreatedAt.Local().Format("2006-01-02 15:04"), who, m.ID, t)
}
