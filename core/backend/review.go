package backend

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// ---- Weekly review ----

// WeeklyReview returns Settings → Weekly review.
func (c *Backend) WeeklyReview() (app.ReviewSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.ReviewSettings{}, err
	}
	return a.WeeklyReview(), nil
}

// SetWeeklyReview turns the Monday review of the agents' week on or off.
func (c *Backend) SetWeeklyReview(on bool) (app.ReviewSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.ReviewSettings{}, err
	}
	return a.SetWeeklyReview(on)
}

// ReviewNow posts a review of the agents' last 7 days in #main now and
// returns the message's ID.
func (c *Backend) ReviewNow() (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return a.ReviewNow(ctx)
}

// ---- Usage bars ----

// OpenRouterUsage returns the numbers for the usage bars under OpenRouter
// in Settings → Models.
func (c *Backend) OpenRouterUsage() (app.OpenRouterUsage, error) {
	a, err := c.appCore()
	if err != nil {
		return app.OpenRouterUsage{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.OpenRouterUsage(ctx), nil
}
