package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// The builder tools let an agent with "Can build agents" (normally
// @assistant) design agents for the user: read a guide, look up models,
// agents and tools, then create or update an agent. Create and update
// always show an approval card first (agent.AlwaysAsk), and
// Service.SaveAgentBy enforces the safety rules.
//
// Analogy: a hiring manager who writes the job description and picks the
// candidate, but the owner signs every contract.

const builderSchemaAgent = `
	"name":         {"type":"string","description":"Display name, e.g. Code Reviewer"},
	"instructions": {"type":"string","description":"The agent's system prompt (see agent_design_guide)"},
	"model":        {"type":"string","description":"Model ID from list_models, e.g. openai/gpt-4o-mini"},
	"fallbacks":    {"type":"array","items":{"type":"string"},"description":"Optional backup model IDs, tried in order"},
	"use_tools":    {"type":"boolean","description":"Whether the agent may use tools at all (default true)"},
	"mcp_tools":    {"type":"array","items":{"type":"string"},"description":"Full names of MCP tools it needs, from list_tools (they always ask the user first). Other MCP tools are set to never."},
	"skills":       {"type":"array","items":{"type":"string"},"description":"Skill names from list_tools"},
	"max_steps":    {"type":"integer","description":"Model calls per reply, 1-50 (default 8)"},
	"max_cost_usd": {"type":"number","description":"Cost limit for one reply in USD; 0 = no limit"},
	"max_minutes":  {"type":"number","description":"Time limit for one reply in minutes; 0 = no limit"},
	"repeat_limit": {"type":"integer","description":"Same tool call with the same result: a note after this many, stop after 2 more. 0 = default (3), -1 = off"},
	"temperature":  {"type":"number","description":"0-2; leave out for the model's default"},
	"color":        {"type":"string","description":"Bot icon color: blue, green, amber, pink, teal, orange, purple, red, sky or lime"}`

// agentSpec is the arguments of create_agent / update_agent. Pointers tell
// "not given" (keep) from "given" in updates.
type agentSpec struct {
	Handle       string    `json:"handle"`
	Name         *string   `json:"name"`
	Instructions *string   `json:"instructions"`
	Model        *string   `json:"model"`
	Fallbacks    *[]string `json:"fallbacks"`
	UseTools     *bool     `json:"use_tools"`
	MCPTools     *[]string `json:"mcp_tools"`
	Skills       *[]string `json:"skills"`
	MaxSteps     *int      `json:"max_steps"`
	MaxCostUSD   *float64  `json:"max_cost_usd"`
	MaxMinutes   *float64  `json:"max_minutes"`
	RepeatLimit  *int      `json:"repeat_limit"`
	Temperature  *float64  `json:"temperature"`
	Color        *string   `json:"color"`
}

func (a *App) addBuilderTools(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "agent_design_guide",
			Description: "Load the guide for designing an agent (questions to ask, how to write instructions, how to choose a model). Read it before creating or updating an agent.",
		},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			if _, _, err := builderCaller(ctx, svc); err != nil {
				return "", err
			}
			return service.DesignGuide, nil
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "list_models",
			Description: "Search the models an agent can use (live list from OpenRouter, plus local models). Only models that support tools. " +
				"Prices are USD per million tokens (input / output). query matches words in model IDs and names (e.g. \"claude\", \"gemini flash\", \"deepseek\"), " +
				"not qualities: for cheap models use max_price instead. Paid models come first (cheapest first); free models are listed last.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"query":       {"type":"string","description":"Words to match in the model ID or name, e.g. \"claude\", \"gemini flash\", \"deepseek\""},
				"max_price":   {"type":"number","description":"Highest input price in USD per million tokens"},
				"min_context": {"type":"integer","description":"Smallest context size in tokens"},
				"limit":       {"type":"integer","description":"How many to return (default 25, at most 60)"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			if _, _, err := builderCaller(ctx, svc); err != nil {
				return "", err
			}
			var in struct {
				Query      string   `json:"query"`
				MaxPrice   *float64 `json:"max_price"`
				MinContext int      `json:"min_context"`
				Limit      int      `json:"limit"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			ms, err := a.Models(ctx)
			if err != nil {
				return "", fmt.Errorf("could not load the model list: %w", err)
			}
			found := filterModels(ms, in.Query, in.MaxPrice, in.MinContext)
			if len(found) == 0 && strings.TrimSpace(in.Query) != "" {
				// "cheap", "fast", "smart": words about qualities match no
				// model name. Show the list without them instead of nothing.
				return fmt.Sprintf("No model name matches %q (query matches model names, not qualities). Without it:\n", in.Query) +
					formatModels(filterModels(ms, "", in.MaxPrice, in.MinContext), in.Limit), nil
			}
			return formatModels(found, in.Limit), nil
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "list_agents",
			Description: "List the user's agents: handle, name, model, tools and the start of their instructions. " +
				"With handle: that agent's full instructions (get them before you change its instructions).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"handle": {"type":"string","description":"One agent's handle, for its full instructions"}}}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			s, _, err := builderCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			var in struct {
				Handle string `json:"handle"`
			}
			if len(args) > 0 {
				_ = json.Unmarshal(args, &in)
			}
			if h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.Handle)), "@"); h != "" {
				ag, ok := s.Agent(h)
				if !ok {
					return "", fmt.Errorf("@%s does not exist", h)
				}
				return fmt.Sprintf("@%s (%s) model=%s fallbacks=%s tools=%v max_steps=%d max_cost_usd=%g max_minutes=%g repeat_limit=%d\nFull instructions:\n%s",
					ag.Handle, ag.Name, ag.Model, strings.Join(ag.Fallbacks, ","), ag.UseTools,
					ag.MaxSteps, ag.MaxCostUSD, ag.MaxMinutes, ag.RepeatLimit, ag.SystemPrompt), nil
			}
			var b strings.Builder
			for _, ag := range s.Agents() {
				fmt.Fprintf(&b, "@%s (%s) model=%s tools=%v", ag.Handle, ag.Name, ag.Model, ag.UseTools)
				if len(ag.Skills) > 0 {
					fmt.Fprintf(&b, " skills=%s", strings.Join(ag.Skills, ","))
				}
				if ag.CanBuildAgents {
					b.WriteString(" can-build-agents")
				}
				fmt.Fprintf(&b, "\n  %s\n", oneLine(ag.SystemPrompt, 200))
			}
			return b.String(), nil
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "list_tools",
			Description: "List the MCP tools and skills that agents can be given (full names to use in mcp_tools and skills).",
		},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			s, _, err := builderCaller(ctx, svc)
			if err != nil {
				return "", err
			}
			var b strings.Builder
			b.WriteString("Built-in tools (every agent with tools has them): current_time, remember, forget_note, search_knowledge, use_skill, read_file, read_page, web_search (if a search key is set).\n\nMCP tools (always ask the user before they run):\n")
			n := 0
			for _, t := range a.mcpTools(ctx) {
				fmt.Fprintf(&b, "- %s: %s\n", t.Name, oneLine(t.Description, 120))
				n++
			}
			if n == 0 {
				b.WriteString("(none; the user can add MCP servers in Tools)\n")
			}
			b.WriteString("\nSkills:\n")
			sks, _ := s.Skills()
			for _, sk := range sks {
				fmt.Fprintf(&b, "- %s: %s\n", sk.Name, oneLine(sk.Description, 120))
			}
			if len(sks) == 0 {
				b.WriteString("(none)\n")
			}
			return b.String(), nil
		},
	})

	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "create_agent",
			Description: "Create a new agent. The user sees a preview and approves, edits or denies it. " +
				"Load agent_design_guide first, and use list_models / list_tools for real IDs.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"handle": {"type":"string","description":"Short name for @mentions: lowercase letters, digits, - or _"},` +
				builderSchemaAgent + `},"required":["handle","name","instructions","model"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveFromSpec(ctx, svc, args, true, false)
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "update_agent",
			Description: "Change an existing agent (not yourself). Give only the fields to change. " +
				"The user sees old and new values and approves, edits or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"handle": {"type":"string","description":"The agent to change"},` +
				builderSchemaAgent + `},"required":["handle"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			return a.saveFromSpec(ctx, svc, args, false, false)
		},
	})
}

// builderCaller returns the service and the calling agent, which must be
// allowed to build agents.
func builderCaller(ctx context.Context, svc func() *service.Service) (*service.Service, agent.Agent, error) {
	s := svc()
	handle := agent.AgentFrom(ctx)
	if s == nil || handle == "" {
		return nil, agent.Agent{}, errors.New("only agents can use this tool")
	}
	me, ok := s.Agent(handle)
	if !ok || !me.CanBuildAgents {
		return nil, agent.Agent{}, errors.New("you are not allowed to build agents")
	}
	return s, me, nil
}

// mcpTools lists the tools from MCP servers (not Gotong's own), by name.
func (a *App) mcpTools(ctx context.Context) []tools.Tool {
	ts, _ := a.host.List(ctx) // a failing server still leaves the others
	var out []tools.Tool
	for _, t := range ts {
		if !strings.HasPrefix(t.Name, "builtin__") {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// checkBuilderCall checks a create/update call (agents, skills, routines) before the
// approval card is shown (Service.SetPrecheck), so a wrong model ID or tool
// name goes back to the agent with suggestions instead of to the user.
func (a *App) checkBuilderCall(ctx context.Context, svc func() *service.Service, call llm.ToolCall) error {
	args := json.RawMessage(call.Function.Arguments)
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var err error
	switch name := call.Function.Name; name {
	case agent.ToolFixIssue:
		_, err = a.checkFix(args)
	case agent.ToolInstallSkills:
		_, err = a.prepareInstall(ctx, svc, args)
	case agent.ToolUpdateAboutMe:
		_, err = parseAboutMeArgs(args)
	case agent.ToolCreateSkill, agent.ToolUpdateSkill:
		_, err = a.saveSkillSpec(ctx, svc, args, name == agent.ToolCreateSkill, true)
	case agent.ToolCreateRoutine, agent.ToolUpdateRoutine:
		_, err = a.saveRoutineSpec(ctx, svc, args, name == agent.ToolCreateRoutine, true)
	default:
		_, err = a.saveFromSpec(ctx, svc, args, name == agent.ToolCreateAgent, true)
	}
	return err
}

// saveFromSpec turns a create/update call into an agent and saves it
// (dry: only checks).
func (a *App) saveFromSpec(ctx context.Context, svc func() *service.Service, args json.RawMessage, isNew, dry bool) (string, error) {
	s, me, err := builderCaller(ctx, svc)
	if err != nil {
		return "", err
	}
	var in agentSpec
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	in.Handle = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.Handle)), "@")

	ag := agent.Agent{Handle: in.Handle, UseTools: true}
	if !isNew {
		cur, ok := s.Agent(in.Handle)
		if !ok {
			return "", fmt.Errorf("@%s does not exist (see list_agents)", in.Handle)
		}
		ag = cur
		ag.ToolPolicy = copyPolicy(cur.ToolPolicy)
	}
	if in.Name != nil {
		ag.Name = *in.Name
	}
	if in.Instructions != nil {
		ag.SystemPrompt = *in.Instructions
	}
	if !isNew && in.Instructions != nil && strings.HasSuffix(strings.TrimSpace(*in.Instructions), "…") {
		return "", fmt.Errorf("the instructions end with \"…\": that is the shortened text from list_agents. "+
			"To keep the instructions, leave instructions out. To change them, call list_agents with handle %q for the full text", in.Handle)
	}
	if isNew || in.Instructions != nil {
		if err := service.CheckInstructions(ag.SystemPrompt); err != nil {
			return "", err
		}
	}
	if in.Model != nil {
		ag.Model = strings.TrimSpace(*in.Model)
	}
	if in.Fallbacks != nil {
		ag.Fallbacks = *in.Fallbacks
	}
	if in.UseTools != nil {
		ag.UseTools = *in.UseTools
	}
	if in.MaxSteps != nil {
		ag.MaxSteps = *in.MaxSteps
	}
	if in.MaxCostUSD != nil {
		ag.MaxCostUSD = *in.MaxCostUSD
	}
	if in.MaxMinutes != nil {
		ag.MaxMinutes = *in.MaxMinutes
	}
	if in.RepeatLimit != nil {
		ag.RepeatLimit = *in.RepeatLimit
	}
	if in.Temperature != nil {
		ag.Temperature = in.Temperature
	}
	if in.Color != nil {
		ag.Color = *in.Color
	}

	if in.Model != nil || in.Fallbacks != nil {
		if err := a.checkModels(ctx, append([]string{ag.Model}, ag.Fallbacks...)); err != nil {
			return "", err
		}
	}
	if in.Skills != nil {
		var names []string
		sks, _ := s.Skills()
		for _, sk := range sks {
			names = append(names, sk.Name)
		}
		ag.Skills = nil
		for _, k := range *in.Skills {
			real, ok := matchName(k, names)
			if !ok {
				avail := "none yet (leave skills out)"
				if len(names) > 0 {
					avail = strings.Join(names, ", ")
				}
				return "", fmt.Errorf("skill %q does not exist. Skills you can give: %s", k, avail)
			}
			ag.Skills = append(ag.Skills, real)
		}
	}
	if in.MCPTools != nil || isNew {
		var want []string
		if in.MCPTools != nil {
			want = *in.MCPTools
		}
		policy, err := mcpPolicy(a.mcpTools(ctx), ag.ToolPolicy, want)
		if err != nil {
			return "", err
		}
		ag.ToolPolicy = policy
	}

	if dry {
		return "", s.CheckAgentBy(me.Handle, ag, isNew)
	}
	saved, err := s.SaveAgentBy(me.Handle, ag, isNew)
	if err != nil {
		return "", err
	}
	verb := "Updated"
	if isNew {
		verb = "Created"
	}
	return fmt.Sprintf("%s @%s (model %s). It does not start by itself: tell the user they can try it by "+
		"mentioning it with an example task in a channel.", verb, saved.Handle, saved.Model), nil
}

// mcpPolicy sets the agent's MCP tools: the wanted ones ask first (or keep
// "run without asking" if the user already chose that), all others are
// set to never. Unknown names are an error, so the model can't invent
// tools. Built-in tools keep their settings.
func mcpPolicy(all []tools.Tool, cur map[string]string, want []string) (map[string]string, error) {
	var names []string
	for _, t := range all {
		names = append(names, t.Name)
	}
	wanted := map[string]bool{}
	for _, w := range want {
		real, ok := matchName(w, names)
		if !ok {
			return nil, fmt.Errorf("MCP tool %q does not exist. %s", w, didYouMean(w, names, 5, "Leave mcp_tools out if the agent needs none."))
		}
		wanted[real] = true
	}
	out := map[string]string{}
	for k, v := range cur {
		if strings.HasPrefix(k, "builtin__") || agent.IsServerWildcard(k) {
			out[k] = v // the user's own choices
		}
	}
	for _, t := range all {
		switch {
		case !wanted[t.Name]:
			out[t.Name] = agent.PolicyDeny
		case cur[t.Name] == agent.PolicyAuto:
			out[t.Name] = agent.PolicyAuto // the user's own choice
		default:
			out[t.Name] = agent.PolicyAsk
		}
	}
	return out, nil
}

// checkModels makes sure each model ID is in the live list (or local/).
func (a *App) checkModels(ctx context.Context, ids []string) error {
	ms, err := a.Models(ctx)
	if err != nil {
		return nil // can't check now; SaveAgent still requires a model
	}
	known := map[string]bool{}
	for _, m := range ms {
		known[m.ID] = true
	}
	var all []string
	for _, m := range ms {
		all = append(all, m.ID)
	}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !known[id] {
			return fmt.Errorf("model %q is not in the list of tool-capable models. %s", id,
				didYouMean(id, all, 3, "Copy IDs exactly from list_models."))
		}
	}
	return nil
}

func filterModels(ms []ModelOption, query string, maxPrice *float64, minContext int) []ModelOption {
	words := strings.Fields(strings.ToLower(query))
	var out []ModelOption
	for _, m := range ms {
		hay := strings.ToLower(m.ID + " " + m.Name)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if !ok || (maxPrice != nil && m.PromptPerM > *maxPrice) || (minContext > 0 && m.ContextLength < minContext) {
			continue
		}
		out = append(out, m)
	}
	// Paid models first, cheapest first; then local; free models last
	// (they are often rate-limited, HTTP 429, so they make poor defaults).
	rank := func(m ModelOption) int {
		switch {
		case llm.IsLocal(m.ID):
			return 1
		case isFree(m):
			return 2
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		return out[i].PromptPerM+out[i].CompletionPerM < out[j].PromptPerM+out[j].CompletionPerM
	})
	return out
}

// isFree: an OpenRouter model with no price (often ending in ":free").
func isFree(m ModelOption) bool {
	return !llm.IsLocal(m.ID) &&
		(strings.HasSuffix(m.ID, ":free") || (m.PromptPerM == 0 && m.CompletionPerM == 0))
}

func formatModels(ms []ModelOption, limit int) string {
	if limit <= 0 {
		limit = 25
	}
	if limit > 60 {
		limit = 60
	}
	if len(ms) == 0 {
		return "No models match. Try fewer words or a higher max_price."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d models match (paid cheapest first by input + output price, free last", len(ms))
	if len(ms) > limit {
		fmt.Fprintf(&b, ", showing %d; narrow the search for others", limit)
	}
	b.WriteString("). ID | name | $ per million tokens in / out | context\n")
	for i, m := range ms {
		if i == limit {
			break
		}
		price := fmt.Sprintf("$%.2f / $%.2f", m.PromptPerM, m.CompletionPerM)
		if llm.IsLocal(m.ID) {
			price = "local (no API cost)"
		} else if llm.IsClaude(m.ID) {
			price += " (the user's Anthropic key)"
		} else if isFree(m) {
			price = "free (often rate-limited: HTTP 429; avoid unless the user asks)"
		}
		ctxLen := "?"
		if m.ContextLength > 0 {
			ctxLen = fmt.Sprintf("%dk", m.ContextLength/1000)
		}
		fmt.Fprintf(&b, "%s | %s | %s | %s\n", m.ID, m.Name, price, ctxLen)
	}
	return b.String()
}

func copyPolicy(p map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range p {
		out[k] = v
	}
	return out
}

// oneLine squeezes whitespace and cuts s to n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// norm keeps only lowercase letters and digits: "z.ai/GLM-5.2" and
// "z-ai/glm-5.2" are the same.
func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// matchName finds name in names exactly, or else by norm when that gives
// exactly one (so a different case or "-" for "." still works).
func matchName(name string, names []string) (string, bool) {
	name = strings.TrimSpace(name)
	var hit []string
	for _, n := range names {
		if n == name {
			return n, true
		}
		if norm(n) == norm(name) && norm(name) != "" {
			hit = append(hit, n)
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return "", false
}

// didYouMean suggests the n names closest to name (edit distance after
// norm), or says what to do when the list is empty.
func didYouMean(name string, names []string, n int, hint string) string {
	if len(names) == 0 {
		return hint
	}
	type cand struct {
		name string
		d    int
	}
	key := norm(name)
	cs := make([]cand, 0, len(names))
	for _, x := range names {
		cs = append(cs, cand{x, editDistance(key, norm(x))})
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].d < cs[j].d })
	var out []string
	for i := 0; i < n && i < len(cs); i++ {
		out = append(out, cs[i].name)
	}
	return "Did you mean: " + strings.Join(out, ", ") + "? " + hint
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
