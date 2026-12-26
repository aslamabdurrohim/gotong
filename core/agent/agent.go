// Package agent runs the agent loop: call the model, run the tools it asks
// for, feed the results back, and repeat until it gives a final answer.
//
// Analogy: a chef working through one order ticket. Cook (call the model);
// if the recipe needs something from the pantry (a tool call), fetch it and
// keep cooking; plate the dish when nothing else is needed; give up after
// MaxSteps trips to the pantry.
package agent

import (
	"strings"
)

// Agent is the definition of one bot: its job, its brain, its limits.
type Agent struct {
	ID           string   `json:"id"`
	Handle       string   `json:"handle"` // used in @mentions, without "@"
	Name         string   `json:"name"`
	SystemPrompt string   `json:"systemPrompt"`
	Model        string   `json:"model"` // OpenRouter model ID
	Temperature  *float64 `json:"temperature,omitempty"`
	MaxSteps     int      `json:"maxSteps,omitempty"` // model calls per turn; default 8, at most 50
	// MaxCostUSD and MaxMinutes limit one reply (0 = no limit). Time spent
	// waiting for the user (approval cards) does not count.
	MaxCostUSD float64 `json:"maxCostUsd,omitempty"`
	MaxMinutes float64 `json:"maxMinutes,omitempty"`
	// RepeatLimit: a tool call that gives the same result for the same
	// input this many times gets a note; two more and the reply stops.
	// 0 = 3, negative = off.
	RepeatLimit int  `json:"repeatLimit,omitempty"`
	UseTools    bool `json:"useTools"`
	// Fallbacks are tried in order when Model fails (OpenRouter routing).
	Fallbacks []string `json:"fallbacks,omitempty"`
	// ToolPolicy maps a tool name to PolicyAuto, PolicyAsk or PolicyDeny.
	// A key "<server>__*" sets every tool of that MCP server that has no
	// entry of its own, including tools the server adds later. Tools not
	// covered use DefaultPolicy.
	ToolPolicy map[string]string `json:"toolPolicy,omitempty"`
	// Access is the agent's permission level: AccessAsk, AccessStandard
	// ("", ToolPolicy and DefaultPolicy decide) or AccessFull. It decides
	// whether a tool asks first; whether the agent has a tool at all stays
	// with ToolPolicy (deny). Only the user sets AccessFull (agent editor):
	// agents and team files cannot.
	Access string `json:"access,omitempty"`

	// Skills are the names of skills this agent may load (see use_skill).
	Skills []string `json:"skills,omitempty"`

	// Color of the agent's bot icon, one of Colors. New agents get the
	// least used color.
	Color string `json:"color,omitempty"`

	// CanBuildAgents gives the agent the builder tools (BuilderTools): it
	// can look up models, agents and tools, and create or change other
	// agents after the user approves each change. Only the user can turn
	// this on (agent editor); agents and team files cannot.
	CanBuildAgents bool `json:"canBuildAgents,omitempty"`

	// SkipAboutMe keeps the user's About me text out of this agent's
	// instructions, and takes away update_about_me. Off (the default):
	// the agent reads it.
	SkipAboutMe bool `json:"skipAboutMe,omitempty"`

	// AllTools sends every tool on every step. Off (the default), large
	// groups (each MCP server, the agent-builder tools) wait until the
	// model loads them with load_tools, so each step sends fewer tokens.
	AllTools bool `json:"allTools,omitempty"`

	// Thinking asks a model that can think (Claude, Gemini 2.5, GPT-5,
	// DeepSeek R1 …) to think before each answer: "low", "medium" or
	// "high" (llm.ThinkingLevels); "" = off (the model's default). Thinking
	// is paid as output tokens. Models that can't think ignore it.
	Thinking string `json:"thinking,omitempty"`

	// HandOff is the agent that continues when this one is done: in a
	// channel, a finished reply that mentions no agent and doesn't ask
	// @you goes on to this agent in the same thread (a pipeline like
	// writer → reviewer). The team's hop and cost limits still apply.
	HandOff string `json:"handOff,omitempty"`
}

// CheckError is returned by Hooks.Approve when a tool call was checked and
// refused before the user was asked (for example an unknown model ID in
// create_agent). The model sees the message and can fix its call.
type CheckError struct{ Err error }

func (e *CheckError) Error() string { return e.Err.Error() }

func (e *CheckError) Unwrap() error { return e.Err }

// Builder tools: given only to agents with CanBuildAgents.
const (
	ToolDesignGuide = "builtin__agent_design_guide"
	ToolListModels  = "builtin__list_models"
	ToolListAgents  = "builtin__list_agents"
	ToolListTools   = "builtin__list_tools"
	ToolCreateAgent = "builtin__create_agent"
	ToolUpdateAgent = "builtin__update_agent"

	ToolListSkills    = "builtin__list_skills"
	ToolCreateSkill   = "builtin__create_skill"
	ToolUpdateSkill   = "builtin__update_skill"
	ToolListRoutines  = "builtin__list_routines"
	ToolCreateRoutine = "builtin__create_routine"
	ToolUpdateRoutine = "builtin__update_routine"

	// Doctor tools: find what is wrong with Gotong (read only) and make
	// one named repair (always asks, backs up first).
	ToolDiagnose = "builtin__diagnose"
	ToolFixIssue = "builtin__fix_issue"

	// ToolInstallSkills installs skills from a GitHub repo (always asks).
	ToolInstallSkills = "builtin__install_skills"
)

// ToolUpdateAboutMe changes the user's About me text. Every agent that
// reads About me has it, and it always asks.
const ToolUpdateAboutMe = "builtin__update_about_me"

// BuilderTools are the tools that need CanBuildAgents.
var BuilderTools = []string{ToolDesignGuide, ToolListModels, ToolListAgents, ToolListTools, ToolCreateAgent, ToolUpdateAgent,
	ToolListSkills, ToolCreateSkill, ToolUpdateSkill, ToolListRoutines, ToolCreateRoutine, ToolUpdateRoutine,
	ToolDiagnose, ToolFixIssue, ToolInstallSkills}

// IsBuilderTool reports whether tool is one of BuilderTools.
func IsBuilderTool(tool string) bool {
	for _, t := range BuilderTools {
		if t == tool {
			return true
		}
	}
	return false
}

// AlwaysAsk reports whether a tool asks the user every time, whatever the
// agent's tool policy says ("Always allow" is not saved for it): tools
// that change agents, skills, routines or Gotong's own files (fix_issue).
func AlwaysAsk(tool string) bool {
	switch tool {
	case ToolCreateAgent, ToolUpdateAgent, ToolCreateSkill, ToolUpdateSkill, ToolCreateRoutine, ToolUpdateRoutine, ToolFixIssue, ToolInstallSkills,
		ToolUpdateAboutMe:
		return true
	}
	return false
}

// Colors are the bot icon colors, in the order new agents get them.
var Colors = []string{"blue", "green", "amber", "pink", "teal", "orange", "purple", "red", "sky", "lime"}

// ValidColor reports whether c is one of Colors.
func ValidColor(c string) bool {
	for _, x := range Colors {
		if x == c {
			return true
		}
	}
	return false
}

// PickColor returns the color used least in used (ties go to the earlier
// color in Colors).
func PickColor(used []string) string {
	count := map[string]int{}
	for _, c := range used {
		count[c]++
	}
	best := Colors[0]
	for _, c := range Colors {
		if count[c] < count[best] {
			best = c
		}
	}
	return best
}

// Permission levels (Agent.Access): one simple choice per agent.
const (
	AccessAsk      = "ask"  // every tool asks before it runs
	AccessStandard = ""     // safe tools run, the rest ask (DefaultPolicy), and per-tool settings
	AccessFull     = "full" // every tool runs without asking (AlwaysAsk tools still ask)
)

// ValidAccess reports whether s is a permission level.
func ValidAccess(s string) bool {
	return s == AccessAsk || s == AccessStandard || s == AccessFull
}

// Tool policies: what happens when the agent wants to call a tool.
const (
	PolicyAuto = "auto" // run without asking
	PolicyAsk  = "ask"  // show an approval card and wait for the user
	PolicyDeny = "deny" // never run; the tool is not even offered to the model
)

// askFirstBuiltins are built-in tools that ask before they run unless the
// user chose otherwise (Always allow, or a policy on the agent):
//   - run_go builds and runs code the agent may have written (go test runs
//     test files, TestMain, init), and claude_code hands a job to Claude
//     Code. Both can run code on the server.
//   - write_file, edit_file and delete_file change the task's files, which
//     run_go and Claude Code then run.
//   - start_preview runs the project's commands, like run_go.
//   - remember saves a note that goes into every later run, so one bad web
//     page could leave a lasting instruction (you see the note on the card).
var askFirstBuiltins = map[string]bool{
	"builtin__run_go":      true,
	"builtin__claude_code": true,
	"builtin__codex":       true, // the other coding agents, like claude_code
	"builtin__copilot":     true,
	"builtin__antigravity": true,
	"builtin__grok":        true,
	"builtin__opencode":    true,
	"builtin__write_file":  true,
	"builtin__edit_file":   true,
	"builtin__delete_file": true,
	"builtin__remember":    true,
	// start_preview runs the project's own commands (npm ci, a dev server).
	"builtin__start_preview": true,
	// post_to_channel speaks in another channel for the agent.
	"builtin__post_to_channel": true,
}

// DefaultPolicy is used for tools an agent has no explicit policy for:
// Gotong's own built-in tools run automatically, except the ones that can
// run code, change files or save memory (askFirstBuiltins); tools from MCP
// servers can act on the outside world, so they ask first.
func DefaultPolicy(tool string) string {
	if askFirstBuiltins[tool] {
		return PolicyAsk
	}
	if strings.HasPrefix(tool, "builtin__") {
		return PolicyAuto
	}
	return PolicyAsk
}

// models returns the model list for OpenRouter fallbacks (nil if none).
func (a Agent) models() []string {
	if len(a.Fallbacks) == 0 {
		return nil
	}
	out := []string{a.Model}
	for _, m := range a.Fallbacks {
		if m = strings.TrimSpace(m); m != "" && m != a.Model {
			out = append(out, m)
		}
	}
	if len(out) == 1 {
		return nil
	}
	return out
}

// PolicyFor returns the effective policy for a tool.
func (a Agent) PolicyFor(tool string) string {
	if tool == ToolUpdateAboutMe { // the "Reads About me" switch, then always ask
		if a.SkipAboutMe || a.ToolPolicy[tool] == PolicyDeny {
			return PolicyDeny
		}
		return PolicyAsk
	}
	if IsBuilderTool(tool) {
		switch {
		case !a.CanBuildAgents || a.ToolPolicy[tool] == PolicyDeny:
			return PolicyDeny // not offered at all
		case AlwaysAsk(tool):
			return PolicyAsk
		}
		return PolicyAuto // looking things up is harmless
	}
	p := a.OwnPolicy(tool)
	if p == PolicyDeny {
		return p // a tool that is off stays off at every level
	}
	switch a.Access {
	case AccessAsk:
		return PolicyAsk
	case AccessFull:
		if AlwaysAsk(tool) {
			return PolicyAsk // changes agents, skills, scheduled tasks or Gotong itself: always your call
		}
		return PolicyAuto
	}
	return p
}

// OwnPolicy is the tool's own setting, without the permission level:
// ToolPolicy, its server's "<server>__*" entry, or DefaultPolicy.
func (a Agent) OwnPolicy(tool string) string {
	switch p := a.ToolPolicy[tool]; p {
	case PolicyAuto, PolicyAsk, PolicyDeny:
		return p
	}
	if w := ServerWildcard(tool); w != "" {
		switch p := a.ToolPolicy[w]; p {
		case PolicyAuto, PolicyAsk, PolicyDeny:
			return p
		}
	}
	return DefaultPolicy(tool)
}

// ServerWildcard is the policy key for "every tool of this MCP server that
// has no setting of its own" ("tasks__*" for "tasks__add_task"), so tools a
// server adds later get the setting the user chose for that server. "" for
// built-in tools and for keys that are wildcards already.
func ServerWildcard(tool string) string {
	i := strings.Index(tool, "__")
	if i <= 0 || strings.HasPrefix(tool, "builtin__") || strings.HasSuffix(tool, "__*") {
		return ""
	}
	return tool[:i] + "__*"
}

// IsServerWildcard reports whether a policy key is a server wildcard.
func IsServerWildcard(key string) bool {
	return strings.HasSuffix(key, "__*") && !strings.HasPrefix(key, "builtin__")
}

// wrapUpPrompt is sent after the last allowed step.
const wrapUpPrompt = "You have reached a limit for this message and cannot call tools now. " +
	"In a few lines, say what you finished, what is not done yet, and what should happen next " +
	"(mention the teammate who should continue, if any)."

// wrapUpRetryPrompt is sent when the first summary was a tool call.
const wrapUpRetryPrompt = "Tools are off now: nothing you write as a tool call will run. " +
	"Write only plain sentences: what is done, what is left, and who should continue."
