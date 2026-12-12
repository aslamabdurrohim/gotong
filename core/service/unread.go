package service

import (
	"context"
	"time"
)

// EvRead: a channel was read on some device (data: ChannelRead), so the
// other devices clear its unread count too.
const EvRead = "chat:read"

// ChannelRead is the data of EvRead.
type ChannelRead struct {
	ChannelID string `json:"channelId"`
}

// MarkRead marks everything in a channel as read now. The read time is
// kept on the server, so the phone and the desktop agree.
func (s *Service) MarkRead(channelID string) error {
	if err := s.st.MarkRead(context.Background(), channelID, time.Now()); err != nil {
		return err
	}
	s.emit.Emit(EvRead, ChannelRead{ChannelID: channelID})
	return nil
}

// UnreadCounts returns, per channel, how many agent messages (thread
// replies too) came after it was last read. Channels with none are left out.
func (s *Service) UnreadCounts() (map[string]int, error) {
	return s.st.UnreadCounts(context.Background())
}
