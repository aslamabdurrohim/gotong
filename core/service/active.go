package service

import (
	"sort"
	"strings"
	"sync"
)

// ActiveRun is an agent that is working right now, with what it has done
// so far. Apps that open or reconnect in the middle of a run missed its
// events; ActiveRuns lets them draw it anyway.
type ActiveRun struct {
	RunStart
	Text      string            `json:"text"`
	Tools     []RunTool         `json:"tools"`     // latest state of each tool call, in order
	Approvals []ApprovalRequest `json:"approvals"` // cards still waiting for an answer
}

// maxActiveText keeps a very long reply from making ActiveRuns huge; the
// full text arrives with run:end anyway.
const maxActiveText = 200_000

// runTracker follows the run events that go out and keeps the state of
// each run that has not ended yet.
type runTracker struct {
	mu   sync.Mutex
	runs map[string]*ActiveRun
	seq  map[string]int // run ID -> start order
	n    int
}

func newRunTracker() *runTracker {
	return &runTracker{runs: map[string]*ActiveRun{}, seq: map[string]int{}}
}

// wrap returns an Emitter that records run events before passing them on.
func (t *runTracker) wrap(next Emitter) Emitter {
	return EmitterFunc(func(event string, data any) {
		t.observe(event, data)
		next.Emit(event, data)
	})
}

func (t *runTracker) observe(event string, data any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ev := data.(type) {
	case RunStart:
		if event == EvRunStart {
			t.n++
			t.runs[ev.RunID] = &ActiveRun{RunStart: ev}
			t.seq[ev.RunID] = t.n
		}
	case RunDelta:
		if r := t.runs[ev.RunID]; r != nil && len(r.Text) < maxActiveText {
			r.Text += ev.Text
		}
	case RunTool:
		r := t.runs[ev.RunID]
		if r == nil {
			return
		}
		for i := range r.Tools {
			if r.Tools[i].CallID == ev.CallID {
				r.Tools[i] = ev
				return
			}
		}
		r.Tools = append(r.Tools, ev)
	case ApprovalRequest:
		if r := t.runs[ev.RunID]; r != nil {
			r.Approvals = append(r.Approvals, ev)
		}
	case ApprovalDone:
		if r := t.runs[ev.RunID]; r != nil {
			for i, a := range r.Approvals {
				if a.ID == ev.ID {
					r.Approvals = append(r.Approvals[:i:i], r.Approvals[i+1:]...)
					break
				}
			}
		}
	case RunEnd:
		delete(t.runs, ev.RunID)
		delete(t.seq, ev.RunID)
	}
}

// list returns copies of the active runs in channelID ("" = all), oldest first.
func (t *runTracker) list(channelID string) []ActiveRun {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []ActiveRun{}
	for _, r := range t.runs {
		if channelID != "" && r.ChannelID != channelID {
			continue
		}
		c := *r
		c.Text = strings.Clone(r.Text)
		c.Tools = append([]RunTool(nil), r.Tools...)
		c.Approvals = append([]ApprovalRequest(nil), r.Approvals...)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return t.seq[out[i].RunID] < t.seq[out[j].RunID] })
	return out
}

// ActiveRuns lists the agents working right now in channelID (all
// channels when empty), with their text and tool calls so far and any
// approval cards waiting for an answer.
func (s *Service) ActiveRuns(channelID string) []ActiveRun {
	return s.active.list(channelID)
}
