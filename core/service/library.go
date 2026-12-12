package service

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// LibraryFile is one file in the file library: the file and the message
// that brought it.
type LibraryFile struct {
	store.FileRef
	MessageID    string    `json:"messageId"`
	ChannelID    string    `json:"channelId"`
	ThreadRootID string    `json:"threadRootId,omitempty"`
	Author       string    `json:"author"`
	AuthorType   string    `json:"authorType"`
	CreatedAt    time.Time `json:"createdAt"`
}

// FilePage is one page of the library. Next (milliseconds) asks for the
// following page; 0 means this was the last one.
type FilePage struct {
	Files []LibraryFile `json:"files"`
	Next  int64         `json:"next,omitempty"`
}

// libraryPage is how many messages one page reads.
const libraryPage = 40

// ListFiles returns files sent in any channel (or one channel), newest
// first. name filters by file name (any case); before is the Next of the
// page before (0 for the first page).
func (s *Service) ListFiles(name, channelID string, before int64) (FilePage, error) {
	q := store.FileQuery{Name: name, ChannelID: channelID, Limit: libraryPage}
	if before > 0 {
		q.Before = time.UnixMilli(before)
	}
	msgs, err := s.st.MessagesWithFiles(context.Background(), q)
	if err != nil {
		return FilePage{}, err
	}
	page := FilePage{Files: []LibraryFile{}}
	for _, m := range msgs {
		for _, f := range m.Files {
			if !store.FileNameMatch(f.Name, name) {
				continue
			}
			page.Files = append(page.Files, LibraryFile{FileRef: f, MessageID: m.ID, ChannelID: m.ChannelID,
				ThreadRootID: m.ThreadRootID, Author: m.Author, AuthorType: m.AuthorType, CreatedAt: m.CreatedAt})
		}
	}
	if len(msgs) == libraryPage {
		page.Next = msgs[len(msgs)-1].CreatedAt.UnixMilli()
	}
	return page, nil
}
