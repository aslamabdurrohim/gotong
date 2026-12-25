package service

// Spending alerts: when this month's cost reaches 50%, 80% and 100% of the
// monthly limit (Settings → Agent teams), Gotong says so once per level and
// month: a notice in the app and a push notification. Checked by Tick.

import (
	"fmt"
	"time"
)

// EvSpendAlert is sent when the month's cost passes a level of the limit.
const EvSpendAlert = "chat:spend-alert"

// SpendAlert is one alert.
type SpendAlert struct {
	Percent  int     `json:"percent"` // 50, 80 or 100
	SpentUSD float64 `json:"spentUsd"`
	CapUSD   float64 `json:"capUsd"`
	Month    string  `json:"month"` // 2026-12
}

// spendLevels are the alert levels, in percent of the monthly limit.
var spendLevels = []int{50, 80, 100}

type spendState struct {
	month string // the month of level
	level int    // the highest level already told
	save  func(month string, level int)
}

// SetSpendAlerts gives the last level told (so a restart doesn't repeat
// it) and how to save a new one (the app does this).
func (s *Service) SetSpendAlerts(month string, level int, save func(month string, level int)) {
	s.mu.Lock()
	s.spend = spendState{month: month, level: level, save: save}
	s.mu.Unlock()
}

// checkSpend tells you when the month's cost passes a new level.
func (s *Service) checkSpend(now time.Time) {
	s.mu.Lock()
	capUSD := s.limits.MonthlyCapUSD
	st := s.spend
	s.mu.Unlock()
	if capUSD <= 0 {
		return
	}
	spent, err := s.MonthSpent()
	if err != nil {
		return
	}
	month := now.Format("2006-01")
	if st.month != month {
		st.level = 0 // a new month starts from nothing
	}
	level := 0
	for _, l := range spendLevels {
		if spent >= capUSD*float64(l)/100 {
			level = l
		}
	}
	if level <= st.level {
		return
	}
	s.mu.Lock()
	s.spend.month, s.spend.level = month, level
	save := s.spend.save
	s.mu.Unlock()
	if save != nil {
		save(month, level)
	}
	a := SpendAlert{Percent: level, SpentUSD: spent, CapUSD: capUSD, Month: month}
	text := fmt.Sprintf("Spending: $%.2f this month, %d%% of your $%.2f monthly limit.", spent, level, capUSD)
	if level >= 100 {
		text += " Agents stop replying until next month, or until you raise the limit in Settings → Agent teams."
	}
	s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong", Text: text})
	s.emit.Emit(EvSpendAlert, a)
}
