package app

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// OpenRouterUsage is what Settings → Models → OpenRouter shows as bars,
// like a phone's data plan: this month in Gotong against the monthly
// limit, and the OpenRouter account's credits (and the key's own limit).
type OpenRouterUsage struct {
	MonthSpentUSD float64 `json:"monthSpentUsd"`
	MonthlyCapUSD float64 `json:"monthlyCapUsd"` // 0 = no monthly limit
	ResetsAt      string  `json:"resetsAt"`      // start of next month, local time (RFC 3339)
	// From OpenRouter (left out when it could not be asked).
	CreditsTotal *float64 `json:"creditsTotal,omitempty"`
	CreditsUsed  *float64 `json:"creditsUsed,omitempty"`
	KeyLimit     *float64 `json:"keyLimit,omitempty"`
	KeyUsed      *float64 `json:"keyUsed,omitempty"`
	// Error says why OpenRouter's numbers are missing ("" when they are there
	// or there is no key).
	Error  string `json:"error,omitempty"`
	HasKey bool   `json:"hasKey"`
}

// OpenRouterUsage collects the numbers for the usage bars. Gotong's own
// month comes from its runs; the rest is asked from OpenRouter.
func (a *App) OpenRouterUsage(ctx context.Context) OpenRouterUsage {
	t := a.TeamLimits()
	now := time.Now()
	u := OpenRouterUsage{
		MonthSpentUSD: t.MonthSpentUSD, MonthlyCapUSD: t.MonthlyCapUSD,
		ResetsAt: time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location()).Format(time.RFC3339),
	}
	if a.LLM == nil || !a.LLM.HasKey() {
		return u
	}
	u.HasKey = true
	k, err := a.LLM.CheckKey(ctx)
	if err != nil {
		u.Error = err.Error()
		return u
	}
	fillCredits(&u, k)
	return u
}

// fillCredits copies OpenRouter's credits and the key's limit.
func fillCredits(u *OpenRouterUsage, k llm.KeyInfo) {
	if k.CreditsLeft != nil && k.CreditsTotal > 0 {
		u.CreditsTotal, u.CreditsUsed = &k.CreditsTotal, &k.CreditsUsed
	}
	if k.Limit != nil && *k.Limit > 0 {
		used := k.Usage
		u.KeyLimit, u.KeyUsed = k.Limit, &used
	}
}
