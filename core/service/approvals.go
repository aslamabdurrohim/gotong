package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// Approval events.
const (
	EvApproval     = "run:approval"      // a tool call waits for the user
	EvApprovalDone = "run:approval-done" // it was answered (or timed out)
)

// ApprovalRequest is the payload of EvApproval: show it as a card with
// Allow / Always allow / Deny buttons, then call ResolveApproval.
type ApprovalRequest struct {
	ID           string `json:"id"`
	RunID        string `json:"runId"`
	ChannelID    string `json:"channelId"`
	ThreadRootID string `json:"threadRootId,omitempty"`
	Agent        string `json:"agent"`
	Tool         string `json:"tool"`
	Args         string `json:"args"`
	// Detail says in words what the call will change, when the server can
	// say it better than the arguments (fix_issue: the repair, before → after).
	Detail string `json:"detail,omitempty"`
	// AskFirst: the agent's permission level is Ask first, so every tool
	// asks and the card has no "Always allow" (it would change nothing).
	AskFirst bool `json:"askFirst,omitempty"`
	// MadeUpLink is the link this call opens, when the agent wrote it
	// itself (agent.SeenLinks). Such a card has no "Always" buttons: the
	// next link can be a different one.
	MadeUpLink string `json:"madeUpLink,omitempty"`
}

// ApprovalDone is the payload of EvApprovalDone.
type ApprovalDone struct {
	ID      string `json:"id"`
	RunID   string `json:"runId"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"` // "user", "always", "timeout", "cancelled"
}

type approvalAnswer struct {
	allow  bool
	always bool
}

// pendingApproval is a tool call waiting for the user.
type pendingApproval struct {
	answer chan approvalAnswer
	agent  string
	tool   string
	link   bool // asks about a made-up link: only its own card answers it
}

// approve decides whether a tool call may run, asking the user when the
// agent's policy for that tool is "ask".
func (s *Service) approve(ctx context.Context, a agent.Agent, runID string, ch Channel, threadRootID string, call llm.ToolCall) (bool, error) {
	// Use the agent's current policy, not the copy the run started with:
	// "Always allow" on an earlier card of this run must count.
	policy, access := a.PolicyFor(call.Function.Name), a.Access
	s.mu.Lock()
	if cur, ok := s.agents[a.Handle]; ok {
		policy, access = cur.PolicyFor(call.Function.Name), cur.Access
	}
	s.mu.Unlock()
	askFirst := access == agent.AccessAsk
	madeUp := ""
	if access != agent.AccessFull { // Full access: you chose that nothing asks
		madeUp = s.links.MadeUpLink(call)
	}
	switch {
	case policy == agent.PolicyDeny:
		return false, nil
	case policy == agent.PolicyAuto && madeUp == "":
		return true, nil
	}

	// Calls that change agents are checked first, so you never approve a
	// card that then fails (a misspelled model ID, an unknown tool).
	s.mu.Lock()
	check, describe := s.precheck, s.describe
	s.mu.Unlock()
	if check != nil && agent.AlwaysAsk(call.Function.Name) {
		if err := check(ctx, a.Handle, call); err != nil {
			return false, &agent.CheckError{Err: err}
		}
	}
	detail := ""
	if describe != nil {
		detail = describe(call)
	}
	if madeUp != "" {
		detail = "Open a link the agent wrote itself: " + madeUp
	}

	id := s.newID("appr")
	answer := make(chan approvalAnswer, 1)
	s.mu.Lock()
	s.pending[id] = pendingApproval{answer: answer, agent: a.Handle, tool: call.Function.Name, link: madeUp != ""}
	timeout := s.limits.ApprovalTimeout
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()

	s.emit.Emit(EvApproval, ApprovalRequest{
		ID: id, RunID: runID, ChannelID: ch.ID, ThreadRootID: threadRootID,
		Agent: a.Handle, Tool: call.Function.Name, Args: call.Function.Arguments, Detail: detail, AskFirst: askFirst, MadeUpLink: madeUp,
	})
	if timeout <= 0 {
		timeout = DefaultLimits.ApprovalTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case ans := <-answer:
		reason := "user"
		if ans.always && (agent.AlwaysAsk(call.Function.Name) || (askFirst && ans.allow)) {
			ans.always = false // asks every time; nothing to remember
		}
		if madeUp != "" {
			ans.always = false // the answer is about this link, not about the tool
			if ans.allow {
				s.links.Add(madeUp)
			}
		}
		if ans.always {
			reason = "always"
			s.rememberPolicy(a.Handle, call.Function.Name, ans.allow)
			s.answerSameTool(id, a.Handle, call.Function.Name, ans.allow)
		}
		s.emit.Emit(EvApprovalDone, ApprovalDone{ID: id, RunID: runID, Allowed: ans.allow, Reason: reason})
		return ans.allow, nil
	case <-timer.C:
		s.emit.Emit(EvApprovalDone, ApprovalDone{ID: id, RunID: runID, Reason: "timeout"})
		return false, nil
	case <-ctx.Done():
		s.emit.Emit(EvApprovalDone, ApprovalDone{ID: id, RunID: runID, Reason: "cancelled"})
		return false, ctx.Err()
	}
}

// ResolveApproval answers a waiting tool call. With always=true the
// answer is saved in the agent's tool policy for next time.
func (s *Service) ResolveApproval(id string, allow, always bool) error {
	s.mu.Lock()
	p, ok := s.pending[id]
	s.mu.Unlock()
	if !ok {
		return errors.New("this approval is no longer waiting")
	}
	select {
	case p.answer <- approvalAnswer{allow: allow, always: always}:
		return nil
	default:
		return errors.New("this approval was already answered")
	}
}

// answerSameTool answers the other cards that are still waiting for the
// same agent and tool, after "Always allow" / "Always deny" on one of them
// (models often ask for several file writes at once).
func (s *Service) answerSameTool(skip, agentHandle, tool string, allow bool) {
	s.mu.Lock()
	var waiting []chan approvalAnswer
	for id, p := range s.pending {
		if id != skip && p.agent == agentHandle && p.tool == tool && !p.link {
			waiting = append(waiting, p.answer)
		}
	}
	s.mu.Unlock()
	for _, ch := range waiting {
		select {
		case ch <- approvalAnswer{allow: allow}:
		default: // already answered
		}
	}
}

// rememberPolicy saves "always allow" / "always deny" for one tool.
func (s *Service) rememberPolicy(handle, tool string, allow bool) {
	s.mu.Lock()
	a, ok := s.agents[handle]
	s.mu.Unlock()
	if !ok {
		return
	}
	policy := map[string]string{}
	for k, v := range a.ToolPolicy {
		policy[k] = v
	}
	if allow {
		policy[tool] = agent.PolicyAuto
	} else {
		policy[tool] = agent.PolicyDeny
	}
	a.ToolPolicy = policy
	if _, err := s.SaveAgent(a, false); err != nil {
		s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong",
			Text: fmt.Sprintf("Could not save the tool setting for @%s: %v", handle, err)})
	}
}

// SetDescribe sets what fills ApprovalRequest.Detail ("" for none).
func (s *Service) SetDescribe(f func(call llm.ToolCall) string) {
	s.mu.Lock()
	s.describe = f
	s.mu.Unlock()
}

// SetPrecheck sets the check run before an approval card for tools that
// change agents (agent.AlwaysAsk). by is the calling agent.
func (s *Service) SetPrecheck(f func(ctx context.Context, by string, call llm.ToolCall) error) {
	s.mu.Lock()
	s.precheck = f
	s.mu.Unlock()
}
