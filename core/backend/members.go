package backend

import "github.com/aslamabdurrohim/gotong/core/service"

// CreateChannelWith adds a channel with its members (agents that may
// answer there). defaultAgent may be empty.
func (c *Backend) CreateChannelWith(name, defaultAgent string, members []string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.CreateChannelWith(name, defaultAgent, members)
}

// ChannelMembers lists the agents in a channel.
func (c *Backend) ChannelMembers(channelID string) ([]string, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.ChannelMembers(channelID)
}

// AddChannelMember adds an agent to a channel.
func (c *Backend) AddChannelMember(channelID, handle string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.AddChannelMembers(channelID, handle)
}

// RemoveChannelMember takes an agent out of a channel.
func (c *Backend) RemoveChannelMember(channelID, handle string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.RemoveChannelMember(channelID, handle)
}

// AnswerNotMember answers a "not in this channel" notice: add the agents
// (they join and answer) or not.
func (c *Backend) AnswerNotMember(messageID string, add bool) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.AnswerNotMember(messageID, add)
}
