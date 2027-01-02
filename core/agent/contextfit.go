package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Big tool results and the model's context window.
//
// A tool result longer than SaveOver characters is saved to a file (see
// core/toolresults) and the model gets a short preview plus the file's
// name; it reads more with ToolReadSaved. Before each model call the
// messages are fitted to the model's context window when its size is
// known, and when a provider still says "too long" the runner shrinks
// the messages and tries once more.

// SavedResults keeps tool results too big to send to the model whole.
type SavedResults interface {
	// Save keeps text and returns its name (tr_ and 12 hex digits).
	Save(agent, tool, text string) (string, error)
	// Read returns up to n characters from start, and the total length.
	Read(name string, start, n int) (string, int, error)
}

const (
	// SaveOver is the size (characters) above which a tool result is
	// saved to a file instead of sent whole.
	SaveOver = 40_000
	// previewChars is how much of a saved result the model sees at once.
	previewChars = 2_000
	// readChars is the most one ToolReadSaved call returns.
	readChars = 40_000

	// ToolReadSaved reads a saved tool result. The runner answers it
	// itself; it is offered only when there is something to read.
	ToolReadSaved = "builtin__read_saved_result"
)

// savedNameRE finds saved-result names in text (the same form as
// toolresults.NameRE; kept here so agent doesn't depend on the store).
var savedNameRE = regexp.MustCompile(`\btr_[0-9a-f]{12}\b`)

// ErrTooLong is returned when the model refuses the request as too long
// even after the runner has left out older messages.
var ErrTooLong = errors.New("the conversation is too long for this model, even after leaving out older messages. " +
	"Start a new thread, or pick a model with a bigger context window")

func readSavedTool() llm.Tool {
	schema := json.RawMessage(`{"type":"object","properties":{` +
		`"name":{"type":"string","description":"The saved result's name, like tr_0123456789ab."},` +
		`"start":{"type":"integer","description":"The character to start from (0 is the beginning). Default 0."}},` +
		`"required":["name"]}`)
	return llm.Tool{Type: "function", Function: llm.ToolFunction{
		Name: ToolReadSaved,
		Description: fmt.Sprintf("Read a tool result that was too long to show in full and was saved instead. "+
			"Returns up to %d characters from start, and says how many are left.", readChars),
		Parameters: schema,
	}}
}

// saveIfBig returns text as it is when it is small enough. A bigger one is
// saved and the model gets a note with the name, then the first part.
func (t *turnRun) saveIfBig(call llm.ToolCall, text string) string {
	if len(text) <= SaveOver {
		return text
	}
	total := len([]rune(text))
	if t.r.Saved != nil {
		name, err := t.r.Saved.Save(t.a.Handle, call.Function.Name, text)
		if err == nil {
			t.offerReadSaved()
			return fmt.Sprintf("[This result is long (%d characters), so it was saved as %s. Below are the first %d characters. "+
				"To read more, call %s with name %q and start %d (each call gives up to %d characters).]\n\n%s",
				total, name, previewChars, ToolReadSaved, name, previewChars, readChars, cutText(text, previewChars))
		}
	}
	// Nowhere to save it: send the first part only.
	return cutText(text, SaveOver) + fmt.Sprintf("\n…(%d more characters left out: the result was too long)", len(text)-SaveOver)
}

// offerReadSaved adds ToolReadSaved to the tools sent to the model, once.
func (t *turnRun) offerReadSaved() {
	if t.readSavedOn || t.r.Saved == nil || !t.a.UseTools {
		return
	}
	t.readSavedOn = true
	t.toolDefs = append(t.toolDefs, readSavedTool())
}

// mentionsSaved reports whether any message names a saved result.
func mentionsSaved(msgs []llm.Message) bool {
	for _, m := range msgs {
		if savedNameRE.MatchString(m.Content) {
			return true
		}
	}
	return false
}

// readSaved answers a ToolReadSaved call.
func (t *turnRun) readSaved(call llm.ToolCall) tools.Result {
	var args struct {
		Name  string `json:"name"`
		Start int    `json:"start"`
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		return tools.Result{Text: "Invalid arguments: give name (and start) as JSON.", IsError: true}
	}
	if args.Start < 0 {
		args.Start = 0
	}
	name := strings.TrimSpace(args.Name)
	text, total, err := t.r.Saved.Read(name, args.Start, readChars)
	if err != nil {
		return tools.Result{Text: fmt.Sprintf("Can't read %q: %v. Saved results are kept for 7 days; run the tool again if you need it.", name, err), IsError: true}
	}
	end := args.Start + len([]rune(text))
	note := fmt.Sprintf("[%s, characters %d to %d of %d", name, args.Start, end, total)
	if end < total {
		note += fmt.Sprintf("; %d left, continue with start %d]", total-end, end)
	} else {
		note += "; this is the end]"
	}
	return tools.Result{Text: note + "\n\n" + text}
}

// Fitting the messages to the model.

// contextFor is the context window (tokens) that the request must fit:
// the smallest known size among the model and its fallbacks, or 0 when
// none is known.
func (r *Runner) contextFor(a Agent) int {
	if r.ContextOf == nil {
		return 0
	}
	models := a.models()
	if len(models) == 0 {
		models = []string{a.Model}
	}
	n := 0
	for _, m := range models {
		if c := r.ContextOf(m); c > 0 && (n == 0 || c < n) {
			n = c
		}
	}
	return n
}

// budgetFor is how many tokens the messages and tools may take in a
// context window of n tokens: the rest is kept for the answer.
func budgetFor(n int) int {
	if n <= 0 {
		return 0
	}
	reserve := min(max(n/5, 1024), 16384)
	if reserve >= n/2 {
		reserve = n / 2
	}
	return n - reserve
}

// estimateTokens guesses how many tokens a request takes. Providers count
// differently, so it errs on the high side: about 3 characters a token.
func estimateTokens(msgs []llm.Message, ts []llm.Tool) int {
	n := 0
	for _, m := range msgs {
		n += 4 + len(m.Content)/3
		for _, c := range m.ToolCalls {
			n += 4 + (len(c.Function.Name)+len(c.Function.Arguments))/3
		}
		for _, p := range m.Parts {
			if p.Type == "text" {
				n += len(p.Text) / 3
			} else {
				n += 1500 // a picture or a file
			}
		}
	}
	if len(ts) > 0 {
		b, _ := json.Marshal(ts)
		n += len(b) / 3
	}
	return n
}

// fitMessages shrinks msgs until they and ts fit in budget tokens, in
// steps that lose the least first:
//  1. older tool results of this turn are cut harder;
//  2. the oldest messages of the conversation are left out (the system
//     prompt and the user's latest message stay);
//  3. every tool result and tool call's arguments are cut short.
//
// start is where this turn's messages begin. msgs is not changed. When
// even step 3 is not enough the result is sent anyway: the provider's
// "too long" answer is then handled by the retry.
func fitMessages(msgs []llm.Message, start int, ts []llm.Tool, budget int) []llm.Message {
	if budget <= 0 || estimateTokens(msgs, ts) <= budget {
		return msgs
	}
	out := compactOld(msgs, start, 2, 500)
	if estimateTokens(out, ts) <= budget {
		return out
	}

	// Leave out the oldest history, one message at a time. [0] is the
	// system prompt; start-1 is the user's latest message.
	first := 0
	if len(out) > 0 && out[0].Role == llm.RoleSystem {
		first = 1
	}
	drop := 0
	for first+drop < start-1 && estimateTokens(out, ts) > budget {
		drop++
		out = removeAt(out, first)
	}
	if drop > 0 {
		// Tool results whose call was left out would be refused.
		for first+drop < start-1 && out[first].Role == llm.RoleTool {
			drop++
			out = removeAt(out, first)
		}
		note := llm.Message{Role: llm.RoleUser, Content: fmt.Sprintf(
			"(%d older messages of this conversation were left out to fit this model's context window.)", drop)}
		out = append(out[:first:first], append([]llm.Message{note}, out[first:]...)...)
	}
	if estimateTokens(out, ts) <= budget {
		return out
	}

	// Last: cut every tool result and tool call's arguments short.
	cut := make([]llm.Message, len(out))
	copy(cut, out)
	for i, m := range cut {
		switch {
		case m.Role == llm.RoleTool && len(m.Content) > 300:
			m.Content = cutText(m.Content, 300) + fmt.Sprintf(
				"\n…(%d more characters left out to fit this model's context window)", len(m.Content)-300)
		case m.Role == llm.RoleAssistant && len(m.ToolCalls) > 0:
			calls := make([]llm.ToolCall, len(m.ToolCalls))
			copy(calls, m.ToolCalls)
			for j := range calls {
				if len(calls[j].Function.Arguments) > 300 {
					calls[j].Function.Arguments = fmt.Sprintf(`{"note":"%d characters of arguments left out to save space"}`, len(calls[j].Function.Arguments))
				}
			}
			m.ToolCalls = calls
		}
		cut[i] = m
	}
	return cut
}

// removeAt returns a copy of msgs without msgs[i].
func removeAt(msgs []llm.Message, i int) []llm.Message {
	out := make([]llm.Message, 0, len(msgs)-1)
	out = append(out, msgs[:i]...)
	return append(out, msgs[i+1:]...)
}

// send makes one model call for the turn, fitted to the model. When the
// provider says the request is too long it halves the estimate and tries
// once more; a second refusal becomes ErrTooLong.
func (r *Runner) send(ctx context.Context, a Agent, req llm.Request, start int, onDelta func(llm.Delta)) (llm.Request, *llm.Result, error) {
	orig := req.Messages
	req.Messages = fitMessages(orig, start, req.Tools, budgetFor(r.contextFor(a)))
	res, err := r.LLM.StreamChat(ctx, req, onDelta)
	if err == nil || !llm.IsContextOverflow(err) || ctx.Err() != nil {
		return req, res, err
	}
	first := res
	smaller := req
	smaller.Messages = fitMessages(orig, start, req.Tools, estimateTokens(req.Messages, req.Tools)/2)
	res, err = r.LLM.StreamChat(ctx, smaller, onDelta)
	if first != nil && res != nil {
		res.Usage = res.Usage.Add(first.Usage)
	} else if res == nil {
		res = first
	}
	if err != nil && llm.IsContextOverflow(err) {
		err = fmt.Errorf("%w (%v)", ErrTooLong, err)
	}
	return smaller, res, err
}
