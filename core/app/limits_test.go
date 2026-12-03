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
	l := limitsFrom(config.Settings{MaxHops: 6, ChainCostCapUSD: 1.5})
	if l.MaxHops != 6 || l.CostCapUSD != 1.5 || l.ApprovalTimeout != service.DefaultLimits.ApprovalTimeout {
		t.Errorf("custom: %+v", l)
	}
}

func TestSetTeamLimitsRefusesOutOfRange(t *testing.T) {
	a := &App{dir: t.TempDir()}
	for _, bad := range []TeamLimits{{0, 0.25}, {11, 0.25}, {3, 0}, {3, 6}} {
		if _, err := a.SetTeamLimits(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
