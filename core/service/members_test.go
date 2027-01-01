package service

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// memberTest: agents lead, dev and writer. Each answers "ok"; to a message
// from you with "ask the team" it answers "@dev @writer please help".
type memberTest struct {
	svc *Service
	ev  *events
}

func newMemberTest(t *testing.T) *memberTest {
	t.Helper()
	mt := &memberTest{ev: newEvents()}
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		last := req.Messages[len(req.Messages)-1].Content
		if strings.HasPrefix(last, "[@user]") && strings.Contains(last, "ask the team") {
			return &llm.Result{Content: "@dev @writer please help"}
		}
		return &llm.Result{Content: "ok"}
	}}
	agents := []agent.Agent{{Handle: "lead", Model: "M"}, {Handle: "dev", Model: "M"}, {Handle: "writer", Model: "M"}}
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), agents, "lead", mt.ev)
	if err != nil {
		t.Fatal(err)
	}
	mt.svc = svc
	return mt
}

// send sends text and returns who answered, in order.
func (mt *memberTest) send(t *testing.T, channelID, text string) []string {
	t.Helper()
	if _, err := mt.svc.Send(channelID, "", text); err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, e := range mt.ev.waitIdle(t) {
		if e.Message != nil {
			who = append(who, e.Message.Author)
		}
	}
	return who
}

// notices returns the "not in this channel" notices of a channel.
func notices(t *testing.T, svc *Service, channelID string) []Message {
	t.Helper()
	hist, err := svc.History(channelID)
	if err != nil {
		t.Fatal(err)
	}
	var out []Message
	for _, m := range hist {
		if m.NotMember != nil {
			out = append(out, m)
		}
	}
	return out
}

func TestMembers_OnlyMembersAnswer(t *testing.T) {
	mt := newMemberTest(t)
	ch, err := mt.svc.CreateChannelWith("build", "lead", []string{"dev"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := mt.svc.ChannelMembers(ch.ID); fmt.Sprint(got) != "[lead dev]" {
		t.Errorf("members = %v", got)
	}

	if who := mt.send(t, ch.ID, "@dev fix it"); fmt.Sprint(who) != "[dev]" {
		t.Errorf("a member: %v answered", who)
	}
	// Not a member: no one answers (not the default agent either), a
	// notice offers to add it.
	if who := mt.send(t, ch.ID, "@writer polish it"); len(who) != 0 {
		t.Errorf("a non-member: %v answered", who)
	}
	ns := notices(t, mt.svc, ch.ID)
	if len(ns) != 1 || fmt.Sprint(ns[0].NotMember.Agents) != "[writer]" || ns[0].NotMember.By != "" ||
		!strings.Contains(ns[0].Text, "@writer is not in #build") {
		t.Fatalf("notices = %+v", ns)
	}
	// A member and a non-member: the member answers.
	if who := mt.send(t, ch.ID, "@dev and @writer look"); fmt.Sprint(who) != "[dev]" {
		t.Errorf("mixed: %v answered", who)
	}
	// #main: everyone is a member.
	if who := mt.send(t, MainChannelID, "@writer hi"); fmt.Sprint(who) != "[writer]" {
		t.Errorf("#main: %v answered", who)
	}
	if n := len(notices(t, mt.svc, MainChannelID)); n != 0 {
		t.Errorf("#main has %d notices", n)
	}

	// Add to channel: writer joins and answers in that conversation.
	if err := mt.svc.AnswerNotMember(ns[0].ID, true); err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, e := range mt.ev.waitIdle(t) {
		if e.Message != nil {
			who = append(who, e.Message.Author)
		}
	}
	if fmt.Sprint(who) != "[writer]" {
		t.Errorf("after Add: %v answered", who)
	}
	if got, _ := mt.svc.ChannelMembers(ch.ID); fmt.Sprint(got) != "[lead dev writer]" {
		t.Errorf("members after Add = %v", got)
	}
	if m, _ := mt.svc.Message(ns[0].ID); m.NotMember.Answer != "added" {
		t.Errorf("notice = %+v", m.NotMember)
	}
	if !mt.ev.sent(EvChannelUpdate) || !mt.ev.sent(EvMessageUpdate) {
		t.Error("no channel or message update")
	}
	// Answering again (another device) does nothing.
	if err := mt.svc.AnswerNotMember(ns[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if m, _ := mt.svc.Message(ns[0].ID); m.NotMember.Answer != "added" {
		t.Errorf("answered twice: %+v", m.NotMember)
	}
}

func TestMembers_DontAdd(t *testing.T) {
	mt := newMemberTest(t)
	ch, _ := mt.svc.CreateChannelWith("quiet", "", nil)
	mt.send(t, ch.ID, "@dev hi")
	ns := notices(t, mt.svc, ch.ID)
	if len(ns) != 1 {
		t.Fatalf("notices = %+v", ns)
	}
	if err := mt.svc.AnswerNotMember(ns[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if ends := mt.ev.waitIdle(t); len(ends) != 0 {
		t.Errorf("Don't add started %d runs", len(ends))
	}
	if m, _ := mt.svc.Message(ns[0].ID); m.NotMember.Answer != "skipped" {
		t.Errorf("notice = %+v", m.NotMember)
	}
	if got, _ := mt.svc.ChannelMembers(ch.ID); len(got) != 0 {
		t.Errorf("members = %v", got)
	}
	if err := mt.svc.AnswerNotMember(MainChannelID, true); err == nil {
		t.Error("not a notice: no error")
	}
}

// An agent passing work to an agent outside the channel asks you first.
func TestMembers_HandOffAsksFirst(t *testing.T) {
	mt := newMemberTest(t)
	ch, _ := mt.svc.CreateChannelWith("build", "lead", []string{"dev"})
	// lead's reply mentions @dev and @writer: a hand-off to both.
	who := mt.send(t, ch.ID, "@lead ask the team")
	if fmt.Sprint(who) != "[lead dev]" {
		t.Errorf("answered: %v", who)
	}
	ns := notices(t, mt.svc, ch.ID)
	if len(ns) != 1 || ns[0].NotMember.By != "lead" || fmt.Sprint(ns[0].NotMember.Agents) != "[writer]" ||
		!strings.Contains(ns[0].Text, "@lead asked @writer") {
		t.Fatalf("notices = %+v", ns)
	}

	// An agent's hand-off setting to a non-member asks too.
	lead, _ := mt.svc.Agent("lead")
	lead.HandOff = "writer"
	if _, err := mt.svc.SaveAgent(lead, false); err != nil {
		t.Fatal(err)
	}
	ch2, _ := mt.svc.CreateChannelWith("solo", "lead", nil)
	if who := mt.send(t, ch2.ID, "plain work"); fmt.Sprint(who) != "[lead]" {
		t.Errorf("answered: %v", who)
	}
	if ns := notices(t, mt.svc, ch2.ID); len(ns) != 1 || ns[0].NotMember.By != "lead" {
		t.Errorf("hand-off notices = %+v", ns)
	}
}

// In a channel an agent hears of the other members only.
func TestMembers_PromptListsMembers(t *testing.T) {
	var mu sync.Mutex
	var systems []string
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		mu.Lock()
		systems = append(systems, req.Messages[0].Content)
		mu.Unlock()
		return &llm.Result{Content: "ok"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "lead", Model: "M"}, {Handle: "dev", Model: "M"}, {Handle: "writer", Model: "M"}}, "lead", ev)
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := svc.CreateChannelWith("build", "lead", []string{"dev"})
	svc.Send(ch.ID, "", "hi")
	ev.waitIdle(t)
	svc.Send(MainChannelID, "", "hi")
	ev.waitIdle(t)
	mu.Lock()
	defer mu.Unlock()
	if len(systems) != 2 {
		t.Fatalf("%d requests", len(systems))
	}
	if !strings.Contains(systems[0], "other AI agents in this channel: @dev)") {
		t.Errorf("#build prompt: %s", systems[0])
	}
	if !strings.Contains(systems[1], "other AI agents in this channel: @dev, @writer)") {
		t.Errorf("#main prompt: %s", systems[1])
	}
}

func TestMembers_AddRemove(t *testing.T) {
	mt := newMemberTest(t)
	svc := mt.svc
	if _, err := svc.CreateChannelWith("x", "", []string{"ghost"}); err == nil || !strings.Contains(err.Error(), "@ghost") {
		t.Errorf("unknown member: %v", err)
	}
	ch, _ := svc.CreateChannelWith("build", "lead", []string{"lead", "dev", "dev"})
	if fmt.Sprint(ch.Members) != "[dev]" {
		t.Errorf("stored members = %v (the default agent needs no entry)", ch.Members)
	}
	if _, err := svc.AddChannelMembers(ch.ID, "writer", "writer"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddChannelMembers(ch.ID, "ghost"); err == nil {
		t.Error("added an unknown agent")
	}
	if _, err := svc.RemoveChannelMember(ch.ID, "lead"); err == nil || !strings.Contains(err.Error(), "stays a member") {
		t.Errorf("removed the default agent: %v", err)
	}
	if _, err := svc.RemoveChannelMember(MainChannelID, "dev"); err == nil {
		t.Error("removed an agent from #main")
	}
	if _, err := svc.AddChannelMembers(DMChannelID("dev"), "writer"); err == nil {
		t.Error("added a member to a DM")
	}
	c, err := svc.RemoveChannelMember(ch.ID, "dev")
	if err != nil || fmt.Sprint(c.Members) != "[writer]" {
		t.Errorf("after remove: %v %v", c.Members, err)
	}

	// A deleted agent leaves every channel.
	if err := svc.DeleteAgent("writer"); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.ChannelMembers(ch.ID); fmt.Sprint(got) != "[lead]" {
		t.Errorf("members after delete = %v", got)
	}
	if c, _ := svc.st.GetChannel(t.Context(), ch.ID); len(c.Members) != 0 {
		t.Errorf("stored = %v", c.Members)
	}
	if got, _ := svc.ChannelMembers(MainChannelID); fmt.Sprint(got) != "[lead dev]" {
		t.Errorf("#main = %v", got)
	}
}
