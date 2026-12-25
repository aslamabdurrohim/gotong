package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// More builder tools: an agent that can build agents can also write skills
// and routines. Like create_agent, every create or change shows the user a
// card first (agent.AlwaysAsk) and is checked before the card
// (checkBuilderCall), so mistakes go back to the agent.

const scheduleHelp = `When it runs: "once 2026-12-24 09:00" (one time), "every 30m", "every 2h", "daily 08:00", "weekdays 08:00", "weekends 10:00" or "mon,wed,fri 09:30" (server time)`

type skillSpec struct {
	Name         string    `json:"name"`
	NewName      *string   `json:"new_name"`
	Description  *string   `json:"description"`
	Instructions *string   `json:"instructions"`
	Agents       *[]string `json:"agents"`
}

type routineSpec struct {
	Routine  string  `json:"routine"` // update: the routine's ID or name
	Name     *string `json:"name"`
	Agent    *string `json:"agent"`
	Channel  *string `json:"channel"`
	Schedule *string `json:"schedule"`
	Prompt   *string `json:"prompt"`
	Enabled  *bool   `json:"enabled"`
	// Watch: an object makes (or changes) a watcher; null makes it a
	// plain scheduled task again.
	Watch json.RawMessage `json:"watch"`
}

func (a *App) addSkillRoutineTools(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "list_skills",
			Description: "List the skills: name, description and the agents that use them. With name: that skill's full instructions (get them before you change its instructions).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"One skill's name, for its full instructions"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			s, _, err := builderCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			var in struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(args, &in)
			views, err := s.Skills()
			if err != nil {
				return "", err
			}
			if n := strings.ToLower(strings.TrimSpace(in.Name)); n != "" {
				for _, v := range views {
					if v.Name == n {
						return fmt.Sprintf("Skill %s (used by: %s)\nDescription: %s\nFull instructions:\n%s",
							v.Name, handlesText(v.Agents), v.Description, v.Instructions), nil
					}
				}
				return "", fmt.Errorf("no skill named %q (see list_skills)", n)
			}
			if len(views) == 0 {
				return "(no skills yet)", nil
			}
			var b strings.Builder
			for _, v := range views {
				fmt.Fprintf(&b, "- %s (used by: %s): %s\n", v.Name, handlesText(v.Agents), oneLine(v.Description, 160))
			}
			return b.String(), nil
		},
	})
	skillSchema := `
		"description":  {"type":"string","description":"When to use this skill (agents decide from this; at most 600 characters)"},
		"instructions": {"type":"string","description":"The steps and rules the agent follows when it uses the skill (markdown)"},
		"agents":       {"type":"array","items":{"type":"string"},"description":"Handles of the agents that may use it"}`
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "create_skill",
			Description: "Create a skill: reusable instructions that agents load when they need them. The user sees a preview and approves or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"name": {"type":"string","description":"Short name: lowercase letters, digits and -, e.g. meeting-notes"},` + skillSchema + `},
				"required":["name","description","instructions"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveSkillSpec(ctx, svc, args, true, false)
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "update_skill",
			Description: "Change a skill. Give only the fields to change (agents replaces the whole list). The user sees the change and approves or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"name":     {"type":"string","description":"The skill to change"},
				"new_name": {"type":"string","description":"A new name, to rename it"},` + skillSchema + `},
				"required":["name"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveSkillSpec(ctx, svc, args, false, false)
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "list_routines",
			Description: "List the scheduled tasks (routines: messages sent to an agent at set times): ID, name, agent, channel, schedule, on or paused, next run. With routine (ID or name): its full prompt.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"routine":{"type":"string","description":"One routine's ID or name, for its full prompt"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			s, _, err := builderCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			var in struct {
				Routine string `json:"routine"`
			}
			_ = json.Unmarshal(args, &in)
			rs, err := s.Routines()
			if err != nil {
				return "", err
			}
			line := func(r store.Routine) string {
				state := "on"
				if !r.Enabled {
					state = "paused"
				}
				next := "-"
				if r.Enabled && !r.NextRun.IsZero() {
					next = r.NextRun.Format("Mon 2 Jan 15:04")
				}
				kind := ""
				if w := r.Watch; w != nil {
					kind = fmt.Sprintf(", watcher of %s %s (when %s", service.WatchName(w), string(w.Args), w.When)
					if len(w.Include) > 0 {
						kind += ", include " + strings.Join(w.Include, "/")
					}
					if len(w.Exclude) > 0 {
						kind += ", exclude " + strings.Join(w.Exclude, "/")
					}
					if w.Then == "tell" {
						kind += ", just tells (no agent)"
					}
					if w.Ask != "" {
						kind += ", smart filter: " + w.Ask
					}
					if w.LastError != "" {
						kind += ", last check failed: " + w.LastError
					}
					kind += ")"
				}
				return fmt.Sprintf("%s %q: @%s in %s, %s%s, %s, next run %s", r.ID, r.Name, r.Agent, channelName(s, r.ChannelID), r.Schedule, kind, state, next)
			}
			if in.Routine != "" {
				r, err := findRoutine(rs, in.Routine)
				if err != nil {
					return "", err
				}
				return line(r) + "\nFull prompt:\n" + r.Prompt, nil
			}
			if len(rs) == 0 {
				return "(no routines yet)", nil
			}
			var b strings.Builder
			for _, r := range rs {
				fmt.Fprintf(&b, "- %s\n  %s\n", line(r), oneLine(r.Prompt, 160))
			}
			return b.String(), nil
		},
	})
	routineSchema := `
		"agent":    {"type":"string","description":"Handle of the agent that answers"},
		"channel":  {"type":"string","description":"Channel name to post in, e.g. main (default main)"},
		"schedule": {"type":"string","description":"` + strings.ReplaceAll(scheduleHelp, `"`, `\"`) + `"},
		"prompt":   {"type":"string","description":"The message the agent gets each time"},
		"enabled":  {"type":"boolean","description":"Whether it runs on its schedule (default true)"},
		"watch":    {"type":["object","null"],"description":"Makes it a watcher: at each run the server first calls one tool of a connected app (no model, free) and wakes the agent only with new items (the first check only remembers what is there). null: a plain scheduled task again.",
			"properties":{
				"source":  {"type":"string","enum":["","feed","email"],"description":"\"\" (default): an MCP tool; feed: an RSS or Atom feed (url); email: a mailbox (mail; the user must have saved its password). A command on the server can only be set up by the user, in Scheduled."},
				"mail":    {"type":"object","description":"For source email: the IMAP account (TLS)","properties":{"host":{"type":"string"},"port":{"type":"integer"},"user":{"type":"string"},"folder":{"type":"string"}}},
				"url":     {"type":"string","description":"For source feed: the feed's address, e.g. https://github.com/owner/repo/releases.atom"},
				"tool":    {"type":"string","description":"An MCP tool, <server>__<tool>, e.g. github__list_issues (not builtin__ tools)"},
				"args":    {"type":"object","description":"The tool's arguments, sent every time"},
				"when":    {"type":"string","enum":["new","changed"],"description":"new (default): new items in the answer; changed: the answer changed"},
				"include": {"type":"array","items":{"type":"string"},"description":"Only items with one of these words"},
				"exclude": {"type":"array","items":{"type":"string"},"description":"Leave out items with one of these words"},
				"then":    {"type":"string","enum":["","tell"],"description":"\"\" (default): wake the agent with the new items. tell: just tell the user (post the new items in the channel and notify; no agent, no cost; prompt optional)"},
				"ask":     {"type":"string","description":"Optional smart filter: a yes/no question a cheap model answers about the new items before the agent wakes, e.g. Is any of these a real bug report? (costs a little per check with new items)"}},
			"required":[]}`
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "create_routine",
			Description: "Create a scheduled task (routine): a message sent to an agent at set times, or once, in a channel. Each run costs like a normal reply. The user sees a preview and approves or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"name": {"type":"string","description":"A short name, e.g. Team standup"},` + routineSchema + `},
				"required":["name","agent","schedule","prompt"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveRoutineSpec(ctx, svc, args, true, false)
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "update_routine",
			Description: "Change a scheduled task (see list_routines). Give only the fields to change; enabled=false pauses it. The user sees the change and approves or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"routine": {"type":"string","description":"The routine's ID or name"},
				"name":    {"type":"string","description":"A new name"},` + routineSchema + `},
				"required":["routine"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveRoutineSpec(ctx, svc, args, false, false)
		},
	})
}

func handlesText(hs []string) string {
	if len(hs) == 0 {
		return "no agent"
	}
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = "@" + h
	}
	return strings.Join(out, ", ")
}

func channelName(s *service.Service, id string) string {
	chs, _ := s.Channels()
	for _, c := range chs {
		if c.ID == id {
			if c.Kind == store.KindDM {
				return "the DM with @" + c.DMAgent
			}
			return "#" + c.Name
		}
	}
	return id
}

// channelID finds a channel by name ("main", "#main") or ID.
func channelID(s *service.Service, name string) (string, error) {
	n := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "#")
	if n == "" {
		return service.MainChannelID, nil
	}
	chs, err := s.Channels()
	if err != nil {
		return "", err
	}
	for _, c := range chs {
		if c.Kind == store.KindChannel && (c.ID == n || c.Name == n) {
			return c.ID, nil
		}
	}
	return "", fmt.Errorf("no channel #%s (channels are made by the user)", n)
}

func findRoutine(rs []store.Routine, key string) (store.Routine, error) {
	key = strings.TrimSpace(key)
	var found []store.Routine
	for _, r := range rs {
		if r.ID == key {
			return r, nil
		}
		if strings.EqualFold(r.Name, key) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return store.Routine{}, fmt.Errorf("no routine %q (see list_routines)", key)
	}
	return store.Routine{}, fmt.Errorf("%d routines are named %q: use the ID from list_routines", len(found), key)
}

// shortened refuses text that ends with "…": the cut text from a list.
func shortened(field, text, how string) error {
	if strings.HasSuffix(strings.TrimSpace(text), "…") {
		return fmt.Errorf("the %s ends with \"…\": that is the shortened text from a list. To keep it, leave %s out; to change it, %s", field, field, how)
	}
	return nil
}

// saveSkillSpec turns a create_skill / update_skill call into a skill and
// saves it (dry: only checks).
func (a *App) saveSkillSpec(ctx context.Context, svc func() *service.Service, args json.RawMessage, isNew, dry bool) (string, error) {
	s, _, err := builderCaller(ctx, svc)
	if err != nil {
		return "", err
	}
	var in skillSpec
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	var sk service.Skill
	var agents []string
	if !isNew {
		views, err := s.Skills()
		if err != nil {
			return "", err
		}
		found := false
		for _, v := range views {
			if v.Name == name {
				sk, agents, found = v.Skill, v.Agents, true
			}
		}
		if !found {
			return "", fmt.Errorf("no skill named %q (see list_skills)", name)
		}
	} else {
		sk.Name = name
	}
	if in.NewName != nil {
		sk.Name = *in.NewName
	}
	if in.Description != nil {
		sk.Description = *in.Description
	}
	if in.Instructions != nil {
		if !isNew {
			if err := shortened("instructions", *in.Instructions, fmt.Sprintf("call list_skills with name %q for the full text", name)); err != nil {
				return "", err
			}
		}
		sk.Instructions = *in.Instructions
	}
	if in.Agents != nil {
		agents = nil
		for _, h := range *in.Agents {
			h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), "@")
			if _, ok := s.Agent(h); !ok {
				return "", fmt.Errorf("@%s does not exist (see list_agents)", h)
			}
			agents = append(agents, h)
		}
	}
	if err := s.CheckSkill(sk, isNew); err != nil {
		return "", err
	}
	// A skill is read by other agents as instructions: refuse text that
	// looks like it could make them do harm, instead of asking the user.
	if w := service.ScanSkill(sk); len(w) > 0 {
		return "", fmt.Errorf("this skill was refused because it looks risky: %s. Rewrite it without that", strings.Join(w, "; "))
	}
	if dry {
		return "", nil
	}
	v, err := s.SaveSkill(sk, isNew, agents)
	if err != nil {
		return "", err
	}
	verb := "Created"
	if !isNew {
		verb = "Saved"
	}
	return fmt.Sprintf("%s skill %s (used by: %s).", verb, v.Name, handlesText(v.Agents)), nil
}

// saveRoutineSpec turns a create_routine / update_routine call into a
// routine and saves it (dry: only checks).
func (a *App) saveRoutineSpec(ctx context.Context, svc func() *service.Service, args json.RawMessage, isNew, dry bool) (string, error) {
	s, _, err := builderCaller(ctx, svc)
	if err != nil {
		return "", err
	}
	var in routineSpec
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	r := store.Routine{Enabled: true, ChannelID: service.MainChannelID}
	if !isNew {
		rs, err := s.Routines()
		if err != nil {
			return "", err
		}
		if r, err = findRoutine(rs, in.Routine); err != nil {
			return "", err
		}
	}
	if in.Name != nil {
		r.Name = *in.Name
	}
	if in.Agent != nil {
		r.Agent = strings.TrimPrefix(strings.TrimSpace(*in.Agent), "@")
	}
	if in.Channel != nil {
		if r.ChannelID, err = channelID(s, *in.Channel); err != nil {
			return "", err
		}
	}
	if in.Schedule != nil {
		r.Schedule = *in.Schedule
	}
	if in.Prompt != nil {
		if !isNew {
			if err := shortened("prompt", *in.Prompt, fmt.Sprintf("call list_routines with routine %q for the full text", in.Routine)); err != nil {
				return "", err
			}
		}
		r.Prompt = *in.Prompt
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if len(in.Watch) > 0 {
		if string(in.Watch) == "null" {
			r.Watch = nil
		} else {
			var w struct {
				Source  string          `json:"source"`
				URL     string          `json:"url"`
				Mail    *store.Mailbox  `json:"mail"`
				Command string          `json:"command"`
				Tool    string          `json:"tool"`
				Args    json.RawMessage `json:"args"`
				When    string          `json:"when"`
				Include []string        `json:"include"`
				Exclude []string        `json:"exclude"`
				Ask     string          `json:"ask"`
				Then    string          `json:"then"`
			}
			if err := json.Unmarshal(in.Watch, &w); err != nil {
				return "", fmt.Errorf("watch: %v", err)
			}
			if w.Source == service.WatchSourceCommand || w.Command != "" {
				// A program on the server runs with no approval at each check:
				// only the user may set one up.
				return "", errors.New("watch: only the user can set up a command watcher (Scheduled in the app); use an MCP tool or a feed")
			}
			r.Watch = &store.Watch{Source: w.Source, URL: w.URL, Mail: w.Mail, Tool: w.Tool, Args: w.Args, When: w.When, Include: w.Include, Exclude: w.Exclude, Ask: w.Ask, Then: w.Then}
		}
	}
	if err := s.CheckRoutine(r); err != nil {
		return "", err
	}
	if dry {
		return "", nil
	}
	saved, err := s.SaveRoutine(r)
	if err != nil {
		return "", err
	}
	state := "it runs " + saved.Schedule
	if saved.Watch != nil {
		state = fmt.Sprintf("it checks %s %s and wakes @%s only with new items (the first check only remembers what is there)", service.WatchName(saved.Watch), saved.Schedule, saved.Agent)
	}
	if !saved.Enabled {
		state = "it is paused"
	}
	verb := "Created"
	if !isNew {
		verb = "Saved"
	}
	return fmt.Sprintf("%s routine %q (%s): @%s posts in %s; %s.", verb, saved.Name, saved.ID, saved.Agent, channelName(s, saved.ChannelID), state), nil
}
