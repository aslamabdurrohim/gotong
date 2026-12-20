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
	"log"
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
	MaxSteps     int      `json:"maxSteps,omitempty"` // model calls per turn; default 8, at most 50
	// MaxCostUSD and MaxMinutes limit one reply (0 = no limit). Time spent
	// waiting for the user (approval cards) does not count.
	MaxCostUSD float64 `json:"maxCostUsd,omitempty"`
	MaxMinutes float64 `json:"maxMinutes,omitempty"`
	// RepeatLimit: a tool call that gives the same result for the same
	// input this many times gets a note; two more and the reply stops.
	// 0 = 3, negative = off.
	RepeatLimit int  `json:"repeatLimit,omitempty"`
	UseTools    bool `json:"useTools"`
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

	// AllTools sends every tool on every step. Off (the default), large
	// groups (each MCP server, the agent-builder tools) wait until the
	// model loads them with load_tools, so each step sends fewer tokens.
	AllTools bool `json:"allTools,omitempty"`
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

	ToolListSkills    = "builtin__list_skills"
	ToolCreateSkill   = "builtin__create_skill"
	ToolUpdateSkill   = "builtin__update_skill"
	ToolListRoutines  = "builtin__list_routines"
	ToolCreateRoutine = "builtin__create_routine"
	ToolUpdateRoutine = "builtin__update_routine"

	// Doctor tools: find what is wrong with Gotong (read only) and make
	// one named repair (always asks, backs up first).
	ToolDiagnose = "builtin__diagnose"
	ToolFixIssue = "builtin__fix_issue"

	// ToolInstallSkills installs skills from a GitHub repo (always asks).
	ToolInstallSkills = "builtin__install_skills"
)

// BuilderTools are the tools that need CanBuildAgents.
var BuilderTools = []string{ToolDesignGuide, ToolListModels, ToolListAgents, ToolListTools, ToolCreateAgent, ToolUpdateAgent,
	ToolListSkills, ToolCreateSkill, ToolUpdateSkill, ToolListRoutines, ToolCreateRoutine, ToolUpdateRoutine,
	ToolDiagnose, ToolFixIssue, ToolInstallSkills}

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
// that change agents, skills, routines or Gotong's own files (fix_issue).
func AlwaysAsk(tool string) bool {
	switch tool {
	case ToolCreateAgent, ToolUpdateAgent, ToolCreateSkill, ToolUpdateSkill, ToolCreateRoutine, ToolUpdateRoutine, ToolFixIssue, ToolInstallSkills:
		return true
	}
	return false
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

// askFirstBuiltins are built-in tools that ask before they run unless the
// user chose otherwise (Always allow, or a policy on the agent):
//   - run_go builds and runs code the agent may have written (go test runs
//     test files, TestMain, init), and claude_code hands a job to Claude
//     Code. Both can run code on the server.
//   - write_file, edit_file and delete_file change the task's files, which
//     run_go and Claude Code then run.
//   - remember saves a note that goes into every later run, so one bad web
//     page could leave a lasting instruction (you see the note on the card).
var askFirstBuiltins = map[string]bool{
	"builtin__run_go":      true,
	"builtin__claude_code": true,
	"builtin__write_file":  true,
	"builtin__edit_file":   true,
	"builtin__delete_file": true,
	"builtin__remember":    true,
}

// DefaultPolicy is used for tools an agent has no explicit policy for:
// Gotong's own built-in tools run automatically, except the ones that can
// run code, change files or save memory (askFirstBuiltins); tools from MCP
// servers can act on the outside world, so they ask first.
func DefaultPolicy(tool string) string {
	if askFirstBuiltins[tool] {
		return PolicyAsk
	}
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
	mu       sync.Mutex
	uses     map[string]int
	extra    llm.Usage
	attached []llm.Message
}

// Attach adds a message (for example a file as content parts) that the
// model gets right after this step's tool results.
func (t *Turn) Attach(m llm.Message) {
	t.mu.Lock()
	t.attached = append(t.attached, m)
	t.mu.Unlock()
}

// takeAttached returns and clears the attached messages.
func (t *Turn) takeAttached() []llm.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.attached
	t.attached = nil
	return out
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
	HitLimit bool          // stopped at a limit (see Limit)
	Limit    string        // which limit: LimitSteps, LimitCost, LimitTime or LimitRepeat
	Model    string        // model that actually answered (may be a fallback)
}

// Runner executes agent turns.
type Runner struct {
	LLM         Chatter
	Tools       tools.Host    // may be nil: the agent then has no tools
	ToolTimeout time.Duration // per tool call; default 60s
}

// Run executes one turn: it asks the model, runs the tools it calls, and
// repeats until the model answers in words or a limit stops it. history
// must already contain the system prompt and the conversation so far (see
// buildContext in core/service/context.go).
func (r *Runner) Run(ctx context.Context, a Agent, history []llm.Message, h Hooks) (out Outcome, err error) {
	ctx = WithAgent(ctx, a.Handle)
	ctx, turn := WithTurn(ctx)
	defer func() { out.Usage = out.Usage.Add(turn.Usage()) }()

	t := &turnRun{r: r, a: a, h: h, out: &out, turn: turn, history: history,
		maxSteps: a.maxSteps(),
		meter:    &meter{a: a, start: time.Now(), now: time.Now},
		repeats:  &repeats{limit: a.repeatLimit()}}
	t.pauseMeterWhileApproving()
	if err := t.listTools(ctx); err != nil {
		return out, err
	}
	t.msgs = append([]llm.Message(nil), history...)
	if len(t.toolDefs) > 0 {
		// Limits matter for work in many steps; an agent without tools
		// answers in one, so its prompt stays as it is.
		t.msgs = withLimits(t.msgs, a)
	}

	for {
		if limit := t.limitBeforeStep(); limit != "" {
			t.stopAtLimit(ctx, limit)
			return out, nil
		}
		res, err := t.askModel(ctx)
		if err != nil {
			return out, err
		}
		if len(res.ToolCalls) == 0 {
			if t.retryNonAnswer(res) {
				continue
			}
			t.finishWithAnswer(res)
			return out, nil
		}
		limit, err := t.runToolCalls(ctx, res.ToolCalls)
		if err != nil {
			return out, err
		}
		t.addAttachedAndSteering()
		if limit != "" {
			t.stopAtLimit(ctx, limit)
			return out, nil
		}
		t.addLimitWarning()
	}
}

// turnRun is the state of one Run: what the model was sent, what it may
// use, and what the turn has produced so far.
type turnRun struct {
	r       *Runner
	a       Agent
	h       Hooks
	out     *Outcome
	turn    *Turn
	history []llm.Message // the conversation before this turn
	msgs    []llm.Message // history plus this turn's messages, as the model sees them

	toolDefs []llm.Tool               // tools sent to the model now
	groups   *toolGroups              // tools that wait until the model loads them
	offered  map[string]time.Duration // only these may run, whatever the model asks for; value = the tool's own timeout

	maxSteps        int
	meter           *meter
	repeats         *repeats
	textCallRetried bool
	emptyRetried    bool
}

// pauseMeterWhileApproving stops the clock while the user decides on an
// approval: waiting for the user is not the agent's time.
func (t *turnRun) pauseMeterWhileApproving() {
	if t.h.Approve == nil {
		return
	}
	approve := t.h.Approve
	t.h.Approve = func(ctx context.Context, call llm.ToolCall) (bool, error) {
		start := time.Now()
		defer func() { t.meter.paused += time.Since(start) }()
		return approve(ctx, call)
	}
}

// spent is the cost of this turn so far, tools that call models included.
func (t *turnRun) spent() float64 { return t.out.Usage.Cost + t.turn.Usage().Cost }

// listTools finds the tools the agent may use and which of them wait in
// groups.
func (t *turnRun) listTools(ctx context.Context) error {
	t.offered = map[string]time.Duration{}
	if !t.a.UseTools || t.r.Tools == nil {
		return nil
	}
	ts, err := t.r.Tools.List(ctx)
	if err != nil && len(ts) == 0 {
		return fmt.Errorf("list tools: %w", err)
	}
	// A partly failing host still gives us the healthy tools.
	allowed := ts[:0]
	for _, tool := range ts {
		if t.a.PolicyFor(tool.Name) != PolicyDeny {
			allowed = append(allowed, tool)
			t.offered[tool.Name] = tool.Timeout
		}
	}
	t.toolDefs, t.groups = splitTools(t.a, allowed)
	return nil
}

// limitBeforeStep says which limit, if any, stops the turn before the
// next model call.
func (t *turnRun) limitBeforeStep() string {
	if t.out.Steps >= t.maxSteps {
		return LimitSteps
	}
	return t.meter.over(t.spent())
}

// askModel makes one model call and adds its reply to the turn.
func (t *turnRun) askModel(ctx context.Context) (*llm.Result, error) {
	t.out.Steps++
	// OpenRouter requires the tools list on every request, not only the first.
	sent := compactOld(t.msgs, len(t.history), keepToolResults, oldToolLimit)
	res, err := t.r.LLM.StreamChat(ctx, llm.Request{
		Model:       t.a.Model,
		Models:      t.a.models(),
		Messages:    sent,
		Tools:       t.toolDefs,
		Temperature: t.a.Temperature,
	}, t.h.OnDelta)
	if res != nil {
		logStep(&t.a, t.out.Steps, sent, t.toolDefs, res)
		t.out.Usage = t.out.Usage.Add(res.Usage)
		if res.Model != "" {
			t.out.Model = res.Model
		}
	}
	if err != nil {
		if res != nil {
			t.out.Final = res.Content // keep partial text for the UI
		}
		return nil, err
	}
	assistant := llm.Message{Role: llm.RoleAssistant, Content: res.Content, ToolCalls: res.ToolCalls}
	t.msgs = append(t.msgs, assistant)
	t.out.Messages = append(t.out.Messages, assistant)
	return res, nil
}

// retryNonAnswer asks the model once more when its reply is not really an
// answer: a tool call written as text, or nothing at all (small models
// sometimes only "think"). Each is retried once, if a step is left.
func (t *turnRun) retryNonAnswer(res *llm.Result) bool {
	stepLeft := t.out.Steps < t.maxSteps
	if len(t.toolDefs) > 0 && LooksLikeToolCallText(res.Content) && !t.textCallRetried && stepLeft {
		t.textCallRetried = true
		t.msgs = append(t.msgs, llm.Message{Role: llm.RoleUser, Content: textCallNote})
		return true
	}
	if strings.TrimSpace(res.Content) == "" && !t.emptyRetried && stepLeft {
		t.emptyRetried = true
		t.msgs = append(t.msgs, llm.Message{Role: llm.RoleUser, Content: emptyNote})
		return true
	}
	return false
}

// finishWithAnswer ends the turn with the model's words.
func (t *turnRun) finishWithAnswer(res *llm.Result) {
	t.out.Final = res.Content
	if t.out.Steps >= t.maxSteps && len(t.toolDefs) > 0 && t.out.Steps > 1 {
		// It used its last step to say where it got to (it was warned):
		// treat it as stopping at the limit, so the app offers Continue.
		t.out.HitLimit, t.out.Limit = true, LimitSteps
		t.out.Final = strings.TrimSpace(t.out.Final) + "\n\n" + t.a.StopNote(LimitSteps)
	}
}

// runToolCalls runs the tools the model asked for, in order, and returns
// the limit that stops the turn ("" for none).
func (t *turnRun) runToolCalls(ctx context.Context, calls []llm.ToolCall) (string, error) {
	// Out of money or time: don't start the tools the model asked for.
	limit := t.meter.over(t.spent())
	for _, call := range calls {
		var result tools.Result
		switch {
		case limit != "":
			result = tools.Result{Text: "Not run: the limit for this reply was reached.", IsError: true}
		case call.Function.Name == ToolLoadTools && t.groups != nil:
			if t.h.OnToolCall != nil {
				t.h.OnToolCall(call)
			}
			t.toolDefs, result = t.groups.load(t.toolDefs, call.Function.Arguments)
			if t.h.OnToolResult != nil {
				t.h.OnToolResult(call, result)
			}
		default:
			result = t.r.runTool(ctx, call, t.offered, t.h)
			if err := ctx.Err(); err != nil {
				return "", err
			}
			note, stop := t.repeats.add(call, result.Text)
			result.Text += note
			if stop {
				limit = LimitRepeat
			}
		}
		toolMsg := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: result.Text}
		t.msgs = append(t.msgs, toolMsg)
		t.out.Messages = append(t.out.Messages, toolMsg)
	}
	return limit, nil
}

// addAttachedAndSteering adds what came in while the tools ran: files a
// tool attached (for the model only, like the tool results) and messages
// the user sent to steer the agent.
func (t *turnRun) addAttachedAndSteering() {
	if t.turn != nil {
		t.msgs = append(t.msgs, t.turn.takeAttached()...)
	}
	if t.h.Steer != nil {
		for _, text := range t.h.Steer() {
			steer := llm.Message{Role: llm.RoleUser, Content: SteerPrefix + text}
			t.msgs = append(t.msgs, steer)
			t.out.Messages = append(t.out.Messages, steer)
		}
	}
}

// addLimitWarning tells the model when a limit is near (for the model
// only; not kept with the reply).
func (t *turnRun) addLimitWarning() {
	if note := t.meter.warning(t.out.Steps, t.spent()); note != "" {
		t.msgs = append(t.msgs, llm.Message{Role: llm.RoleUser, Content: note})
	}
}

// stopAtLimit ends the turn at a limit. One more call without tools lets
// the agent say where it got to, instead of leaving the work half done
// without a word.
func (t *turnRun) stopAtLimit(ctx context.Context, limit string) {
	t.out.HitLimit = true
	t.out.Limit = limit
	t.out.Final = "(I stopped before I had an answer.)"
	if summary := t.r.wrapUp(ctx, t.a, t.history, t.msgs, t.toolDefs, t.h, t.out); summary != "" {
		t.out.Final = summary
	} else if len(t.out.Messages) > 0 {
		t.out.Final = toolSummary(t.out.Messages)
	}
	t.out.Final += "\n\n" + t.a.StopNote(limit)
}

// emptyNote asks for an answer after an empty reply.
const emptyNote = "[Gotong] Your last reply was empty. Write your answer to the user now."

// textCallNote is sent when a model wrote a tool call as text.
const textCallNote = "[Gotong] Your last message contained a tool call written as text, so nothing ran. " +
	"To use a tool, make a real tool call. Otherwise answer in plain sentences."

// withLimits adds the agent's limits to the system prompt (the first
// message; the service's context builder always puts one there).
func withLimits(msgs []llm.Message, a Agent) []llm.Message {
	if len(msgs) > 0 && msgs[0].Role == llm.RoleSystem {
		msgs[0].Content = strings.TrimRight(msgs[0].Content, "\n") + "\n\n" + a.LimitsText()
	}
	return msgs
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
const wrapUpPrompt = "You have reached a limit for this message and cannot call tools now. " +
	"In a few lines, say what you finished, what is not done yet, and what should happen next " +
	"(mention the teammate who should continue, if any)."

// wrapUpRetryPrompt is sent when the first summary was a tool call.
const wrapUpRetryPrompt = "Tools are off now: nothing you write as a tool call will run. " +
	"Write only plain sentences: what is done, what is left, and who should continue."

// wrapUp asks for a short summary without tools. It returns "" when the
// model gave none it could use (an error, or a tool call twice).
func (r *Runner) wrapUp(ctx context.Context, a Agent, history, msgs []llm.Message, toolDefs []llm.Tool, h Hooks, out *Outcome) string {
	ask := func(prompt string, onDelta func(llm.Delta)) string {
		req := llm.Request{
			Model:       a.Model,
			Models:      a.models(),
			Messages:    append(compactOld(msgs, len(history), keepToolResults, oldToolLimit), llm.Message{Role: llm.RoleUser, Content: prompt}),
			Tools:       toolDefs, // some providers want the tools whenever tool messages are present
			Temperature: a.Temperature,
		}
		if len(toolDefs) > 0 {
			req.ToolChoice = "none"
		}
		res, err := r.LLM.StreamChat(ctx, req, onDelta)
		if res != nil {
			out.Usage = out.Usage.Add(res.Usage)
		}
		if err != nil || res == nil || len(res.ToolCalls) > 0 || LooksLikeToolCallText(res.Content) {
			return ""
		}
		return strings.TrimSpace(res.Content)
	}
	if ctx.Err() != nil {
		return ""
	}
	if s := ask(wrapUpPrompt, h.OnDelta); s != "" {
		return s
	}
	if ctx.Err() != nil {
		return ""
	}
	return ask(wrapUpRetryPrompt, nil)
}

// runTool never returns a Go error: every problem becomes a tool result the
// model can read and recover from (e.g. retry with fixed JSON).
func (r *Runner) runTool(ctx context.Context, call llm.ToolCall, offered map[string]time.Duration, h Hooks) tools.Result {
	if h.OnToolCall != nil {
		h.OnToolCall(call)
	}
	var res tools.Result
	if own, ok := offered[call.Function.Name]; ok {
		res = r.execTool(ctx, call, own, h)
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

func (r *Runner) execTool(ctx context.Context, call llm.ToolCall, own time.Duration, h Hooks) tools.Result {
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
	if own > timeout {
		timeout = own // a tool that runs builds or programs (tools.Tool.Timeout)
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

// PromptSize is what one model call sent, in bytes of JSON: the
// instructions (system message), the tool list and the rest of the chat.
// A token is about 4 bytes of English.
type PromptSize struct {
	System, Tools, Chat int
	NumTools            int
}

// MeasurePrompt splits a request's size into its parts, so the server log
// shows where an agent's tokens go.
func MeasurePrompt(msgs []llm.Message, ts []llm.Tool) PromptSize {
	var p PromptSize
	for i, m := range msgs {
		b, _ := json.Marshal(m)
		if i == 0 && m.Role == llm.RoleSystem {
			p.System = len(b)
		} else {
			p.Chat += len(b)
		}
	}
	if len(ts) > 0 {
		b, _ := json.Marshal(ts)
		p.Tools = len(b)
	}
	p.NumTools = len(ts)
	return p
}

// logStep writes one line per model call: the size of each part of the
// prompt and the tokens it cost (cached = read from the provider's cache).
func logStep(a *Agent, step int, msgs []llm.Message, ts []llm.Tool, res *llm.Result) {
	p := MeasurePrompt(msgs, ts)
	model := res.Model
	if model == "" {
		model = a.Model
	}
	log.Printf("agent @%s step %d (%s): instructions %d KB, %d tools %d KB, chat %d KB; %d prompt tokens (%d cached), %d out, $%.5f",
		a.Handle, step, model, kb(p.System), p.NumTools, kb(p.Tools), kb(p.Chat),
		res.Usage.PromptTokens, res.Usage.Cached(), res.Usage.CompletionTokens, res.Usage.Cost)
}

func kb(n int) int { return (n + 1023) / 1024 }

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
