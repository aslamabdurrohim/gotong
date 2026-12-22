package service

// Stopping the server gracefully: no new agent work starts, and the work
// already started (agent replies, the replies queued behind them in the
// same conversation, the agents they pass work to) finishes first.

import "time"

// EvServerStopping tells the apps that the server is stopping and waits
// for the work in progress.
const EvServerStopping = "server:stopping"

// ServerStopping is the data of EvServerStopping.
type ServerStopping struct {
	Working int `json:"working"` // agent replies still running or waiting their turn
}

// stoppingNote is the notice for a message sent while the server stops.
const stoppingNote = "Gotong is restarting, so no agent starts now. Your message is saved: " +
	"send it again when the server is back."

// StopStarting stops new agent work: messages are still saved, but they
// start no agent, and scheduled tasks don't run (they catch up when the
// server is back). Work already started goes on.
func (s *Service) StopStarting() {
	s.mu.Lock()
	s.stopping = true
	n := s.working
	s.mu.Unlock()
	s.emit.Emit(EvServerStopping, ServerStopping{Working: n})
}

// Working is how many agent replies are running or waiting their turn
// (each message that started agents counts once, with the agents it
// passes work to).
func (s *Service) Working() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.working
}

// CancelAll stops every running agent reply (they end as "stopped" and
// keep what they wrote), and no other turn starts after it: for a stop
// that can't wait.
func (s *Service) CancelAll() {
	s.mu.Lock()
	s.stopping, s.halted = true, true
	cancels := make([]func(), 0, len(s.runs))
	for _, c := range s.runs {
		cancels = append(cancels, c)
	}
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// WaitIdle waits until no agent work is left or the time is up; it
// reports whether all work finished.
func (s *Service) WaitIdle(limit time.Duration, poll time.Duration) bool {
	end := time.Now().Add(limit)
	for {
		if s.Working() == 0 {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(poll)
	}
}
