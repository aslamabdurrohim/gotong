package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// Limits for one reply of an agent, besides MaxSteps (see Agent).
//
// Analogy: a taxi ride with a meter. The passenger sets how many stops,
// how much money and how much time the ride may take; the driver can see
// the meter, hears "almost there" before the end, and at the limit pulls
// over and says where they are instead of throwing the passenger out.

// Stop reasons in Outcome.Limit.
const (
	LimitSteps  = "steps"
	LimitCost   = "cost"
	LimitTime   = "time"
	LimitRepeat = "repeat"
)

const (
	DefaultMaxSteps    = 8
	MaxMaxSteps        = 50
	DefaultRepeatLimit = 3
	// A call that gave the same result RepeatLimit times gets a note; after
	// repeatStopAfter more, the reply stops.
	repeatStopAfter = 2
	// warnSteps and warnShare decide when the agent is told it is near a
	// limit: this many steps left, or this share of money or time used.
	warnSteps = 2
	warnShare = 0.8
)

func (a Agent) maxSteps() int {
	if a.MaxSteps <= 0 {
		return DefaultMaxSteps
	}
	return a.MaxSteps
}

// repeatLimit is 0 when the guard is off.
func (a Agent) repeatLimit() int {
	switch {
	case a.RepeatLimit < 0:
		return 0
	case a.RepeatLimit == 0:
		return DefaultRepeatLimit
	}
	return a.RepeatLimit
}

func (a Agent) maxDuration() time.Duration {
	return time.Duration(a.MaxMinutes * float64(time.Minute))
}

// LimitsText describes the limits for the agent's system prompt.
func (a Agent) LimitsText() string {
	parts := []string{fmt.Sprintf("up to %d steps (one step = one model call)", a.maxSteps())}
	if a.MaxCostUSD > 0 {
		parts = append(parts, "$"+money(a.MaxCostUSD))
	}
	if a.MaxMinutes > 0 {
		parts = append(parts, minutes(a.MaxMinutes))
	}
	return "Limits for this reply: " + joinAnd(parts) + ". Plan your work to fit. " +
		"If you cannot finish, stop in time and say what is done, what is left, and who should continue."
}

// StopNote is the line added to a reply that stopped at a limit.
func (a Agent) StopNote(limit string) string {
	switch limit {
	case LimitCost:
		return fmt.Sprintf("(Stopped at the cost limit of $%s for one reply.)", money(a.MaxCostUSD))
	case LimitTime:
		return fmt.Sprintf("(Stopped at the time limit of %s for one reply.)", minutes(a.MaxMinutes))
	case LimitRepeat:
		return "(Stopped because the same tool call kept giving the same result.)"
	}
	return fmt.Sprintf("(Stopped at the step limit of %d.)", a.maxSteps())
}

// meter follows what one reply has used.
type meter struct {
	a      Agent
	start  time.Time
	paused time.Duration // time spent waiting for the user (approval cards)
	now    func() time.Time
}

func (m *meter) elapsed() time.Duration { return m.now().Sub(m.start) - m.paused }

// over returns the limit that is used up (not steps), or "".
func (m *meter) over(cost float64) string {
	if m.a.MaxCostUSD > 0 && cost >= m.a.MaxCostUSD {
		return LimitCost
	}
	if d := m.a.maxDuration(); d > 0 && m.elapsed() >= d {
		return LimitTime
	}
	return ""
}

// warning returns a note for the agent when a limit is near, or "".
func (m *meter) warning(stepsDone int, cost float64) string {
	var near []string
	if left := m.a.maxSteps() - stepsDone; left <= warnSteps {
		if left == 1 {
			near = append(near, "1 step left")
		} else {
			near = append(near, fmt.Sprintf("%d steps left", left))
		}
	}
	if m.a.MaxCostUSD > 0 && cost >= warnShare*m.a.MaxCostUSD {
		near = append(near, fmt.Sprintf("$%s of $%s used", money(cost), money(m.a.MaxCostUSD)))
	}
	if d := m.a.maxDuration(); d > 0 && m.elapsed() >= time.Duration(warnShare*float64(d)) {
		near = append(near, fmt.Sprintf("%s of %s used", minutes(m.elapsed().Minutes()), minutes(m.a.MaxMinutes)))
	}
	if len(near) == 0 {
		return ""
	}
	return "[Gotong] Near your limits for this reply: " + joinAnd(near) +
		". Finish now, or write what is done and what is left."
}

// repeats counts tool calls that keep giving the same result for the same
// input. A tool is still run every time (a file may have changed), so the
// agent never gets an old result.
type repeats struct {
	limit int
	seen  map[string]repeatState
}

type repeatState struct {
	result [32]byte
	n      int
}

// add records a call and its result. It returns a note to add to the
// result (or "") and whether the reply should stop.
func (r *repeats) add(call llm.ToolCall, result string) (note string, stop bool) {
	if r.limit <= 0 {
		return "", false
	}
	if r.seen == nil {
		r.seen = map[string]repeatState{}
	}
	key := call.Function.Name + "\x00" + canonicalJSON(call.Function.Arguments)
	sum := sha256.Sum256([]byte(result))
	st := r.seen[key]
	if st.n > 0 && st.result == sum {
		st.n++
	} else {
		st = repeatState{result: sum, n: 1}
	}
	r.seen[key] = st
	switch {
	case st.n >= r.limit+repeatStopAfter:
		return "", true
	case st.n >= r.limit:
		return fmt.Sprintf("\n\n[Gotong] You called %s with the same input %d times and got the same result. "+
			"Do not call it again; use what you already have.", call.Function.Name, st.n), false
	}
	return "", false
}

// canonicalJSON makes {"b":1,"a":2} and {"a":2, "b":1} the same key.
func canonicalJSON(s string) string {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return strings.TrimSpace(s)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil { // map keys come out sorted
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(b.String())
}

// toolCallMarkers show that a model wrote a tool call as plain text
// instead of making one (seen with DeepSeek's "DSML" format at the step
// limit, and with other models' XML-like formats).
var toolCallMarkers = []string{"dsml", "<tool_call", "</tool_call", "<function_call", "<invoke", "function_calls>", "<|tool", "<｜tool"}

// LooksLikeToolCallText reports whether s contains a tool call written as text.
func LooksLikeToolCallText(s string) bool {
	low := strings.ToLower(s)
	for _, m := range toolCallMarkers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// toolSummary is the reply Gotong writes itself when the model could not
// write a summary: which tools ran, how often.
func toolSummary(msgs []llm.Message) string {
	count := map[string]int{}
	for _, m := range msgs {
		for _, c := range m.ToolCalls {
			count[c.Function.Name]++
		}
	}
	if len(count) == 0 {
		return "I stopped before I could finish, and I could not write a summary."
	}
	names := make([]string, 0, len(count))
	for n := range count {
		names = append(names, n)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = n
		if count[n] > 1 {
			parts[i] = fmt.Sprintf("%s ×%d", n, count[n])
		}
	}
	return "I stopped before I could finish, and I could not write a summary. Tools I used: " + strings.Join(parts, ", ") + "."
}

func money(v float64) string {
	s := fmt.Sprintf("%.4f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if !strings.Contains(s, ".") {
		return s
	}
	if i := strings.Index(s, "."); len(s)-i-1 < 2 {
		s += strings.Repeat("0", 2-(len(s)-i-1))
	}
	return s
}

func minutes(v float64) string {
	if v == 1 {
		return "1 minute"
	}
	s := fmt.Sprintf("%.1f", v)
	s = strings.TrimSuffix(s, ".0")
	return s + " minutes"
}

func joinAnd(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}
