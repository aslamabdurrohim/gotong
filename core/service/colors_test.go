package service

import (
	"context"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestAgentColors(t *testing.T) {
	st := store.NewMem()
	// An agent saved before colors existed, and one with a color.
	ctx := context.Background()
	st.SaveAgent(ctx, agent.Agent{ID: "old", Handle: "old", Model: "m"})
	st.SaveAgent(ctx, agent.Agent{ID: "blu", Handle: "blu", Model: "m", Color: "blue"})
	svc, err := New(&agent.Runner{}, st, nil, "old", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	old, _ := svc.Agent("old")
	if old.Color != "green" { // blue is taken
		t.Fatalf("old agent got %q, want green", old.Color)
	}
	if saved, _ := st.ListAgents(ctx); saved[0].Color == "" && saved[1].Color == "" {
		t.Fatal("assigned color was not saved")
	}

	a, err := svc.SaveAgent(agent.Agent{Handle: "new", Model: "m"}, true)
	if err != nil || a.Color != "amber" {
		t.Fatalf("new agent: %q, %v (want amber)", a.Color, err)
	}
	// Saving without a color keeps the old one; a chosen color is kept.
	a, _ = svc.SaveAgent(agent.Agent{Handle: "new", Model: "m"}, false)
	if a.Color != "amber" {
		t.Fatalf("color changed on save: %q", a.Color)
	}
	a, _ = svc.SaveAgent(agent.Agent{Handle: "new", Model: "m", Color: "pink"}, false)
	if a.Color != "pink" {
		t.Fatalf("chosen color: %q", a.Color)
	}
	if _, err := svc.SaveAgent(agent.Agent{Handle: "new", Model: "m", Color: "#fff"}, false); err == nil {
		t.Fatal("unknown color accepted")
	}
}

func TestPickColor(t *testing.T) {
	if c := agent.PickColor(nil); c != agent.Colors[0] {
		t.Fatal(c)
	}
	used := append([]string{}, agent.Colors...)
	used = append(used, "blue")
	if c := agent.PickColor(used); c != "green" {
		t.Fatalf("got %s, want green (blue used twice)", c)
	}
}
