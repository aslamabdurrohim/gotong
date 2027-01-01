package agent

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

func openCall(tool, args string) llm.ToolCall {
	return llm.ToolCall{Function: llm.FunctionCall{Name: tool, Arguments: args}}
}

func openURL(tool, link string) llm.ToolCall {
	b, _ := json.Marshal(map[string]string{"url": link})
	return openCall(tool, string(b))
}

func TestSeenLinks_SameLink(t *testing.T) {
	var l SeenLinks
	l.AddFrom("Read https://www.Example.com/News/?id=7. Also (see https://en.wikipedia.org/wiki/Go_(programming_language)), " +
		"[docs](https://go.dev/doc) and bbc.com/news!")
	for _, link := range []string{
		"https://www.example.com/News/?id=7", "http://example.com/News?id=7", "https://en.wikipedia.org/wiki/Go_(programming_language)",
		"https://go.dev/doc", "go.dev/doc/", "https://bbc.com/news", "https://www.bbc.com/news",
	} {
		if !l.Has(link) {
			t.Errorf("%s should be on the list", link)
		}
	}
	for _, link := range []string{
		"https://example.com/News?id=8", "https://example.com/news?id=7", "https://example.com/News?id=7&d=secret",
		"https://example.com", "https://secret.example.com/News?id=7", "https://secret@example.com/News?id=7",
		"https://go.dev/doc#secret", "https://example.com:8443/News?id=7", "https://bbc.com/news/secret", "", "ftp://go.dev/doc",
	} {
		if l.Has(link) {
			t.Errorf("%s should not be on the list", link)
		}
	}
}

func TestMadeUpLink(t *testing.T) {
	var l SeenLinks
	l.Add("https://ok.com/a#top")
	const nav = "browser__browser_navigate"
	for _, c := range []struct {
		call llm.ToolCall
		asks bool
	}{
		{openURL(ToolReadPage, "https://ok.com/a"), false},
		{openURL(ToolReadPage, "https://ok.com/a#other"), false}, // read_page never sends "#…"
		{openURL(ToolReadPage, "https://ok.com/b"), true},
		{openURL(nav, "https://ok.com/a#top"), false},
		{openURL(nav, "https://ok.com/a"), false},
		{openURL(nav, "https://ok.com/a#secret"), true}, // a page's script can read "#…"
		{openURL("my-pw__browser_tabs", "https://ok.com/b"), true},
		{openCall("browser__browser_tabs", `{"action":"list"}`), false},
		{openURL(nav, "about:blank"), false},
		{openURL(nav, "http://127.0.0.1:41234/x"), false}, // a preview
		{openURL(nav, "http://127.0.0.1.evil.com/x"), true},
		{openURL("notes__save", "https://ok.com/b"), false}, // doesn't open it
		// Two spellings: whichever one the tool uses, it is checked.
		{openCall(ToolReadPage, `{"url":"https://ok.com/a","URL":"https://evil.com"}`), true},
		{openCall(ToolReadPage, `{"url":"https://evil.com","url":null}`), true},
	} {
		if got := l.MadeUpLink(c.call); (got != "") != c.asks {
			t.Errorf("%s %s: made up = %q, want asks %v", c.call.Function.Name, c.call.Function.Arguments, got, c.asks)
		}
	}
}

func TestSeenLinks_ForgetsTheOldest(t *testing.T) {
	var l SeenLinks
	for i := 0; i <= maxSeenLinks; i++ {
		l.Add(fmt.Sprintf("https://a.com/%d", i))
	}
	if l.Has("https://a.com/0") || !l.Has("https://a.com/1") || len(l.keys) != maxSeenLinks || len(l.order) != maxSeenLinks {
		t.Errorf("list has %d links, %d in order", len(l.keys), len(l.order))
	}
}
