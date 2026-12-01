// Package service is the headless core of Gotong: the "kitchen".
// The desktop shell (Wails), the CLI, and later an HTTP server are only
// "dining rooms" that call this API and listen to its events.
//
// Phase 0 keeps conversations in memory. Phase 1 replaces that with
// SQLite (an event log plus read views) behind the same methods.
package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Event names emitted by the service.
const (
	EvMessage  = "chat:message" // a message was added (user or final agent reply)
	EvRunStart = "run:start"    // an agent started working
	EvRunDelta = "run:delta"    // streamed text from an agent
	EvRunTool  = "run:tool"     // a tool call started or finished
	EvRunEnd   = "run:end"      // an agent finished (ok, error or cancelled)
)

// Emitter delivers events to whoever is listening (UI, CLI, ...).
type Emitter interface {
	Emit(event string, data any)
}

// EmitterFunc adapts a function to Emitter.
type EmitterFunc func(event string, data any)

func (f EmitterFunc) Emit(event string, data any) { f(event, data) }

// Message is one chat message as shown in the UI.
type Message struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	AuthorType     string    `json:"authorType"` // "user" or "agent"
	Author         string    `json:"author"`     // "you" or the agent handle
	Text           string    `json:"text"`
	Status         string    `json:"status"` // "done", "failed", "cancelled"
	CreatedAt      time.Time `json:"createdAt"`
}

// RunStart is the payload of EvRunStart.
type RunStart struct {
	RunID          string `json:"runId"`
	ConversationID string `json:"conversationId"`
	Agent          string `json:"agent"`
	AgentName      string `json:"agentName"`
}

// RunDelta is the payload of EvRunDelta.
type RunDelta struct {
	RunID     string `json:"runId"`
	Text      string `json:"text,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
}

// RunTool is the payload of EvRunTool.
type RunTool struct {
	RunID   string `json:"runId"`
	CallID  string `json:"callId"`
	Tool    string `json:"tool"`
	Args    string `json:"args"`
	Phase   string `json:"phase"` // "start" or "end"
	Result  string `json:"result,omitempty"`
	IsError bool   `json:"isError,omitempty"`
}

// RunEnd is the payload of EvRunEnd.
type RunEnd struct {
	RunID   string    `json:"runId"`
	Status  string    `json:"status"` // "done", "failed", "cancelled"
	Error   string    `json:"error,omitempty"`
	Usage   llm.Usage `json:"usage"`
	Steps   int       `json:"steps"`
	Message *Message  `json:"message,omitempty"`
}

// Service is safe for concurrent use.
type Service struct {
	runner *agent.Runner
	emit   Emitter

	mu       sync.Mutex
	agents   map[string]agent.Agent // by handle
	order    []string               // handles in display order
	defAgent string
	convs    map[string][]Message
	convLock map[string]*sync.Mutex // one active turn per conversation
	runs     map[string]context.CancelFunc

	seq atomic.Int64
}

// New creates a service. defaultHandle answers messages without @mentions.
func New(runner *agent.Runner, agents []agent.Agent, defaultHandle string, emit Emitter) (*Service, error) {
	if len(agents) == 0 {
		return nil, errors.New("at least one agent is required")
	}
	if emit == nil {
		emit = EmitterFunc(func(string, any) {})
	}
	s := &Service{
		runner:   runner,
		emit:     emit,
		agents:   map[string]agent.Agent{},
		convs:    map[string][]Message{},
		convLock: map[string]*sync.Mutex{},
		runs:     map[string]context.CancelFunc{},
	}
	for _, a := range agents {
		h := strings.ToLower(strings.TrimPrefix(a.Handle, "@"))
		if h == "" {
			return nil, fmt.Errorf("agent %q has no handle", a.Name)
		}
		if _, dup := s.agents[h]; dup {
			return nil, fmt.Errorf("duplicate agent handle @%s", h)
		}
		a.Handle = h
		s.agents[h] = a
		s.order = append(s.order, h)
	}
	s.defAgent = strings.ToLower(strings.TrimPrefix(defaultHandle, "@"))
	if _, ok := s.agents[s.defAgent]; !ok {
		s.defAgent = s.order[0]
	}
	return s, nil
}

// Agents returns the agents in display order.
func (s *Service) Agents() []agent.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agent.Agent, 0, len(s.order))
	for _, h := range s.order {
		out = append(out, s.agents[h])
	}
	return out
}

// History returns a copy of a conversation's messages.
func (s *Service) History(convID string) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.convs[convID]...)
}

// SendResult tells the caller what was started.
type SendResult struct {
	Message Message  `json:"message"`
	Agents  []string `json:"agents"` // handles that will answer, in order
}

// Send stores a user message and starts the mentioned agents (or the
// default agent) in the background. Several mentioned agents answer one
// after another, so each one sees the replies before it — e.g.
// "@researcher find X, then @writer summarize".
func (s *Service) Send(convID, text string) (SendResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return SendResult{}, errors.New("empty message")
	}
	if convID == "" {
		convID = "main"
	}
	msg := Message{
		ID: s.newID("msg"), ConversationID: convID, AuthorType: "user", Author: "you",
		Text: text, Status: "done", CreatedAt: time.Now(),
	}
	s.mu.Lock()
	s.convs[convID] = append(s.convs[convID], msg)
	handles := s.route(text)
	lock := s.convLock[convID]
	if lock == nil {
		lock = &sync.Mutex{}
		s.convLock[convID] = lock
	}
	s.mu.Unlock()
	s.emit.Emit(EvMessage, msg)

	go func() {
		lock.Lock() // wait for an earlier turn in this conversation to finish
		defer lock.Unlock()
		for _, h := range handles {
			if !s.runAgent(convID, h) {
				return // stop the chain if a run was cancelled
			}
		}
	}()
	return SendResult{Message: msg, Agents: handles}, nil
}

// Cancel stops a running agent. Unknown IDs are ignored.
func (s *Service) Cancel(runID string) {
	s.mu.Lock()
	cancel := s.runs[runID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

var mentionRE = regexp.MustCompile(`(?:^|[^\w@])@([a-zA-Z0-9_-]+)`)

// route returns the agents to run, in mention order. Caller holds s.mu.
func (s *Service) route(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionRE.FindAllStringSubmatch(text, -1) {
		h := strings.ToLower(m[1])
		if _, ok := s.agents[h]; ok && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		out = []string{s.defAgent}
	}
	return out
}

// runAgent runs one agent turn. It returns false if the run was cancelled.
func (s *Service) runAgent(convID, handle string) bool {
	s.mu.Lock()
	a := s.agents[handle]
	history := append([]Message(nil), s.convs[convID]...)
	others := make([]string, 0, len(s.order))
	for _, h := range s.order {
		if h != handle {
			others = append(others, h)
		}
	}
	runID := s.newID("run")
	ctx, cancel := context.WithCancel(context.Background())
	s.runs[runID] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.runs, runID)
		s.mu.Unlock()
	}()

	s.emit.Emit(EvRunStart, RunStart{RunID: runID, ConversationID: convID, Agent: a.Handle, AgentName: a.Name})

	batch := newBatcher(40*time.Millisecond, func(text, reasoning string) {
		s.emit.Emit(EvRunDelta, RunDelta{RunID: runID, Text: text, Reasoning: reasoning})
	})
	out, err := s.runner.Run(ctx, a, BuildContext(a, others, history), agent.Hooks{
		OnDelta: func(d llm.Delta) { batch.add(d.Content, d.Reasoning) },
		OnToolCall: func(c llm.ToolCall) {
			batch.flush() // keep text and tool cards in order
			s.emit.Emit(EvRunTool, RunTool{RunID: runID, CallID: c.ID, Tool: c.Function.Name, Args: c.Function.Arguments, Phase: "start"})
		},
		OnToolResult: func(c llm.ToolCall, r tools.Result) {
			s.emit.Emit(EvRunTool, RunTool{RunID: runID, CallID: c.ID, Tool: c.Function.Name, Args: c.Function.Arguments,
				Phase: "end", Result: truncate(r.Text, 4000), IsError: r.IsError})
		},
	})
	batch.stop()

	end := RunEnd{RunID: runID, Status: "done", Usage: out.Usage, Steps: out.Steps}
	switch {
	case errors.Is(err, context.Canceled):
		end.Status = "cancelled"
	case err != nil:
		end.Status, end.Error = "failed", err.Error()
	}

	text := out.Final
	if text == "" && end.Status != "done" {
		text = "(" + end.Status + ")"
	}
	if text != "" {
		reply := Message{
			ID: s.newID("msg"), ConversationID: convID, AuthorType: "agent", Author: a.Handle,
			Text: text, Status: end.Status, CreatedAt: time.Now(),
		}
		s.mu.Lock()
		s.convs[convID] = append(s.convs[convID], reply)
		s.mu.Unlock()
		end.Message = &reply
	}
	s.emit.Emit(EvRunEnd, end)
	return end.Status != "cancelled"
}

func (s *Service) newID(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixMilli(), s.seq.Add(1))
}

// MaxContextMessages bounds how much chat history is sent to the model.
// Phase 1 replaces this with a token budget.
const MaxContextMessages = 40

// BuildContext turns the shared chat into the message list one agent sees.
// The model API only knows user/assistant roles, so the agent's own past
// replies become "assistant" and everything else (you and other agents)
// becomes "user", prefixed with who said it.
func BuildContext(a agent.Agent, otherHandles []string, history []Message) []llm.Message {
	var sys strings.Builder
	sys.WriteString(a.SystemPrompt)
	fmt.Fprintf(&sys, "\n\nYou are @%s", a.Handle)
	if a.Name != "" {
		fmt.Fprintf(&sys, " (%s)", a.Name)
	}
	sys.WriteString(" in a group chat with the user")
	if len(otherHandles) > 0 {
		sys.WriteString(" and other AI agents: @" + strings.Join(otherHandles, ", @"))
	}
	sys.WriteString(". Messages from others start with [@name]. Reply only as yourself, without a [@name] prefix.")

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: sys.String()}}
	if len(history) > MaxContextMessages {
		history = history[len(history)-MaxContextMessages:]
	}
	for _, m := range history {
		if m.AuthorType == "agent" && m.Author == a.Handle {
			msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Content: m.Text})
			continue
		}
		who := "user"
		if m.AuthorType == "agent" {
			who = m.Author
		}
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: "[@" + who + "]: " + m.Text})
	}
	return msgs
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("\n… (%d more bytes)", len(s)-n)
}

// batcher groups streamed pieces so the UI gets ~25 updates per second
// instead of one event per token.
type batcher struct {
	mu        sync.Mutex
	text, rsn strings.Builder
	send      func(text, reasoning string)
	done      chan struct{}
	wg        sync.WaitGroup
}

func newBatcher(every time.Duration, send func(text, reasoning string)) *batcher {
	b := &batcher{send: send, done: make(chan struct{})}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				b.flush()
			case <-b.done:
				return
			}
		}
	}()
	return b
}

func (b *batcher) add(text, reasoning string) {
	b.mu.Lock()
	b.text.WriteString(text)
	b.rsn.WriteString(reasoning)
	b.mu.Unlock()
}

func (b *batcher) flush() {
	b.mu.Lock()
	defer b.mu.Unlock() // held while sending, so pieces stay in order
	if b.text.Len() == 0 && b.rsn.Len() == 0 {
		return
	}
	text, rsn := b.text.String(), b.rsn.String()
	b.text.Reset()
	b.rsn.Reset()
	b.send(text, rsn)
}

func (b *batcher) stop() {
	close(b.done)
	b.wg.Wait()
	b.flush()
}
