package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Agents are members of channels, as people are in Slack. Only members
// answer in a channel; mentioning an agent that is not in it posts a notice
// with "Add to channel" instead of starting it.
//
//   - #main: every agent, always.
//   - a DM: its agent only.
//   - another channel: its default agent plus the agents in Members.

// isMember reports whether an agent may answer in ch.
func isMember(ch Channel, handle string) bool {
	switch {
	case ch.Kind == store.KindDM:
		return handle == ch.DMAgent
	case ch.ID == MainChannelID:
		return true
	}
	return handle == ch.DefaultAgent || slices.Contains(ch.Members, handle)
}

// membersLocked returns ch's members that exist, in the agents' order.
// Caller holds s.mu.
func (s *Service) membersLocked(ch Channel) []string {
	out := []string{}
	for _, h := range s.order {
		if isMember(ch, h) {
			out = append(out, h)
		}
	}
	return out
}

// ChannelMembers returns the agents in a channel, in the agents' order.
func (s *Service) ChannelMembers(channelID string) ([]string, error) {
	ch, err := s.st.GetChannel(context.Background(), channelID)
	if err != nil {
		return nil, fmt.Errorf("channel %q: %w", channelID, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.membersLocked(ch), nil
}

// memberNow reports whether an agent is in a channel now (the channel a
// chain started with may have changed since).
func (s *Service) memberNow(ch Channel, handle string) bool {
	if ch.Kind != store.KindChannel || ch.ID == MainChannelID {
		return isMember(ch, handle)
	}
	if fresh, err := s.st.GetChannel(context.Background(), ch.ID); err == nil {
		ch = fresh
	}
	return isMember(ch, handle)
}

// membersMu keeps two changes to one channel's members from losing one.
var membersMu sync.Mutex

// AddChannelMembers adds agents to a channel. In #main every agent is a
// member already.
func (s *Service) AddChannelMembers(channelID string, handles ...string) (Channel, error) {
	membersMu.Lock()
	defer membersMu.Unlock()
	ch, err := s.st.GetChannel(context.Background(), channelID)
	if err != nil {
		return Channel{}, fmt.Errorf("channel %q: %w", channelID, err)
	}
	if ch.Kind != store.KindChannel {
		return Channel{}, errors.New("a DM is with one agent: it has no members to add")
	}
	if ch.ID == MainChannelID {
		return ch, nil
	}
	members := slices.Clone(ch.Members)
	s.mu.Lock()
	for _, h := range handles {
		h = normalizeHandle(h)
		if _, ok := s.agents[h]; !ok {
			s.mu.Unlock()
			return Channel{}, fmt.Errorf("@%s does not exist", h)
		}
		if !slices.Contains(members, h) {
			members = append(members, h)
		}
	}
	s.mu.Unlock()
	if len(members) == len(ch.Members) {
		return ch, nil
	}
	if err := s.st.SetChannelMembers(context.Background(), ch.ID, members); err != nil {
		return Channel{}, err
	}
	ch.Members = members
	s.emit.Emit(EvChannelUpdate, ch)
	return ch, nil
}

// RemoveChannelMember takes an agent out of a channel. Its messages stay;
// a reply it is writing finishes.
func (s *Service) RemoveChannelMember(channelID, handle string) (Channel, error) {
	membersMu.Lock()
	defer membersMu.Unlock()
	handle = normalizeHandle(handle)
	ch, err := s.st.GetChannel(context.Background(), channelID)
	switch {
	case err != nil:
		return Channel{}, fmt.Errorf("channel %q: %w", channelID, err)
	case ch.Kind != store.KindChannel:
		return Channel{}, errors.New("a DM is with one agent: it has no members to remove")
	case ch.ID == MainChannelID:
		return Channel{}, errors.New("every agent is in #main")
	case handle == ch.DefaultAgent:
		return Channel{}, fmt.Errorf("@%s answers in #%s when nobody is mentioned, so it stays a member", handle, ch.Name)
	case !slices.Contains(ch.Members, handle):
		return ch, nil
	}
	members := slices.DeleteFunc(slices.Clone(ch.Members), func(h string) bool { return h == handle })
	if err := s.st.SetChannelMembers(context.Background(), ch.ID, members); err != nil {
		return Channel{}, err
	}
	ch.Members = members
	s.emit.Emit(EvChannelUpdate, ch)
	return ch, nil
}

// removeFromChannels takes a deleted agent out of every channel, so a new
// agent with the same name doesn't inherit its places.
func (s *Service) removeFromChannels(handle string) {
	membersMu.Lock()
	defer membersMu.Unlock()
	chs, err := s.st.ListChannels(context.Background())
	if err != nil {
		return
	}
	for _, c := range chs {
		if c.Kind != store.KindChannel || !slices.Contains(c.Members, handle) {
			continue
		}
		c.Members = slices.DeleteFunc(slices.Clone(c.Members), func(h string) bool { return h == handle })
		if s.st.SetChannelMembers(context.Background(), c.ID, c.Members) == nil {
			s.emit.Emit(EvChannelUpdate, c)
		}
	}
}

// splitMembers splits handles into the agents in ch and the others.
func splitMembers(ch Channel, handles []string) (in, out []string) {
	for _, h := range handles {
		if isMember(ch, h) {
			in = append(in, h)
		} else {
			out = append(out, h)
		}
	}
	return in, out
}

func atNames(handles []string) string {
	names := make([]string, len(handles))
	for i, h := range handles {
		names[i] = "@" + h
	}
	return strings.Join(names, ", ")
}

// noticeNotMember posts Gotong's notice that agents were mentioned in a
// channel they are not in. by is the agent that mentioned them ("" = you).
// The text is for Telegram and older apps; the app shows Add to channel.
func (s *Service) noticeNotMember(ch Channel, threadRootID, by string, agents []string) {
	verb := "is"
	if len(agents) > 1 {
		verb = "are"
	}
	text := fmt.Sprintf("%s %s not in #%s, so they did not answer. Add them to the channel (channel settings → Members) and mention them again.",
		atNames(agents), verb, ch.Name)
	if by != "" {
		text = fmt.Sprintf("@%s asked %s, but %s %s not in #%s. Add them to the channel (channel settings → Members) to let them answer.",
			by, atNames(agents), atNames(agents), verb, ch.Name)
	}
	m := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: "system", Author: "gotong", Text: text, Status: "done", CreatedAt: time.Now(),
		NotMember: &store.NotMember{Agents: agents, By: by},
	}
	if err := s.st.AddMessage(context.Background(), m); err != nil {
		m.Text += " (not saved: " + err.Error() + ")"
	}
	s.emit.Emit(EvNotice, m)
}

// AnswerNotMember answers a "not in this channel" notice. With add the
// agents join the channel and answer in that conversation.
func (s *Service) AnswerNotMember(messageID string, add bool) error {
	ctx := context.Background()
	m, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return fmt.Errorf("notice %q: %w", messageID, err)
	}
	if m.NotMember == nil {
		return errors.New("that message doesn't ask to add anyone")
	}
	if m.NotMember.Answer != "" {
		return nil // answered already (on another device)
	}
	ch, err := s.st.GetChannel(ctx, m.ChannelID)
	if err != nil {
		return err
	}
	if add && ch.Archived {
		return fmt.Errorf("#%s is archived: unarchive it first", ch.Name)
	}
	var agents []string
	s.mu.Lock()
	for _, h := range m.NotMember.Agents {
		if _, ok := s.agents[h]; ok {
			agents = append(agents, h)
		}
	}
	s.mu.Unlock()
	if add && len(agents) == 0 {
		return errors.New("those agents don't exist any more")
	}
	if add {
		if ch, err = s.AddChannelMembers(ch.ID, agents...); err != nil {
			return err
		}
	}
	nm := *m.NotMember
	nm.Answer = "skipped"
	if add {
		nm.Answer = "added"
	}
	if err := s.st.SetNotMember(ctx, m.ID, &nm); err != nil {
		return err
	}
	m.NotMember = &nm
	s.emit.Emit(EvMessageUpdate, m)
	if add {
		s.startAgents(ch, m.ThreadRootID, agents)
	}
	return nil
}

// startAgents runs agents in a conversation as if you had mentioned them,
// after any turn already running there.
func (s *Service) startAgents(ch Channel, threadRootID string, handles []string) {
	key := ch.ID + "/" + threadRootID
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return
	}
	lock := s.takeTurnLock(key)
	s.working++
	s.mu.Unlock()
	go func() {
		defer keepGoing("an agent turn")
		defer func() {
			s.mu.Lock()
			s.working--
			s.mu.Unlock()
		}()
		defer s.dropTurnLock(key, lock)
		lock.Lock()
		defer lock.Unlock()
		s.runChain(ch, threadRootID, handles)
	}()
}
