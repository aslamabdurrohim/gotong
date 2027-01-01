package service

import (
	"context"
	"log"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// recordRun saves a run: what one model call cost. Runs are what the
// monthly limits and Usage count, so a failed save is tried once more and
// then logged, never dropped without a word.
func (s *Service) recordRun(r store.Run) {
	err := s.st.AddRun(context.Background(), r)
	if err == nil {
		return
	}
	time.Sleep(100 * time.Millisecond) // a busy database usually frees up quickly
	if err = s.st.AddRun(context.Background(), r); err != nil {
		log.Printf("could not save the cost of a run (@%s, $%.4f): %v", r.Agent, r.CostUSD, err)
	}
}
