package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// MaxFileReads is how many files an agent can open with read_file in one
// reply. Files can be large (a PDF or an image is sent whole).
const MaxFileReads = 5

// ReadFileTool is the built-in tool's name.
const ReadFileTool = "read_file"

type runConvKey struct{}

// conversation is where a run happens, so tools can check what it may see.
type conversation struct {
	channelID    string
	threadRootID string
	project      string // the channel's project ("" for none)
	model        string
}

func withConversation(ctx context.Context, ch Channel, threadRootID, model string) context.Context {
	return context.WithValue(ctx, runConvKey{}, conversation{channelID: ch.ID, threadRootID: threadRootID, project: ch.Project, model: model})
}

// ReadFile gives the running agent a file sent earlier in this channel.
// Only the newest messages carry their files; older ones only list them
// ("[Attached: name (…, id file_…)]"), and the agent opens one with this.
// The file is added to the conversation right after the tool's result.
func (s *Service) ReadFile(ctx context.Context, id string) (string, error) {
	conv, ok := ctx.Value(runConvKey{}).(conversation)
	turn := agent.TurnFrom(ctx)
	if !ok || turn == nil {
		return "", errors.New("read_file only works in a reply in a channel")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("give the file's id (it is in the [Attached: …] note)")
	}
	if turn.Use(ReadFileTool) > MaxFileReads {
		return "", fmt.Errorf("you already opened %d files in this reply; answer with what you have", MaxFileReads)
	}
	in, err := s.st.FileInChannel(ctx, conv.channelID, id)
	if err != nil {
		return "", err
	}
	if !in {
		return "", fmt.Errorf("no file %q was sent in this channel", id)
	}
	f, err := s.st.GetFile(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("file %q is gone", id)
	}
	if err != nil {
		return "", err
	}
	part := s.filePart(f.FileRef, conv.model, s.seesImages(conv.model))
	s.links.AddFrom(part.Text) // a text file you sent
	turn.Attach(llm.Message{Role: llm.RoleUser, Content: "[@gotong]: the file you opened with read_file:",
		Parts: []llm.ContentPart{part}})
	if part.Type == "text" && strings.HasPrefix(part.Text, "[") {
		return "Could not give you " + f.Name + ": see the next message.", nil
	}
	return fmt.Sprintf("Opened %s (%s). It is in the next message.", f.Name, humanSize(f.Size)), nil
}

// WithConversation marks ctx as an agent run in a channel (and thread), as
// Run does; tools use it to know where they work. For tests of tools.
func WithConversation(ctx context.Context, ch Channel, threadRootID, model string) context.Context {
	return withConversation(ctx, ch, threadRootID, model)
}
