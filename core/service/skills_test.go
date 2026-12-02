package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

func TestSkills(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	svc, _, _ := newClockSvc(t, &now)

	if _, err := svc.SaveSkill(Skill{Name: "Bad Name", Description: "d", Instructions: "i"}, true, nil); err == nil {
		t.Error("bad name accepted")
	}
	if _, err := svc.SaveSkill(Skill{Name: "x", Instructions: "i"}, true, nil); err == nil {
		t.Error("missing description accepted")
	}
	v, err := svc.SaveSkill(Skill{Name: "pirate", Description: "Use for pirate talk.", Instructions: "Say ARRR."}, true, []string{"assistant"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Agents) != 1 || v.Agents[0] != "assistant" {
		t.Fatalf("agents %v", v.Agents)
	}
	if _, err := svc.SaveSkill(Skill{Name: "pirate", Description: "d", Instructions: "i"}, true, nil); err == nil {
		t.Error("duplicate name accepted")
	}

	// Only agents given the skill can load it.
	if text, err := svc.LoadSkill("assistant", "Pirate"); err != nil || !strings.Contains(text, "Say ARRR.") {
		t.Fatalf("load: %q %v", text, err)
	}
	if _, err := svc.LoadSkill("writer", "pirate"); err == nil {
		t.Error("@writer loaded a skill it was not given")
	}
	if _, err := svc.LoadSkill("assistant", "nope"); err == nil || !strings.Contains(err.Error(), "pirate") {
		t.Errorf("unknown skill error should list the agent's skills: %v", err)
	}

	// Rename and move it to @writer.
	v.Name = "sea-talk"
	v2, err := svc.SaveSkill(v.Skill, false, []string{"writer"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v2.Agents) != 1 || v2.Agents[0] != "writer" {
		t.Fatalf("after move: %v", v2.Agents)
	}
	a := svc.agents["assistant"]
	w := svc.agents["writer"]
	if len(a.Skills) != 0 || len(w.Skills) != 1 || w.Skills[0] != "sea-talk" {
		t.Fatalf("agent skills: assistant %v writer %v", a.Skills, w.Skills)
	}

	// Deleting removes it from agents too.
	if err := svc.DeleteSkill(v.ID); err != nil {
		t.Fatal(err)
	}
	if len(svc.agents["writer"].Skills) != 0 {
		t.Fatal("deleted skill still assigned")
	}
	if list, _ := svc.Skills(); len(list) != 0 {
		t.Fatal("skill not deleted")
	}
}

func TestSkillHint(t *testing.T) {
	sks := []Skill{{Name: "notes", Description: "Use for meeting notes.", Instructions: "SECRET STEPS"}}
	withTools := skillHint(agent.Agent{UseTools: true}, sks)
	if !strings.Contains(withTools, "use_skill") || !strings.Contains(withTools, "Use for meeting notes.") || strings.Contains(withTools, "SECRET STEPS") {
		t.Fatalf("with tools, only names and descriptions: %q", withTools)
	}
	noTools := skillHint(agent.Agent{UseTools: false}, sks)
	if !strings.Contains(noTools, "SECRET STEPS") {
		t.Fatalf("without tools the instructions are included: %q", noTools)
	}
	denied := skillHint(agent.Agent{UseTools: true, ToolPolicy: map[string]string{UseSkillTool: agent.PolicyDeny}}, sks)
	if !strings.Contains(denied, "SECRET STEPS") {
		t.Fatal("use_skill set to Never: instructions should be included")
	}
	if skillHint(agent.Agent{}, nil) != "" {
		t.Fatal("no skills, no hint")
	}
}

func TestParseSkill(t *testing.T) {
	md := "\uFEFF---\r\nname: meeting-notes\r\ndescription: \"Use when the user shares a meeting transcript.\"\r\n---\r\n\r\n# Steps\r\n1. Summarise.\r\n"
	sk, err := ParseSkill(md)
	if err != nil {
		t.Fatal(err)
	}
	if sk.Name != "meeting-notes" || sk.Description != "Use when the user shares a meeting transcript." || !strings.HasPrefix(sk.Instructions, "# Steps") {
		t.Fatalf("parsed %+v", sk)
	}
	back, err := ParseSkill(SkillMarkdown(sk))
	if err != nil || back.Name != sk.Name || back.Description != sk.Description || back.Instructions != sk.Instructions {
		t.Fatalf("round trip %+v (%v)", back, err)
	}
	if sk, err := ParseSkill("Just do X."); err != nil || sk.Instructions != "Just do X." {
		t.Fatalf("plain text: %+v %v", sk, err)
	}
	if _, err := ParseSkill("---\nname: x\n"); err == nil {
		t.Fatal("unclosed front matter accepted")
	}
}
