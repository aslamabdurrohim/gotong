package web

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// ToMarkdown turns an HTML page into readable markdown: headings, lists,
// paragraphs and links survive; scripts, styles, menus and footers are
// dropped. It is a forgiving scanner, not a full HTML parser: the goal is
// text a model can read, like photocopying a page without the adverts.
func ToMarkdown(doc string, base *url.URL) (title, md string) {
	c := converter{base: base}
	c.run(doc)
	title = strings.TrimSpace(collapseSpace(html.UnescapeString(c.title.String())))
	return title, tidy(string(c.out))
}

// Elements whose content is never shown.
var rawTags = map[string]bool{"script": true, "style": true, "noscript": true, "template": true,
	"svg": true, "canvas": true, "iframe": true, "object": true, "textarea": true, "select": true}

// Page furniture: menus, footers, side bars, forms.
var skipTags = map[string]bool{"nav": true, "footer": true, "aside": true, "form": true, "button": true, "dialog": true}

var blockTags = map[string]bool{"p": true, "div": true, "section": true, "article": true, "main": true,
	"header": true, "table": true, "ul": true, "ol": true, "dl": true, "figure": true, "figcaption": true,
	"blockquote": true, "address": true, "details": true, "summary": true, "body": true, "center": true}

type converter struct {
	base  *url.URL
	out   buf
	title strings.Builder

	inTitle  bool
	pre      int
	skipTag  string // inside a skipped element (menus etc.)
	skipNest int
	links    []link // open <a> elements
}

type link struct {
	href  string
	start int // out.Len() when the link opened
}

func (c *converter) run(s string) {
	for i := 0; i < len(s); {
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			c.text(s[i:])
			return
		}
		if lt > 0 {
			c.text(s[i : i+lt])
		}
		i += lt
		switch {
		case strings.HasPrefix(s[i:], "<!--"):
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				return
			}
			i += 4 + end + 3
			continue
		case strings.HasPrefix(s[i:], "<!") || strings.HasPrefix(s[i:], "<?"):
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				return
			}
			i += end + 1
			continue
		}
		name, attrs, closing, selfClose, n := parseTag(s[i:])
		if n == 0 { // a lone "<" in text
			c.text("<")
			i++
			continue
		}
		i += n
		if !closing && rawTags[name] && !selfClose {
			// Skip to the matching close tag; its content is not HTML.
			end := indexFold(s[i:], "</"+name)
			if end < 0 {
				return
			}
			i += end
			if gt := strings.IndexByte(s[i:], '>'); gt >= 0 {
				i += gt + 1
			} else {
				return
			}
			continue
		}
		c.tag(name, attrs, closing, selfClose)
	}
}

// parseTag reads one tag at the start of s ("<a href=x>"). n is 0 when s does
// not start with a tag.
func parseTag(s string) (name string, attrs map[string]string, closing, selfClose bool, n int) {
	i := 1
	if i < len(s) && s[i] == '/' {
		closing = true
		i++
	}
	start := i
	for i < len(s) && (isAlnum(s[i]) || s[i] == '-' || s[i] == ':') {
		i++
	}
	if i == start {
		return "", nil, false, false, 0
	}
	name = strings.ToLower(s[start:i])
	attrs = map[string]string{}
	for i < len(s) {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return name, attrs, closing, selfClose, len(s)
		}
		if s[i] == '>' {
			return name, attrs, closing, selfClose, i + 1
		}
		if s[i] == '/' {
			selfClose = true
			i++
			continue
		}
		ks := i
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		key := strings.ToLower(s[ks:i])
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		val := ""
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && isSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				i++
				vs := i
				for i < len(s) && s[i] != q {
					i++
				}
				val = s[vs:i]
				if i < len(s) {
					i++
				}
			} else {
				vs := i
				for i < len(s) && !isSpace(s[i]) && s[i] != '>' {
					i++
				}
				val = s[vs:i]
			}
		}
		if key != "" {
			attrs[key] = html.UnescapeString(val)
		}
	}
	return name, attrs, closing, selfClose, len(s)
}

func (c *converter) tag(name string, attrs map[string]string, closing, selfClose bool) {
	if c.skipTag != "" {
		if name == c.skipTag {
			if closing {
				c.skipNest--
				if c.skipNest == 0 {
					c.skipTag = ""
				}
			} else if !selfClose {
				c.skipNest++
			}
		}
		return
	}
	if !closing && skipTags[name] && !selfClose {
		c.skipTag, c.skipNest = name, 1
		return
	}
	if name == "title" {
		c.inTitle = !closing
		return
	}
	switch name {
	case "br":
		c.out.WriteString("\n")
	case "hr":
		c.out.WriteString("\n\n---\n\n")
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if closing {
			c.out.WriteString("\n\n")
		} else {
			c.out.WriteString("\n\n" + strings.Repeat("#", int(name[1]-'0')) + " ")
		}
	case "li":
		if !closing {
			c.out.WriteString("\n- ")
		}
	case "dt", "tr":
		c.out.WriteString("\n")
	case "dd":
		if !closing {
			c.out.WriteString("\n  ")
		}
	case "td", "th":
		if !closing {
			c.out.WriteString(" | ")
		}
	case "pre":
		if closing {
			if c.pre > 0 {
				c.pre--
			}
			c.out.WriteString("\n```\n\n")
		} else {
			c.pre++
			c.out.WriteString("\n\n```\n")
		}
	case "a":
		if closing {
			c.closeLink()
		} else {
			c.links = append(c.links, link{href: c.resolve(attrs["href"]), start: c.out.Len()})
		}
	default:
		if blockTags[name] {
			c.out.WriteString("\n\n")
		}
	}
}

func (c *converter) closeLink() {
	if len(c.links) == 0 {
		return
	}
	l := c.links[len(c.links)-1]
	c.links = c.links[:len(c.links)-1]
	if l.href == "" || l.start > c.out.Len() {
		return
	}
	inner := string(c.out[l.start:])
	text := strings.TrimSpace(inner)
	if text == "" || strings.ContainsAny(text, "\n") || text == l.href {
		return
	}
	c.out = c.out[:l.start]
	if inner[0] == ' ' {
		c.out.WriteString(" ")
	}
	c.out.WriteString("[" + text + "](" + l.href + ")")
}

func (c *converter) resolve(href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if c.base != nil {
		u = c.base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func (c *converter) text(s string) {
	if c.skipTag != "" {
		return
	}
	s = html.UnescapeString(s)
	if c.inTitle {
		c.title.WriteString(s)
		return
	}
	if c.pre > 0 {
		c.out.WriteString(s)
		return
	}
	s = collapseSpace(s)
	if s == " " && len(c.out) > 0 && c.out[len(c.out)-1] == ' ' {
		return
	}
	c.out.WriteString(s)
}

var spaceRun = regexp.MustCompile(`[ \t\r\n\f\v\x{00a0}]+`)

func collapseSpace(s string) string { return spaceRun.ReplaceAllString(s, " ") }

var manyNewlines = regexp.MustCompile(`\n{3,}`)

// tidy trims each line and removes empty table rows and extra blank lines.
func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := lines[:0]
	inCode := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "```" {
			inCode = !inCode
			out = append(out, "```")
			continue
		}
		if inCode {
			out = append(out, strings.TrimRight(l, " \t"))
			continue
		}
		l = strings.TrimSpace(l)
		if strings.Trim(l, "| -") == "" && l != "---" {
			l = ""
		}
		l = strings.TrimPrefix(l, "| ")
		out = append(out, l)
	}
	s = strings.Join(out, "\n")
	s = strings.ReplaceAll(s, "```\n```\n", "")
	return strings.TrimSpace(manyNewlines.ReplaceAllString(s, "\n\n"))
}

// indexFold finds sub in s, ignoring ASCII case.
func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); {
		j := strings.IndexByte(s[i:], sub[0])
		if j < 0 {
			return -1
		}
		i += j
		if i+len(sub) <= len(s) && strings.EqualFold(s[i:i+len(sub)], sub) {
			return i
		}
		i++
	}
	return -1
}

// buf is a byte buffer that, unlike strings.Builder, can be cut back.
type buf []byte

func (b *buf) WriteString(s string) { *b = append(*b, s...) }
func (b buf) Len() int              { return len(b) }

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }
