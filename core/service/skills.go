package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvSkills tells the UI that skills changed (data: []SkillView).
const EvSkills = "chat:skills"

// UseSkillTool is the built-in tool an agent calls to load a skill.
const UseSkillTool = "builtin__use_skill"

// Limits for a skill.
const (
	MaxSkillDescription  = 600
	MaxSkillInstructions = 100_000
)

// Skill is a reusable set of instructions; see store.Skill.
type Skill = store.Skill

// SkillView is a skill plus the agents that may use it.
type SkillView struct {
	Skill
	Agents []string `json:"agents"`
	// Warnings are signs that the skill could make an agent do harm
	// (see ScanSkill). Read the skill before giving it to agents.
	Warnings []string `json:"warnings,omitempty"`
	// Files that came with it (path and size; installed skills).
	Files []SkillFile `json:"files,omitempty"`
}

var skillNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Skills lists all skills with the agents that use them.
func (s *Service) Skills() ([]SkillView, error) {
	all, err := s.st.ListSkills(context.Background())
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SkillView, 0, len(all))
	for _, sk := range all {
		v := SkillView{Skill: sk, Agents: []string{}, Warnings: ScanSkill(sk)}
		if fs, err := s.st.ListSkillFiles(context.Background(), sk.ID); err == nil && len(fs) > 0 {
			v.Files = fs
		}
		for _, h := range s.order {
			if contains(s.agents[h].Skills, sk.Name) {
				v.Agents = append(v.Agents, h)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// cleanSkill trims a skill, removes hidden characters and checks its fields.
func cleanSkill(sk *Skill) error {
	sk.Name, _ = removeHidden(strings.ToLower(strings.TrimSpace(sk.Name)))
	sk.Description, _ = removeHidden(strings.TrimSpace(sk.Description))
	sk.Instructions, _ = removeHidden(strings.TrimSpace(sk.Instructions))
	switch {
	case !skillNameRE.MatchString(sk.Name):
		return errors.New("name: use lowercase letters, digits and - (for example meeting-notes)")
	case sk.Description == "":
		return errors.New("say when to use this skill: agents decide from this description")
	case len(sk.Description) > MaxSkillDescription:
		return fmt.Errorf("the description is too long (at most %d characters)", MaxSkillDescription)
	case sk.Instructions == "":
		return errors.New("write the instructions the agent should follow")
	case len(sk.Instructions) > MaxSkillInstructions:
		return fmt.Errorf("the instructions are too long (at most %d characters); put reference material in knowledge files", MaxSkillInstructions)
	}
	return nil
}

// existingSkill returns the stored skill that sk replaces (nil when new),
// and refuses a name another skill already has.
func (s *Service) existingSkill(sk Skill, isNew bool) (*Skill, error) {
	all, err := s.st.ListSkills(context.Background())
	if err != nil {
		return nil, err
	}
	var old *Skill
	for i := range all {
		if all[i].ID == sk.ID && !isNew {
			old = &all[i]
		} else if all[i].Name == sk.Name {
			return nil, fmt.Errorf("a skill named %q already exists", sk.Name)
		}
	}
	if !isNew && old == nil {
		return nil, store.ErrNotFound
	}
	return old, nil
}

// ValidSkill checks a skill's fields (name, description, instructions)
// as SaveSkill does, without looking at other skills.
func ValidSkill(sk Skill) error {
	return cleanSkill(&sk)
}

// CheckSkill checks a skill as SaveSkill would, without saving it.
func (s *Service) CheckSkill(sk Skill, isNew bool) error {
	if err := cleanSkill(&sk); err != nil {
		return err
	}
	_, err := s.existingSkill(sk, isNew)
	return err
}

// SaveSkill adds (isNew) or changes a skill and sets which agents may use it.
func (s *Service) SaveSkill(sk Skill, isNew bool, agents []string) (SkillView, error) {
	if err := cleanSkill(&sk); err != nil {
		return SkillView{}, err
	}
	ctx := context.Background()
	old, err := s.existingSkill(sk, isNew)
	if err != nil {
		return SkillView{}, err
	}
	now := s.clock()
	if isNew {
		sk.ID, sk.CreatedAt = s.newID("skill"), now
	} else {
		sk.CreatedAt = old.CreatedAt
	}
	sk.UpdatedAt = now
	if err := s.st.SaveSkill(ctx, sk); err != nil {
		return SkillView{}, err
	}

	// Who may use it (a rename moves the old name along).
	oldName := sk.Name
	if old != nil {
		oldName = old.Name
	}
	s.mu.Lock()
	handles := append([]string{}, s.order...)
	s.mu.Unlock()
	for _, h := range handles {
		if err := s.setAgentSkill(h, oldName, sk.Name, contains(agents, h)); err != nil {
			return SkillView{}, err
		}
	}
	s.emitSkills()
	views, _ := s.Skills()
	for _, v := range views {
		if v.ID == sk.ID {
			return v, nil
		}
	}
	return SkillView{Skill: sk, Agents: []string{}, Warnings: ScanSkill(sk)}, nil
}

// ImportSkill reads a SKILL.md file for the editor: the skill, with its
// warnings (hidden characters already removed). Nothing is saved.
func ImportSkill(markdown string) (SkillView, error) {
	sk, err := ParseSkill(markdown)
	if err != nil {
		return SkillView{}, err
	}
	warn := ScanSkill(sk)
	sk.Name, _ = removeHidden(sk.Name)
	sk.Description, _ = removeHidden(sk.Description)
	sk.Instructions, _ = removeHidden(sk.Instructions)
	return SkillView{Skill: sk, Agents: []string{}, Warnings: warn}, nil
}

// setAgentSkill makes agent h use skill newName (removing oldName) or not.
func (s *Service) setAgentSkill(h, oldName, newName string, use bool) error {
	s.mu.Lock()
	a, ok := s.agents[h]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	var next []string
	for _, n := range a.Skills {
		if n != oldName && n != newName {
			next = append(next, n)
		}
	}
	if use {
		next = append(next, newName)
	}
	sort.Strings(next)
	if strings.Join(next, ",") == strings.Join(a.Skills, ",") {
		return nil
	}
	a.Skills = next
	if err := s.st.SaveAgent(context.Background(), a); err != nil {
		return err
	}
	s.mu.Lock()
	s.agents[h] = a
	s.mu.Unlock()
	s.emit.Emit(EvAgents, s.Agents())
	return nil
}

// DeleteSkill removes a skill and takes it away from every agent.
func (s *Service) DeleteSkill(id string) error {
	all, err := s.st.ListSkills(context.Background())
	if err != nil {
		return err
	}
	name := ""
	for _, sk := range all {
		if sk.ID == id {
			name = sk.Name
		}
	}
	if name == "" {
		return store.ErrNotFound
	}
	if err := s.st.DeleteSkill(context.Background(), id); err != nil {
		return err
	}
	s.mu.Lock()
	handles := append([]string{}, s.order...)
	s.mu.Unlock()
	for _, h := range handles {
		if err := s.setAgentSkill(h, name, name, false); err != nil {
			return err
		}
	}
	s.emitSkills()
	return nil
}

func (s *Service) emitSkills() {
	if v, err := s.Skills(); err == nil {
		s.emit.Emit(EvSkills, v)
	}
}

// skillsOf returns the skills agent a may use.
func (s *Service) skillsOf(a agent.Agent) []Skill {
	if len(a.Skills) == 0 {
		return nil
	}
	all, err := s.st.ListSkills(context.Background())
	if err != nil {
		return nil
	}
	var out []Skill
	for _, sk := range all {
		if contains(a.Skills, sk.Name) {
			out = append(out, sk)
		}
	}
	return out
}

// LoadSkill returns the instructions of a skill agent handle may use.
func (s *Service) LoadSkill(handle, name string) (string, error) {
	s.mu.Lock()
	a, ok := s.agents[handle]
	s.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown agent @%s", handle)
	}
	name = strings.ToLower(strings.TrimSpace(name))
	for _, sk := range s.skillsOf(a) {
		if sk.Name == name {
			return fmt.Sprintf("Skill %q. Follow these instructions for this task:\n\n%s", sk.Name, sk.Instructions) + s.skillFilesNote(sk), nil
		}
	}
	var names []string
	for _, sk := range s.skillsOf(a) {
		names = append(names, sk.Name)
	}
	if len(names) == 0 {
		return "", errors.New("you have no skills")
	}
	return "", fmt.Errorf("no skill %q; your skills: %s", name, strings.Join(names, ", "))
}

// skillHint tells an agent which skills it has. With the use_skill tool it
// sees only names and descriptions (loading the rest when needed); without
// tools the instructions are included directly.
func skillHint(a agent.Agent, skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	if a.UseTools && a.PolicyFor(UseSkillTool) != agent.PolicyDeny {
		b.WriteString("\n\nSkills you can use. When a request matches a skill's description, first load the skill with the use_skill tool (by name), then follow its instructions:")
		for _, sk := range skills {
			fmt.Fprintf(&b, "\n- %s: %s", sk.Name, sk.Description)
		}
		return b.String()
	}
	b.WriteString("\n\nSkills (follow one when the request matches its description):")
	for _, sk := range skills {
		fmt.Fprintf(&b, "\n\n## %s\nUse when: %s\n\n%s", sk.Name, sk.Description, sk.Instructions)
	}
	return b.String()
}

// ParseSkill reads a SKILL.md file: YAML-like front matter with name and
// description, then the instructions.
//
//	---
//	name: meeting-notes
//	description: Use when the user shares a meeting transcript.
//	---
//	# Steps ...
func ParseSkill(markdown string) (Skill, error) {
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	text = strings.TrimPrefix(text, "\uFEFF") // a byte-order mark some editors add
	var sk Skill
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			return sk, errors.New("the front matter (between --- lines) is not closed")
		}
		front := text[4 : 4+end]
		text = strings.TrimPrefix(text[4+end+4:], "\n")
		lines := strings.Split(front, "\n")
		for i := 0; i < len(lines); i++ {
			line := lines[i]
			if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
				continue // part of a value above
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			// A YAML block value ("description: >" then indented lines), or a
			// plain value that goes on in indented lines.
			var more []string
			for i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t")) {
				i++
				more = append(more, strings.TrimSpace(lines[i]))
			}
			switch v {
			case ">", ">-", ">+", "|", "|-", "|+":
				sep := " "
				if v[0] == '|' {
					sep = "\n"
				}
				v = strings.TrimSpace(strings.Join(more, sep))
			default:
				if len(more) > 0 {
					v = strings.TrimSpace(v + " " + strings.Join(more, " "))
				}
				v = strings.Trim(v, `"'`)
			}
			switch strings.TrimSpace(strings.ToLower(k)) {
			case "name":
				sk.Name = v
			case "description":
				sk.Description = v
			}
		}
	}
	sk.Instructions = strings.TrimSpace(text)
	if sk.Instructions == "" {
		return sk, errors.New("the file has no instructions")
	}
	return sk, nil
}

// SkillMarkdown writes a skill as a SKILL.md file.
func SkillMarkdown(sk Skill) string {
	desc := strings.ReplaceAll(sk.Description, "\n", " ")
	return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", sk.Name, desc, sk.Instructions)
}
