package app

import (
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
)

func TestLimitsFrom(t *testing.T) {
	if l := limitsFrom(config.Settings{}); l.MaxHops != service.DefaultLimits.MaxHops || l.CostCapUSD != service.DefaultLimits.CostCapUSD {
		t.Errorf("defaults: %+v", l)
	}
	l := limitsFrom(config.Settings{MaxHops: 6, ChainCostCapUSD: 1.5, MonthlyCapUSD: 20})
	if l.MaxHops != 6 || l.CostCapUSD != 1.5 || l.MonthlyCapUSD != 20 || l.ApprovalTimeout != service.DefaultLimits.ApprovalTimeout {
		t.Errorf("custom: %+v", l)
	}
}

func TestSetTeamLimitsRefusesOutOfRange(t *testing.T) {
	a := &App{dir: t.TempDir()}
	for _, bad := range []TeamLimits{
		{MaxHops: 0, CostCapUSD: 0.25}, {MaxHops: 11, CostCapUSD: 0.25}, {MaxHops: 3, CostCapUSD: 0}, {MaxHops: 3, CostCapUSD: 6},
		{MaxHops: 3, CostCapUSD: 0.25, MonthlyCapUSD: 0.1}, {MaxHops: 3, CostCapUSD: 0.25, MonthlyCapUSD: 20000},
	} {
		if _, err := a.SetTeamLimits(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
