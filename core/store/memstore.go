package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// Mem is an in-memory Store, used in tests.
type Mem struct {
	mu       sync.Mutex
	channels map[string]Channel
	order    []string             // channel IDs in insert order
	messages []Message            // in insert order
	readAt   map[string]time.Time // channel ID → read time (MarkRead)
	agents   []agent.Agent
	runs     []Run
	notes    []Note
	routines []Routine
	skills   []Skill
	skillFs  map[string][]SkillFile
	asks     []Ask
	timers   []Timer
	changes  []NoteChange // oldest first
	docs     []Document
	chunks   map[string][]string // document ID -> chunks
	sums     map[string]Summary
	files    map[string]File
	tasks    map[string]Task
}

func (s *Mem) GetSummary(_ context.Context, key string) (Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum, ok := s.sums[key]
	if !ok {
		return Summary{}, ErrNotFound
	}
	return sum, nil
}

func (s *Mem) SaveSummary(_ context.Context, sum Summary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sums == nil {
		s.sums = map[string]Summary{}
	}
	s.sums[sum.Key] = sum
	return nil
}

// NewMem returns an empty in-memory store.
func NewMem() *Mem {
	return &Mem{channels: map[string]Channel{}}
}

func (s *Mem) ListChannels(context.Context) ([]Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Channel, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.channels[id])
	}
	// Same order as SQLite: by creation time, then insert order.
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *Mem) GetChannel(_ context.Context, id string) (Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return Channel{}, ErrNotFound
	}
	return c, nil
}

func (s *Mem) SetDefaultAgent(_ context.Context, id, handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return ErrNotFound
	}
	c.DefaultAgent = handle
	s.channels[id] = c
	return nil
}

func (s *Mem) SetChannelMembers(_ context.Context, id string, members []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return ErrNotFound
	}
	c.Members = append([]string(nil), members...)
	s.channels[id] = c
	return nil
}

func (s *Mem) SetNotMember(_ context.Context, id string, nm *NotMember) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			if nm == nil {
				s.messages[i].NotMember = nil
			} else {
				c := *nm
				c.Agents = append([]string(nil), nm.Agents...)
				s.messages[i].NotMember = &c
			}
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SetChannelArchived(_ context.Context, id string, archived bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return ErrNotFound
	}
	c.Archived = archived
	s.channels[id] = c
	return nil
}

func (s *Mem) MessagesWithFiles(_ context.Context, q FileQuery) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q.Limit <= 0 {
		q.Limit = 50
	}
	out := []Message{}
	for i := len(s.messages) - 1; i >= 0; i-- {
		m := s.messages[i]
		if len(m.Files) == 0 || m.Status == StatusDeleted || (q.ChannelID != "" && m.ChannelID != q.ChannelID) ||
			(!q.Before.IsZero() && !m.CreatedAt.Before(q.Before)) {
			continue
		}
		match := false
		for _, f := range m.Files {
			match = match || FileNameMatch(f.Name, q.Name)
		}
		if match {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (s *Mem) MarkRead(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.channels[id]; !ok {
		return ErrNotFound
	}
	if s.readAt == nil {
		s.readAt = map[string]time.Time{}
	}
	if at.After(s.readAt[id]) {
		s.readAt[id] = at
	}
	return nil
}

func (s *Mem) UnreadCounts(context.Context) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for _, m := range s.messages {
		if m.AuthorType != "agent" || m.Status == StatusDeleted {
			continue
		}
		if _, ok := s.channels[m.ChannelID]; !ok {
			continue
		}
		if m.CreatedAt.After(s.readAt[m.ChannelID]) {
			out[m.ChannelID]++
		}
	}
	return out, nil
}

func (s *Mem) ListUnread(_ context.Context, perChannel int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Message
	for _, m := range s.messages {
		if m.AuthorType != "agent" || m.Status == StatusDeleted {
			continue
		}
		if _, ok := s.channels[m.ChannelID]; !ok || !m.CreatedAt.After(s.readAt[m.ChannelID]) {
			continue
		}
		all = append(all, m)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].ChannelID != all[j].ChannelID {
			return all[i].ChannelID < all[j].ChannelID
		}
		return all[i].CreatedAt.Before(all[j].CreatedAt)
	})
	var out []Message
	for i, m := range all {
		later := 0 // newer messages of the same channel
		for _, n := range all[i+1:] {
			if n.ChannelID == m.ChannelID {
				later++
			}
		}
		if later < perChannel {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *Mem) SetChannelProject(_ context.Context, id, project string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return ErrNotFound
	}
	c.Project = project
	s.channels[id] = c
	return nil
}

func (s *Mem) GetTask(_ context.Context, rootID string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[rootID]
	if !ok {
		return Task{}, ErrNotFound
	}
	return t, nil
}

func (s *Mem) SaveTask(_ context.Context, t Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tasks == nil {
		s.tasks = map[string]Task{}
	}
	s.tasks[t.RootID] = t
	return nil
}

func (s *Mem) ListTasks(context.Context) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Task{}
	for _, t := range s.tasks {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *Mem) DeleteChannel(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.channels[id]; !ok {
		return ErrNotFound
	}
	delete(s.channels, id)
	for k, t := range s.tasks {
		if t.ChannelID == id {
			delete(s.tasks, k)
		}
	}
	for i, x := range s.order {
		if x == id {
			s.order = append(s.order[:i:i], s.order[i+1:]...)
			break
		}
	}
	delete(s.sums, id)
	timers := s.timers[:0]
	for _, t := range s.timers {
		if t.ChannelID != id {
			timers = append(timers, t)
		}
	}
	s.timers = timers
	kept := s.messages[:0]
	for _, m := range s.messages {
		if m.ChannelID != id {
			kept = append(kept, m)
			continue
		}
		for _, f := range m.Files {
			delete(s.files, f.ID)
		}
		delete(s.sums, "thread:"+m.ID)
	}
	s.messages = kept
	asks := s.asks[:0]
	for _, a := range s.asks {
		if a.ChannelID != id {
			asks = append(asks, a)
		}
	}
	s.asks = asks
	return nil
}

func (s *Mem) CreateChannel(_ context.Context, c Channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.channels[c.ID]; dup {
		return fmt.Errorf("channel %q already exists", c.ID)
	}
	s.channels[c.ID] = c
	s.order = append(s.order, c.ID)
	return nil
}

func (s *Mem) AddMessage(_ context.Context, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.channels[m.ChannelID]; !ok {
		return fmt.Errorf("channel %q: %w", m.ChannelID, ErrNotFound)
	}
	m.ReplyCount = 0
	s.messages = append(s.messages, m)
	return nil
}

func (s *Mem) GetMessage(_ context.Context, id string) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ID == id {
			return m, nil
		}
	}
	return Message{}, ErrNotFound
}

func (s *Mem) ListMessages(_ context.Context, channelID string, limit int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	replies := map[string]int{}
	top := []Message{}
	for _, m := range s.messages {
		if m.ChannelID != channelID {
			continue
		}
		if m.ThreadRootID != "" {
			replies[m.ThreadRootID]++
			continue
		}
		top = append(top, m)
	}
	if limit <= 0 {
		limit = 200 // as the SQLite store
	}
	if len(top) > limit {
		top = top[len(top)-limit:]
	}
	for i := range top {
		top[i].ReplyCount = replies[top[i].ID]
	}
	return top, nil
}

func (s *Mem) ListThread(_ context.Context, rootID string) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Message
	for _, m := range s.messages {
		if m.ID == rootID || m.ThreadRootID == rootID {
			out = append(out, m)
		}
	}
	if len(out) == 0 || out[0].ID != rootID {
		return nil, ErrNotFound
	}
	return out, nil
}

func (s *Mem) Close() error { return nil }

func (s *Mem) ListAgents(context.Context) ([]agent.Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]agent.Agent{}, s.agents...), nil
}

func (s *Mem) SaveAgent(_ context.Context, a agent.Agent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.agents {
		if s.agents[i].Handle == a.Handle {
			s.agents[i] = a
			return nil
		}
	}
	s.agents = append(s.agents, a)
	return nil
}

func (s *Mem) DeleteAgent(_ context.Context, handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.agents {
		if s.agents[i].Handle == handle {
			s.agents = append(s.agents[:i], s.agents[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) AddRun(_ context.Context, r Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs = append(s.runs, r)
	return nil
}

func (s *Mem) ListRuns(_ context.Context, agent string, since time.Time, limit int) ([]Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Run
	for i := len(s.runs) - 1; i >= 0 && len(out) < limit; i-- {
		if r := s.runs[i]; r.Agent == agent && !r.StartedAt.Before(since) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}

func (s *Mem) UsageSince(_ context.Context, since time.Time) ([]UsageRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := map[[2]string]int{}
	out := []UsageRow{}
	for _, r := range s.runs {
		if r.StartedAt.Before(since) {
			continue
		}
		k := [2]string{r.Agent, r.Model}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, UsageRow{Agent: r.Agent, Model: r.Model})
		}
		out[i].Runs++
		out[i].Tokens += r.PromptTokens + r.CompletionTokens
		out[i].CostUSD += r.CostUSD
	}
	return out, nil
}

// Search here is a plain case-insensitive "contains all words" match.
func (s *Mem) Search(_ context.Context, query string, limit int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	words := queryWords(query)
	out := []Message{}
	if len(words) == 0 {
		return out, nil
	}
	if limit <= 0 {
		limit = 50 // as the SQLite store
	}
	for i := len(s.messages) - 1; i >= 0 && len(out) < limit; i-- {
		toks := textWords(s.messages[i].Text)
		ok := true
		for _, w := range words { // every word, like the SQLite store
			if !startsAWord(toks, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, s.messages[i])
		}
	}
	return out, nil
}

// textWords splits text into lower-case words of letters and digits, as
// SQLite's full-text search does.
func textWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// queryWords are the words of a search (punctuation dropped).
func queryWords(query string) []string { return textWords(query) }

// startsAWord reports whether w starts one of the words: the SQLite store
// searches for "w"* (a word prefix), so "of" finds "offer" but not "coffee".
func startsAWord(words []string, w string) bool {
	for _, t := range words {
		if strings.HasPrefix(t, w) {
			return true
		}
	}
	return false
}

func (s *Mem) ListNotes(_ context.Context, agent string) ([]Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Note{}
	for _, n := range s.notes {
		if n.Agent == agent {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *Mem) AddNote(_ context.Context, n Note) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes = append(s.notes, n)
	return nil
}

func (s *Mem) DeleteNote(_ context.Context, agent, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notes {
		if n.ID == id && (agent == "" || n.Agent == agent) {
			s.notes = append(s.notes[:i], s.notes[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) ListNoteChanges(_ context.Context, agent string, limit int) ([]NoteChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = MaxNoteChanges
	}
	out := []NoteChange{}
	for i := len(s.changes) - 1; i >= 0 && len(out) < limit; i-- {
		if s.changes[i].Agent == agent {
			out = append(out, s.changes[i])
		}
	}
	return out, nil
}

func (s *Mem) SaveNoteChange(_ context.Context, c NoteChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.changes {
		if s.changes[i].ID == c.ID {
			s.changes[i] = c
			return nil
		}
	}
	s.changes = append(s.changes, c)
	n := 0
	for i := len(s.changes) - 1; i >= 0; i-- {
		if s.changes[i].Agent == c.Agent {
			n++
			if n > MaxNoteChanges {
				s.changes = append(s.changes[:i], s.changes[i+1:]...)
			}
		}
	}
	return nil
}

func (s *Mem) ListAsks(context.Context) ([]Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Ask{}, s.asks...), nil
}

func (s *Mem) AddAsk(_ context.Context, a Ask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.asks {
		if x.ID == a.ID {
			return nil
		}
	}
	s.asks = append(s.asks, a)
	return nil
}

func (s *Mem) DeleteAsk(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.asks {
		if s.asks[i].ID == id {
			s.asks = append(s.asks[:i], s.asks[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) ListSkills(context.Context) ([]Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Skill{}, s.skills...), nil
}

func (s *Mem) SaveSkill(_ context.Context, sk Skill) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.skills {
		if s.skills[i].ID == sk.ID {
			s.skills[i] = sk
			return nil
		}
	}
	s.skills = append(s.skills, sk)
	return nil
}

func (s *Mem) DeleteSkill(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.skills {
		if s.skills[i].ID == id {
			s.skills = append(s.skills[:i], s.skills[i+1:]...)
			delete(s.skillFs, id)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SetSkillFiles(_ context.Context, skillID string, files []SkillFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.skillFs == nil {
		s.skillFs = map[string][]SkillFile{}
	}
	cp := make([]SkillFile, 0, len(files))
	for _, f := range files {
		f.Size = len(f.Content)
		cp = append(cp, f)
	}
	sort.Slice(cp, func(i, j int) bool { return cp[i].Path < cp[j].Path })
	if len(cp) == 0 {
		delete(s.skillFs, skillID)
	} else {
		s.skillFs[skillID] = cp
	}
	return nil
}

func (s *Mem) ListSkillFiles(_ context.Context, skillID string) ([]SkillFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []SkillFile{}
	for _, f := range s.skillFs[skillID] {
		f.Content = ""
		out = append(out, f)
	}
	return out, nil
}

func (s *Mem) SkillFile(_ context.Context, skillID, path string) (SkillFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.skillFs[skillID] {
		if f.Path == path {
			return f, nil
		}
	}
	return SkillFile{}, ErrNotFound
}

func (s *Mem) ListRoutines(context.Context) ([]Routine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Routine{}, s.routines...), nil
}

func (s *Mem) SaveRoutine(_ context.Context, r Routine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.routines {
		if s.routines[i].ID == r.ID {
			s.routines[i] = r
			return nil
		}
	}
	s.routines = append(s.routines, r)
	return nil
}

func (s *Mem) DeleteRoutine(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.routines {
		if s.routines[i].ID == id {
			s.routines = append(s.routines[:i], s.routines[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) AddDocument(_ context.Context, d Document, chunks []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chunks == nil {
		s.chunks = map[string][]string{}
	}
	d.Chunks = len(chunks)
	s.docs = append(s.docs, d)
	s.chunks[d.ID] = chunks
	return nil
}

func (s *Mem) ListDocuments(_ context.Context, agent string) ([]Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Document{}
	for _, d := range s.docs {
		if d.Agent == agent {
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *Mem) DeleteDocument(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.docs {
		if d.ID == id {
			s.docs = append(s.docs[:i], s.docs[i+1:]...)
			delete(s.chunks, id)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SearchDocuments(_ context.Context, agent, query string, limit int) ([]DocumentHit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	words := queryWords(query)
	type scored struct {
		hit   DocumentHit
		score int
	}
	var found []scored
	for _, d := range s.docs {
		if d.Agent != agent {
			continue
		}
		for _, c := range s.chunks[d.ID] {
			toks, n := textWords(c), 0
			for _, w := range words { // any word matches, like the SQLite store
				if startsAWord(toks, w) {
					n++
				}
			}
			if n > 0 {
				found = append(found, scored{DocumentHit{DocumentID: d.ID, Name: d.Name, Text: c}, n})
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	if limit <= 0 {
		limit = 5 // as the SQLite store
	}
	out := []DocumentHit{}
	for _, f := range found {
		if len(out) >= limit {
			break
		}
		out = append(out, f.hit)
	}
	return out, nil
}

func (s *Mem) AddFile(_ context.Context, f File) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = map[string]File{}
	}
	f.Data = append([]byte(nil), f.Data...)
	s.files[f.ID] = f
	return nil
}

func (s *Mem) GetFile(_ context.Context, id string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	if !ok {
		return File{}, ErrNotFound
	}
	f.Data = append([]byte(nil), f.Data...)
	return f, nil
}

func (s *Mem) DeleteFile(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, id)
	return nil
}

func (s *Mem) EditMessage(_ context.Context, id, text string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			s.messages[i].Text = text
			t := at
			s.messages[i].EditedAt = &t
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) DeleteMessage(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			s.messages[i].Text, s.messages[i].Files, s.messages[i].Status = "", nil, StatusDeleted
			s.messages[i].Reactions, s.messages[i].PinnedAt, s.messages[i].SavedAt = nil, nil, nil
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SetReactions(_ context.Context, id string, reactions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			s.messages[i].Reactions = append([]string(nil), reactions...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SetPinned(_ context.Context, id string, at *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			if at == nil {
				s.messages[i].PinnedAt = nil
			} else {
				t := *at
				s.messages[i].PinnedAt = &t
			}
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) SetSaved(_ context.Context, id string, at *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.messages {
		if s.messages[i].ID == id {
			s.messages[i].SavedAt = at
			return nil
		}
	}
	return ErrNotFound
}

func (s *Mem) ListSaved(_ context.Context, limit int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Message
	for _, m := range s.messages {
		if m.SavedAt != nil {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SavedAt.After(*out[j].SavedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Mem) ListPinned(_ context.Context, channelID string) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Message
	for _, m := range s.messages {
		if m.ChannelID == channelID && m.PinnedAt != nil {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].PinnedAt.Before(*out[j].PinnedAt) })
	return out, nil
}

func (s *Mem) FileInChannel(_ context.Context, channelID, fileID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ChannelID != channelID {
			continue
		}
		for _, f := range m.Files {
			if f.ID == fileID {
				return true, nil
			}
		}
	}
	return false, nil
}

func (s *Mem) DeleteUnsentFiles(_ context.Context, before time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	used := map[string]bool{}
	for _, m := range s.messages {
		for _, f := range m.Files {
			used[f.ID] = true
		}
		for _, st := range m.Tools {
			for _, f := range st.Files {
				used[f.ID] = true
			}
		}
	}
	n := 0
	for id, f := range s.files {
		if !used[id] && f.CreatedAt.Before(before) {
			delete(s.files, id)
			n++
		}
	}
	return n, nil
}

func (s *Mem) AddTimer(_ context.Context, t Timer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timers = append(s.timers, t)
	return nil
}

func (s *Mem) ListTimers(context.Context) ([]Timer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Timer{}, s.timers...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].DueAt.Before(out[j].DueAt) })
	return out, nil
}

func (s *Mem) DeleteTimer(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.timers {
		if t.ID == id {
			s.timers = append(s.timers[:i:i], s.timers[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}
