package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/schedule"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func validSchedule(s string) bool {
	_, err := schedule.Parse(s)
	return err == nil
}

// A team package is one Markdown file with a team's agents, skills,
// channels and routines, to share a setup or move it to another Gotong.
// Each item is a heading, a small JSON block (```gotong-agent …) and, for
// long text (instructions, prompts), a plain text block after it. It never
// holds chats, agent notes, knowledge files, keys, devices or MCP servers.
//
// Importing is careful, because a team file can come from someone else:
// routines arrive paused, MCP tools set to "run without asking" become
// "ask first", and skills with warnings (ScanSkill) go to no agent.

const (
	TeamFormat  = "gotong-team"
	TeamVersion = 1
	// MaxTeamSize is the largest team file Gotong reads.
	MaxTeamSize = 2 << 20
)

type teamHeader struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Name    string `json:"name,omitempty"`
}

type teamSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type teamChannel struct {
	Name         string `json:"name"`
	Topic        string `json:"topic,omitempty"`
	DefaultAgent string `json:"defaultAgent,omitempty"`
}

type teamRoutine struct {
	Name     string `json:"name"`
	Agent    string `json:"agent"`
	Channel  string `json:"channel"` // channel name
	Schedule string `json:"schedule"`
}

// Team is a parsed team file.
type Team struct {
	Name     string
	Agents   []agent.Agent
	Skills   []Skill
	Channels []teamChannel
	Routines []teamRoutine
	prompts  []string // Routines[i]'s prompt
}

// ---- writing ----

// fence returns a code fence longer than any run of backticks in text.
func fence(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

func writeJSONBlock(b *strings.Builder, kind string, v any) {
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintf(b, "```%s\n%s\n```\n\n", kind, data)
}

func writeTextBlock(b *strings.Builder, label, text string) {
	f := fence(text)
	fmt.Fprintf(b, "%s:\n\n%stext\n%s\n%s\n\n", label, f, text, f)
}

// ExportTeam writes all agents, skills, channels and routines as a team
// file called name.
func (s *Service) ExportTeam(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "My team"
	}
	skills, err := s.Skills()
	if err != nil {
		return "", err
	}
	chans, err := s.Channels()
	if err != nil {
		return "", err
	}
	routines, err := s.Routines()
	if err != nil {
		return "", err
	}
	chanName := map[string]string{}
	for _, c := range chans {
		chanName[c.ID] = c.Name
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Team: %s\n\n", name)
	fmt.Fprintf(&b, "A Gotong team, exported %s. To use it: Agents → Import team.\n", s.clock().Format("2 January 2006"))
	b.WriteString("Not included: chats, agent notes, knowledge files, keys, devices and MCP servers.\n\n")
	writeJSONBlock(&b, TeamFormat, teamHeader{Format: TeamFormat, Version: TeamVersion, Name: name})

	for _, a := range s.Agents() {
		fmt.Fprintf(&b, "## Agent @%s", a.Handle)
		if a.Name != "" && !strings.EqualFold(a.Name, a.Handle) {
			fmt.Fprintf(&b, " (%s)", a.Name)
		}
		b.WriteString("\n\n")
		prompt := a.SystemPrompt
		var fields map[string]any // the agent without its ID and instructions
		raw, _ := json.Marshal(a)
		_ = json.Unmarshal(raw, &fields)
		delete(fields, "id")
		delete(fields, "systemPrompt")
		delete(fields, "canBuildAgents") // only set by the user, on each server
		writeJSONBlock(&b, "gotong-agent", fields)
		writeTextBlock(&b, "Instructions", prompt)
	}
	for _, k := range skills {
		fmt.Fprintf(&b, "## Skill %s\n\n", k.Name)
		writeJSONBlock(&b, "gotong-skill", teamSkill{Name: k.Name, Description: k.Description})
		writeTextBlock(&b, "Instructions", k.Instructions)
	}
	for _, c := range chans {
		if c.Kind != store.KindChannel || c.Archived {
			continue
		}
		fmt.Fprintf(&b, "## Channel #%s\n\n", c.Name)
		writeJSONBlock(&b, "gotong-channel", teamChannel{Name: c.Name, Topic: c.Topic, DefaultAgent: c.DefaultAgent})
	}
	for _, r := range routines {
		cn := chanName[r.ChannelID]
		if cn == "" {
			continue // its channel is a DM or gone
		}
		fmt.Fprintf(&b, "## Routine %s\n\n", r.Name)
		writeJSONBlock(&b, "gotong-routine", teamRoutine{Name: r.Name, Agent: r.Agent, Channel: cn, Schedule: r.Schedule})
		writeTextBlock(&b, "Prompt", r.Prompt)
	}
	return b.String(), nil
}

// ---- reading ----

var fenceOpenRE = regexp.MustCompile("^(`{3,})([A-Za-z0-9_-]*)\\s*$")

type mdBlock struct{ kind, body string }

// codeBlocks returns the fenced code blocks of a Markdown text.
func codeBlocks(md string) ([]mdBlock, error) {
	var out []mdBlock
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		m := fenceOpenRE.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		start, closed := i+1, false
		for i++; i < len(lines); i++ {
			if strings.TrimRight(lines[i], " \t") == m[1] {
				closed = true
				break
			}
		}
		if !closed {
			return nil, fmt.Errorf("a %s block is not closed", m[2])
		}
		out = append(out, mdBlock{kind: m[2], body: strings.Join(lines[start:i], "\n")})
	}
	return out, nil
}

// ParseTeam reads a team file made by ExportTeam (or written by hand in
// the same shape).
func ParseTeam(md string) (Team, error) {
	var t Team
	if len(md) > MaxTeamSize {
		return t, fmt.Errorf("the team file is too large (at most %d MB)", MaxTeamSize>>20)
	}
	blocks, err := codeBlocks(md)
	if err != nil {
		return t, err
	}
	header := false
	var pending func(string) // where the next text block goes
	for _, bl := range blocks {
		decode := func(v any) error {
			if err := json.Unmarshal([]byte(bl.body), v); err != nil {
				return fmt.Errorf("%s block: %w", bl.kind, err)
			}
			return nil
		}
		switch bl.kind {
		case TeamFormat:
			var h teamHeader
			if err := decode(&h); err != nil {
				return t, err
			}
			if h.Format != TeamFormat || h.Version < 1 {
				return t, errors.New("not a Gotong team file")
			}
			if h.Version > TeamVersion {
				return t, fmt.Errorf("this team file needs a newer Gotong (format version %d)", h.Version)
			}
			header, t.Name = true, h.Name
			pending = nil
		case "gotong-agent":
			var a agent.Agent
			if err := decode(&a); err != nil {
				return t, err
			}
			a.ID = ""
			t.Agents = append(t.Agents, a)
			i := len(t.Agents) - 1
			pending = func(text string) { t.Agents[i].SystemPrompt = text }
		case "gotong-skill":
			var k teamSkill
			if err := decode(&k); err != nil {
				return t, err
			}
			t.Skills = append(t.Skills, Skill{Name: k.Name, Description: k.Description})
			i := len(t.Skills) - 1
			pending = func(text string) { t.Skills[i].Instructions = text }
		case "gotong-channel":
			var c teamChannel
			if err := decode(&c); err != nil {
				return t, err
			}
			t.Channels = append(t.Channels, c)
			pending = nil
		case "gotong-routine":
			var r teamRoutine
			if err := decode(&r); err != nil {
				return t, err
			}
			t.Routines = append(t.Routines, r)
			t.prompts = append(t.prompts, "")
			i := len(t.Routines) - 1
			pending = func(text string) { t.prompts[i] = text }
		case "text", "":
			if pending != nil {
				pending(bl.body)
				pending = nil
			}
		}
	}
	if !header {
		return t, errors.New("not a Gotong team file (no ```gotong-team block)")
	}
	return t, nil
}

// ---- importing ----

// TeamItem is one line of an import preview or report.
type TeamItem struct {
	Kind   string `json:"kind"`   // agent, skill, channel, routine
	Name   string `json:"name"`   // @handle, skill name, #channel, routine name
	Action string `json:"action"` // add, update, skip
	Note   string `json:"note,omitempty"`
}

// TeamReport says what importing a team file does (or did).
type TeamReport struct {
	Name    string     `json:"name"`
	Items   []TeamItem `json:"items"`
	Applied bool       `json:"applied"`
}

// ImportTeam reads a team file and, when apply is set, adds or updates
// its items. Without apply it only reports what would happen (a preview).
func (s *Service) ImportTeam(md string, apply bool) (TeamReport, error) {
	t, err := ParseTeam(md)
	if err != nil {
		return TeamReport{}, err
	}
	rep := TeamReport{Name: t.Name, Applied: apply}
	add := func(kind, name, action, note string) {
		rep.Items = append(rep.Items, TeamItem{Kind: kind, Name: name, Action: action, Note: note})
	}

	views, err := s.Skills()
	if err != nil {
		return rep, err
	}
	existingSkill := map[string]SkillView{}
	for _, v := range views {
		existingSkill[v.Name] = v
	}
	chans, err := s.Channels()
	if err != nil {
		return rep, err
	}
	chanByName := map[string]Channel{}
	for _, c := range chans {
		if c.Kind == store.KindChannel {
			chanByName[c.Name] = c
		}
	}
	s.mu.Lock()
	hadAgent := map[string]bool{}
	for h := range s.agents {
		hadAgent[h] = true
	}
	s.mu.Unlock()
	inFile := map[string]bool{}
	for _, a := range t.Agents {
		inFile[normalizeHandle(a.Handle)] = true
	}
	agentKnown := func(h string) bool { h = normalizeHandle(h); return hadAgent[h] || inFile[h] }

	// Skills first, so agents can name them. Risky ones go to no agent.
	risky := map[string]bool{}
	for _, k := range t.Skills {
		k.Name = strings.ToLower(strings.TrimSpace(k.Name))
		warn := ScanSkill(k)
		note := ""
		if len(warn) > 0 {
			risky[k.Name] = true
			note = fmt.Sprintf("%d warning(s): given to no agent; read it in Skills first", len(warn))
		}
		old, exists := existingSkill[k.Name]
		action := "add"
		if exists {
			action = "update"
		}
		add("skill", k.Name, action, note)
		if !apply {
			continue
		}
		holders := []string{}
		if exists {
			k.ID = old.ID
			if !risky[k.Name] {
				holders = old.Agents
			}
		}
		if _, err := s.SaveSkill(k, !exists, holders); err != nil {
			return rep, fmt.Errorf("skill %s: %w", k.Name, err)
		}
	}

	for _, a := range t.Agents {
		h := normalizeHandle(a.Handle)
		var notes []string
		var keep []string
		for _, k := range a.Skills {
			if risky[k] {
				notes = append(notes, "skill "+k+" left out (it has warnings)")
				continue
			}
			keep = append(keep, k)
		}
		a.Skills = keep
		var loosened []string
		for tool, p := range a.ToolPolicy {
			if p == agent.PolicyAuto && !strings.HasPrefix(tool, "builtin__") {
				a.ToolPolicy[tool] = agent.PolicyAsk
				loosened = append(loosened, tool)
			}
		}
		if len(loosened) > 0 {
			sort.Strings(loosened)
			notes = append(notes, "asks before using "+strings.Join(loosened, ", ")+" (was: run without asking)")
		}
		// "Can build agents" is never taken from a file: a new agent does
		// not get it, an existing one keeps its own setting.
		wanted := a.CanBuildAgents
		a.CanBuildAgents = false
		if cur, ok := s.Agent(h); ok && hadAgent[h] {
			a.CanBuildAgents = cur.CanBuildAgents
		}
		if wanted && !a.CanBuildAgents {
			notes = append(notes, "\"Can build agents\" left off (turn it on yourself in the agent editor)")
		}
		for tool := range a.ToolPolicy {
			if agent.IsBuilderTool(tool) {
				delete(a.ToolPolicy, tool)
			}
		}
		action := "add"
		if hadAgent[h] {
			action = "update"
		}
		add("agent", "@"+h, action, strings.Join(notes, "; "))
		if !apply {
			continue
		}
		if _, err := s.SaveAgent(a, !hadAgent[h]); err != nil {
			return rep, fmt.Errorf("@%s: %w", h, err)
		}
	}

	for _, c := range t.Channels {
		name := strings.TrimSpace(c.Name)
		if _, exists := chanByName[name]; exists {
			add("channel", "#"+name, "skip", "already exists; kept as it is")
			continue
		}
		def := normalizeHandle(c.DefaultAgent)
		note := ""
		if def != "" && !agentKnown(def) {
			note, def = "its default agent @"+def+" is not here", ""
		}
		add("channel", "#"+name, "add", note)
		if !apply {
			continue
		}
		ch, err := s.CreateChannel(name, def)
		if err != nil {
			return rep, fmt.Errorf("#%s: %w", name, err)
		}
		chanByName[ch.Name] = ch
		if name != ch.Name {
			chanByName[name] = ch
		}
	}

	existingRoutine := map[string]bool{}
	if rs, err := s.Routines(); err == nil {
		for _, r := range rs {
			existingRoutine[r.ChannelID+"\x00"+r.Name] = true
		}
	}
	for i, r := range t.Routines {
		_, chanThere := chanByName[r.Channel]
		chanComing := false
		for _, c := range t.Channels {
			chanComing = chanComing || strings.TrimSpace(c.Name) == r.Channel
		}
		switch {
		case !agentKnown(r.Agent):
			add("routine", r.Name, "skip", "its agent @"+normalizeHandle(r.Agent)+" is not here")
			continue
		case !chanThere && !chanComing:
			add("routine", r.Name, "skip", "its channel #"+r.Channel+" is not here")
			continue
		case !validSchedule(r.Schedule):
			add("routine", r.Name, "skip", "its schedule "+strconv.Quote(r.Schedule)+" is not valid")
			continue
		case chanThere && existingRoutine[chanByName[r.Channel].ID+"\x00"+r.Name]:
			add("routine", r.Name, "skip", "a scheduled task with this name already exists in #"+r.Channel)
			continue
		}
		add("routine", r.Name, "add", "paused: turn it on in Scheduled when you are ready")
		if !apply {
			continue
		}
		ch := chanByName[r.Channel]
		if _, err := s.SaveRoutine(Routine{Name: r.Name, Agent: r.Agent, ChannelID: ch.ID,
			Prompt: t.prompts[i], Schedule: r.Schedule, Enabled: false}); err != nil {
			return rep, fmt.Errorf("routine %s: %w", r.Name, err)
		}
	}
	return rep, nil
}
