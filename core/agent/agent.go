// Package agent runs the agent loop: call the model, run the tools it asks
// for, feed the results back, and repeat until it gives a final answer.
//
// Analogy: a chef working through one order ticket. Cook (call the model);
// if the recipe needs something from the pantry (a tool call), fetch it and
// keep cooking; plate the dish when nothing else is needed; give up after
// MaxSteps trips to the pantry.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Agent is the definition of one bot: its job, its brain, its limits.
type Agent struct {
	ID           string   `json:"id"`
	Handle       string   `json:"handle"` // used in @mentions, without "@"
	Name         string   `json:"name"`
	SystemPrompt string   `json:"systemPrompt"`
	Model        string   `json:"model"` // OpenRouter model ID
	Temperature  *float64 `json:"temperature,omitempty"`
	MaxSteps     int      `json:"maxSteps,omitempty"` // model calls per turn; default 8
	UseTools     bool     `json:"useTools"`
	// Fallbacks are tried in order when Model fails (OpenRouter routing).
	Fallbacks []string `json:"fallbacks,omitempty"`
	// ToolPolicy maps a tool name to PolicyAuto, PolicyAsk or PolicyDeny.
	// A key "<server>__*" sets every tool of that MCP server that has no
	// entry of its own, including tools the server adds later. Tools not
	// covered use DefaultPolicy.
	ToolPolicy map[string]string `json:"toolPolicy,omitempty"`

	// Skills are the names of skills this agent may load (see use_skill).
	Skills []string `json:"skills,omitempty"`

	// Color of the agent's bot icon, one of Colors. New agents get the
	// least used color.
	Color string `json:"color,omitempty"`

	// CanBuildAgents gives the agent the builder tools (BuilderTools): it
	// can look up models, agents and tools, and create or change other
	// agents after the user approves each change. Only the user can turn
	// this on (agent editor); agents and team files cannot.
	CanBuildAgents bool `json:"canBuildAgents,omitempty"`
}

// CheckError is returned by Hooks.Approve when a tool call was checked and
// refused before the user was asked (for example an unknown model ID in
// create_agent). The model sees the message and can fix its call.
type CheckError struct{ Err error }

func (e *CheckError) Error() string { return e.Err.Error() }
func (e *CheckError) Unwrap() error { return e.Err }

// Builder tools: given only to agents with CanBuildAgents.
const (
	ToolDesignGuide = "builtin__agent_design_guide"
	ToolListModels  = "builtin__list_models"
	ToolListAgents  = "builtin__list_agents"
	ToolListTools   = "builtin__list_tools"
	ToolCreateAgent = "builtin__create_agent"
	ToolUpdateAgent = "builtin__update_agent"
)

// BuilderTools are the tools that need CanBuildAgents.
var BuilderTools = []string{ToolDesignGuide, ToolListModels, ToolListAgents, ToolListTools, ToolCreateAgent, ToolUpdateAgent}

// IsBuilderTool reports whether tool is one of BuilderTools.
func IsBuilderTool(tool string) bool {
	for _, t := range BuilderTools {
		if t == tool {
			return true
		}
	}
	return false
}

// AlwaysAsk reports whether a tool asks the user every time, whatever the
// agent's tool policy says ("Always allow" is not saved for it): tools
// that change agents.
func AlwaysAsk(tool string) bool {
	return tool == ToolCreateAgent || tool == ToolUpdateAgent
}

// Colors are the bot icon colors, in the order new agents get them.
var Colors = []string{"blue", "green", "amber", "pink", "teal", "orange", "purple", "red", "sky", "lime"}

// ValidColor reports whether c is one of Colors.
func ValidColor(c string) bool {
	for _, x := range Colors {
		if x == c {
			return true
		}
	}
	return false
}

// PickColor returns the color used least in used (ties go to the earlier
// color in Colors).
func PickColor(used []string) string {
	count := map[string]int{}
	for _, c := range used {
		count[c]++
	}
	best := Colors[0]
	for _, c := range Colors {
		if count[c] < count[best] {
			best = c
		}
	}
	return best
}

// Tool policies: what happens when the agent wants to call a tool.
const (
	PolicyAuto = "auto" // run without asking
	PolicyAsk  = "ask"  // show an approval card and wait for the user
	PolicyDeny = "deny" // never run; the tool is not even offered to the model
)

// DefaultPolicy is used for tools an agent has no explicit policy for:
// Gotong's own built-in tools are harmless and run automatically; tools
// from MCP servers can act on the outside world, so they ask first.
func DefaultPolicy(tool string) string {
	if strings.HasPrefix(tool, "builtin__") {
		return PolicyAuto
	}
	return PolicyAsk
}

type ctxKey struct{}

// WithAgent records which agent is running, so tools such as memory can
// act on behalf of that agent.
func WithAgent(ctx context.Context, handle string) context.Context {
	return context.WithValue(ctx, ctxKey{}, handle)
}

// Turn is per-turn bookkeeping shared with tools: how often a tool was used
// in this turn (for limits such as "5 web searches per reply") and the cost
// of model calls a tool made itself (read_page asks a small model), which is
// added to the turn's usage.
type Turn struct {
	mu    sync.Mutex
	uses  map[string]int
	extra llm.Usage
}

type turnKey struct{}

// WithTurn starts per-turn bookkeeping (Runner.Run does this).
func WithTurn(ctx context.Context) (context.Context, *Turn) {
	t := &Turn{}
	return context.WithValue(ctx, turnKey{}, t), t
}

// TurnFrom returns the running turn, or nil outside an agent turn.
func TurnFrom(ctx context.Context) *Turn {
	t, _ := ctx.Value(turnKey{}).(*Turn)
	return t
}

// Use counts one use of name and returns the new count.
func (t *Turn) Use(name string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.uses == nil {
		t.uses = map[string]int{}
	}
	t.uses[name]++
	return t.uses[name]
}

// AddUsage adds the cost of a model call made by a tool.
func (t *Turn) AddUsage(u llm.Usage) {
	t.mu.Lock()
	t.extra = t.extra.Add(u)
	t.mu.Unlock()
}

// Usage is the cost of model calls tools made in this turn.
func (t *Turn) Usage() llm.Usage {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.extra
}

// AgentFrom returns the handle stored by WithAgent, or "".
func AgentFrom(ctx context.Context) string {
	h, _ := ctx.Value(ctxKey{}).(string)
	return h
}

// models returns the model list for OpenRouter fallbacks (nil if none).
func (a Agent) models() []string {
	if len(a.Fallbacks) == 0 {
		return nil
	}
	out := []string{a.Model}
	for _, m := range a.Fallbacks {
		if m = strings.TrimSpace(m); m != "" && m != a.Model {
			out = append(out, m)
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// PolicyFor returns the effective policy for a tool.
func (a Agent) PolicyFor(tool string) string {
	if IsBuilderTool(tool) {
		switch {
		case !a.CanBuildAgents || a.ToolPolicy[tool] == PolicyDeny:
			return PolicyDeny // not offered at all
		case AlwaysAsk(tool):
			return PolicyAsk
		}
		return PolicyAuto // looking things up is harmless
	}
	switch p := a.ToolPolicy[tool]; p {
	case PolicyAuto, PolicyAsk, PolicyDeny:
		return p
	}
	if w := ServerWildcard(tool); w != "" {
		switch p := a.ToolPolicy[w]; p {
		case PolicyAuto, PolicyAsk, PolicyDeny:
			return p
		}
	}
	return DefaultPolicy(tool)
}

// ServerWildcard is the policy key for "every tool of this MCP server that
// has no setting of its own" ("tasks__*" for "tasks__add_task"), so tools a
// server adds later get the setting the user chose for that server. "" for
// built-in tools and for keys that are wildcards already.
func ServerWildcard(tool string) string {
	i := strings.Index(tool, "__")
	if i <= 0 || strings.HasPrefix(tool, "builtin__") || strings.HasSuffix(tool, "__*") {
		return ""
	}
	return tool[:i] + "__*"
}

// IsServerWildcard reports whether a policy key is a server wildcard.
func IsServerWildcard(key string) bool {
	return strings.HasSuffix(key, "__*") && !strings.HasPrefix(key, "builtin__")
}

// Chatter is the part of the LLM client the loop needs (lets tests fake it).
type Chatter interface {
	StreamChat(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error)
}

// Hooks lets the caller watch a run. Any field may be nil.
type Hooks struct {
	OnDelta      func(d llm.Delta)
	OnToolCall   func(call llm.ToolCall)
	OnToolResult func(call llm.ToolCall, res tools.Result)
	// Approve is asked before each tool call. Nil means auto-approve.
	// Phase 1 will show an approval card in the UI here.
	Approve func(ctx context.Context, call llm.ToolCall) (bool, error)
	// Steer returns messages the user sent while this turn was working
	// (and forgets them). They are given to the model before its next
	// step, so it can change course. Nil means none.
	Steer func() []string
}

// SteerPrefix starts a message the user sent while the agent was working.
const SteerPrefix = "[New message from the user while you were working. Read it before you go on, and change your plan if it asks you to.]\n"

// Outcome is the result of one agent turn.
type Outcome struct {
	Final    string        // final answer text shown in the chat
	Messages []llm.Message // assistant + tool messages produced in this turn
	Usage    llm.Usage     // summed over all model calls
	Steps    int           // number of model calls
	HitLimit bool          // stopped because MaxSteps was reached
	Model    string        // model that actually answered (may be a fallback)
}

// Runner executes agent turns.
type Runner struct {
	LLM         Chatter
	Tools       tools.Host    // may be nil: the agent then has no tools
	ToolTimeout time.Duration // per tool call; default 60s
}

// Run executes one turn. history must already contain the system prompt
// and the conversation so far (see service.BuildContext).
func (r *Runner) Run(ctx context.Context, a Agent, history []llm.Message, h Hooks) (out Outcome, err error) {
	ctx = WithAgent(ctx, a.Handle)
	ctx, turn := WithTurn(ctx)
	defer func() { out.Usage = out.Usage.Add(turn.Usage()) }()
	maxSteps := a.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 8
	}

	var toolDefs []llm.Tool
	offered := map[string]bool{} // only these may run, whatever the model asks for
	if a.UseTools && r.Tools != nil {
		ts, err := r.Tools.List(ctx)
		if err != nil && len(ts) == 0 {
			return out, fmt.Errorf("list tools: %w", err)
		}
		// A partly failing host still gives us the healthy tools.
		allowed := ts[:0]
		for _, t := range ts {
			if a.PolicyFor(t.Name) != PolicyDeny {
				allowed = append(allowed, t)
				offered[t.Name] = true
			}
		}
		toolDefs = toLLMTools(allowed)
	}

	msgs := append([]llm.Message(nil), history...)
	for out.Steps < maxSteps {
		out.Steps++
		// OpenRouter requires the tools list on every request, not only the first.
		res, err := r.LLM.StreamChat(ctx, llm.Request{
			Model:       a.Model,
			Models:      a.models(),
			Messages:    compactOld(msgs, len(history), keepToolResults, oldToolLimit),
			Tools:       toolDefs,
			Temperature: a.Temperature,
		}, h.OnDelta)
		if res != nil {
			out.Usage = out.Usage.Add(res.Usage)
			if res.Model != "" {
				out.Model = res.Model
			}
		}
		if err != nil {
			if res != nil {
				out.Final = res.Content // keep partial text for the UI
			}
			return out, err
		}

		assistant := llm.Message{Role: llm.RoleAssistant, Content: res.Content, ToolCalls: res.ToolCalls}
		msgs = append(msgs, assistant)
		out.Messages = append(out.Messages, assistant)

		if len(res.ToolCalls) == 0 {
			out.Final = res.Content
			return out, nil
		}

		for _, call := range res.ToolCalls {
			result := r.runTool(ctx, call, offered, h)
			if err := ctx.Err(); err != nil {
				return out, err
			}
			toolMsg := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: result.Text}
			msgs = append(msgs, toolMsg)
			out.Messages = append(out.Messages, toolMsg)
		}
		if h.Steer != nil {
			for _, text := range h.Steer() {
				steer := llm.Message{Role: llm.RoleUser, Content: SteerPrefix + text}
				msgs = append(msgs, steer)
				out.Messages = append(out.Messages, steer)
			}
		}
	}

	out.HitLimit = true
	out.Final = fmt.Sprintf("(Stopped after %d steps without a final answer. Try a simpler request or raise the step limit.)", maxSteps)
	// One more call without tools, so the agent says where it got to
	// instead of leaving the work half done without a word.
	if len(toolDefs) > 0 {
		if summary := r.wrapUp(ctx, a, history, msgs, toolDefs, h, &out); summary != "" {
			out.Final = summary + fmt.Sprintf("\n\n(Stopped at the step limit of %d.)", maxSteps)
		}
	}
	return out, nil
}

// Within one run, only the newest keepToolResults tool results are sent in
// full; older ones (and the arguments of older tool calls, e.g. whole files
// an agent wrote) are cut to oldToolLimit characters. Every step resends
// the whole conversation, so without this an agent that reads and writes
// many files pays for them again on every step.
const (
	keepToolResults = 6
	oldToolLimit    = 2000
)

// compactOld returns the messages for the next request. Only the part this
// run added (from start on) is changed, and msgs itself is left as it is.
func compactOld(msgs []llm.Message, start, keep, limit int) []llm.Message {
	cut, n := -1, 0
	for i := len(msgs) - 1; i >= start && i >= 0; i-- {
		if msgs[i].Role == llm.RoleTool {
			n++
			if n == keep {
				cut = i
				break
			}
		}
	}
	if cut < 0 {
		return msgs
	}
	out := make([]llm.Message, len(msgs))
	copy(out, msgs)
	for i := start; i < cut; i++ {
		m := out[i]
		switch {
		case m.Role == llm.RoleTool && len(m.Content) > limit:
			m.Content = cutText(m.Content, limit) + fmt.Sprintf(
				"\n…(%d more characters left out to save space; call the tool again if you need them)", len(m.Content)-limit)
		case m.Role == llm.RoleAssistant && len(m.ToolCalls) > 0:
			calls := make([]llm.ToolCall, len(m.ToolCalls))
			copy(calls, m.ToolCalls)
			for j := range calls {
				if len(calls[j].Function.Arguments) > limit {
					calls[j].Function.Arguments = fmt.Sprintf(`{"note":"%d characters of arguments left out to save space"}`, len(calls[j].Function.Arguments))
				}
			}
			m.ToolCalls = calls
		}
		out[i] = m
	}
	return out
}

// cutText shortens s to at most n bytes without splitting a character.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// wrapUpPrompt is sent after the last allowed step.
const wrapUpPrompt = "You have used all your steps for this message and cannot call tools now. " +
	"In a few lines, say what you finished, what is not done yet, and what should happen next " +
	"(mention the teammate who should continue, if any)."

func (r *Runner) wrapUp(ctx context.Context, a Agent, history, msgs []llm.Message, toolDefs []llm.Tool, h Hooks, out *Outcome) string {
	req := llm.Request{
		Model:       a.Model,
		Models:      a.models(),
		Messages:    append(compactOld(msgs, len(history), keepToolResults, oldToolLimit), llm.Message{Role: llm.RoleUser, Content: wrapUpPrompt}),
		Tools:       toolDefs, // some providers want the tools whenever tool messages are present
		ToolChoice:  "none",
		Temperature: a.Temperature,
	}
	res, err := r.LLM.StreamChat(ctx, req, h.OnDelta)
	if res != nil {
		out.Usage = out.Usage.Add(res.Usage)
	}
	if err != nil || res == nil {
		return ""
	}
	return strings.TrimSpace(res.Content)
}

// runTool never returns a Go error: every problem becomes a tool result the
// model can read and recover from (e.g. retry with fixed JSON).
func (r *Runner) runTool(ctx context.Context, call llm.ToolCall, offered map[string]bool, h Hooks) tools.Result {
	if h.OnToolCall != nil {
		h.OnToolCall(call)
	}
	var res tools.Result
	if offered[call.Function.Name] {
		res = r.execTool(ctx, call, h)
	} else {
		// A tool this agent was not given (turned off, set to "Never", or
		// made up). Models can be talked into this by text they read.
		res = tools.Result{Text: fmt.Sprintf("The tool %q is not available to you. Answer without it.", call.Function.Name), IsError: true}
	}
	if h.OnToolResult != nil {
		h.OnToolResult(call, res)
	}
	return res
}

func (r *Runner) execTool(ctx context.Context, call llm.ToolCall, h Hooks) tools.Result {
	if r.Tools == nil {
		return tools.Result{Text: "No tools are available.", IsError: true}
	}
	args := json.RawMessage(call.Function.Arguments)
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var obj map[string]any
	if err := json.Unmarshal(args, &obj); err != nil {
		return tools.Result{
			Text:    fmt.Sprintf("Invalid arguments: expected a JSON object (%v). Please call the tool again with valid JSON.", err),
			IsError: true,
		}
	}

	if h.Approve != nil {
		ok, err := h.Approve(ctx, call)
		var bad *CheckError
		if errors.As(err, &bad) {
			return tools.Result{Text: bad.Error() + "\n(Nothing was shown to the user. Fix the call and try again.)", IsError: true}
		}
		if err != nil {
			return tools.Result{Text: "Approval failed: " + err.Error(), IsError: true}
		}
		if !ok {
			return tools.Result{Text: "The user denied this tool call. Do not retry it; continue without it or ask the user.", IsError: true}
		}
	}

	timeout := r.ToolTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := r.Tools.Call(tctx, call.Function.Name, args)
	if err != nil {
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			return tools.Result{Text: fmt.Sprintf("Tool timed out after %s.", timeout), IsError: true}
		}
		return tools.Result{Text: "Tool error: " + err.Error(), IsError: true}
	}
	if res.Text == "" {
		res.Text = "(no output)"
	}
	return res
}

func toLLMTools(ts []tools.Tool) []llm.Tool {
	out := make([]llm.Tool, 0, len(ts))
	for _, t := range ts {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = tools.EmptySchema
		}
		out = append(out, llm.Tool{
			Type:     "function",
			Function: llm.ToolFunction{Name: t.Name, Description: t.Description, Parameters: schema},
		})
	}
	return out
}
