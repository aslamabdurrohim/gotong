package service

import (
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// builderHint tells an agent with "Can build agents" that it has the
// builder tools. The full guide is loaded on demand (agent_design_guide),
// so ordinary messages don't pay for it. In a channel, the agent is told
// to recommend its DM first.
func builderHint(a agent.Agent, isDM bool) string {
	if !a.UseTools || a.PolicyFor(agent.ToolCreateAgent) == agent.PolicyDeny {
		return ""
	}
	hint := "\n\nYou can build agents for the user: when they want a new agent, or want to change one, " +
		"first load the agent_design_guide tool and follow it."
	if !isDM {
		hint += " When you receive an agent-building request in a channel, first recommend in one short line " +
			"to continue in your DM — agent changes are easier to follow there and keep the channel for the team's work. " +
			"If the user insists (e.g. says 'do it here anyway'), proceed in the channel."
	}
	return hint + " Every create or update is shown to the user for approval."
}

// DesignGuide is what agent_design_guide returns: how to interview the
// user, write instructions and pick a model.
const DesignGuide = `# Agent design guide

Goal: help the user get a working agent, even if they don't know how to write instructions or choose a model.

## 1. Ask first (one short message, at most 5 questions)
- What is the agent's job? Ask for one real example task.
- Who reads its answers, and in what tone and language?
- Does it need tools? (web search, reading pages, files, code, the user's MCP servers)
- Budget: cheap, balanced, or best quality?
- A handle (short name for @mentions). Suggest one.
If the user already answered some of these, don't ask again. If they say "you decide", decide and say what you chose.

## 2. Look before you write
- list_agents: avoid a duplicate; maybe an existing agent should be updated instead.
- Changing an agent: send only the fields that change (a model change needs only handle and model). To change its instructions, call list_agents with its handle first and edit the full text; the list without handle shows only the start.
- list_tools: only use tools and skills that really exist.
- list_models: pick from the live list. Never invent a model ID.
- Copy model IDs, MCP tool names and skill names exactly as listed (character by character: "z-ai/glm-5.2" is not "z.ai/glm-5.2"). If a call is refused, use one of the names it suggests.
- Skills and MCP tools are optional: leave them out unless one listed fits the job.

## 3. Write the instructions (the system prompt)
Use this order, in plain words, usually 10-30 lines:
1. Role: "You are @handle, a ... for the user."
2. Job: what it does, with the example task.
3. Rules: what it must and must not do; when to keep answers short.
4. Tools: when to use each tool it has, and when not to.
5. When to ask the user: "If you need a decision, information or an action from the user, mention @you."
6. Answer format: length, lists or prose, language.
Don't paste the whole conversation into the instructions. Don't promise things the agent can't do.

## 4. Choose the model
- Give 2-3 options from list_models: cheap, balanced, strong. Show the ID and the price per million tokens (in/out), and one short reason each.
- Agents that use tools need a model that supports tools (list_models only returns those).
- Don't choose free models (":free", price $0) unless the user asks for free: they are often rate-limited (HTTP 429) and then the agent fails. A cheap paid model costs very little.
- Add one backup model (fallbacks) from another provider, so the agent still works when the main one is busy.
- list_models' query matches model names (claude, gemini, deepseek, gpt, qwen...), not words like "cheap" or "fast"; use max_price for cheap.
- Long documents or long channels need a large context.
- Your knowledge of models may be old: say so when you are not sure about a model's quality, and suggest a test run.
- Recommend one, and let the user choose.

## 5. Tools and safety
- Give only the tools the job needs (mcp_tools). Other MCP tools are set to "never" for this agent.
- MCP tools always ask the user before they run; only the user can change that.
- You cannot change yourself, and you cannot give another agent the right to build agents.
- Limits for one reply: max_steps (default 8), max_cost_usd and max_minutes (0 = no limit), repeat_limit (same tool call with the same result; default 3, -1 = off). Agents that work long (coding, research) need more steps, e.g. 20-30; if the user worries about cost, suggest a cost limit. The agent is told its limits and can be continued after one.

## 6. Create, then test
- Call create_agent (or update_agent). The user sees a preview card and approves, edits or denies it.
- If the user denies, ask what to change; don't send the same thing again.
- After it is created, offer a test run: the user mentions the new agent with the example task in a channel, then checks the answer and the cost. Mentioning it in your own reply does not start it.
`

// MinInstructions is the shortest system prompt the builder may write. Weak
// models tend to write one line ("Review Go code."), which makes a weak
// agent; the refusal sends them back to the guide.
const MinInstructions = 150

// CheckInstructions refuses instructions that are too short to follow the
// design guide.
func CheckInstructions(text string) error {
	if n := len([]rune(strings.TrimSpace(text))); n < MinInstructions {
		return fmt.Errorf("the instructions are too short (%d characters, at least %d). "+
			"Write them as the design guide says (section 3): role (\"You are @handle, ...\"), job with the example task, "+
			"rules (must / must not), when to use its tools, when to ask the user (mention @you), and the answer format "+
			"(length, language). Usually 10-30 lines", n, MinInstructions)
	}
	return nil
}
