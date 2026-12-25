package backend

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// CatchUp sums up the agents' unread replies in all channels ("What did I
// miss?"). Nothing is marked as read.
func (c *Backend) CatchUp() (service.CatchUp, error) {
	s, err := c.svc()
	if err != nil {
		return service.CatchUp{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return s.CatchUp(ctx)
}
