package app

import (
	"errors"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// TeamLimits are the limits on agents passing work to each other after one
// message: how many hand-offs (@mentions of another agent) and how much the
// whole chain may cost.
type TeamLimits struct {
	MaxHops    int     `json:"maxHops"`
	CostCapUSD float64 `json:"costCapUsd"`
	// MonthlyCapUSD stops all agent replies for the rest of the calendar
	// month once they cost this much (0 = no limit).
	MonthlyCapUSD float64 `json:"monthlyCapUsd"`
	// MonthSpentUSD is what agents cost so far this month (read only).
	MonthSpentUSD float64 `json:"monthSpentUsd"`
}

// Allowed ranges for TeamLimits.
const (
	MaxTeamHops    = 10
	MaxTeamCostUSD = 5.0
	MinMonthlyUSD  = 0.5
	MaxMonthlyUSD  = 10000.0
)

func limitsFrom(s config.Settings) service.Limits {
	l := service.DefaultLimits
	if s.MaxHops > 0 {
		l.MaxHops = s.MaxHops
	}
	if s.ChainCostCapUSD > 0 {
		l.CostCapUSD = s.ChainCostCapUSD
	}
	l.MonthlyCapUSD = s.MonthlyCapUSD
	return l
}

// TeamLimits returns the current limits.
func (a *App) TeamLimits() TeamLimits {
	a.settingsMu.Lock()
	l := limitsFrom(a.settings)
	a.settingsMu.Unlock()
	t := TeamLimits{MaxHops: l.MaxHops, CostCapUSD: l.CostCapUSD, MonthlyCapUSD: l.MonthlyCapUSD}
	if a.Service != nil {
		t.MonthSpentUSD, _ = a.Service.MonthSpent()
	}
	return t
}

// SetTeamLimits saves new limits; they apply to the next message.
func (a *App) SetTeamLimits(t TeamLimits) (TeamLimits, error) {
	if t.MaxHops < 1 || t.MaxHops > MaxTeamHops {
		return a.TeamLimits(), errors.New("hand-offs per message must be between 1 and 10")
	}
	if t.CostCapUSD < 0.01 || t.CostCapUSD > MaxTeamCostUSD {
		return a.TeamLimits(), errors.New("cost limit per message must be between $0.01 and $5")
	}
	if t.MonthlyCapUSD != 0 && (t.MonthlyCapUSD < MinMonthlyUSD || t.MonthlyCapUSD > MaxMonthlyUSD) {
		return a.TeamLimits(), errors.New("the monthly limit must be 0 (no limit) or between $0.50 and $10,000")
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.MaxHops = t.MaxHops
	a.settings.ChainCostCapUSD = t.CostCapUSD
	a.settings.MonthlyCapUSD = t.MonthlyCapUSD
	err := config.SaveSettings(a.dir, a.settings)
	l := limitsFrom(a.settings)
	a.settingsMu.Unlock()
	a.Service.SetLimits(l)
	return a.TeamLimits(), err
}

// spendAlerted saves the last spending alert told, so a restart doesn't
// repeat it.
func (a *App) spendAlerted(month string, level int) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.SpendAlertMonth, a.settings.SpendAlertLevel = month, level
	_ = config.SaveSettings(a.dir, a.settings)
}
