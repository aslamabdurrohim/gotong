package backend

import (
	"context"
	"time"
)

// TranslateMessage shows a message in "en" (English) or "id" (Bahasa
// Indonesia). Only you see the translation.
func (c *Backend) TranslateMessage(id, lang string) (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return s.Translate(ctx, id, lang)
}
