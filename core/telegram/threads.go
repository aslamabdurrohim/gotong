package telegram

import (
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"
)

// threads remembers which Telegram message belongs to which Gotong thread,
// so Telegram's Reply continues the thread (also after a restart).
type threads struct {
	path string
	mu   sync.Mutex
	// per bot: Telegram message ID → Gotong thread root, in the order added
	Bots  map[string]*threadMap `json:"bots"`
	dirty bool
	timer *time.Timer
}

type threadMap struct {
	Roots map[int]string `json:"roots"`
	Order []int          `json:"order"`
	// first Telegram message of each root, to reply under it
	First map[string]int `json:"first"`
}

const maxThreads = 3000

func loadThreads(path string) *threads {
	t := &threads{path: path, Bots: map[string]*threadMap{}}
	if path == "" {
		return t
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, t)
		if t.Bots == nil {
			t.Bots = map[string]*threadMap{}
		}
	}
	return t
}

func (t *threads) bot(handle string) *threadMap {
	m := t.Bots[handle]
	if m == nil {
		m = &threadMap{Roots: map[int]string{}, First: map[string]int{}}
		t.Bots[handle] = m
	}
	if m.Roots == nil {
		m.Roots = map[int]string{}
	}
	if m.First == nil {
		m.First = map[string]int{}
	}
	return m
}

func (t *threads) add(handle string, tgID int, root string) {
	if tgID == 0 || root == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.bot(handle)
	m.Roots[tgID] = root
	m.Order = append(m.Order, tgID)
	if _, ok := m.First[root]; !ok {
		m.First[root] = tgID
	}
	for len(m.Order) > maxThreads {
		old := m.Order[0]
		m.Order = m.Order[1:]
		if r := m.Roots[old]; m.First[r] == old {
			delete(m.First, r)
		}
		delete(m.Roots, old)
	}
	t.saveSoon()
}

func (t *threads) root(handle string, tgID int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bot(handle).Roots[tgID]
}

func (t *threads) tg(handle, root string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bot(handle).First[root]
}

func (t *threads) saveSoon() {
	t.dirty = true
	if t.timer == nil && t.path != "" {
		t.timer = time.AfterFunc(2*time.Second, t.save)
	}
}

func (t *threads) save() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.timer = nil
	if !t.dirty || t.path == "" {
		return
	}
	data, err := json.Marshal(t)
	if err == nil {
		err = os.WriteFile(t.path, data, 0o600)
	}
	if err != nil {
		log.Printf("telegram: %v", err)
	}
	t.dirty = false
}
