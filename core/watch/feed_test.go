package watch

import (
	"strings"
	"testing"
)

func TestFeed(t *testing.T) {
	rss := `<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title>
<item><title>  Hello
 world </title><link>https://x.test/1</link><guid>post-1</guid><pubDate>Mon, 21 Dec 2026 10:00:00 GMT</pubDate></item>
<item><title>No guid</title><link>https://x.test/2</link></item></channel></rss>`
	out, err := Feed([]byte(rss))
	if err != nil {
		t.Fatal(err)
	}
	items := Items(out)
	if len(items) != 2 || items[0].Key != "id:post-1" || items[1].Key != "id:https://x.test/2" || !strings.Contains(items[0].Text, `"title":"Hello world"`) {
		t.Fatalf("rss = %s → %+v", out, items)
	}
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><title>Releases</title>
<entry><id>tag:github.com,2008:Repository/1/v1.2.0</id><title>v1.2.0</title><updated>2026-12-20T10:00:00Z</updated>
<link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/v1.2.0"/></entry></feed>`
	out, err = Feed([]byte(atom))
	if err != nil {
		t.Fatal(err)
	}
	items = Items(out)
	if len(items) != 1 || !strings.HasPrefix(items[0].Key, "id:tag:github.com") || !strings.Contains(items[0].Text, "releases/tag/v1.2.0") {
		t.Fatalf("atom = %s", out)
	}
	rdf := `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>X</title></channel><item><title>One</title><link>https://y.test/1</link><dc:date>2026-12-01</dc:date></item></rdf:RDF>`
	if out, err := Feed([]byte(rdf)); err != nil || !strings.Contains(out, `"date":"2026-12-01"`) {
		t.Errorf("rdf = %s %v", out, err)
	}
	if _, err := Feed([]byte("<html><body>hi</body></html>")); err == nil || !strings.Contains(err.Error(), "not an RSS or Atom feed") {
		t.Errorf("html: %v", err)
	}
	if _, err := Feed([]byte("not xml")); err == nil {
		t.Error("not xml passed")
	}
	if out, _ := Feed([]byte(`<rss><channel></channel></rss>`)); out != "[]" {
		t.Errorf("empty = %s", out)
	}
}
