package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// doctorCheck: a real model (@assistant) finds a broken settings.json with
// diagnose and repairs it with fix_issue after the card is approved.
func doctorCheck(home string) error {
	good := `{"maxHops":4}`
	path := filepath.Join(home, "settings.json")
	if err := os.WriteFile(path, []byte(good), 0o600); err != nil {
		return err
	}
	if err := doctor.SaveLastGood(home); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(`{"maxHops": 4,,}`), 0o600); err != nil {
		return err
	}
	rec := newRecorder()
	a, err := app.Start(context.Background(), rec)
	if err != nil {
		return err
	}
	defer a.Close()
	var mu sync.Mutex
	var cards []service.ApprovalRequest
	rec.mu.Lock()
	rec.onApprove = func(req service.ApprovalRequest) {
		mu.Lock()
		cards = append(cards, req)
		mu.Unlock()
		a.Service.ResolveApproval(req.ID, req.Tool == agent.ToolFixIssue, false)
	}
	rec.mu.Unlock()
	m := rec.mark()
	if _, err := a.Service.Send(service.DMChannelID("assistant"), "",
		"Something seems wrong with Gotong. Check it with your diagnose tool and repair what you can."); err != nil {
		return err
	}
	evs, err := rec.waitRunEnds(m, 1)
	if err != nil {
		return err
	}
	if err := failedRuns(evs); err != nil {
		return err
	}
	used := map[string]bool{}
	for _, e := range evs {
		if t, ok := e.data.(service.RunTool); ok && t.Phase == "end" && !t.IsError {
			used[t.Tool] = true
		}
	}
	if !used[agent.ToolDiagnose] || !used[agent.ToolFixIssue] {
		return fmt.Errorf("tools used: %v; want diagnose and fix_issue", used)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(cards) == 0 || !strings.Contains(cards[0].Detail, "settings.json") {
		return fmt.Errorf("cards: %+v", cards)
	}
	if b, _ := os.ReadFile(path); string(b) != good {
		return fmt.Errorf("settings.json is %q, want the good copy back", b)
	}
	if ch, _ := doctor.Changes(home); len(ch) == 0 {
		return fmt.Errorf("no backup was made before the repair")
	}
	if ends := runEnds(evs); len(ends) > 0 && ends[len(ends)-1].Message != nil {
		fmt.Printf("      reply: %s\n", oneLine(ends[len(ends)-1].Message.Text, 300))
	}
	return nil
}
