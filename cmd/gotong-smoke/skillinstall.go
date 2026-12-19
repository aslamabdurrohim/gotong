package main

import (
	"fmt"
	"strings"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// installSkillsCheck: a real model installs skills from the real
// github.com/obra/superpowers after the card is approved, and a skill's
// reference file can be read.
func installSkillsCheck(svc *service.Service, rec *recorder) error {
	var mu sync.Mutex
	var cards []service.ApprovalRequest
	rec.mu.Lock()
	old := rec.onApprove
	rec.onApprove = func(req service.ApprovalRequest) {
		mu.Lock()
		cards = append(cards, req)
		mu.Unlock()
		svc.ResolveApproval(req.ID, req.Tool == agent.ToolInstallSkills, false)
	}
	rec.mu.Unlock()
	defer func() { rec.mu.Lock(); rec.onApprove = old; rec.mu.Unlock() }()

	m := rec.mark()
	if _, err := svc.Send(service.DMChannelID("assistant"), "", "Install the skills from https://github.com/obra/superpowers to this app."); err != nil {
		return err
	}
	evs, err := rec.waitRunEnds(m, 1)
	if err != nil {
		return err
	}
	if err := failedRuns(evs); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if len(cards) == 0 || !strings.Contains(cards[0].Detail, "github.com/obra/superpowers") {
		return fmt.Errorf("no install card: %+v", cards)
	}
	views, err := svc.Skills()
	if err != nil {
		return err
	}
	withFiles := ""
	for _, v := range views {
		if len(v.Files) > 0 && withFiles == "" && contains(v.Agents, "assistant") {
			withFiles = v.Name
			if _, err := svc.LoadSkillFile("assistant", v.Name, v.Files[0].Path); err != nil {
				return fmt.Errorf("file %s of %s: %v", v.Files[0].Path, v.Name, err)
			}
		}
	}
	if len(views) < 5 || withFiles == "" {
		return fmt.Errorf("%d skills installed, one with files: %q", len(views), withFiles)
	}
	fmt.Printf("      %d skills installed; card: %s\n", len(views), oneLine(cards[0].Detail, 160))
	return nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
