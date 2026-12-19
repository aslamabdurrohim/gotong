package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Every model call sends the whole tool list, and each step of a reply is
// a model call. MCP servers can bring many large tools that a reply rarely
// needs, so they wait in groups: the model sees only the group names and
// their tool names, and loads a group with ToolLoadTools when it needs it.
// Like a toolbox: the common tools are on the bench, the rest stay in
// labelled drawers until someone opens one.

// ToolLoadTools loads a group of tools for the rest of the reply.
const ToolLoadTools = "builtin__load_tools"

// GroupBuilder holds the agent-builder tools (only builder agents have them).
const GroupBuilder = "agent-builder"

// groupAbout says what a built-in group is for: a list of tool names alone
// didn't make a cheap model load the builder group to install skills.
var groupAbout = map[string]string{
	GroupBuilder: "make or change agents, skills and scheduled tasks; install skills from a GitHub link; check and repair Gotong itself",
}

// lazyGroupMin: a group smaller than this (bytes of JSON) is sent right
// away; loading it would cost a step, which is more than it saves.
const lazyGroupMin = 1536

// toolGroups are the tools not sent yet, by group.
type toolGroups struct {
	order  []string
	tools  map[string][]llm.Tool
	loaded map[string]bool
}

// groupOf names the group a tool waits in, or "" for tools always sent.
// MCP tools are named "<server>__<tool>".
func groupOf(t tools.Tool) string {
	if IsBuilderTool(t.Name) {
		return GroupBuilder
	}
	if t.Source == "builtin" || t.Source == "" {
		return ""
	}
	if i := strings.Index(t.Name, "__"); i > 0 {
		return t.Name[:i]
	}
	return t.Source
}

// splitTools returns the tools to send now and the groups that wait (nil
// when nothing waits). With AllTools set, everything is sent.
func splitTools(a Agent, ts []tools.Tool) ([]llm.Tool, *toolGroups) {
	all := toLLMTools(ts)
	if a.AllTools {
		return all, nil
	}
	g := &toolGroups{tools: map[string][]llm.Tool{}, loaded: map[string]bool{}}
	var now []llm.Tool
	for i, t := range ts {
		name := groupOf(t)
		if name == "" {
			now = append(now, all[i])
			continue
		}
		if _, ok := g.tools[name]; !ok {
			g.order = append(g.order, name)
		}
		g.tools[name] = append(g.tools[name], all[i])
	}
	var wait []string
	for _, name := range g.order {
		if b, _ := json.Marshal(g.tools[name]); len(b) < lazyGroupMin {
			now = append(now, g.tools[name]...)
			delete(g.tools, name)
			continue
		}
		wait = append(wait, name)
	}
	if len(wait) == 0 {
		return now, nil
	}
	sort.Strings(wait)
	g.order = wait
	return append(now, g.loadTool()), g
}

// loadTool describes ToolLoadTools with each waiting group and its tool
// names, so the model knows what it can load.
func (g *toolGroups) loadTool() llm.Tool {
	var b strings.Builder
	b.WriteString("Load a group of tools before you use them. To keep each step small, these groups are not loaded yet:")
	for _, name := range g.order {
		var names []string
		for _, t := range g.tools[name] {
			n := t.Function.Name
			if i := strings.Index(n, "__"); i > 0 {
				n = n[i+2:]
			}
			names = append(names, n)
		}
		if about := groupAbout[name]; about != "" {
			fmt.Fprintf(&b, "\n- %s (%s): %s", name, about, strings.Join(names, ", "))
		} else {
			fmt.Fprintf(&b, "\n- %s: %s", name, strings.Join(names, ", "))
		}
	}
	b.WriteString("\nLoad only what the task needs. Loaded tools stay for the rest of this reply.")
	schema, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"group": map[string]any{"type": "string", "enum": g.order, "description": "the group to load"},
		},
		"required": []string{"group"},
	})
	return llm.Tool{Type: "function", Function: llm.ToolFunction{Name: ToolLoadTools, Description: b.String(), Parameters: schema}}
}

// load adds a group's tools to defs. It returns the new list and the text
// for the model.
func (g *toolGroups) load(defs []llm.Tool, args string) ([]llm.Tool, tools.Result) {
	var in struct {
		Group string `json:"group"`
	}
	_ = json.Unmarshal([]byte(args), &in)
	name := strings.TrimSpace(in.Group)
	ts, ok := g.tools[name]
	if !ok {
		return defs, tools.Result{Text: fmt.Sprintf("No group named %q. The groups are: %s.", name, strings.Join(g.order, ", ")), IsError: true}
	}
	var names []string
	for _, t := range ts {
		names = append(names, t.Function.Name)
	}
	if g.loaded[name] {
		return defs, tools.Result{Text: fmt.Sprintf("The %s tools are already loaded: %s.", name, strings.Join(names, ", "))}
	}
	g.loaded[name] = true
	out := append(append([]llm.Tool(nil), defs...), ts...)
	return out, tools.Result{Text: fmt.Sprintf("Loaded %d %s tools: %s. You can call them now.", len(ts), name, strings.Join(names, ", "))}
}
