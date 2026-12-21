package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

func TestCodingTeamTemplate(t *testing.T) {
	svc, _ := newSvc(t)
	ts, err := svc.TeamTemplates()
	if err != nil || len(ts) != 1 || ts[0].ID != "coding-team" || ts[0].Name != "Coding team" {
		t.Fatalf("templates = %+v, %v", ts, err)
	}
	// The preview: three agents, four skills, one channel, all new and
	// without warnings.
	rep, err := svc.ImportTeam(ts[0].File, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range rep.Items {
		if it.Action != "add" || it.Note != "" {
			t.Errorf("item %+v", it)
		}
		got = append(got, it.Kind+":"+it.Name)
	}
	want := "skill:write-spec,skill:make-plan,skill:build-from-plan,skill:review-checklist,agent:@planner,agent:@coder,agent:@code-reviewer,channel:#coding"
	if strings.Join(got, ",") != want {
		t.Fatalf("preview = %s", strings.Join(got, ","))
	}
	if _, err := svc.ImportTeam(ts[0].File, true); err != nil {
		t.Fatal(err)
	}
	planner, ok := svc.Agent("planner")
	coder, _ := svc.Agent("coder")
	reviewer, _ := svc.Agent("code-reviewer")
	if !ok || !planner.UseTools || planner.Model == "" || len(planner.SystemPrompt) < 200 || len(planner.Skills) != 2 {
		t.Fatalf("planner = %+v", planner)
	}
	// Planner and reviewer can't change files; the coder can, and asks
	// before handing work to Claude Code.
	for _, a := range []agent.Agent{planner, reviewer} {
		for _, tool := range []string{"builtin__write_file", "builtin__edit_file", "builtin__delete_file"} {
			if a.PolicyFor(tool) != agent.PolicyDeny {
				t.Errorf("@%s %s = %s", a.Handle, tool, a.PolicyFor(tool))
			}
		}
	}
	// The coder edits files in its own task without a card, but asks before
	// it runs code (run_go) or deletes a file.
	if coder.PolicyFor("builtin__write_file") != agent.PolicyAuto || coder.PolicyFor("builtin__edit_file") != agent.PolicyAuto ||
		coder.PolicyFor("builtin__claude_code") != agent.PolicyAsk || coder.PolicyFor("builtin__run_go") != agent.PolicyAsk ||
		coder.PolicyFor("builtin__delete_file") != agent.PolicyAsk {
		t.Errorf("coder policies = %+v", coder.ToolPolicy)
	}
	// The agents never start each other: handles in their text are in
	// backticks only.
	for _, a := range []agent.Agent{planner, coder, reviewer} {
		if hs := svc.mentionedAgents(a.SystemPrompt); len(hs) != 0 {
			t.Errorf("@%s's instructions mention %v outside backticks", a.Handle, hs)
		}
	}
	chs, _ := svc.Channels()
	found := false
	for _, c := range chs {
		found = found || (c.Name == "coding" && c.DefaultAgent == "planner")
	}
	if !found {
		t.Error("no #coding channel with @planner")
	}
}

// The Coding team doesn't need to know about the user: its agents don't
// read About me.
func TestCodingTeamSkipsAboutMe(t *testing.T) {
	ts, err := (&Service{}).TeamTemplates()
	if err != nil {
		t.Fatal(err)
	}
	team, err := ParseTeam(ts[0].File)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range team.Agents {
		if !a.SkipAboutMe {
			t.Errorf("@%s reads About me", a.Handle)
		}
	}
}
