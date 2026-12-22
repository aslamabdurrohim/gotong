package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestAgents_CRUD(t *testing.T) {
	svc, _ := newSvc(t)
	if _, err := svc.SaveAgent(agent.Agent{Handle: "Bad Handle", Model: "m"}, true); err == nil {
		t.Error("bad handle should fail")
	}
	if _, err := svc.SaveAgent(agent.Agent{Handle: "writer", Model: "m"}, true); err == nil {
		t.Error("duplicate should fail")
	}
	a, err := svc.SaveAgent(agent.Agent{Handle: "@Researcher", Model: "m", SystemPrompt: " find facts "}, true)
	if err != nil || a.Handle != "researcher" || a.Name != "researcher" || a.SystemPrompt != "find facts" {
		t.Fatalf("saved = %+v, %v", a, err)
	}
	chs, _ := svc.Channels()
	if chs[len(chs)-1].ID != dmID("researcher") {
		t.Errorf("no DM for new agent: %+v", chs)
	}
	a.Model = "m2"
	if _, err := svc.SaveAgent(a, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAgent("writer"); err != nil {
		t.Fatal(err)
	}
	var handles []string
	for _, x := range svc.Agents() {
		handles = append(handles, x.Handle+"="+x.Model)
	}
	if strings.Join(handles, ",") != "assistant=A,researcher=m2" {
		t.Errorf("agents = %v", handles)
	}
	svc.DeleteAgent("researcher")
	if err := svc.DeleteAgent("assistant"); err == nil {
		t.Error("deleting the last agent should fail")
	}
}

func TestNew_StoredAgentsWinOverSeed(t *testing.T) {
	st := store.NewMem()
	st.SaveAgent(context.Background(), agent.Agent{Handle: "mine", Model: "X"})
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, st, []agent.Agent{{Handle: "seed", Model: "S"}}, "seed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if as := svc.Agents(); len(as) != 1 || as[0].Handle != "mine" {
		t.Errorf("agents = %+v", as)
	}
}

func TestDeleteAgentCleansUp(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	svc, ev, _ := newClockSvc(t, &now)
	ch, _ := svc.CreateChannel("drafts", "writer")
	r, _ := svc.SaveRoutine(Routine{Name: "R", Agent: "writer", Prompt: "p", Schedule: "daily 08:00", Enabled: true})
	if err := svc.DeleteAgent("writer"); err != nil {
		t.Fatal(err)
	}
	if c, _ := svc.st.GetChannel(context.Background(), ch.ID); c.DefaultAgent != "" {
		t.Errorf("#drafts still answered by @%s", c.DefaultAgent)
	}
	rs, _ := svc.Routines()
	if rs[0].Enabled {
		t.Error("routine of a deleted agent is still on")
	}
	if !ev.has(EvNotice, "@writer was deleted") {
		t.Error("no notice about the clean-up")
	}
	if n := svc.Tick(now.Add(48 * time.Hour)); n != 0 {
		t.Errorf("paused routine ran (%d)", n)
	}
	if err := svc.RunRoutine(r.ID); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("run now: err = %v", err)
	}
	err := svc.RunRoutine(r.ID)
	if err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("err = %v", err)
	}
	h, _ := svc.History(MainChannelID)
	for _, m := range h {
		if m.AuthorType != "system" {
			t.Fatalf("something was posted for the paused routine: %+v", m)
		}
	}
}

func TestLimitNewServer(t *testing.T) {
	svc, _ := newSvc(t)
	coder, err := svc.SaveAgent(agent.Agent{Handle: "coder", Model: "m", UseTools: true,
		ToolPolicy: map[string]string{"notion__*": agent.PolicyAsk}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.LimitNewServer("notion", "assistant"); err != nil {
		t.Fatal(err)
	}
	a, _ := svc.Agent("assistant")
	w, _ := svc.Agent("writer")
	c, _ := svc.Agent("coder")
	if a.PolicyFor("notion__search") == agent.PolicyDeny {
		t.Error("@assistant lost the new server")
	}
	if w.PolicyFor("notion__search") != agent.PolicyDeny || w.ToolPolicy["notion__*"] != agent.PolicyDeny {
		t.Errorf("@writer got the new server: %v", w.ToolPolicy)
	}
	// An agent that already has a setting for the server keeps it.
	if c.PolicyFor("notion__search") != agent.PolicyAsk {
		t.Errorf("@coder's own setting changed: %v (was %v)", c.ToolPolicy, coder.ToolPolicy)
	}
	// Other servers are not touched.
	if w.PolicyFor("github__list_issues") != agent.PolicyAsk {
		t.Error("another server changed")
	}
}
