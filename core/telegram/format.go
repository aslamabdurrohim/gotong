package telegram

import (
	"html"
	"regexp"
	"strings"
)

// MaxText is the most characters Telegram shows in one message.
const MaxText = 4096

// chunkLimit leaves room for the HTML tags ToHTML adds.
const chunkLimit = 3300

var (
	reBold   = regexp.MustCompile(`\*\*([^*\n]+?)\*\*|__([^_\n]+?)__`)
	reItalic = regexp.MustCompile(`(^|[\s(])[*_]([^*_\s][^*_\n]*?)[*_]([\s).,!?:;]|$)`)
	reLink   = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^\s)]+)\)`)
	reCode   = regexp.MustCompile("`([^`\n]+)`")
	reHead   = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	reBullet = regexp.MustCompile(`^(\s*)[-*+]\s+`)
	reTag    = regexp.MustCompile(`<[^>]+>`)
)

// ToHTML turns an agent's Markdown into the small HTML Telegram reads:
// bold, italic, code, code blocks and links. Headings become bold lines,
// list dashes become bullets and tables are shown as code blocks.
func ToHTML(md string) string {
	var out []string
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	inCode := false
	var block []string // lines of a code block or a table
	flush := func() {
		if block != nil {
			out = append(out, "<pre>"+html.EscapeString(strings.Join(block, "\n"))+"</pre>")
			block = nil
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if inCode {
				if block == nil {
					block = []string{}
				}
				flush()
			} else {
				flush()
				block = []string{}
			}
			inCode = !inCode
			continue
		}
		if inCode {
			block = append(block, line)
			continue
		}
		if strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|") {
			if strings.Trim(trimmed, "|-: ") == "" {
				continue // the |---|---| line under a table's header
			}
			if block == nil {
				block = []string{}
			}
			block = append(block, trimmed)
			continue
		}
		flush()
		if m := reHead.FindStringSubmatch(trimmed); m != nil {
			out = append(out, "<b>"+inline(m[1])+"</b>")
			continue
		}
		line = reBullet.ReplaceAllString(line, "$1• ")
		out = append(out, inline(line))
	}
	if inCode && block == nil {
		block = []string{}
	}
	flush()
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// inline formats one line: code spans first (nothing inside them is
// formatted), then links, bold and italic, on escaped text.
func inline(s string) string {
	var codes []string
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		codes = append(codes, "<code>"+html.EscapeString(m[1:len(m)-1])+"</code>")
		return "\x00" + string(rune('A'+len(codes)-1)) + "\x00"
	})
	var links []string
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		p := reLink.FindStringSubmatch(m)
		links = append(links, `<a href="`+html.EscapeString(p[2])+`">`+html.EscapeString(p[1])+"</a>")
		return "\x01" + string(rune('A'+len(links)-1)) + "\x01"
	})
	s = html.EscapeString(s)
	s = reBold.ReplaceAllStringFunc(s, func(m string) string {
		p := reBold.FindStringSubmatch(m)
		return "<b>" + p[1] + p[2] + "</b>"
	})
	s = reItalic.ReplaceAllString(s, "$1<i>$2</i>$3")
	for i, l := range links {
		s = strings.Replace(s, "\x01"+string(rune('A'+i))+"\x01", l, 1)
	}
	for i, c := range codes {
		s = strings.Replace(s, "\x00"+string(rune('A'+i))+"\x00", c, 1)
	}
	return s
}

// StripHTML is the plain text of ToHTML's output, for when Telegram
// refuses the HTML.
func StripHTML(s string) string {
	return html.UnescapeString(reTag.ReplaceAllString(s, ""))
}

// Split cuts Markdown into parts that fit in one Telegram message each,
// at line ends. A code block cut in two is closed and opened again.
func Split(md string) []string {
	var parts []string
	var cur []string
	size := 0
	fence := "" // the opening ``` line of a block we are in
	push := func() {
		if len(cur) == 0 {
			return
		}
		if fence != "" {
			cur = append(cur, "```")
		}
		parts = append(parts, strings.Join(cur, "\n"))
		cur, size = nil, 0
		if fence != "" {
			cur, size = []string{fence}, len(fence)+1
		}
	}
	for _, line := range strings.Split(md, "\n") {
		for len(line) > chunkLimit { // one very long line
			cut := chunkLimit
			for cut > 0 && !utf8Start(line[cut]) {
				cut--
			}
			if size > 0 {
				push()
			}
			cur, size = append(cur, line[:cut]), cut
			push()
			line = line[cut:]
		}
		if size+len(line)+1 > chunkLimit {
			push()
		}
		cur = append(cur, line)
		size += len(line) + 1
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			if fence == "" {
				fence = strings.TrimSpace(line)
			} else {
				fence = ""
			}
		}
	}
	fence = "" // nothing to close at the end
	push()
	if len(parts) == 0 {
		return []string{""}
	}
	return parts
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
