package agent

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// The builder group says what it is for, so a model asked to "install the
// skills from this link" knows to load it.
func TestBuilderGroupSaysWhatItIsFor(t *testing.T) {
	g := &toolGroups{order: []string{GroupBuilder, "github"}, tools: map[string][]llm.Tool{
		GroupBuilder: {{Function: llm.ToolFunction{Name: ToolInstallSkills}}},
		"github":     {{Function: llm.ToolFunction{Name: "github__list_issues"}}},
	}}
	d := g.loadTool().Function.Description
	if !strings.Contains(d, "- agent-builder (make or change agents") || !strings.Contains(d, "install skills from a GitHub link") || !strings.Contains(d, "- github: list_issues") {
		t.Errorf("description:\n%s", d)
	}
}
