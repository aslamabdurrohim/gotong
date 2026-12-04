package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvAgents is emitted with the full agent list after any change.
const EvAgents = "chat:agents"

var handleRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// SaveAgent creates (isNew) or updates an agent. The handle cannot change
// after creation, because messages and DMs refer to it.
func (s *Service) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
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
	case a.MaxSteps < 0 || a.MaxSteps > 30:
		return a, errors.New("max steps must be between 1 and 30 (0 uses the default of 8)")
	case a.Temperature != nil && (*a.Temperature < 0 || *a.Temperature > 2):
		return a, errors.New("temperature must be between 0 and 2")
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
					changed = append(changed, fmt.Sprintf("routine %q is paused (pick another agent to turn it back on)", r.Name))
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
