package agent

import "github.com/aslamabdurrohim/gotong/core/llm"

// TakeAttachedForTest returns and clears the attached messages (for tests
// in other packages).
func (t *Turn) TakeAttachedForTest() []llm.Message { return t.takeAttached() }
