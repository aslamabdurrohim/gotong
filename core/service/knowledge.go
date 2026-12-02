package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Knowledge file limits.
const (
	MaxDocumentChars = 2_000_000 // about 2 MB of text
	ChunkChars       = 1200      // size of one searchable piece
)

// AddDocument saves a text file for an agent and indexes it for the
// search_knowledge tool.
func (s *Service) AddDocument(handle, name, text string) (store.Document, error) {
	handle = normalizeHandle(handle)
	name = strings.TrimSpace(name)
	s.mu.Lock()
	_, ok := s.agents[handle]
	s.mu.Unlock()
	switch {
	case !ok:
		return store.Document{}, fmt.Errorf("unknown agent @%s", handle)
	case name == "":
		return store.Document{}, errors.New("the file needs a name")
	case strings.TrimSpace(text) == "":
		return store.Document{}, errors.New("the file is empty")
	case !utf8.ValidString(text):
		return store.Document{}, errors.New("only text files (UTF-8) are supported")
	case len(text) > MaxDocumentChars:
		return store.Document{}, fmt.Errorf("the file is too big (limit %d MB of text)", MaxDocumentChars/1_000_000)
	}
	chunks := ChunkText(text, ChunkChars)
	d := store.Document{ID: s.newID("doc"), Agent: handle, Name: name, Size: utf8.RuneCountInString(text),
		Chunks: len(chunks), CreatedAt: time.Now()}
	return d, s.st.AddDocument(context.Background(), d, chunks)
}

// Documents lists an agent's knowledge files.
func (s *Service) Documents(handle string) ([]store.Document, error) {
	return s.st.ListDocuments(context.Background(), normalizeHandle(handle))
}

// DeleteDocument removes a knowledge file.
func (s *Service) DeleteDocument(id string) error {
	return s.st.DeleteDocument(context.Background(), id)
}

// SearchDocuments searches an agent's knowledge files.
func (s *Service) SearchDocuments(handle, query string) ([]store.DocumentHit, error) {
	return s.st.SearchDocuments(context.Background(), normalizeHandle(handle), query, 5)
}

// ChunkText splits text into pieces of about size characters, preferring
// paragraph and then line breaks, so each search hit reads naturally.
func ChunkText(text string, size int) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	var cur strings.Builder
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			out = append(out, t)
		}
		cur.Reset()
	}
	for _, para := range strings.Split(text, "\n\n") {
		for len(para) > size { // a very long paragraph: cut at a line break or space
			cut := strings.LastIndexAny(para[:size], "\n ")
			if cut < size/2 {
				cut = size
			}
			flush()
			cur.WriteString(para[:cut])
			flush()
			para = para[cut:]
		}
		if cur.Len()+len(para) > size {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(para)
	}
	flush()
	return out
}

// knowledgeHint tells an agent which files it can search.
func knowledgeHint(docs []store.Document) string {
	if len(docs) == 0 {
		return ""
	}
	names := make([]string, 0, len(docs))
	for _, d := range docs {
		names = append(names, d.Name)
	}
	return "\n\nYou have knowledge files: " + strings.Join(names, ", ") +
		". Use the search_knowledge tool to look things up in them before answering questions they may cover."
}
