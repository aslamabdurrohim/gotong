package helpdocs

import (
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	cases := map[string]string{
		"how do I record a voice note?":           "Voice notes",
		"set a reminder about a message":          "Remind me",
		"how to share my team with a friend link": "Share a team by link",
	}
	for q, want := range cases {
		hits := Search(q, 3)
		if len(hits) == 0 {
			t.Errorf("%q: no hits", q)
			continue
		}
		found := false
		for _, h := range hits {
			if strings.Contains(h.Title, want) {
				found = true
			}
		}
		if !found {
			var titles []string
			for _, h := range hits {
				titles = append(titles, h.Title)
			}
			t.Errorf("%q: want %q in %v", q, want, titles)
		}
	}
	if hits := Search("the and how", 3); hits != nil {
		t.Errorf("stop words matched: %v", hits)
	}
	if len(sections) < 50 {
		t.Errorf("only %d sections", len(sections))
	}
}

func TestSplit(t *testing.T) {
	s := split("f.md", "# Top\nintro\n## Chat\n- **Files:** attach.\n  more\n- **Edit:** fix it.\n")
	if len(s) != 4 || s[2].Title != "Chat › Files" || !strings.Contains(s[2].Text, "more") || s[3].Title != "Chat › Edit" {
		t.Fatalf("sections = %+v", s)
	}
}
