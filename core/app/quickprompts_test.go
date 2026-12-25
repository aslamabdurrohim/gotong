package app

import (
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
)

func TestQuickPrompts(t *testing.T) {
	a := &App{dir: t.TempDir()}
	if l := a.QuickPrompts(); len(l) != 0 {
		t.Fatalf("start = %+v", l)
	}
	got, err := a.SetQuickPrompts([]config.QuickPrompt{{Name: " /Summary ", Text: " Sum up this channel. "}, {Name: "tl-dr", Text: "Short please"}})
	if err != nil || len(got) != 2 || got[0] != (config.QuickPrompt{Name: "summary", Text: "Sum up this channel."}) {
		t.Fatalf("set = %+v %v", got, err)
	}
	// Kept in settings.json.
	s, _ := config.LoadSettings(a.dir)
	if len(s.QuickPrompts) != 2 {
		t.Errorf("saved = %+v", s.QuickPrompts)
	}
	for _, bad := range [][]config.QuickPrompt{
		{{Name: "two words", Text: "x"}},
		{{Name: "a", Text: "x"}, {Name: "A", Text: "y"}},
		{{Name: "empty", Text: "  "}},
		{{Name: "", Text: "x"}},
	} {
		if _, err := a.SetQuickPrompts(bad); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	if l := a.QuickPrompts(); len(l) != 2 {
		t.Errorf("a refused change changed the list: %+v", l)
	}
	if l, err := a.SetQuickPrompts(nil); err != nil || len(l) != 0 {
		t.Errorf("clear = %+v %v", l, err)
	}
}
