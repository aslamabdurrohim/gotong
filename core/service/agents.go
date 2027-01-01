package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvAgents is emitted with the full agent list after any change.
const EvAgents = "chat:agents"

var handleRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// SaveAgent creates (isNew) or updates an agent. The handle cannot change
// after creation, because messages and DMs refer to it.
func (s *Service) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
	a, err := validateAgent(a)
	if err != nil {
		return a, err
	}
	return s.saveValid(a, isNew)
}

// validateAgent tidies and checks an agent's fields.
func validateAgent(a agent.Agent) (agent.Agent, error) {
	a.Handle = normalizeHandle(a.Handle)
	a.Name = strings.TrimSpace(a.Name)
	a.Model = strings.TrimSpace(a.Model)
	a.SystemPrompt = strings.TrimSpace(a.SystemPrompt)
	switch {
	case !handleRE.MatchString(a.Handle):
		return a, errors.New("handle: use 1–32 lowercase letters, digits, - or _ (it starts with a letter or digit)")
	case a.Handle == "you" || a.Handle == "gotong":
		return a, fmt.Errorf("handle: @%s is reserved", a.Handle)
	case a.Model == "":
		return a, errors.New("model is required (an OpenRouter model ID such as openai/gpt-4o-mini)")
	case a.MaxSteps < 0 || a.MaxSteps > agent.MaxMaxSteps:
		return a, fmt.Errorf("max steps must be between 1 and %d (0 uses the default of %d)", agent.MaxMaxSteps, agent.DefaultMaxSteps)
	case a.MaxCostUSD < 0 || a.MaxCostUSD > 100:
		return a, errors.New("cost limit per reply must be between $0 and $100 (0 = no limit)")
	case a.MaxMinutes < 0 || a.MaxMinutes > 24*60:
		return a, errors.New("time limit per reply must be between 0 and 1440 minutes (0 = no limit)")
	case a.RepeatLimit < -1 || a.RepeatLimit > 20:
		return a, errors.New("repeat limit must be between 2 and 20 (0 = default of 3, -1 = off)")
	case a.RepeatLimit == 1:
		return a, errors.New("repeat limit must be at least 2 (or -1 for off)")
	case a.Temperature != nil && (*a.Temperature < 0 || *a.Temperature > 2):
		return a, errors.New("temperature must be between 0 and 2")
	case !llm.ValidThinking(a.Thinking):
		return a, fmt.Errorf("thinking: use off, %s", strings.Join(llm.ThinkingLevels, ", "))
	case !agent.ValidAccess(a.Access):
		return a, errors.New(`permission level: use "ask" (ask first), "" (standard) or "full" (full access)`)
	}
	a.HandOff = normalizeHandle(a.HandOff)
	switch {
	case a.HandOff == a.Handle && a.HandOff != "":
		return a, errors.New("hand off: an agent can't hand off to itself")
	case a.HandOff == "you" || a.HandOff == "gotong":
		return a, fmt.Errorf("hand off: @%s is not an agent", a.HandOff)
	}
	if a.Name == "" {
		a.Name = a.Handle
	}
	if a.ID == "" {
		a.ID = a.Handle
	}
	if a.Color != "" && !agent.ValidColor(a.Color) {
		return a, fmt.Errorf("color must be one of: %s", strings.Join(agent.Colors, ", "))
	}
	for tool, p := range a.ToolPolicy {
		if p != agent.PolicyAuto && p != agent.PolicyAsk && p != agent.PolicyDeny {
			return a, fmt.Errorf("tool %s: policy must be auto, ask or deny", tool)
		}
	}
	return a, nil
}

func (s *Service) saveValid(a agent.Agent, isNew bool) (agent.Agent, error) {
	s.mu.Lock()
	old, exists := s.agents[a.Handle]
	if a.Color == "" {
		if exists && old.Color != "" {
			a.Color = old.Color
		} else {
			a.Color = agent.PickColor(s.usedColorsLocked(""))
		}
	}
	s.mu.Unlock()
	if isNew && exists {
		return a, fmt.Errorf("@%s already exists", a.Handle)
	}
	if !isNew && !exists {
		return a, fmt.Errorf("@%s does not exist", a.Handle)
	}

	ctx := context.Background()
	if err := s.st.SaveAgent(ctx, a); err != nil {
		return a, err
	}
	s.mu.Lock()
	s.agents[a.Handle] = a
	if !exists {
		s.order = append(s.order, a.Handle)
	}
	s.mu.Unlock()

	if !exists { // every agent gets a DM
		if _, err := s.st.GetChannel(ctx, dmID(a.Handle)); errors.Is(err, store.ErrNotFound) {
			c := Channel{ID: dmID(a.Handle), Kind: store.KindDM, Name: a.Handle, DMAgent: a.Handle, CreatedAt: time.Now()}
			if err := s.st.CreateChannel(ctx, c); err == nil {
				s.emit.Emit(EvChannel, c)
			}
		}
	}
	s.emit.Emit(EvAgents, s.Agents())
	return a, nil
}

// DeleteAgent removes an agent. Its old messages stay; its DM is hidden.
func (s *Service) DeleteAgent(handle string) error {
	handle = normalizeHandle(handle)
	s.mu.Lock()
	_, ok := s.agents[handle]
	last := len(s.order) == 1
	s.mu.Unlock()
	switch {
	case !ok:
		return fmt.Errorf("@%s does not exist", handle)
	case last:
		return errors.New("keep at least one agent")
	}
	if err := s.st.DeleteAgent(context.Background(), handle); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.agents, handle)
	for i, h := range s.order {
		if h == handle {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
	s.emit.Emit(EvAgents, s.Agents())
	s.removeFromChannels(handle)
	s.cleanUpAfterAgent(handle)
	return nil
}

// cleanUpAfterAgent removes a deleted agent from channels (as the default
// agent) and pauses its routines, so nothing silently answers in its place.
// It tells the user what changed with a notice in #main.
func (s *Service) cleanUpAfterAgent(handle string) {
	ctx := context.Background()
	var changed []string
	if chs, err := s.st.ListChannels(ctx); err == nil {
		for _, c := range chs {
			if c.Kind == store.KindChannel && c.DefaultAgent == handle {
				if s.st.SetDefaultAgent(ctx, c.ID, "") == nil {
					changed = append(changed, "#"+c.Name+" has no default agent now (@mention someone there)")
				}
			}
		}
	}
	s.routineMu.Lock()
	if rs, err := s.st.ListRoutines(ctx); err == nil {
		for _, r := range rs {
			if r.Agent == handle && r.Enabled {
				r.Enabled = false
				if s.st.SaveRoutine(ctx, r) == nil {
					changed = append(changed, fmt.Sprintf("scheduled task %q is paused (pick another agent to turn it back on)", r.Name))
				}
			}
		}
	}
	s.routineMu.Unlock()
	if len(changed) == 0 {
		return
	}
	s.emitRoutines()
	if main, err := s.st.GetChannel(ctx, MainChannelID); err == nil {
		s.notice(main, "", fmt.Sprintf("@%s was deleted: %s.", handle, strings.Join(changed, "; ")))
	}
}

// Agent returns one agent by handle.
func (s *Service) Agent(handle string) (agent.Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[handle]
	return a, ok
}

// usedColorsLocked lists the colors of all agents except skip. s.mu held.
func (s *Service) usedColorsLocked(skip string) []string {
	var used []string
	for h, a := range s.agents {
		if h != skip && a.Color != "" {
			used = append(used, a.Color)
		}
	}
	return used
}

// SaveAgentBy creates or updates an agent on behalf of another agent (the
// builder tools; the user has already approved the change on a card). It
// adds rules that hold whatever the model asks for:
//   - the builder must still be allowed to build agents;
//   - an agent cannot change itself;
//   - only the user turns on "Can build agents" or the builder tools;
//   - tools from MCP servers can be set to ask or never, not to run
//     without asking (a setting the user made earlier is kept).
func (s *Service) SaveAgentBy(by string, a agent.Agent, isNew bool) (agent.Agent, error) {
	a, err := s.prepareAgentBy(by, a, isNew)
	if err != nil {
		return a, err
	}
	saved, err := s.SaveAgent(a, isNew)
	if err == nil {
		s.mu.Lock()
		if !contains(s.built[normalizeHandle(by)], saved.Handle) {
			s.built[normalizeHandle(by)] = append(s.built[normalizeHandle(by)], saved.Handle)
		}
		s.mu.Unlock()
	}
	return saved, err
}

// CheckAgentBy runs SaveAgentBy's rules and SaveAgent's checks without
// saving (before the approval card).
func (s *Service) CheckAgentBy(by string, a agent.Agent, isNew bool) error {
	a, err := s.prepareAgentBy(by, a, isNew)
	if err != nil {
		return err
	}
	_, err = validateAgent(a)
	return err
}

func (s *Service) prepareAgentBy(by string, a agent.Agent, isNew bool) (agent.Agent, error) {
	by = normalizeHandle(by)
	a.Handle = normalizeHandle(a.Handle)
	s.mu.Lock()
	builder, okBuilder := s.agents[by]
	old, exists := s.agents[a.Handle]
	s.mu.Unlock()
	switch {
	case !okBuilder || !builder.CanBuildAgents:
		return a, fmt.Errorf("@%s is not allowed to build agents", by)
	case a.Handle == by:
		return a, errors.New("an agent cannot change its own settings; ask the user to do it in the agent editor")
	case isNew && exists:
		return a, fmt.Errorf("@%s already exists; pick another handle or update it", a.Handle)
	case !isNew && !exists:
		return a, fmt.Errorf("@%s does not exist", a.Handle)
	}

	policy := map[string]string{}
	for tool, p := range a.ToolPolicy {
		if agent.IsBuilderTool(tool) {
			continue // only the user changes these
		}
		if p == agent.PolicyAuto && !strings.HasPrefix(tool, "builtin__") && old.OwnPolicy(tool) != agent.PolicyAuto {
			return a, fmt.Errorf("tool %s: only the user can let an agent run MCP tools without asking; use \"ask\" or \"deny\"", tool)
		}
		policy[tool] = p
	}
	// The permission level: an agent may make another agent ask first,
	// never give it more freedom (only the user does that).
	wantAsk := a.Access == agent.AccessAsk
	a.Access = agent.AccessStandard
	a.CanBuildAgents = false
	if exists {
		a.ID = old.ID
		a.Access = old.Access
		a.CanBuildAgents = old.CanBuildAgents
		for tool, p := range old.ToolPolicy {
			if agent.IsBuilderTool(tool) {
				policy[tool] = p
			}
		}
	} else {
		a.ID = ""
	}
	if wantAsk {
		a.Access = agent.AccessAsk
	}
	a.ToolPolicy = policy
	if len(a.ToolPolicy) == 0 {
		a.ToolPolicy = nil
	}
	return a, nil
}

// LimitNewServer gives a newly added MCP server's tools only to the agent
// keep (normally @assistant): every other agent gets "<server>__*" = deny
// (its tools are not offered at all), unless it already has a setting for
// that server. You give the server to another agent by ticking it in that
// agent's editor. Like a new app on a shared computer: only the owner's
// account gets it until you add it for others.
func (s *Service) LimitNewServer(server, keep string) error {
	wild := server + "__*"
	for _, a := range s.Agents() {
		if a.Handle == keep {
			continue
		}
		if _, set := a.ToolPolicy[wild]; set {
			continue
		}
		p := make(map[string]string, len(a.ToolPolicy)+1)
		for k, v := range a.ToolPolicy {
			p[k] = v
		}
		p[wild] = agent.PolicyDeny
		a.ToolPolicy = p
		if _, err := s.SaveAgent(a, false); err != nil {
			return fmt.Errorf("@%s: %w", a.Handle, err)
		}
	}
	return nil
}
