package service

// The JSON team file (format version 2). One JSON object with lists of
// agents, skills, channels and scheduled tasks. Older team files (Markdown
// with ```gotong-* blocks, version 1) still import: ParseTeam reads both.
//
// It is checked twice: when Gotong writes it (an export that would not
// import is refused) and when Gotong reads it. Unknown fields are refused,
// so a typo like "modle" is caught instead of being ignored, and every error
// says where it is, like agents[2].model.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// TeamJSONVersion is the version of the JSON team file.
// Version 3 (#159) added the agent field "thinking", version 4 (#180)
// "handOff", 5 (#195) "access", 6 the channel field "members"; older
// versions read the same way (a channel without members gets all the
// file's agents).
const TeamJSONVersion = 6

// MaxTeamName is the longest team name.
const MaxTeamName = 100

// teamFile is the JSON team file.
type teamFile struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Name     string          `json:"name"`
	About    string          `json:"about,omitempty"`    // what the team is for and how to use it
	Exported string          `json:"exported,omitempty"` // the date it was written
	Agents   []teamAgent     `json:"agents"`
	Skills   []teamSkillFull `json:"skills"`
	Channels []teamChannel   `json:"channels"`
	Routines []teamRoutineV2 `json:"routines"`
}

// teamAgent is an agent in the file: its settings, and its instructions
// under "instructions" (not "systemPrompt"). id and canBuildAgents are never
// written; when a file has them, they are ignored.
type teamAgent struct {
	agent.Agent
	Instructions string `json:"instructions"`
}

// MarshalJSON writes the agent's fields without id, systemPrompt and
// canBuildAgents, with instructions last.
func (a teamAgent) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(a.Agent)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	// Keep the struct's order (json.Marshal of a map would sort the keys).
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	write := func(k string, v json.RawMessage) {
		if !first {
			b.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(v)
	}
	for _, k := range jsonKeys(raw) {
		if k == "id" || k == "systemPrompt" || k == "canBuildAgents" {
			continue
		}
		write(k, fields[k])
	}
	instr, _ := json.Marshal(a.Instructions)
	write("instructions", instr)
	b.WriteByte('}')
	return b.Bytes(), nil
}

// jsonKeys lists an object's keys in the order they are written.
func jsonKeys(obj []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(obj))
	var keys []string
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys
		}
		keys = append(keys, t.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}
	return keys
}

type teamSkillFull struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

type teamRoutineV2 struct {
	Name     string `json:"name"`
	Agent    string `json:"agent"`
	Channel  string `json:"channel"`
	Schedule string `json:"schedule"`
	Prompt   string `json:"prompt"`
}

// looksJSON tells a JSON team file from a Markdown one.
func looksJSON(text string) bool {
	t := strings.TrimLeft(text, " \t\r\n\ufeff")
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
}

// teamToFile turns a Team into the JSON file's shape.
func teamToFile(t Team, about, exported string) teamFile {
	f := teamFile{Format: TeamFormat, Version: TeamJSONVersion, Name: t.Name, About: about, Exported: exported,
		Agents: []teamAgent{}, Skills: []teamSkillFull{}, Channels: []teamChannel{}, Routines: []teamRoutineV2{}}
	for _, a := range t.Agents {
		f.Agents = append(f.Agents, teamAgent{Agent: a, Instructions: a.SystemPrompt})
	}
	for _, k := range t.Skills {
		f.Skills = append(f.Skills, teamSkillFull{Name: k.Name, Description: k.Description, Instructions: k.Instructions})
	}
	f.Channels = append(f.Channels, t.Channels...)
	for i, r := range t.Routines {
		f.Routines = append(f.Routines, teamRoutineV2{Name: r.Name, Agent: r.Agent, Channel: r.Channel,
			Schedule: r.Schedule, Prompt: t.prompts[i]})
	}
	return f
}

// WriteTeamJSON writes t as a JSON team file and checks it the same way an
// import does, so Gotong never hands you a file it would refuse.
func WriteTeamJSON(t Team, about, exported string) (string, error) {
	data, err := json.MarshalIndent(teamToFile(t, about, exported), "", "  ")
	if err != nil {
		return "", err
	}
	out := string(data) + "\n"
	if _, err := parseTeamJSON(out); err != nil {
		return "", fmt.Errorf("the team file Gotong made does not pass its own check (%v); please report this", err)
	}
	return out, nil
}

// parseTeamJSON reads and checks a JSON team file.
func parseTeamJSON(text string) (Team, error) {
	var t Team
	// The version first, without the strict check: a file from a newer
	// Gotong may have fields this one doesn't know.
	var head struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(strings.TrimLeft(text, " \t\r\n"), "\ufeff")), &head) == nil &&
		head.Format == TeamFormat && head.Version > TeamJSONVersion {
		return t, fmt.Errorf("this team file needs a newer Gotong (format version %d): update Gotong first", head.Version)
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimPrefix(strings.TrimLeft(text, " \t\r\n"), "\ufeff")))
	dec.DisallowUnknownFields()
	var f teamFile
	if err := dec.Decode(&f); err != nil {
		return t, jsonError(text, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return t, errors.New("there is more text after the team file's closing }; remove it")
	}
	switch {
	case f.Format != TeamFormat:
		return t, fmt.Errorf(`format: must be %q (this is not a Gotong team file)`, TeamFormat)
	case f.Version < 2:
		return t, fmt.Errorf("version: must be %d for a JSON team file", TeamJSONVersion)
	case f.Version > TeamJSONVersion:
		return t, fmt.Errorf("this team file needs a newer Gotong (format version %d)", f.Version)
	}
	t.Name = strings.TrimSpace(f.Name)
	for _, a := range f.Agents {
		a.Agent.ID = ""
		if a.Instructions != "" || a.Agent.SystemPrompt == "" {
			a.Agent.SystemPrompt = a.Instructions
		}
		t.Agents = append(t.Agents, a.Agent)
	}
	for _, k := range f.Skills {
		t.Skills = append(t.Skills, Skill{Name: k.Name, Description: k.Description, Instructions: k.Instructions})
	}
	t.Channels = f.Channels
	for _, r := range f.Routines {
		t.Routines = append(t.Routines, teamRoutine{Name: r.Name, Agent: r.Agent, Channel: r.Channel, Schedule: r.Schedule})
		t.prompts = append(t.prompts, r.Prompt)
	}
	return t, validateTeam(t)
}

// jsonError says where a JSON mistake is, as a line and column.
func jsonError(text string, err error) error {
	var off int64 = -1
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syn):
		off = syn.Offset
	case errors.As(err, &typ) && typ.Field == "":
		return errors.New("the team file must be one JSON object: { \"format\": \"gotong-team\", … }")
	case errors.As(err, &typ):
		off = typ.Offset
		field := strings.ReplaceAll(typ.Field, ".Agent.", ".") // the embedded agent.Agent
		return fmt.Errorf("%s: should be %s, not a %s (near line %d)", field, kindName(typ.Type.Kind().String()), typ.Value, lineOf(text, off))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		f := strings.TrimPrefix(err.Error(), "json: unknown field ")
		return fmt.Errorf("unknown field %s: check its spelling (if the file comes from a newer Gotong, update Gotong)", f)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("the team file ends too early: a } or ] is missing")
	}
	if off < 0 {
		return fmt.Errorf("the team file is not valid JSON: %v", err)
	}
	line, col := lineCol(text, off)
	msg := strings.TrimPrefix(err.Error(), "json: ")
	return fmt.Errorf("the team file is not valid JSON at line %d, column %d: %s", line, col, msg)
}

func lineCol(text string, off int64) (line, col int) {
	line, col = 1, 1
	for i, r := range text {
		if int64(i) >= off {
			break
		}
		if r == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	return line, col
}

func lineOf(text string, off int64) int {
	l, _ := lineCol(text, off)
	return l
}

func kindName(k string) string {
	switch k {
	case "string":
		return "text in quotes"
	case "slice":
		return "a list [ ]"
	case "map", "struct":
		return "an object { }"
	case "bool":
		return "true or false"
	case "ptr":
		return "a number"
	}
	return "a number"
}

// validateTeam checks a team's fields; each error says where.
func validateTeam(t Team) error {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	switch {
	case t.Name == "":
		bad("name: give the team a name")
	case len([]rune(t.Name)) > MaxTeamName:
		bad("name: at most %d characters", MaxTeamName)
	}
	handles := map[string]bool{}
	for i, a := range t.Agents {
		if _, err := validateAgent(a); err != nil {
			bad("agents[%d] (@%s): %v", i, a.Handle, err)
			continue
		}
		h := normalizeHandle(a.Handle)
		if handles[h] {
			bad("agents[%d]: @%s is in the file twice", i, h)
		}
		handles[h] = true
	}
	skills := map[string]bool{}
	for i, k := range t.Skills {
		if err := cleanSkill(&k); err != nil {
			bad("skills[%d] (%s): %v", i, k.Name, err)
			continue
		}
		if skills[k.Name] {
			bad("skills[%d]: %s is in the file twice", i, k.Name)
		}
		skills[k.Name] = true
	}
	chans := map[string]bool{}
	for i, c := range t.Channels {
		name := strings.TrimSpace(c.Name)
		norm := strings.Trim(channelNameRE.ReplaceAllString(strings.ToLower(name), "-"), "-")
		switch {
		case name == "":
			bad("channels[%d].name: give the channel a name", i)
		case norm != name:
			bad("channels[%d].name: %q: use lowercase letters, digits, - and _ (like %q)", i, name, norm)
		case chans[name]:
			bad("channels[%d]: #%s is in the file twice", i, name)
		}
		if c.DefaultAgent != "" && !handleRE.MatchString(normalizeHandle(c.DefaultAgent)) {
			bad("channels[%d].defaultAgent: %q is not an agent handle", i, c.DefaultAgent)
		}
		for _, h := range c.Members {
			if !handleRE.MatchString(normalizeHandle(h)) {
				bad("channels[%d].members: %q is not an agent handle", i, h)
			}
		}
		chans[name] = true
	}
	for i, r := range t.Routines {
		switch {
		case strings.TrimSpace(r.Name) == "":
			bad("routines[%d].name: give the scheduled task a name", i)
		case !handleRE.MatchString(normalizeHandle(r.Agent)):
			bad("routines[%d].agent: %q is not an agent handle", i, r.Agent)
		case strings.TrimSpace(r.Channel) == "":
			bad("routines[%d].channel: say which channel it posts in", i)
		case !validSchedule(r.Schedule):
			bad("routines[%d].schedule: %q is not valid (like \"daily 07:00\" or \"sun 20:00\")", i, r.Schedule)
		case strings.TrimSpace(t.prompts[i]) == "":
			bad("routines[%d].prompt: say what the agent should do", i)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	if len(errs) > 8 {
		errs = append(errs[:8], fmt.Sprintf("and %d more", len(errs)-8))
	}
	return errors.New("the team file has mistakes: " + strings.Join(errs, "; "))
}

// exportableChannel: only channels go in a team file (not DMs or archived ones).
func exportableChannel(c Channel) bool { return c.Kind == store.KindChannel && !c.Archived }
