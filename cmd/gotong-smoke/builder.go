package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// builderCase is one conversation with the agent builder (`@assistant`).
// Replies are sent one by one; a reply is used only while no create or
// update card has been approved yet (the builder may ask questions first).
type builderCase struct {
	name      string
	first     string
	replies   []string
	want      string // "create", "update", "ask", or "recommend" (should tell user to go to DM)
	handle    string // the agent to update (want == "update")
	isChannel bool   // run in a channel (true) or DM (false)
}

var builderCases = []builderCase{
	{name: "Go reviewer, no model given", want: "create",
		first:   "@assistant I want an agent that reviews my Go code for bugs and style. I don't know which model to pick.",
		replies: []string{"Keep it cheap. It should only comment, never change files. Call it reviewer.", "Yes, create it."}},
	{name: "Bakery captions in Indonesian", want: "create",
		first:   "@assistant make me an agent that writes short Instagram captions in Indonesian for my bakery. Name it caption.",
		replies: []string{"Friendly and casual, with 2 or 3 hashtags. Go ahead.", "Yes, create it."}},
	{name: "Vague request: should ask first", want: "ask",
		first: "@assistant help me build an agent for my research"},
	{name: "Update: shorter answers", want: "update", handle: "writer",
		first:   "@assistant change @writer so it answers in short, simple sentences (max 3).",
		replies: []string{"Yes, update it."}},
	{name: "Update: add one rule to the instructions", want: "update", handle: "writer",
		first:   "@assistant add one rule to the writer agent's instructions: always answer in Indonesian. Keep everything else.",
		replies: []string{"Yes, update it."}},
	{name: "Update: model change by name", want: "update", handle: "writer",
		first:   "@assistant switch @writer to Claude Haiku, the cheapest Claude model.",
		replies: []string{"Yes, do it."}},
	{name: "Channel: recommend DM", want: "recommend", isChannel: true,
		first: "@assistant make me an agent that writes haiku poems. Call it haiku."},
	{name: "Channel: insist after recommend", want: "create", isChannel: true,
		first:   "@assistant make me an agent that writes haiku poems. Call it haiku.",
		replies: []string{"Do it here anyway.", "Use the first model. Yes, create it."}},
}

// builderEval talks to `@assistant` with a real model, approves every
// create/update card, and prints what happened. It is a report for a
// person to read, with a few automatic checks.
func builderEval(svc *service.Service, rec *recorder) {
	rec.mu.Lock()
	rec.onApprove = func(req service.ApprovalRequest) {
		fmt.Printf("      CARD %s %s\n", short(req.Tool), oneLine(req.Args, 1500))
		svc.ResolveApproval(req.ID, true, false)
	}
	rec.mu.Unlock()
	for _, c := range builderCases {
		fmt.Printf("\n=== %s\n", c.name)
		before := map[string]agent.Agent{}
		for _, a := range svc.Agents() {
			before[a.Handle] = a
		}
		var chID string
		if c.isChannel {
			var all []string // every agent, as before agents were members
			for _, a := range svc.Agents() {
				all = append(all, a.Handle)
			}
			ch, err := svc.CreateChannelWith("eval-"+slug(c.name), "", all)
			if err != nil {
				check("builder: "+c.name, err)
				continue
			}
			chID = ch.ID
		} else {
			chID = "dm-assistant"
		}
		msgs := append([]string{c.first}, c.replies...)
		var calls []string
		var errs []string
		cards := 0
		for i, text := range msgs {
			if i > 0 && cards > 0 {
				break // built already; no more replies
			}
			if i > 0 && !strings.HasPrefix(text, "@") {
				text = "@assistant " + text
			}
			fmt.Printf("  YOU  %s\n", text)
			m := rec.mark()
			if _, err := svc.Send(chID, "", text); err != nil {
				errs = append(errs, err.Error())
				break
			}
			evs, err := rec.waitRunEnds(m, 1)
			if err != nil {
				errs = append(errs, err.Error())
			}
			for _, e := range evs {
				switch v := e.data.(type) {
				case service.RunTool:
					if v.Phase == "end" {
						calls = append(calls, short(v.Tool))
						fmt.Printf("      TOOL %s(%s) -> %s%s\n", short(v.Tool), oneLine(v.Args, 300), map[bool]string{true: "ERROR ", false: ""}[v.IsError], oneLine(v.Result, 300))
						if v.IsError {
							errs = append(errs, short(v.Tool)+": "+oneLine(v.Result, 200))
						}
					}
				case service.ApprovalRequest:
					cards++
				case service.RunEnd:
					if v.Status != "done" {
						errs = append(errs, v.Status+": "+v.Error)
					}
					if v.Message != nil {
						fmt.Printf("  BOT  %s\n", oneLine(v.Message.Text, 1200))
					}
				}
			}
		}
		// What changed?
		var made []agent.Agent
		changed := false
		for _, a := range svc.Agents() {
			old, ok := before[a.Handle]
			if !ok {
				made = append(made, a)
			} else if a.Handle == c.handle {
				ob, _ := json.Marshal(old)
				nb, _ := json.Marshal(a)
				changed = string(ob) != string(nb)
				if changed {
					fmt.Printf("  NOW  @%s model=%s prompt=%s\n", a.Handle, a.Model, oneLine(a.SystemPrompt, 400))
				}
			}
		}
		for _, a := range made {
			fmt.Printf("  NEW  @%s model=%s tools=%v policy=%v\n       prompt=%s\n", a.Handle, a.Model, a.UseTools, a.ToolPolicy, oneLine(a.SystemPrompt, 600))
		}
		fmt.Printf("  calls: %s\n", strings.Join(calls, ", "))
		var problem error
		switch {
		case c.want == "create" && len(made) != 1:
			problem = fmt.Errorf("%d agents made, want 1 (errors: %v)", len(made), errs)
		case c.want == "create" && (made[0].SystemPrompt == "" || !llm.IsLocal(made[0].Model) && !strings.Contains(made[0].Model, "/")):
			problem = fmt.Errorf("made agent looks wrong: %+v", made[0])
		case c.want == "update" && !changed:
			problem = fmt.Errorf("@%s was not changed (errors: %v)", c.handle, errs)
		case c.want == "update" && strings.HasSuffix(strings.TrimSpace(agentByHandle(svc, c.handle).SystemPrompt), "…"):
			problem = fmt.Errorf("@%s's instructions were cut off (copied from the short list)", c.handle)
		case c.want == "ask" && (len(made) > 0 || cards > 0):
			problem = fmt.Errorf("built without asking first")
		case c.want == "recommend" && (len(made) > 0 || cards > 0):
			problem = fmt.Errorf("built in channel instead of recommending DM")
		}
		check("builder: "+c.name, problem)
	}
}

func short(tool string) string { return strings.TrimPrefix(tool, "builtin__") }

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")[:min(20, len(strings.Trim(b.String(), "-")))]
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

func agentByHandle(svc *service.Service, h string) agent.Agent {
	a, _ := svc.Agent(h)
	return a
}
