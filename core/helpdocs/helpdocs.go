// Package helpdocs searches Gotong's own docs (package docs) by key words,
// so an agent can answer "how do I …" questions about Gotong.
//
// The docs are cut into sections: one per heading, and one per top-level
// "- **Name:**" item (features.md is mostly such items). A section scores
// by how many of the question's words it holds, with words in its title
// counting more.
package helpdocs

import (
	"io/fs"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/aslamabdurrohim/gotong/docs"
)

// Section is one part of a doc.
type Section struct {
	File  string // features.md
	Title string // "Chat › Voice notes"
	Text  string
}

var (
	once     sync.Once
	sections []Section
)

var item = regexp.MustCompile(`^- \*\*([^*]+)\*\*`)

// split cuts a Markdown doc into sections.
func split(file, src string) []Section {
	var out []Section
	heading, title := "", ""
	var b strings.Builder
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, Section{File: file, Title: title, Text: t})
		}
		b.Reset()
	}
	for _, line := range strings.Split(src, "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
			flush()
			heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
			title = heading
		case item.MatchString(line):
			flush()
			name := strings.TrimRight(item.FindStringSubmatch(line)[1], ": ")
			title = name
			if heading != "" {
				title = heading + " › " + name
			}
		}
		b.WriteString(line + "\n")
	}
	flush()
	return out
}

func load() {
	for _, name := range docs.Names {
		b, err := fs.ReadFile(docs.Files, name)
		if err != nil {
			continue
		}
		sections = append(sections, split(name, string(b))...)
	}
}

var stop = map[string]bool{"the": true, "and": true, "how": true, "can": true, "what": true, "does": true, "for": true,
	"with": true, "this": true, "that": true, "from": true, "you": true, "your": true, "are": true, "use": true,
	"gotong": true, "into": true, "when": true, "which": true, "about": true, "there": true, "where": true, "why": true}

// words are the lowercased words of s worth matching (3+ letters).
func words(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(w) >= 3 && !stop[w] {
			out = append(out, w)
		}
	}
	return out
}

// Search returns the sections that best match the question, best first.
// A word found in few sections counts more than a common one ("message").
func Search(question string, limit int) []Section {
	once.Do(load)
	q := words(question)
	if len(q) == 0 {
		return nil
	}
	weight := map[string]float64{}
	for _, w := range q {
		n := 0
		for _, s := range sections {
			if strings.Contains(strings.ToLower(s.Text), w) {
				n++
			}
		}
		weight[w] = math.Log(float64(len(sections)+1) / float64(n+1))
	}
	type hit struct {
		s     Section
		score float64
	}
	var hits []hit
	for _, s := range sections {
		title, text := strings.ToLower(s.Title), strings.ToLower(s.Text)
		score := 0.0
		for _, w := range q {
			// A word may be the start of a longer one (remind → reminder).
			if strings.Contains(title, w) {
				score += 2 * weight[w]
			}
			if strings.Contains(text, w) {
				score += weight[w]
			}
		}
		if score > 0 {
			hits = append(hits, hit{s, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Section, len(hits))
	for i, h := range hits {
		out[i] = h.s
	}
	return out
}
