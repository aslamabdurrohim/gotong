package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// PictureTool is the built-in tool that makes pictures (Settings → Pictures).
const PictureTool = "make_picture"

// MaxPicturesPerReply is how many pictures an agent can make in one reply
// (each one costs money).
const MaxPicturesPerReply = 4

// pictureFiles are the pictures make_picture made in a reply: they are sent
// with the reply, like a file you attach.
func pictureFiles(steps []store.ToolStep) []store.FileRef {
	var out []store.FileRef
	for _, st := range steps {
		if (st.Tool == PictureTool || st.Tool == "builtin__"+PictureTool) && !st.Failed {
			out = append(out, st.Files...)
		}
	}
	return out
}

// PictureReference gives a picture sent in this channel as a data URL, for
// make_picture to start from (to change it, or keep its style).
func (s *Service) PictureReference(ctx context.Context, id string) (string, error) {
	conv, ok := ctx.Value(runConvKey{}).(conversation)
	if !ok || agent.TurnFrom(ctx) == nil {
		return "", errors.New("make_picture only works in a reply in a channel")
	}
	id = strings.TrimSpace(id)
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
	if !strings.HasPrefix(f.Type, "image/") {
		return "", fmt.Errorf("%s is not a picture", f.Name)
	}
	return "data:" + f.Type + ";base64," + base64.StdEncoding.EncodeToString(f.Data), nil
}
