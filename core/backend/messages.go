// RPC methods for channels, messages, files, reactions, pins, saved
// messages, search and Needs you.

package backend

import (
	"encoding/base64"

	"github.com/aslamabdurrohim/gotong/core/agentfiles"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// CreateChannel adds a channel. defaultAgent may be empty.
func (c *Backend) CreateChannel(name, defaultAgent string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.CreateChannel(name, defaultAgent)
}

// ArchiveChannel hides a channel and makes it read-only.
func (c *Backend) ArchiveChannel(id string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.ArchiveChannel(id)
}

// UnarchiveChannel brings an archived channel back.
func (c *Backend) UnarchiveChannel(id string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.UnarchiveChannel(id)
}

// ListFiles returns one page of the file library: files sent in any
// channel (or channelID), newest first, filtered by name. before is the
// previous page's Next (0 for the first page).
func (c *Backend) ListFiles(name, channelID string, before int64) (service.FilePage, error) {
	s, err := c.svc()
	if err != nil {
		return service.FilePage{}, err
	}
	return s.ListFiles(name, channelID, before)
}

// ListAgentFiles lists the files your agents wrote in their work folders
// (MCP workspace folders, project folders and coding tasks' worktrees),
// newest first and grouped by folder. name filters by file name (any
// case). Hidden files, .git and node_modules are left out, and links are
// never followed (Files → Agent files).
func (c *Backend) ListAgentFiles(name string) ([]agentfiles.FolderFiles, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.ListAgentFiles(name), nil
}

// GetAgentFile returns one file from an agent folder (folder is the
// folder's path from ListAgentFiles, path is the file's path in it), to
// show or save it, up to 10 MB. It only reads.
func (c *Backend) GetAgentFile(folder, path string) (agentfiles.Content, error) {
	a, err := c.appCore()
	if err != nil {
		return agentfiles.Content{}, err
	}
	return a.GetAgentFile(folder, path)
}

// MarkRead marks a channel as read (on every device).
func (c *Backend) MarkRead(channelID string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.MarkRead(channelID)
}

// UnreadCounts returns new agent messages per channel since it was read.
func (c *Backend) UnreadCounts() (map[string]int, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.UnreadCounts()
}

// DeleteChannel removes a channel and all its messages for good.
func (c *Backend) DeleteChannel(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteChannel(id)
}

// History returns the recent top-level messages of a channel.
func (c *Backend) History(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.History(channelID)
}

// Thread returns a thread's root message and replies.
func (c *Backend) Thread(rootID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Thread(rootID)
}

// ExportChannel returns a channel or DM as Markdown, with all its messages
// and threads (channel options → Export to Markdown). The app saves it as
// a .md file.
func (c *Backend) ExportChannel(channelID string) (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportChannel(channelID)
}

// Send posts a message to a channel, or to a thread when threadRootID is
// set. Replies arrive as events.
func (c *Backend) Send(channelID, threadRootID, text string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Send(channelID, threadRootID, text)
}

// SendFiles is Send with files uploaded with UploadFile (the text may be
// empty then).
func (c *Backend) SendFiles(channelID, threadRootID, text string, fileIDs []string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.SendFiles(channelID, threadRootID, text, fileIDs)
}

// UploadFile stores a file (standard base64) for a message you are about
// to send with SendFiles: images, PDFs and text files, up to 10 MB.
func (c *Backend) UploadFile(name, dataBase64 string) (store.FileRef, error) {
	s, err := c.svc()
	if err != nil {
		return store.FileRef{}, err
	}
	return s.UploadFile(name, dataBase64)
}

// FileContent is a file with its data in standard base64.
type FileContent struct {
	store.FileRef
	Data string `json:"data"`
}

// GetFile returns a file sent in a message, to show or save it.
func (c *Backend) GetFile(id string) (FileContent, error) {
	s, err := c.svc()
	if err != nil {
		return FileContent{}, err
	}
	f, err := s.GetFile(id)
	if err != nil {
		return FileContent{}, err
	}
	return FileContent{FileRef: f.FileRef, Data: base64.StdEncoding.EncodeToString(f.Data)}, nil
}

// Retry asks the agent that wrote a reply to answer again, once, with
// another model.
func (c *Backend) Retry(messageID, model string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.Retry(messageID, model)
}

// EditMessage changes the text of a message you sent.
func (c *Backend) EditMessage(id, text string) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.EditMessage(id, text)
}

// React adds your reaction (one of Reactions) to a message, or removes it.
func (c *Backend) React(id, emoji string) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.React(id, emoji)
}

// Reactions lists the emoji you can react with.
func (c *Backend) Reactions() []string { return service.Reactions }

// Pin pins a message in its channel, or unpins it.
func (c *Backend) Pin(id string, pin bool) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.Pin(id, pin)
}

// Pinned returns a channel's pinned messages, oldest pin first.
func (c *Backend) Pinned(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Pinned(channelID)
}

// DeleteMessage deletes a message you sent, with its files.
func (c *Backend) DeleteMessage(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteMessage(id)
}

// Cancel stops a running agent.
func (c *Backend) Cancel(runID string) {
	if s, err := c.svc(); err == nil {
		s.Cancel(runID)
	}
}

// ActiveRuns lists the agents working right now in a channel ("" = all
// channels), so an app that opens or reconnects mid-run can show them.
func (c *Backend) ActiveRuns(channelID string) ([]service.ActiveRun, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.ActiveRuns(channelID), nil
}

// ResolveApproval answers a tool approval card.
func (c *Backend) ResolveApproval(id string, allow, always bool) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.ResolveApproval(id, allow, always)
}

// Search finds messages in all channels and threads.
func (c *Backend) Search(query string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Search(query)
}

// NeedsYou returns the agent replies that wait for you (they mention @you).
func (c *Backend) NeedsYou() ([]service.Ask, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.NeedsYou()
}

// DismissAsk closes one without answering it.
func (c *Backend) DismissAsk(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DismissAsk(id)
}

// Save puts a message in your Saved list or takes it off.
func (c *Backend) Save(id string, save bool) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.Save(id, save)
}

// Saved returns your saved messages, newest saved first.
func (c *Backend) Saved() ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Saved()
}
