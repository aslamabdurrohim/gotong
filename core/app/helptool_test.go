package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestHelpTool(t *testing.T) {
	h := tools.NewFuncHost()
	addHelpTool(h)
	args, _ := json.Marshal(map[string]string{"question": "record a voice note"})
	r, _ := h.Call(context.Background(), HelpTool, args)
	if r.IsError || !strings.Contains(r.Text, "Voice notes") || !strings.Contains(r.Text, "features.md") {
		t.Fatalf("result = %+v", r)
	}
	args, _ = json.Marshal(map[string]string{"question": "zzqx"})
	if r, _ := h.Call(context.Background(), HelpTool, args); !r.IsError {
		t.Errorf("no match = %+v", r)
	}
}
