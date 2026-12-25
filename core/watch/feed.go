package watch

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
)

// FeedItem is one post of an RSS or Atom feed.
type FeedItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link,omitempty"`
	Date  string `json:"date,omitempty"`
}

// Feed reads an RSS 2.0, RSS 1.0 (RDF) or Atom feed and returns its posts
// as a JSON list (each with an "id"), so Items can read it like any tool's
// answer.
func Feed(data []byte) (string, error) {
	var doc struct {
		XMLName xml.Name
		Channel struct {
			Items []rssItem `xml:"item"`
		} `xml:"channel"`
		Items   []rssItem   `xml:"item"`  // RSS 1.0: items next to the channel
		Entries []atomEntry `xml:"entry"` // Atom
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return "", errors.New("this is not an RSS or Atom feed (" + err.Error() + ")")
	}
	var out []FeedItem
	switch strings.ToLower(doc.XMLName.Local) {
	case "rss", "rdf":
		items := append(doc.Channel.Items, doc.Items...)
		for _, it := range items {
			fi := FeedItem{ID: first(it.GUID, it.Link, it.Title), Title: clean(it.Title), Link: strings.TrimSpace(it.Link), Date: first(it.PubDate, it.Date)}
			out = append(out, fi)
		}
	case "feed":
		for _, e := range doc.Entries {
			link := ""
			for _, l := range e.Links {
				if l.Rel == "" || l.Rel == "alternate" {
					link = l.Href
					break
				}
			}
			out = append(out, FeedItem{ID: first(e.ID, link, e.Title), Title: clean(e.Title), Link: link, Date: first(e.Updated, e.Published)})
		}
	default:
		return "", errors.New("this is not an RSS or Atom feed (it starts with <" + doc.XMLName.Local + ">)")
	}
	if len(out) > MaxItems {
		out = out[:MaxItems]
	}
	if out == nil {
		out = []FeedItem{}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	GUID    string `xml:"guid"`
	PubDate string `xml:"pubDate"`
	Date    string `xml:"http://purl.org/dc/elements/1.1/ date"`
}

type atomEntry struct {
	ID        string `xml:"id"`
	Title     string `xml:"title"`
	Updated   string `xml:"updated"`
	Published string `xml:"published"`
	Links     []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
	} `xml:"link"`
}

func first(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }
