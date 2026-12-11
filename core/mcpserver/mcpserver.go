// Package mcpserver offers Gotong as an MCP server, so other AI apps (Claude
// Desktop, Claude Code, Cursor…) can read channels, send messages and ask
// Gotong's agents for help. It runs on gotong-server at /v1/mcp, behind the
// same device token as the apps (Authorization: Bearer <token>).
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/webhook"
)

const (
	// DefaultWait and MaxWait are how long ask_agent waits for the reply.
	DefaultWait = 120 * time.Second
	MaxWait     = 10 * time.Minute
	// MaxRead is the most messages read_messages returns.
	MaxRead = 100
	// maxText cuts a long message in read_messages (a reply to ask_agent
	// is never cut).
	maxText = 4000
)

const instructions = `Gotong is the user's own team of AI agents in a Slack-like app.
Use list_channels and list_agents to see what is there, read_messages to read a channel,
send_message to post in a channel (agents answer there later), and ask_agent to give an
agent a task and wait for its answer. Messages you send are shown to the user as coming
from this app.`

type deviceKey struct{}

// WithDevice records which paired device makes the request (its name is
// shown as the author of messages it sends).
func WithDevice(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, deviceKey{}, name)
}

// Handler serves MCP (streamable HTTP, one request at a time, no sessions).
// svc returns the running service, or an error while it is not ready.
// Put it behind the device token check; WithDevice sets the author's name.
func Handler(svc func() (*service.Service, error), version string) http.Handler {
	cache := mcp.NewSchemaCache()
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		device, _ := r.Context().Value(deviceKey{}).(string)
		return newServer(svc, version, device, cache)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

type tools struct {
	svc    func() (*service.Service, error)
	author string
}

func newServer(svc func() (*service.Service, error), version, device string, cache *mcp.SchemaCache) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "gotong", Title: "Gotong", Version: version},
		&mcp.ServerOptions{Instructions: instructions, SchemaCache: cache})
	t := &tools{svc: svc, author: authorName(device)}
	mcp.AddTool(s, &mcp.Tool{Name: "list_channels",
		Description: "List Gotong's channels and direct messages, with their ids and the agents that answer in them."}, t.listChannels)
	mcp.AddTool(s, &mcp.Tool{Name: "list_agents",
		Description: "List Gotong's agents: their @handle, name, model and what they do."}, t.listAgents)
	mcp.AddTool(s, &mcp.Tool{Name: "read_messages",
		Description: "Read the newest messages of a channel (or of one thread), oldest first."}, t.readMessages)
	mcp.AddTool(s, &mcp.Tool{Name: "send_message",
		Description: "Post a message in a channel or thread. @mention an agent to make it answer there; this does not wait for the answer (use read_messages later, or ask_agent)."}, t.sendMessage)
	mcp.AddTool(s, &mcp.Tool{Name: "ask_agent",
		Description: "Give one of Gotong's agents a task or question and wait for its answer (by default in the agent's direct messages). The agent can use its own tools, files and memory."}, t.askAgent)
	return s
}

// authorName is how messages from this app show in Gotong.
func authorName(device string) string {
	device = strings.TrimSpace(device)
	if device == "" {
		return "mcp"
	}
	return "mcp " + device
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

type noArgs struct{}

func (t *tools) listChannels(_ context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	svc, err := t.svc()
	if err != nil {
		return nil, nil, err
	}
	chs, err := svc.Channels()
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	for _, c := range chs {
		if c.Archived {
			continue
		}
		switch c.Kind {
		case store.KindDM:
			fmt.Fprintf(&b, "DM with @%s (id %s)\n", c.DMAgent, c.ID)
		default:
			fmt.Fprintf(&b, "#%s (id %s)", c.Name, c.ID)
			if c.DefaultAgent != "" {
				fmt.Fprintf(&b, ": @%s answers messages without an @mention", c.DefaultAgent)
			}
			if c.Topic != "" {
				fmt.Fprintf(&b, ". Topic: %s", c.Topic)
			}
			b.WriteString("\n")
		}
	}
	if b.Len() == 0 {
		return text("No channels."), nil, nil
	}
	return text(strings.TrimSpace(b.String())), nil, nil
}

func (t *tools) listAgents(_ context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	svc, err := t.svc()
	if err != nil {
		return nil, nil, err
	}
	as := svc.Agents()
	sort.Slice(as, func(i, j int) bool { return as[i].Handle < as[j].Handle })
	var b strings.Builder
	for _, a := range as {
		fmt.Fprintf(&b, "@%s", a.Handle)
		if a.Name != "" && a.Name != a.Handle {
			fmt.Fprintf(&b, " (%s)", a.Name)
		}
		fmt.Fprintf(&b, ", model %s", a.Model)
		if d := firstLine(a.SystemPrompt); d != "" {
			if len(d) > 200 {
				d = cut(d, 200) + "…"
			}
			fmt.Fprintf(&b, ". %s", d)
		}
		b.WriteString("\n")
	}
	if b.Len() == 0 {
		return text("No agents."), nil, nil
	}
	return text(strings.TrimSpace(b.String())), nil, nil
}

type readIn struct {
	Channel string `json:"channel,omitempty" jsonschema:"the channel's name (for example main) or id; empty is #main"`
	Thread  string `json:"thread_id,omitempty" jsonschema:"a message id: read that message's thread instead"`
	Limit   int    `json:"limit,omitempty" jsonschema:"how many of the newest messages (default 20, at most 100)"`
}

func (t *tools) readMessages(_ context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, any, error) {
	svc, err := t.svc()
	if err != nil {
		return nil, nil, err
	}
	var list []service.Message
	if in.Thread != "" {
		if list, err = svc.Thread(in.Thread); err != nil {
			return nil, nil, fmt.Errorf("thread %q: %w", in.Thread, err)
		}
		if in.Channel != "" {
			chID, err := webhook.ResolveChannel(svc, in.Channel)
			if err != nil {
				return nil, nil, err
			}
			if len(list) > 0 && list[0].ChannelID != chID {
				return nil, nil, errors.New("that thread is in another channel")
			}
		}
	} else {
		chID, err := webhook.ResolveChannel(svc, in.Channel)
		if err != nil {
			return nil, nil, err
		}
		if list, err = svc.History(chID); err != nil {
			return nil, nil, err
		}
	}
	n := in.Limit
	if n <= 0 {
		n = 20
	}
	n = min(n, MaxRead)
	if len(list) > n {
		list = list[len(list)-n:]
	}
	if len(list) == 0 {
		return text("No messages."), nil, nil
	}
	var b strings.Builder
	for _, m := range list {
		writeMessage(&b, m, maxText)
	}
	return text(strings.TrimSpace(b.String())), nil, nil
}

type sendIn struct {
	Channel string `json:"channel,omitempty" jsonschema:"the channel's name (for example main) or id; empty is #main"`
	Text    string `json:"text" jsonschema:"the message; @mention an agent (for example @assistant) to make it answer"`
	Thread  string `json:"thread_id,omitempty" jsonschema:"a message id: reply in that message's thread"`
}

func (t *tools) sendMessage(_ context.Context, _ *mcp.CallToolRequest, in sendIn) (*mcp.CallToolResult, any, error) {
	svc, err := t.svc()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, nil, errors.New("text is empty")
	}
	chID, err := webhook.ResolveChannel(svc, in.Channel)
	if err != nil {
		return nil, nil, err
	}
	res, err := svc.SendAs(chID, in.Thread, in.Text, "webhook", t.author, "")
	if err != nil {
		return nil, nil, err
	}
	out := "Sent (message id " + res.Message.ID + ")."
	if len(res.Agents) > 0 {
		out += " Answering: @" + strings.Join(res.Agents, ", @") + ". Use read_messages later to see the answers."
	} else {
		out += " No agent was asked to answer."
	}
	return text(out), nil, nil
}

type askIn struct {
	Agent   string `json:"agent" jsonschema:"the agent's handle, for example assistant"`
	Text    string `json:"text" jsonschema:"the task or question"`
	Channel string `json:"channel,omitempty" jsonschema:"post in this channel (name or id) instead of the agent's direct messages"`
	Thread  string `json:"thread_id,omitempty" jsonschema:"a message id: continue in that message's thread"`
	Wait    int    `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the answer (default 120, at most 600)"`
}

func (t *tools) askAgent(ctx context.Context, _ *mcp.CallToolRequest, in askIn) (*mcp.CallToolResult, any, error) {
	svc, err := t.svc()
	if err != nil {
		return nil, nil, err
	}
	handle := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Agent), "@"))
	if _, ok := svc.Agent(handle); !ok {
		return nil, nil, fmt.Errorf("no agent @%s (see list_agents)", handle)
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, nil, errors.New("text is empty")
	}
	chID := service.DMChannelID(handle)
	if in.Channel != "" {
		if chID, err = webhook.ResolveChannel(svc, in.Channel); err != nil {
			return nil, nil, err
		}
	}
	wait := DefaultWait
	if in.Wait > 0 {
		wait = min(time.Duration(in.Wait)*time.Second, MaxWait)
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	res, err := svc.SendAndWait(wctx, chID, in.Thread, in.Text, "webhook", t.author, handle)
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	for _, m := range res.Replies {
		writeMessage(&b, m, 0)
	}
	where := "thread_id " + res.Message.ID
	if res.Message.ThreadRootID != "" {
		where = "thread_id " + res.Message.ThreadRootID
	}
	switch {
	case res.Steered:
		b.WriteString("The agent was already working here; it reads your message before its next step. Use read_messages to see its answer.\n")
	case !res.Done:
		fmt.Fprintf(&b, "Still working after %s. Use read_messages (channel %s) later to see the answer.\n", wait, chID)
	case len(res.Replies) == 0:
		b.WriteString("The agent finished without a reply.\n")
	}
	fmt.Fprintf(&b, "(To continue this conversation, ask again with %s.)", where)
	return text(strings.TrimSpace(b.String())), nil, nil
}

// writeMessage adds one message as "[time] @author (id …): text"; max 0 is
// no limit.
func writeMessage(b *strings.Builder, m service.Message, max int) {
	who := m.Author
	switch m.AuthorType {
	case "agent":
		who = "@" + m.Author
	case "user":
		who = "user"
	case "routine":
		who = "scheduled task " + m.Author
	}
	t := m.Text
	if m.Status == store.StatusDeleted {
		t = "(deleted)"
	}
	if max > 0 && len(t) > max {
		t = cut(t, max) + fmt.Sprintf(" … (%d more bytes)", len(t)-max)
	}
	for _, f := range m.Files {
		t += fmt.Sprintf("\n[file: %s, %s]", f.Name, f.Type)
	}
	fmt.Fprintf(b, "[%s] %s (id %s): %s\n\n", m.CreatedAt.Local().Format("2006-01-02 15:04"), who, m.ID, t)
}

func cut(s string, n int) string {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}
