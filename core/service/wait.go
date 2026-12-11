package service

import (
	"context"
	"sync"
)

// DMChannelID is the ID of the direct-message channel with an agent.
func DMChannelID(handle string) string { return dmID(normalizeHandle(handle)) }

// WaitResult is what SendAndWait returns.
type WaitResult struct {
	SendResult
	// Replies are the agents' messages after the sent one, in the same
	// conversation (the channel, or the thread), oldest first.
	Replies []Message `json:"replies"`
	// Done is false when ctx ended before the agents finished; Replies then
	// has only what was finished so far.
	Done bool `json:"done"`
}

// SendAndWait is SendAs, then waits (until ctx ends) for the agents it
// started to finish, and returns their replies.
func (s *Service) SendAndWait(ctx context.Context, channelID, threadRootID, text, authorType, author, agent string) (WaitResult, error) {
	finished := make(chan struct{})
	var once sync.Once
	res, err := s.sendAs(channelID, threadRootID, text, authorType, author, agent, func() { once.Do(func() { close(finished) }) })
	if err != nil {
		return WaitResult{}, err
	}
	out := WaitResult{SendResult: res}
	if res.Steered {
		// The message went to an agent already working: its reply is that
		// run's reply, which this call did not start. Don't wait for it.
		out.Done = true
		return out, nil
	}
	select {
	case <-finished:
		out.Done = true
	case <-ctx.Done():
	}
	out.Replies, err = s.repliesAfter(res.Message)
	return out, err
}

// repliesAfter returns the agents' messages after m in its conversation.
func (s *Service) repliesAfter(m Message) ([]Message, error) {
	var (
		list []Message
		err  error
	)
	if m.ThreadRootID != "" {
		list, err = s.Thread(m.ThreadRootID)
	} else {
		list, err = s.History(m.ChannelID)
	}
	if err != nil {
		return nil, err
	}
	var out []Message
	seen := false
	for _, x := range list {
		if x.ID == m.ID {
			seen = true
			continue
		}
		if seen && x.AuthorType == "agent" && x.ThreadRootID == m.ThreadRootID {
			out = append(out, x)
		}
	}
	return out, nil
}
