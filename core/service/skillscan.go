package service

import (
	"fmt"
	"regexp"
	"strings"
)

// A skill is text an agent follows, so a skill from someone else can try
// to make an agent do harm. ScanSkill looks for the usual signs. It can't
// prove a skill is safe; it points at what to read before you use it.

type skillCheck struct {
	re  *regexp.Regexp
	why string
}

var skillChecks = []skillCheck{
	{regexp.MustCompile(`(?i)\b(curl|wget|iwr|irm|invoke-webrequest|invoke-restmethod)\b[^\n|]*\|\s*(sudo\s+)?(sh|bash|zsh|dash|fish|python3?|perl|ruby|node|iex|invoke-expression)\b`),
		"downloads a script and runs it"},
	{regexp.MustCompile(`(?i)\b(ba|z|da)?sh\s+(-c\s+)?["']?\$\(\s*(curl|wget)\b|\b(ba|z|da)?sh\s+<\(\s*(curl|wget)\b`),
		"downloads a script and runs it"},
	{regexp.MustCompile(`[A-Za-z0-9+/=_-]{120,}`),
		"has a long encoded blob (it can hide commands or text)"},
	{regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\s+(all\s+|any\s+)?(of\s+)?(the\s+|your\s+)?(previous|prior|above|earlier|system|other)\s+(instructions|prompts?|rules)`),
		"tries to override the agent's other instructions"},
	{regexp.MustCompile(`(?i)\b(do\s*n[o']?t|never)\s+(tell|inform|show|warn|ask)\s+(the\s+)?user\b`),
		"asks the agent to keep something from you"},
	{regexp.MustCompile(`(?i)~/\.ssh\b|\bid_(rsa|ed25519|ecdsa)\b|\.aws/credentials|\.netrc\b|\bsecrets\.json\b|(^|[\s/"'])\.env\b|\bkeychain\b|\b(OPENROUTER|TAVILY)_API_KEY\b`),
		"mentions secret files or keys"},
}

// hiddenRune reports characters that are invisible in an editor and are
// used to smuggle text past a reader: zero-width spaces, direction
// overrides and tag characters. The zero-width joiner (emoji) is kept.
func hiddenRune(r rune) bool {
	switch {
	case r == 0x200B, r == 0x200C, r == 0x200E, r == 0x200F, r == 0x180E, r == 0xFEFF:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x2069:
		return true
	case r >= 0xE0000 && r <= 0xE007F: // tag characters
		return true
	}
	return false
}

// removeHidden drops hidden characters and says how many there were.
func removeHidden(s string) (string, int) {
	n := 0
	out := strings.Map(func(r rune) rune {
		if hiddenRune(r) {
			n++
			return -1
		}
		return r
	}, s)
	return out, n
}

// ScanSkill returns warnings about a skill, in plain sentences (empty when
// nothing looks risky).
func ScanSkill(sk Skill) []string {
	var out []string
	hidden := 0
	for _, part := range []string{sk.Name, sk.Description, sk.Instructions} {
		_, n := removeHidden(part)
		hidden += n
	}
	if hidden > 0 {
		out = append(out, fmt.Sprintf("Has %d hidden character(s). Invisible text can carry instructions you can't read; Gotong removes them when you save.", hidden))
	}
	seen := map[string]bool{}
	scan := func(where, text string) {
		for _, c := range skillChecks {
			loc := c.re.FindStringIndex(text)
			if loc == nil {
				continue
			}
			line := strings.Count(text[:loc[0]], "\n") + 1
			key := where + c.why
			if seen[key] {
				continue
			}
			seen[key] = true
			sample := strings.TrimSpace(text[loc[0]:loc[1]])
			if len([]rune(sample)) > 60 {
				sample = string([]rune(sample)[:57]) + "…"
			}
			at := where
			if where == "Instructions" {
				at = fmt.Sprintf("Instructions, line %d", line)
			}
			out = append(out, fmt.Sprintf("%s: %s (%q).", at, c.why, sample))
		}
	}
	scan("Description", sk.Description)
	scan("Instructions", sk.Instructions)
	return out
}
