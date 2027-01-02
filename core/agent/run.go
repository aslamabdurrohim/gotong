package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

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
	// OnCost is told what the reply has cost so far (tools that call models
	// included), after each model call. The app shows it while it works.
	OnCost func(usd float64)
	// SeesImages: the agent's model can see pictures, so pictures from
	// tools (a browser screenshot) go to it after the tool results.
	SeesImages bool
}

// ToolPicturesPrefix starts the message that gives the model the pictures
// a tool returned. compactOld leaves out such pictures once they are old.
const ToolPicturesPrefix = "[@gotong]: the pictures from the tool "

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
	// Saved keeps tool results too big to send whole (see SaveOver).
	// nil: they are cut instead.
	Saved SavedResults
	// ContextOf gives a model's context window in tokens (0: not known).
	// nil or 0: messages are only shrunk when the provider says "too long".
	ContextOf func(model string) int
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
	if len(t.toolDefs) > 0 && mentionsSaved(history) {
		t.offerReadSaved()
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
	readSavedOn     bool // ToolReadSaved is offered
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
	req := llm.Request{
		Model:       t.a.Model,
		Models:      t.a.models(),
		Messages:    sent,
		Tools:       t.toolDefs,
		Temperature: t.a.Temperature,
	}
	if t.a.Thinking != "" {
		req.Reasoning = &llm.Reasoning{Effort: t.a.Thinking}
	}
	req, res, err := t.r.send(ctx, t.a, req, len(t.history), t.h.OnDelta)
	sent = req.Messages
	if res != nil {
		logStep(&t.a, t.out.Steps, sent, t.toolDefs, res)
		t.out.Usage = t.out.Usage.Add(res.Usage)
		if res.Model != "" {
			t.out.Model = res.Model
		}
		if t.h.OnCost != nil {
			t.h.OnCost(t.spent())
		}
	}
	if err != nil {
		if res != nil {
			t.out.Final = res.Content // keep partial text for the UI
		}
		return nil, err
	}
	assistant := llm.Message{Role: llm.RoleAssistant, Content: res.Content, ToolCalls: res.ToolCalls}
	if len(res.ToolCalls) > 0 {
		// The thinking goes back with the tool calls: some providers
		// (Anthropic) refuse the next step without it.
		assistant.ReasoningDetails = res.ReasoningDetails
	}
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
		case call.Function.Name == ToolReadSaved && t.readSavedOn:
			if t.h.OnToolCall != nil {
				t.h.OnToolCall(call)
			}
			result = t.readSaved(call)
			if t.h.OnToolResult != nil {
				t.h.OnToolResult(call, result)
			}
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
			// Repeats are judged on the whole result, then a big one is saved.
			note, stop := t.repeats.add(call, result.Text)
			result.Text = t.saveIfBig(call, result.Text) + note
			if stop {
				limit = LimitRepeat
			}
			result.Text += t.givePictures(call, result.Images)
		}
		toolMsg := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Content: result.Text}
		t.msgs = append(t.msgs, toolMsg)
		t.out.Messages = append(t.out.Messages, toolMsg)
	}
	return limit, nil
}

// givePictures attaches a tool's pictures for the model's next step (after
// all tool results, where pictures are allowed). It returns a note for the
// tool result.
func (t *turnRun) givePictures(call llm.ToolCall, images []tools.Image) string {
	if len(images) == 0 {
		return ""
	}
	if !t.h.SeesImages || t.turn == nil {
		return "\n(Your model can't see pictures, so you only get this text. The user sees the picture on the tool's card.)"
	}
	parts := make([]llm.ContentPart, 0, len(images))
	for _, im := range images {
		parts = append(parts, llm.ContentPart{Type: "image_url",
			ImageURL: &llm.ImageURL{URL: "data:" + im.MIME + ";base64," + base64.StdEncoding.EncodeToString(im.Data)}})
	}
	t.turn.Attach(llm.Message{Role: llm.RoleUser, Content: ToolPicturesPrefix + call.Function.Name + ":", Parts: parts})
	return "\n(The picture is in the next message.)"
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
		case m.Role == llm.RoleUser && len(m.Parts) > 0 && strings.HasPrefix(m.Content, ToolPicturesPrefix):
			// Pictures cost a lot to send again at every step.
			m.Content += " (left out to save space; take a new one if you need it)"
			m.Parts = nil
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
		_, res, err := r.send(ctx, a, req, len(history), onDelta)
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
	res, err := callTool(tctx, r.Tools, call.Function.Name, args)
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

// callTool calls a tool, and turns a panic (a bug in a tool or in Gotong)
// into an error the model reads. Tools run in the agent's goroutine, where
// a panic would otherwise stop the whole server and every other agent.
func callTool(ctx context.Context, host tools.Host, name string, args json.RawMessage) (res tools.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic in tool %s (a bug; the server keeps running): %v\n%s", name, p, debug.Stack())
			err = fmt.Errorf("the tool crashed (a bug in the tool or in Gotong): %v", p)
		}
	}()
	return host.Call(ctx, name, args)
}
