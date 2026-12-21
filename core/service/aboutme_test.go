package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// About me goes into every agent's instructions, except agents whose
// "Reads About me" switch is off.
func TestAboutMe(t *testing.T) {
	now := time.Now()
	svc, ev, l := newClockSvc(t, &now)
	about := "I am Aslam, a software engineer in Jakarta. I like short answers."
	svc.SetAboutMe(func() string { return "  " + about + "\n" })

	sys := func() string { return l.reqs[len(l.reqs)-1].Messages[0].Content }
	svc.Send(MainChannelID, "", "@writer hi")
	ev.waitIdle(t)
	if !strings.Contains(sys(), "About the user") || !strings.Contains(sys(), about) {
		t.Fatalf("About me missing: %q", sys())
	}

	w, _ := svc.Agent("writer")
	w.SkipAboutMe = true
	if _, err := svc.SaveAgent(w, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Agent("writer"); !got.SkipAboutMe {
		t.Fatal("the switch was not saved")
	}
	svc.Send(MainChannelID, "", "@writer hi again")
	ev.waitIdle(t)
	if strings.Contains(sys(), about) || strings.Contains(sys(), "update_about_me") {
		t.Fatalf("an agent with the switch off read About me: %q", sys())
	}
}

func TestAboutMeHint(t *testing.T) {
	a := agent.Agent{Handle: "pa", UseTools: true}
	if h := aboutMeHint(a, ""); strings.Contains(h, "About the user") || !strings.Contains(h, "update_about_me") {
		t.Errorf("empty text, tools on: %q", h)
	}
	if h := aboutMeHint(agent.Agent{Handle: "w"}, "x"); !strings.Contains(h, "x") || strings.Contains(h, "update_about_me") {
		t.Errorf("no tools: the tool must not be mentioned: %q", h)
	}
	a.ToolPolicy = map[string]string{agent.ToolUpdateAboutMe: agent.PolicyDeny}
	if h := aboutMeHint(a, "x"); strings.Contains(h, "update_about_me") {
		t.Errorf("tool denied but mentioned: %q", h)
	}
	if h := aboutMeHint(agent.Agent{SkipAboutMe: true, UseTools: true}, "x"); h != "" {
		t.Errorf("switch off: %q", h)
	}
}
