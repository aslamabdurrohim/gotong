package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func installSvc(t *testing.T) *Service {
	t.Helper()
	svc, err := New(&agent.Runner{}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true},
		{Handle: "writer", Model: "M", UseTools: true},
	}, "assistant", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestInstallSkills(t *testing.T) {
	svc := installSvc(t)
	list := []InstallSkill{{
		Skill: Skill{Name: "debugging", Description: "Use when a test fails", Instructions: "Read references/steps.md first."},
		Files: []SkillFile{{Path: "references/steps.md", Content: "1. Reproduce.\n2. Find the cause."}, {Path: "scripts/run", Content: "#!/bin/sh\necho hi\n"}},
	}}
	if rep, err := svc.CheckInstall(list, []string{"assistant"}); err != nil || len(rep) != 0 {
		t.Fatalf("check: %v %v", rep, err)
	}
	if _, err := svc.InstallSkills(list, []string{"assistant"}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.LoadSkill("assistant", "debugging")
	if err != nil || !strings.Contains(got, "Read references/steps.md first.") || !strings.Contains(got, "- references/steps.md (") || !strings.Contains(got, "nothing here runs them") {
		t.Fatalf("load: %q %v", got, err)
	}
	f, err := svc.LoadSkillFile("assistant", "debugging", "./references/steps.md")
	if err != nil || !strings.Contains(f, "Find the cause.") {
		t.Fatalf("file: %q %v", f, err)
	}
	if _, err := svc.LoadSkillFile("assistant", "debugging", "nope.md"); err == nil || !strings.Contains(err.Error(), "references/steps.md") {
		t.Errorf("missing file: %v", err)
	}
	if _, err := svc.LoadSkillFile("writer", "debugging", "references/steps.md"); err == nil {
		t.Error("an agent without the skill read its file")
	}

	// Install again: an update. The writer was given the skill by hand and keeps it.
	views, _ := svc.Skills()
	if len(views[0].Files) != 2 || views[0].Files[0].Content != "" {
		t.Fatalf("view files: %+v", views[0].Files)
	}
	if _, err := svc.SaveSkill(views[0].Skill, false, []string{"assistant", "writer"}); err != nil {
		t.Fatal(err)
	}
	list[0].Skill.Instructions = "New steps."
	list[0].Files = []SkillFile{{Path: "new.md", Content: "x"}}
	if rep, _ := svc.CheckInstall(list, nil); len(rep) != 1 || rep[0] != "debugging" {
		t.Fatalf("replaces = %v", rep)
	}
	if _, err := svc.InstallSkills(list, nil); err != nil {
		t.Fatal(err)
	}
	views, _ = svc.Skills()
	if len(views) != 1 || views[0].Instructions != "New steps." || strings.Join(views[0].Agents, ",") != "assistant,writer" || len(views[0].Files) != 1 {
		t.Fatalf("after update: %+v", views)
	}
	// Deleting the skill deletes its files.
	if err := svc.DeleteSkill(views[0].ID); err != nil {
		t.Fatal(err)
	}
	if fs, _ := svc.st.ListSkillFiles(t.Context(), views[0].ID); len(fs) != 0 {
		t.Errorf("files left: %+v", fs)
	}
}

func TestInstallChecks(t *testing.T) {
	svc := installSvc(t)
	ok := Skill{Name: "a", Description: "d", Instructions: "i"}
	for name, c := range map[string]struct {
		list   []InstallSkill
		agents []string
		want   string
	}{
		"empty":       {nil, nil, "no skills"},
		"bad name":    {[]InstallSkill{{Skill: Skill{Name: "Bad Name", Description: "d", Instructions: "i"}}}, nil, "name:"},
		"twice":       {[]InstallSkill{{Skill: ok}, {Skill: ok}}, nil, "two skills"},
		"agent":       {[]InstallSkill{{Skill: ok}}, []string{"ghost"}, "@ghost"},
		"dotdot":      {[]InstallSkill{{Skill: ok, Files: []SkillFile{{Path: "../x.md", Content: "x"}}}}, nil, "plain relative path"},
		"binary":      {[]InstallSkill{{Skill: ok, Files: []SkillFile{{Path: "x.png", Content: "\x00\x01"}}}}, nil, "not a text file"},
		"big":         {[]InstallSkill{{Skill: ok, Files: []SkillFile{{Path: "x.md", Content: strings.Repeat("a", MaxSkillFile+1)}}}}, nil, "too big"},
		"git folder":  {[]InstallSkill{{Skill: ok, Files: []SkillFile{{Path: ".git/config", Content: "x"}}}}, nil, "plain relative path"},
		"absolute":    {[]InstallSkill{{Skill: ok, Files: []SkillFile{{Path: "/etc/passwd", Content: "x"}}}}, nil, "plain relative path"},
		"description": {[]InstallSkill{{Skill: Skill{Name: "a", Instructions: "i"}}}, nil, "say when to use"},
	} {
		if _, err := svc.CheckInstall(c.list, c.agents); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestParseSkillBlockDescription(t *testing.T) {
	sk, err := ParseSkill("---\nname: writing-plans\ndescription: >\n  Use when you have a spec\n  before touching code\nlicense: MIT\n---\n# Plans\n")
	if err != nil || sk.Name != "writing-plans" || sk.Description != "Use when you have a spec before touching code" {
		t.Fatalf("%+v %v", sk, err)
	}
	sk, _ = ParseSkill("---\nname: x\ndescription: \"Use when the user asks\n  for a plan\"\n---\nbody")
	if sk.Description != "Use when the user asks for a plan" {
		t.Errorf("continued: %q", sk.Description)
	}
}
