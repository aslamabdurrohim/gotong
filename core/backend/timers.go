package backend

import (
	"errors"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// parseAt reads a time from the app (RFC 3339, with the device's offset).
func parseAt(at string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return time.Time{}, errors.New("time: not a valid time")
	}
	return t, nil
}

// RemindMe sets a reminder about a message (at: RFC 3339).
func (c *Backend) RemindMe(messageID, at string) (service.Timer, error) {
	s, err := c.svc()
	if err != nil {
		return service.Timer{}, err
	}
	t, err := parseAt(at)
	if err != nil {
		return service.Timer{}, err
	}
	return s.RemindMe(messageID, t)
}

// SendLater keeps a message and sends it at the given time (RFC 3339).
func (c *Backend) SendLater(channelID, threadRootID, text, at string) (service.Timer, error) {
	s, err := c.svc()
	if err != nil {
		return service.Timer{}, err
	}
	t, err := parseAt(at)
	if err != nil {
		return service.Timer{}, err
	}
	return s.SendLater(channelID, threadRootID, text, t)
}

// Timers lists your reminders and scheduled messages, soonest first.
func (c *Backend) Timers() ([]service.Timer, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Timers()
}

// CancelTimer removes a reminder or scheduled message before its time.
func (c *Backend) CancelTimer(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.CancelTimer(id)
}
