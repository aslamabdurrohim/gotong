package watch

import (
	"strings"
	"testing"
)

func TestItemsFromJSONAndLines(t *testing.T) {
	// A GitHub-like list: the key is "id" (it comes before "number").
	gh := `[{"id":11,"number":5,"title":"Login fails"},{"id":12,"number":6,"title":"Typo"}]`
	items := Items(gh)
	if len(items) != 2 || items[0].Key != "id:11" || !strings.Contains(items[1].Text, "Typo") {
		t.Fatalf("array = %+v", items)
	}
	// The list inside an object; items without an ID get a hash.
	wrapped := `{"total":2,"issues":[{"title":"a"},{"title":"b"}]}`
	items = Items(wrapped)
	if len(items) != 2 || !strings.HasPrefix(items[0].Key, "h:") || items[0].Key == items[1].Key {
		t.Fatalf("object = %+v", items)
	}
	// The same object with keys in another order hashes the same.
	if Items(`[{"a":1,"b":2}]`)[0].Key != Items(`[{"b":2,"a":1}]`)[0].Key {
		t.Error("key order changed the hash")
	}
	// An object without a list is one item; plain text is read line by line.
	if items := Items(`{"status":"ok"}`); len(items) != 1 {
		t.Errorf("one object = %+v", items)
	}
	items = Items("main.go:3: TODO one\n\n  main.go:9: TODO two  \n")
	if len(items) != 2 || items[1].Text != "main.go:9: TODO two" {
		t.Errorf("lines = %+v", items)
	}
	if Items("  ") != nil {
		t.Error("empty answer has items")
	}
	// A broken JSON-looking answer is read as lines.
	if items := Items("[not json\nsecond"); len(items) != 2 {
		t.Errorf("broken JSON = %+v", items)
	}
	long := strings.Repeat("x", MaxItemText+50)
	if it := Items(long)[0]; !strings.HasSuffix(it.Text, "…") {
		t.Error("long text not cut")
	}
}

func TestNewRememberFilterFingerprint(t *testing.T) {
	a := Items("one\ntwo\nthree")
	seen := Remember(nil, a[:2], 10)
	nw := New(a, seen)
	if len(nw) != 1 || nw[0].Text != "three" {
		t.Fatalf("new = %+v", nw)
	}
	if dup := New(Items("x\nx"), nil); len(dup) != 1 {
		t.Errorf("the same item twice counts once: %+v", dup)
	}
	seen = Remember(seen, nw, 2)
	if len(seen) != 2 || seen[0] != nw[0].Key {
		t.Errorf("remember keeps the newest first, at most 2: %v", seen)
	}

	f := Filter(Items("Bug: login\nFeature: dark mode\nbug in WIP draft"), []string{"BUG"}, []string{"wip"})
	if len(f) != 1 || f[0].Text != "Bug: login" {
		t.Errorf("filter = %+v", f)
	}
	if Fingerprint(Items("a\nb")) == Fingerprint(Items("a\nc")) || Fingerprint(Items("a")) != Fingerprint(Items("a")) {
		t.Error("fingerprint")
	}

	many := Items(strings.Repeat("item line\n", 1) + "b\nc\nd\ne")
	txt := Text(many, 2, 8000)
	if !strings.Contains(txt, "- item line\n- b") || !strings.HasSuffix(txt, "(and 3 more)") {
		t.Errorf("text = %q", txt)
	}
	if txt := Text(Items("aaaaaaaaaa\nbbbbbbbbbb"), 20, 15); !strings.Contains(txt, "(and 1 more)") {
		t.Errorf("char cap = %q", txt)
	}
}
