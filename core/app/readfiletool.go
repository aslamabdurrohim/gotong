package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// addReadFileTool adds read_file: open a file sent earlier in the channel.
// Only the newest messages carry their files; older ones list them with an
// id in an "[Attached: …]" note.
func addReadFileTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: service.ReadFileTool,
			Description: "Open a file that was sent earlier in this channel (an image, PDF or text file). Older messages " +
				"only list their files as [Attached: name (kind, size, id file_…)]; give that id to see the file. " +
				fmt.Sprintf("At most %d files per reply.", service.MaxFileReads),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The file's id, for example file_123"}},"required":["id"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s := svc()
			if s == nil {
				return "", errors.New("read_file is only available to agents")
			}
			return s.ReadFile(ctx, in.ID)
		},
	})
}
