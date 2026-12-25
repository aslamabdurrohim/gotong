package backend

import "github.com/aslamabdurrohim/gotong/core/config"

// QuickPrompts returns your saved prompts (/name in the message box).
func (c *Backend) QuickPrompts() ([]config.QuickPrompt, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.QuickPrompts(), nil
}

// SetQuickPrompts replaces your saved prompts.
func (c *Backend) SetQuickPrompts(list []config.QuickPrompt) ([]config.QuickPrompt, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.SetQuickPrompts(list)
}
