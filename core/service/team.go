package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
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

// A team file holds a team's agents, skills, channels and routines, to
// share a setup or move it to another Gotong. Gotong writes it as one JSON
// object (teamjson.go). Older team files were Markdown, with a small JSON
// block (```gotong-agent …) and a text block per item; they still import.
// It never holds chats, agent notes, knowledge files, keys, devices or MCP
// servers.
//
// Importing is careful, because a team file can come from someone else:
// routines arrive paused, MCP tools set to "run without asking" become
// "ask first", and skills with warnings (ScanSkill) go to no agent.

const (
	TeamFormat = "gotong-team"
	// TeamVersion is the version of the older Markdown team file.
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
	// Members are the agents in the channel besides the default agent. A
	// file without it (older files) makes all of its agents members.
	Members []string `json:"members,omitempty"`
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

// teamAbout is the note at the top of an exported team file.
const teamAbout = "A Gotong team. To use it: Agents → Import team. " +
	"Not included: chats, agent notes, knowledge files, keys, devices and MCP servers."

// ExportTeam writes all agents, skills, channels and routines as a JSON
// team file called name (see teamjson.go). The file is checked before it
// is returned.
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

	t := Team{Name: name}
	for _, a := range s.Agents() {
		a.ID, a.CanBuildAgents = "", false // canBuildAgents is only set by the user, on each server
		t.Agents = append(t.Agents, a)
	}
	for _, k := range skills {
		t.Skills = append(t.Skills, Skill{Name: k.Name, Description: k.Description, Instructions: k.Instructions})
	}
	for _, c := range chans {
		if exportableChannel(c) {
			t.Channels = append(t.Channels, teamChannel{Name: c.Name, Topic: c.Topic, DefaultAgent: c.DefaultAgent, Members: c.Members})
		}
	}
	for _, r := range routines {
		cn := chanName[r.ChannelID]
		if cn == "" {
			continue // its channel is a DM or gone
		}
		t.Routines = append(t.Routines, teamRoutine{Name: r.Name, Agent: r.Agent, Channel: cn, Schedule: r.Schedule})
		t.prompts = append(t.prompts, r.Prompt)
	}
	return WriteTeamJSON(t, teamAbout, s.clock().Format("2006-01-02"))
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

// ParseTeam reads a team file: the JSON file ExportTeam writes, or an
// older Markdown team file (format version 1).
func ParseTeam(text string) (Team, error) {
	if len(text) > MaxTeamSize {
		return Team{}, fmt.Errorf("the team file is too large (at most %d MB)", MaxTeamSize>>20)
	}
	if strings.TrimSpace(text) == "" {
		return Team{}, errors.New("the team file is empty: paste a team file or open one")
	}
	if looksJSON(text) {
		return parseTeamJSON(text)
	}
	return parseTeamMarkdown(text)
}

// parseTeamMarkdown reads an older team file: Markdown with ```gotong-*
// blocks. Gotong no longer writes these, but still reads them.
func parseTeamMarkdown(md string) (Team, error) {
	var t Team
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
// The order matters: skills first (agents name them), then agents,
// channels, and routines (they need an agent and a channel).
func (s *Service) ImportTeam(text string, apply bool) (TeamReport, error) {
	t, err := ParseTeam(text)
	if err != nil {
		return TeamReport{}, err
	}
	im, err := s.newTeamImport(t, apply)
	if err != nil {
		return im.rep, err
	}
	for _, step := range []func() error{im.skills, im.agents, im.channels, im.routines} {
		if err := step(); err != nil {
			return im.rep, err
		}
	}
	return im.rep, nil
}

// teamImport is one ImportTeam: the file, what is here already, and the
// report it builds.
type teamImport struct {
	s     *Service
	t     Team
	apply bool
	rep   TeamReport

	existingSkill map[string]SkillView
	chanByName    map[string]Channel
	hadAgent      map[string]bool // agents here before the import
	inFile        map[string]bool // agents in the file
	risky         map[string]bool // skills with warnings: given to no agent
}

func (s *Service) newTeamImport(t Team, apply bool) (*teamImport, error) {
	im := &teamImport{s: s, t: t, apply: apply, rep: TeamReport{Name: t.Name, Applied: apply},
		existingSkill: map[string]SkillView{}, chanByName: map[string]Channel{},
		hadAgent: map[string]bool{}, inFile: map[string]bool{}, risky: map[string]bool{}}
	views, err := s.Skills()
	if err != nil {
		return im, err
	}
	for _, v := range views {
		im.existingSkill[v.Name] = v
	}
	chans, err := s.Channels()
	if err != nil {
		return im, err
	}
	for _, c := range chans {
		if c.Kind == store.KindChannel {
			im.chanByName[c.Name] = c
		}
	}
	s.mu.Lock()
	for h := range s.agents {
		im.hadAgent[h] = true
	}
	s.mu.Unlock()
	for _, a := range t.Agents {
		im.inFile[normalizeHandle(a.Handle)] = true
	}
	return im, nil
}

func (im *teamImport) add(kind, name, action, note string) {
	im.rep.Items = append(im.rep.Items, TeamItem{Kind: kind, Name: name, Action: action, Note: note})
}

func (im *teamImport) agentKnown(h string) bool {
	h = normalizeHandle(h)
	return im.hadAgent[h] || im.inFile[h]
}

// skills adds or updates the file's skills. Risky ones go to no agent.
func (im *teamImport) skills() error {
	for _, k := range im.t.Skills {
		k.Name = strings.ToLower(strings.TrimSpace(k.Name))
		warn := ScanSkill(k)
		note := ""
		if len(warn) > 0 {
			im.risky[k.Name] = true
			note = fmt.Sprintf("%d warning(s): given to no agent; read it in Skills first", len(warn))
		}
		old, exists := im.existingSkill[k.Name]
		action := "add"
		if exists {
			action = "update"
		}
		im.add("skill", k.Name, action, note)
		if !im.apply {
			continue
		}
		holders := []string{}
		if exists {
			k.ID = old.ID
			if !im.risky[k.Name] {
				holders = old.Agents
			}
		}
		if _, err := im.s.SaveSkill(k, !exists, holders); err != nil {
			return fmt.Errorf("skill %s: %w", k.Name, err)
		}
	}
	return nil
}

// agents adds or updates the file's agents, made safer first (see
// safeAgent).
func (im *teamImport) agents() error {
	for _, a := range im.t.Agents {
		h := normalizeHandle(a.Handle)
		a, notes := im.safeAgent(h, a)
		action := "add"
		if im.hadAgent[h] {
			action = "update"
		}
		im.add("agent", "@"+h, action, strings.Join(notes, "; "))
		if !im.apply {
			continue
		}
		if _, err := im.s.SaveAgent(a, !im.hadAgent[h]); err != nil {
			return fmt.Errorf("@%s: %w", h, err)
		}
	}
	return nil
}

// safeAgent changes a file's agent so the file can't give it more than you
// would: no risky skills, outside tools ask first, and "Can build agents"
// (with its tools) is never taken from a file. notes say what changed.
func (im *teamImport) safeAgent(h string, a agent.Agent) (agent.Agent, []string) {
	var notes []string
	var keep []string
	for _, k := range a.Skills {
		if im.risky[k] {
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
	// Full access is only given by the user: a team file can't give it
	// (an existing agent that already has it keeps it).
	if a.Access == agent.AccessFull {
		a.Access = agent.AccessStandard
		if cur, ok := im.s.Agent(h); ok && im.hadAgent[h] && cur.Access == agent.AccessFull {
			a.Access = agent.AccessFull
		} else {
			notes = append(notes, "\"Full access\" left off: it uses Standard (choose Full access yourself in the agent editor)")
		}
	}
	// A new agent does not get "Can build agents"; an existing one keeps
	// its own setting.
	wanted := a.CanBuildAgents
	a.CanBuildAgents = false
	if cur, ok := im.s.Agent(h); ok && im.hadAgent[h] {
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
	return a, notes
}

// channels adds the file's channels that are not here yet; existing ones
// are kept as they are.
func (im *teamImport) channels() error {
	for _, c := range im.t.Channels {
		name := strings.TrimSpace(c.Name)
		if _, exists := im.chanByName[name]; exists {
			im.add("channel", "#"+name, "skip", "already exists; kept as it is")
			continue
		}
		def := normalizeHandle(c.DefaultAgent)
		note := ""
		if def != "" && !im.agentKnown(def) {
			note, def = "its default agent @"+def+" is not here", ""
		}
		var members []string
		listed := c.Members
		if listed == nil { // an older file: all of its agents
			for _, a := range im.t.Agents {
				listed = append(listed, a.Handle)
			}
		}
		for _, h := range listed {
			if h = normalizeHandle(h); im.agentKnown(h) {
				members = append(members, h)
			}
		}
		im.add("channel", "#"+name, "add", note)
		if !im.apply {
			continue
		}
		members = slices.DeleteFunc(members, func(h string) bool { _, ok := im.s.Agent(h); return !ok }) // one the import skipped
		ch, err := im.s.CreateChannelWith(name, def, members)
		if err != nil {
			return fmt.Errorf("#%s: %w", name, err)
		}
		im.chanByName[ch.Name] = ch
		if name != ch.Name {
			im.chanByName[name] = ch
		}
	}
	return nil
}

// routines adds the file's scheduled tasks, paused. One is skipped when
// its agent or channel is missing, its schedule is wrong, or its channel
// already has a task with that name.
func (im *teamImport) routines() error {
	existingRoutine := map[string]bool{}
	if rs, err := im.s.Routines(); err == nil {
		for _, r := range rs {
			existingRoutine[r.ChannelID+"\x00"+r.Name] = true
		}
	}
	for i, r := range im.t.Routines {
		_, chanThere := im.chanByName[r.Channel]
		chanComing := false
		for _, c := range im.t.Channels {
			chanComing = chanComing || strings.TrimSpace(c.Name) == r.Channel
		}
		switch {
		case !im.agentKnown(r.Agent):
			im.add("routine", r.Name, "skip", "its agent @"+normalizeHandle(r.Agent)+" is not here")
			continue
		case !chanThere && !chanComing:
			im.add("routine", r.Name, "skip", "its channel #"+r.Channel+" is not here")
			continue
		case !validSchedule(r.Schedule):
			im.add("routine", r.Name, "skip", "its schedule "+strconv.Quote(r.Schedule)+" is not valid")
			continue
		case chanThere && existingRoutine[im.chanByName[r.Channel].ID+"\x00"+r.Name]:
			im.add("routine", r.Name, "skip", "a scheduled task with this name already exists in #"+r.Channel)
			continue
		}
		im.add("routine", r.Name, "add", "paused: turn it on in Scheduled when you are ready")
		if !im.apply {
			continue
		}
		ch := im.chanByName[r.Channel]
		if _, err := im.s.SaveRoutine(Routine{Name: r.Name, Agent: r.Agent, ChannelID: ch.ID,
			Prompt: im.t.prompts[i], Schedule: r.Schedule, Enabled: false}); err != nil {
			return fmt.Errorf("routine %s: %w", r.Name, err)
		}
	}
	return nil
}
