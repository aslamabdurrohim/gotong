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

// Goal sends a goal that the answering agent works on in rounds, until a
// check says it is done (or the rounds or budget run out). rounds and
// budgetUSD of 0 take the defaults (5 rounds, $1).
func (c *Backend) Goal(channelID, threadRootID, text string, rounds int, budgetUSD float64) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Goal(channelID, threadRootID, text, rounds, budgetUSD)
}
