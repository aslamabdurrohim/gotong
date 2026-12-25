package backend

import "github.com/aslamabdurrohim/gotong/core/service"

// Research sends a question that the answering agent researches in depth:
// many web searches, then a long report with sources.
func (c *Backend) Research(channelID, threadRootID, text string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Research(channelID, threadRootID, text)
}
