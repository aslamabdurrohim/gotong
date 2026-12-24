// Package watch turns a tool's answer into a list of items, so a watcher
// can tell which ones are new. It never calls a model: it is the free
// check in front of a scheduled task (the doorbell, not the guard).
//
// A JSON answer is read as a list: a top-level array, or the first array
// inside an object ("items", "issues", "data", …). Anything else is read
// line by line. Each item has a key: its "id", "number", "url" … when it
// has one, or a hash of its text.
package watch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Item is one thing in a tool's answer.
type Item struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// MaxItemText cuts one item's text (a big JSON object).
const MaxItemText = 800

// MaxItems is the most items read from one answer.
const MaxItems = 500

// listKeys are tried first when an object holds the list.
var listKeys = []string{"items", "issues", "pull_requests", "data", "results", "nodes", "messages", "events", "notifications", "list", "entries"}

// idKeys name an item's own ID, best first.
var idKeys = []string{"id", "node_id", "number", "uuid", "key", "url", "html_url", "link", "guid"}

// Items reads a tool's answer as a list of items.
func Items(answer string) []Item {
	answer = strings.TrimSpace(answer)
	var v any
	if (strings.HasPrefix(answer, "[") || strings.HasPrefix(answer, "{")) && json.Unmarshal([]byte(answer), &v) == nil {
		return jsonItems(v)
	}
	var out []Item
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, Item{Key: hash(line), Text: cut(line)})
		if len(out) == MaxItems {
			break
		}
	}
	return out
}

func jsonItems(v any) []Item {
	list, ok := v.([]any)
	if !ok {
		obj, isObj := v.(map[string]any)
		if !isObj {
			return []Item{oneItem(v)}
		}
		list, ok = findList(obj)
		if !ok {
			return []Item{oneItem(v)}
		}
	}
	out := make([]Item, 0, len(list))
	for _, e := range list {
		out = append(out, oneItem(e))
		if len(out) == MaxItems {
			break
		}
	}
	return out
}

func findList(obj map[string]any) ([]any, bool) {
	for _, k := range listKeys {
		if l, ok := obj[k].([]any); ok {
			return l, true
		}
	}
	// Else the first array, by key name (maps have no order).
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if l, ok := obj[k].([]any); ok {
			return l, true
		}
	}
	return nil, false
}

func oneItem(e any) Item {
	b, _ := json.Marshal(e) // map keys come out sorted: the same object hashes the same
	text := string(b)
	if s, ok := e.(string); ok {
		text = s
	}
	if obj, ok := e.(map[string]any); ok {
		for _, k := range idKeys {
			if id, has := obj[k]; has && id != nil && fmt.Sprint(id) != "" {
				return Item{Key: k + ":" + fmt.Sprint(id), Text: cut(text)}
			}
		}
	}
	return Item{Key: hash(text), Text: cut(text)}
}

// Filter keeps items that contain one of include (when given) and none of
// exclude; case is ignored.
func Filter(items []Item, include, exclude []string) []Item {
	var out []Item
	for _, it := range items {
		t := strings.ToLower(it.Text)
		if len(include) > 0 && !containsAny(t, include) {
			continue
		}
		if containsAny(t, exclude) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func containsAny(text string, words []string) bool {
	for _, w := range words {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// Fingerprint is one hash of all the items: it changes when any item does.
func Fingerprint(items []Item) string {
	h := sha256.New()
	for _, it := range items {
		h.Write([]byte(it.Key))
		h.Write([]byte{0})
		h.Write([]byte(it.Text))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// New returns the items whose keys are not in seen.
func New(items []Item, seen []string) []Item {
	known := make(map[string]bool, len(seen))
	for _, k := range seen {
		known[k] = true
	}
	var out []Item
	for _, it := range items {
		if !known[it.Key] {
			out = append(out, it)
			known[it.Key] = true // the same item twice in one answer counts once
		}
	}
	return out
}

// Remember puts the items' keys in front of seen (newest first) and keeps
// at most max keys.
func Remember(seen []string, items []Item, max int) []string {
	out := make([]string, 0, len(seen)+len(items))
	in := map[string]bool{}
	for _, it := range items {
		if !in[it.Key] {
			in[it.Key] = true
			out = append(out, it.Key)
		}
	}
	for _, k := range seen {
		if !in[k] {
			in[k] = true
			out = append(out, k)
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// Text is the items as the agent reads them: at most maxItems items and
// about maxChars characters, then how many more there were.
func Text(items []Item, maxItems, maxChars int) string {
	var b strings.Builder
	shown := 0
	for _, it := range items {
		line := "- " + strings.ReplaceAll(it.Text, "\n", " ") + "\n"
		if shown == maxItems || (shown > 0 && b.Len()+len(line) > maxChars) {
			break
		}
		b.WriteString(line)
		shown++
	}
	if more := len(items) - shown; more > 0 {
		fmt.Fprintf(&b, "(and %d more)\n", more)
	}
	return strings.TrimRight(b.String(), "\n")
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "h:" + hex.EncodeToString(h[:8])
}

func cut(s string) string {
	if utf8.RuneCountInString(s) <= MaxItemText {
		return s
	}
	return string([]rune(s)[:MaxItemText]) + "…"
}
