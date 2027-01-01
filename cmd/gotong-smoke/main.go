// gotong-smoke runs end-to-end scenarios against the real core: OpenRouter,
// tools, SQLite and the keychain key. It uses a throwaway config folder, so
// your own chats are not touched. It costs a few cents of OpenRouter credit.
//
//	go run ./cmd/gotong-smoke
//
// Exit code 0 means every scenario passed.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
)

const stepTimeout = 120 * time.Second

// writeTestAgents gives the smoke home the default agents plus @writer (a
// second agent without tools). A new server starts with @assistant only, but
// the scenarios need two agents for threads, hand-offs and routines.
func writeTestAgents(home string) error {
	af := config.DefaultAgents()
	af.Agents = append(af.Agents, agent.Agent{ID: "writer", Handle: "writer", Name: "Writer",
		SystemPrompt: "You turn notes and facts from the chat into clear, simple English. " +
			"Short sentences, no jargon. You do not call tools."})
	b, err := json.MarshalIndent(af, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "agents.json"), b, 0o600)
}

// recorder keeps every event and lets scenarios wait for one.
type recorder struct {
	mu        sync.Mutex
	events    []evt
	onApprove func(service.ApprovalRequest)
	changed   chan struct{}
}

type evt struct {
	name string
	data any
}

func newRecorder() *recorder { return &recorder{changed: make(chan struct{}, 1000)} }

func (r *recorder) Emit(name string, data any) {
	r.mu.Lock()
	r.events = append(r.events, evt{name, data})
	cb := r.onApprove
	r.mu.Unlock()
	if req, ok := data.(service.ApprovalRequest); ok && cb != nil {
		go cb(req)
	}
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

func (r *recorder) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *recorder) since(i int) []evt {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]evt(nil), r.events[i:]...)
}

// waitRunEnds waits until n runs have ended after mark, then a quiet second.
func (r *recorder) waitRunEnds(from, n int) ([]evt, error) {
	deadline := time.After(stepTimeout)
	for {
		evs := r.since(from)
		ends := 0
		for _, e := range evs {
			if e.name == service.EvRunEnd {
				ends++
			}
		}
		if ends >= n {
			time.Sleep(1500 * time.Millisecond) // let follow-up runs/notices start
			if len(r.since(from)) == len(evs) || ends > n {
				return r.since(from), nil
			}
			continue
		}
		select {
		case <-r.changed:
		case <-time.After(500 * time.Millisecond):
		case <-deadline:
			return evs, fmt.Errorf("timed out: %d of %d runs ended", ends, n)
		}
	}
}

func runEnds(evs []evt) []service.RunEnd {
	var out []service.RunEnd
	for _, e := range evs {
		if v, ok := e.data.(service.RunEnd); ok {
			out = append(out, v)
		}
	}
	return out
}

func failedRuns(evs []evt) error {
	for _, e := range runEnds(evs) {
		if e.Status != "done" {
			return fmt.Errorf("run %s %s: %s", e.RunID, e.Status, e.Error)
		}
	}
	return nil
}

var failures int

func check(name string, err error) {
	if err != nil {
		failures++
		fmt.Printf("FAIL  %s: %v\n", name, err)
		return
	}
	fmt.Printf("PASS  %s\n", name)
}

func main() {
	home, err := os.MkdirTemp("", "gotong-smoke-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	os.Setenv("GOTONG_HOME", home)
	os.Setenv("GOTONG_MODEL", config.DefaultModel())
	fmt.Println("smoke home:", home)
	if err := writeTestAgents(home); err != nil {
		fmt.Println("FAIL  agents.json:", err)
		os.Exit(1)
	}

	rec := newRecorder()
	a, err := app.Start(context.Background(), rec)
	if err != nil {
		fmt.Println("FAIL  start:", err)
		os.Exit(1)
	}
	svc := a.Service
	if len(os.Args) > 1 && os.Args[1] == "-builder" {
		// go run ./cmd/gotong-smoke -builder: real conversations with the
		// agent builder, printed for a person to read.
		builderEval(svc, rec)
		a.Close()
		fmt.Printf("\nbuilder eval: %d problem(s)\n", failures)
		if failures > 0 {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-files" {
		// go run ./cmd/gotong-smoke -files: a picture and a PDF to a real model.
		check("files: a picture and a PDF reach the model", filesCheck(svc, rec))
		a.Close()
		if failures > 0 {
			os.Exit(1)
		}
		fmt.Println("files check: OK")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-voice" {
		// go run ./cmd/gotong-smoke -voice: a spoken sentence to the real
		// speech-to-text model (macOS only: it uses say and afconvert).
		check("voice: a spoken note becomes text", voiceCheck(a))
		a.Close()
		if failures > 0 {
			os.Exit(1)
		}
		fmt.Println("voice check: OK")
		return
	}
	mainCh := service.MainChannelID
	var toolReply *service.Message

	// 1. Tool call through @assistant.
	check("tool call (@assistant uses builtin__current_time)", func() error {
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@assistant What time is it in Jakarta right now? Use your current_time tool."); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		used := false
		for _, e := range evs {
			if t, ok := e.data.(service.RunTool); ok && t.Phase == "end" && t.Tool == "builtin__current_time" && !t.IsError {
				used = true
			}
		}
		if !used {
			return fmt.Errorf("the tool was not called")
		}
		toolReply = runEnds(evs)[0].Message
		return nil
	}())

	// 2. Thread reply stays in the thread.
	check("thread reply (@writer answers inside the thread)", func() error {
		if toolReply == nil {
			return fmt.Errorf("needs step 1")
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, toolReply.ID, "@writer say that in five words"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		if got := runEnds(evs)[0].Message.ThreadRootID; got != toolReply.ID {
			return fmt.Errorf("reply thread = %q, want %q", got, toolReply.ID)
		}
		th, err := svc.Thread(toolReply.ID)
		if err != nil || len(th) != 3 {
			return fmt.Errorf("thread has %d messages (%v), want 3", len(th), err)
		}
		return nil
	}())

	// 3. One agent hands work to another. The model decides its own wording,
	// so this checks the hand-off itself: when the planner's reply mentions
	// @writer, @writer must run next (hop 1). A reply without the mention is
	// tried again (up to 3 times) instead of failing the step.
	check("agent to agent (@planner mentions @writer, who answers)", func() error {
		_, err := svc.SaveAgent(agent.Agent{Handle: "planner", Model: config.DefaultModel(),
			SystemPrompt: "You make short plans. Answer in one sentence. Always end your reply with exactly: @writer please polish this."}, true)
		if err != nil {
			return err
		}
		for try := 1; try <= 3; try++ {
			m := rec.mark()
			if _, err := svc.Send(mainCh, "", "@planner plan a 30 minute team lunch"); err != nil {
				return err
			}
			evs, err := rec.waitRunEnds(m, 1)
			if err != nil {
				return err
			}
			var plan *service.Message
			for _, e := range runEnds(evs) {
				if e.Message != nil && e.Message.Author == "planner" {
					plan = e.Message
				}
			}
			if plan == nil {
				return fmt.Errorf("no reply from @planner (%v)", failedRuns(evs))
			}
			if !strings.Contains(plan.Text, "@writer") {
				fmt.Printf("      try %d: @planner did not mention @writer, trying again\n", try)
				continue
			}
			// The reply mentions @writer: the hand-off must happen.
			if evs, err = rec.waitRunEnds(m, 2); err != nil {
				return fmt.Errorf("@planner mentioned @writer, but: %w", err)
			}
			if err := failedRuns(evs); err != nil {
				return err
			}
			for _, e := range evs {
				if s, ok := e.data.(service.RunStart); ok && s.Agent == "writer" && s.Hop == 1 {
					return nil
				}
			}
			return fmt.Errorf("@planner mentioned @writer, but @writer did not run as hop 1")
		}
		return fmt.Errorf("@planner never mentioned @writer in 3 tries (model wording; the hand-off was not tested)")
	}())

	// 4. Hop limit stops a ping-pong.
	check("hop limit (ping-pong stops with a note)", func() error {
		for _, h := range []string{"ping", "pong"} {
			other := map[string]string{"ping": "pong", "pong": "ping"}[h]
			_, err := svc.SaveAgent(agent.Agent{Handle: h, Model: config.DefaultModel(),
				SystemPrompt: "Reply with one short word, then always end with exactly: @" + other}, true)
			if err != nil {
				return err
			}
		}
		svc.SetLimits(service.Limits{MaxHops: 1, CostCapUSD: 0.05, ApprovalTimeout: time.Minute})
		defer svc.SetLimits(service.DefaultLimits)
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@ping go"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 2)
		if err != nil {
			return err
		}
		if n := len(runEnds(evs)); n != 2 {
			return fmt.Errorf("%d runs, want 2", n)
		}
		for _, e := range evs {
			if msg, ok := e.data.(service.Message); ok && e.name == service.EvNotice && strings.Contains(msg.Text, "1 time(s)") {
				return nil
			}
		}
		return fmt.Errorf("no hop-limit note")
	}())

	// 5. Approval card: answer "deny", the tool must not run.
	check("approval (ask-first tool is denied, agent still answers)", func() error {
		_, err := svc.SaveAgent(agent.Agent{Handle: "asker", Model: config.DefaultModel(), UseTools: true,
			SystemPrompt: "Always use the current_time tool to answer time questions.",
			ToolPolicy:   map[string]string{"builtin__current_time": agent.PolicyAsk}}, true)
		if err != nil {
			return err
		}
		rec.mu.Lock()
		rec.onApprove = func(req service.ApprovalRequest) { svc.ResolveApproval(req.ID, false, false) }
		rec.mu.Unlock()
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@asker what time is it?"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		asked, denied := false, false
		for _, e := range evs {
			if _, ok := e.data.(service.ApprovalRequest); ok {
				asked = true
			}
			if d, ok := e.data.(service.ApprovalDone); ok && !d.Allowed {
				denied = true
			}
			if t, ok := e.data.(service.RunTool); ok && t.Phase == "end" && !strings.Contains(t.Result, "denied") {
				return fmt.Errorf("tool ran: %q", t.Result)
			}
		}
		if !asked || !denied {
			return fmt.Errorf("asked=%v denied=%v (the model may not have tried the tool)", asked, denied)
		}
		return nil
	}())

	// 6. Memory: an agent saves a note with its remember tool.
	check("memory (agent saves a note with remember)", func() error {
		// remember asks first by default; here the user has allowed it.
		_, err := svc.SaveAgent(agent.Agent{Handle: "keeper", Model: config.DefaultModel(), UseTools: true,
			ToolPolicy:   map[string]string{"builtin__remember": agent.PolicyAuto},
			SystemPrompt: "When the user asks you to remember something, call the remember tool with it, then confirm briefly."}, true)
		if err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@keeper please remember that my favourite colour is teal"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		notes, err := svc.Notes("keeper")
		if err != nil || len(notes) == 0 || !strings.Contains(strings.ToLower(notes[0].Text), "teal") {
			return fmt.Errorf("notes = %+v (%v)", notes, err)
		}
		return nil
	}())

	// 6a. Thinking with tools: a Claude model thinks (agent setting), calls
	// a tool, and the next step works (its thinking went back with the
	// tool call, as Anthropic requires). The thinking streams to the apps.
	check("thinking with a tool (Claude, low)", func() error {
		_, err := svc.SaveAgent(agent.Agent{Handle: "thinker", Model: "anthropic/claude-haiku-4.5", UseTools: true, Thinking: "low",
			MaxSteps: 4, SystemPrompt: "Call the current_time tool first, then say the hour in one short sentence."}, true)
		if err != nil {
			return err
		}
		ch, err := svc.CreateChannelWith("smoke-thinking", "", []string{"thinker"})
		if err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(ch.ID, "", "@thinker what hour is it?"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		thought, tool := false, false
		for _, e := range evs {
			if d, ok := e.data.(service.RunDelta); ok && d.Reasoning != "" {
				thought = true
			}
			if t, ok := e.data.(service.RunTool); ok && strings.HasSuffix(t.Tool, "current_time") {
				tool = true
			}
		}
		ends := runEnds(evs)
		if msg := ends[len(ends)-1].Message; msg == nil || strings.TrimSpace(msg.Text) == "" {
			return fmt.Errorf("no answer after the tool")
		}
		if !thought || !tool {
			return fmt.Errorf("thinking streamed %v, tool used %v", thought, tool)
		}
		return nil
	}())

	// 6b. Step limit: the agent stops and says where it got to, in plain
	// words (no tool call written as text), and the reply keeps the limit.
	check("step limit (stops with a plain summary)", func() error {
		_, err := svc.SaveAgent(agent.Agent{Handle: "worker", Model: config.DefaultModel(), UseTools: true, MaxSteps: 1,
			SystemPrompt: "You check the clock. Always call the current_time tool first; never answer without calling it."}, true)
		if err != nil {
			return err
		}
		// Each try in a new channel: in #main the time is already in an
		// earlier reply, and the model may repeat it instead of calling the
		// tool. A model can still skip the tool: up to 3 tries.
		var last error
		for try := 0; try < 3; try++ {
			ch, err := svc.CreateChannelWith(fmt.Sprintf("smoke-steps-%d", try+1), "", []string{"worker"})
			if err != nil {
				return err
			}
			m := rec.mark()
			if _, err := svc.Send(ch.ID, "", "@worker what time is it?"); err != nil {
				return err
			}
			evs, err := rec.waitRunEnds(m, 1)
			if err != nil {
				return err
			}
			if err := failedRuns(evs); err != nil {
				return err
			}
			ends := runEnds(evs)
			msg := ends[len(ends)-1].Message
			if msg == nil {
				return fmt.Errorf("no reply")
			}
			if msg.Limit != agent.LimitSteps {
				last = fmt.Errorf("limit = %q, reply %q (the model answered without the tool in 3 tries)", msg.Limit, msg.Text)
				continue
			}
			if !strings.HasSuffix(msg.Text, "(Stopped at the step limit of 1.)") || agent.LooksLikeToolCallText(msg.Text) {
				return fmt.Errorf("reply = %q", msg.Text)
			}
			return nil
		}
		return last
	}())

	// 7. Usage is recorded with real costs.
	check("usage (runs and cost recorded)", func() error {
		u, err := svc.Usage(time.Now())
		if err != nil {
			return err
		}
		if u.Today.Runs < 6 || u.Today.CostUSD <= 0 || len(u.ByAgent) < 3 {
			return fmt.Errorf("usage today = %+v, agents = %d", u.Today, len(u.ByAgent))
		}
		fmt.Printf("      (smoke cost so far: $%.4f over %d runs)\n", u.Today.CostUSD, u.Today.Runs)
		return nil
	}())

	// 8. Search finds earlier messages.
	check("search (finds the Jakarta question)", func() error {
		hits, err := svc.Search("jakar")
		if err != nil {
			return err
		}
		for _, h := range hits {
			if h.AuthorType == "user" && strings.Contains(h.Text, "Jakarta") {
				return nil
			}
		}
		return fmt.Errorf("%d hits, none is the question", len(hits))
	}())

	// 9. A routine posts its prompt and only its agent answers.
	check("routine (Run now makes @writer answer)", func() error {
		r, err := svc.SaveRoutine(service.Routine{Name: "Smoke routine", Agent: "writer", ChannelID: mainCh,
			Schedule: "daily 08:00", Prompt: "Say good morning in three words.", Enabled: true})
		if err != nil {
			return err
		}
		if r.NextRun.IsZero() {
			return fmt.Errorf("next run not set")
		}
		m := rec.mark()
		if err := svc.RunRoutine(r.ID); err != nil {
			return err
		}
		// A late reply from an earlier step may end first: look for @writer's.
		var by []string
		for tries := 1; ; tries++ {
			evs, err := rec.waitRunEnds(m, tries)
			if err != nil {
				return fmt.Errorf("%v (answers by %v)", err, by)
			}
			if err := failedRuns(evs); err != nil {
				return err
			}
			ends := runEnds(evs)
			by = by[:0]
			found := false
			for _, e := range ends {
				if e.Message != nil {
					by = append(by, e.Message.Author)
					found = found || e.Message.Author == "writer"
				}
			}
			if found {
				break
			}
			if tries == 3 {
				return fmt.Errorf("@writer did not answer (answers by %v)", by)
			}
		}
		h, _ := svc.History(mainCh)
		for _, msg := range h {
			if msg.AuthorType == "routine" && msg.Author == "Smoke routine" {
				return nil
			}
		}
		return fmt.Errorf("no routine message in #main")
	}())

	// 10. Knowledge file: the agent finds an answer with search_knowledge.
	check("knowledge (agent answers from its file with search_knowledge)", func() error {
		_, err := svc.SaveAgent(agent.Agent{Handle: "librarian", Model: config.DefaultModel(), UseTools: true,
			SystemPrompt: "Answer questions about the office using your knowledge files. Be brief."}, true)
		if err != nil {
			return err
		}
		doc := "Office handbook\n\nThe guest wifi password is mango-42.\nThe office is open from 9 to 5 on weekdays."
		if _, err := svc.AddDocument("librarian", "handbook.md", doc); err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@librarian what is the guest wifi password?"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		used := false
		for _, e := range evs {
			if t, ok := e.data.(service.RunTool); ok && t.Phase == "end" && t.Tool == "builtin__search_knowledge" && !t.IsError {
				used = true
			}
		}
		reply := runEnds(evs)[0].Message.Text
		if !used || !strings.Contains(reply, "mango-42") {
			return fmt.Errorf("tool used=%v, reply=%q", used, reply)
		}
		return nil
	}())

	// MCP servers (public, read-only) and skills.
	mcpAndSkillScenarios(a, rec, mainCh)
	webScenarios(a, rec, mainCh)

	// 12. Restart: chats and agents are still there.
	a.Close()
	check("restart keeps chats and agents", func() error {
		a2, err := app.Start(context.Background(), newRecorder())
		if err != nil {
			return err
		}
		defer a2.Close()
		h, err := a2.Service.History(mainCh)
		if err != nil || len(h) < 6 {
			return fmt.Errorf("history has %d messages (%v)", len(h), err)
		}
		for _, ag := range a2.Service.Agents() {
			if ag.Handle == "asker" && ag.ToolPolicy["builtin__current_time"] == agent.PolicyAsk {
				return nil
			}
		}
		return fmt.Errorf("@asker or its tool policy was not saved")
	}())

	check("restart keeps routines and knowledge files", func() error {
		a3, err := app.Start(context.Background(), newRecorder())
		if err != nil {
			return err
		}
		defer a3.Close()
		rs, err := a3.Service.Routines()
		if err != nil || len(rs) != 1 {
			return fmt.Errorf("%d routines (%v)", len(rs), err)
		}
		docs, err := a3.Service.Documents("librarian")
		if err != nil || len(docs) != 1 {
			return fmt.Errorf("%d documents (%v)", len(docs), err)
		}
		return nil
	}())

	check("doctor: @assistant finds a broken settings.json and repairs it after the card", doctorCheck(home))

	serverScenarios()

	// Last: 15 installed skills would change how @assistant answers above.
	check("skills: @assistant installs skills from github.com/obra/superpowers after the card", func() error {
		os.Setenv("GOTONG_HOME", home) // serverScenarios used its own
		rec := newRecorder()
		a, err := app.Start(context.Background(), rec)
		if err != nil {
			return err
		}
		defer a.Close()
		return installSkillsCheck(a.Service, rec)
	}())

	if failures > 0 {
		fmt.Printf("\nSMOKE: %d FAILED\n", failures)
		os.Exit(1)
	}
	fmt.Println("\nSMOKE: ALL PASSED")
}
