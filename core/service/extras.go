package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// UsageReport is what the Usage view shows.
type UsageReport struct {
	Today   UsageTotal       `json:"today"`
	Week    UsageTotal       `json:"week"`    // last 7 days
	Month   UsageTotal       `json:"month"`   // last 30 days
	ByAgent []store.UsageRow `json:"byAgent"` // last 30 days, Model empty
	ByModel []store.UsageRow `json:"byModel"` // last 30 days, Agent empty
}

// UsageTotal sums runs in a period.
type UsageTotal struct {
	Runs    int     `json:"runs"`
	Tokens  int     `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
}

// Usage summarises cost and tokens. now is passed for tests; use time.Now().
func (s *Service) Usage(now time.Time) (UsageReport, error) {
	ctx := context.Background()
	total := func(since time.Time) (UsageTotal, []store.UsageRow, error) {
		rows, err := s.st.UsageSince(ctx, since)
		var t UsageTotal
		for _, r := range rows {
			t.Runs += r.Runs
			t.Tokens += r.Tokens
			t.CostUSD += r.CostUSD
		}
		return t, rows, err
	}
	var rep UsageReport
	var err error
	y, m, d := now.Date()
	if rep.Today, _, err = total(time.Date(y, m, d, 0, 0, 0, 0, now.Location())); err != nil {
		return rep, err
	}
	if rep.Week, _, err = total(now.AddDate(0, 0, -7)); err != nil {
		return rep, err
	}
	var rows []store.UsageRow
	if rep.Month, rows, err = total(now.AddDate(0, 0, -30)); err != nil {
		return rep, err
	}
	rep.ByAgent = groupUsage(rows, func(r store.UsageRow) store.UsageRow { return store.UsageRow{Agent: r.Agent} })
	rep.ByModel = groupUsage(rows, func(r store.UsageRow) store.UsageRow { return store.UsageRow{Model: r.Model} })
	return rep, nil
}

func groupUsage(rows []store.UsageRow, key func(store.UsageRow) store.UsageRow) []store.UsageRow {
	idx := map[store.UsageRow]int{}
	out := []store.UsageRow{}
	for _, r := range rows {
		k := key(r)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, k)
		}
		out[i].Runs += r.Runs
		out[i].Tokens += r.Tokens
		out[i].CostUSD += r.CostUSD
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CostUSD > out[j].CostUSD })
	return out
}

// Search finds messages across all channels and threads.
func (s *Service) Search(query string) ([]Message, error) {
	return s.st.Search(context.Background(), query, 50)
}

// Notes returns an agent's saved notes.
func (s *Service) Notes(handle string) ([]store.Note, error) {
	return s.st.ListNotes(context.Background(), normalizeHandle(handle))
}

// MaxNoteLength keeps notes short; they are added to every prompt.
const MaxNoteLength = 500

// AddNote saves a note for an agent (from the remember tool or the UI).
func (s *Service) AddNote(handle, text string) (store.Note, error) {
	handle = normalizeHandle(handle)
	text = strings.TrimSpace(text)
	s.mu.Lock()
	_, ok := s.agents[handle]
	s.mu.Unlock()
	switch {
	case !ok:
		return store.Note{}, fmt.Errorf("unknown agent @%s", handle)
	case text == "":
		return store.Note{}, errors.New("the note is empty")
	case len(text) > MaxNoteLength:
		return store.Note{}, fmt.Errorf("notes are limited to %d characters", MaxNoteLength)
	}
	n := store.Note{ID: s.newID("note"), Agent: handle, Text: text, CreatedAt: time.Now()}
	return n, s.st.AddNote(context.Background(), n)
}

// DeleteNote removes a note. With handle set, only that agent's note.
func (s *Service) DeleteNote(handle, id string) error {
	return s.st.DeleteNote(context.Background(), normalizeHandle(handle), strings.TrimSpace(id))
}

// ExportAgents returns all agents as pretty JSON.
func (s *Service) ExportAgents() (string, error) {
	b, err := json.MarshalIndent(map[string]any{"agents": s.Agents()}, "", "  ")
	return string(b), err
}

// ImportAgents creates or updates agents from JSON made by ExportAgents
// (or a plain list of agents). It returns how many were saved.
func (s *Service) ImportAgents(data string) (int, error) {
	var wrapped struct {
		Agents []agent.Agent `json:"agents"`
	}
	var list []agent.Agent
	if err := json.Unmarshal([]byte(data), &wrapped); err == nil && wrapped.Agents != nil {
		list = wrapped.Agents
	} else if err := json.Unmarshal([]byte(data), &list); err != nil {
		return 0, fmt.Errorf("not valid agents JSON: %w", err)
	}
	saved := 0
	for _, a := range list {
		h := normalizeHandle(a.Handle)
		s.mu.Lock()
		_, exists := s.agents[h]
		s.mu.Unlock()
		if _, err := s.SaveAgent(a, !exists); err != nil {
			return saved, fmt.Errorf("@%s: %w", h, err)
		}
		saved++
	}
	return saved, nil
}
