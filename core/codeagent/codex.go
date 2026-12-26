package codeagent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Codex is OpenAI's Codex CLI (`codex exec`), signed in with the user's
// ChatGPT plan.
//
// Its rules come from a permissions profile Gotong writes to
// $CODEX_HOME/gotong.config.toml and selects with `-p gotong`:
//
//   - every command Codex runs is in Codex's sandbox: it may read the
//     disk, except Gotong's data folder, the private folders (keys, other
//     agents' settings) and Codex's own sign-in and history; it may write
//     only in the task's folder; it has no network;
//   - web search is off.
//
// The task's own Codex settings (.codex/config.toml in the folder, written
// by agents) are used by Codex only in a project the user marked as
// trusted, so Gotong refuses to run when Codex trusts the task's folder.
// `--ignore-rules` drops command rules files, `--ephemeral` keeps no
// session files. The job goes in on standard input ("-").
var Codex = Provider{
	ID: "codex", Name: "Codex", Command: "codex", Sandboxed: true, ModelHint: "gpt-5-codex",
	Login: "run codex once on the server and choose Sign in with ChatGPT",
	args:  codexArgs,
	parse: parseCodex,
	// With one of these set, Codex bills the API key, not the ChatGPT plan.
	dropEnv: []string{"OPENAI_API_KEY", "CODEX_API_KEY"},
}

// codexProfileName is the profile Gotong writes and selects (-p).
const codexProfileName = "gotong"

// codexHomeFiles are files in Codex's own folder that its commands may not
// read: the sign-in, and other sessions' history.
var codexHomeFiles = []string{"auth.json", "sessions", "history.jsonl", "archived_sessions"}

// codexHome is Codex's folder ($CODEX_HOME, or ~/.codex).
func codexHome() string {
	if h := strings.TrimSpace(os.Getenv("CODEX_HOME")); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

func codexArgs(s Settings, dir string, private []string, _ string) ([]string, error) {
	home := codexHome()
	if home == "" {
		return nil, errors.New("Codex: can't find the home folder; set CODEX_HOME for the server")
	}
	if p, ok := codexTrusts(home, dir); ok {
		return nil, fmt.Errorf("Codex trusts the folder %s, so it would use the task's own Codex settings, which agents can write. "+
			"Remove that folder's trust_level from %s and try again", p, filepath.Join(home, "config.toml"))
	}
	if err := writeCodexProfile(home, dir, private); err != nil {
		return nil, fmt.Errorf("Codex: could not write Gotong's settings for it: %w", err)
	}
	args := []string{"exec", "-p", codexProfileName, "--ephemeral", "--ignore-rules", "--web-search", "disabled", "--json"}
	if s.Model != "" {
		args = append(args, "-m", s.Model)
	}
	return append(args, "-"), nil
}

// codexProfile is the text of $CODEX_HOME/gotong.config.toml.
func codexProfile(home, dir string, private []string) string {
	var deny []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || !filepath.IsAbs(p) {
			return
		}
		for _, q := range []string{filepath.Clean(p), realPath(p)} {
			if q == "" || seen[q] || within(q, dir) {
				continue // never deny the task's folder or a folder in it
			}
			seen[q] = true
			deny = append(deny, q)
		}
	}
	for _, p := range private {
		add(p)
	}
	userHome, _ := os.UserHomeDir()
	for _, d := range privateDirs {
		if userHome != "" {
			add(filepath.Join(userHome, strings.TrimPrefix(d, "~/")))
		}
	}
	for _, f := range codexHomeFiles {
		add(filepath.Join(home, f))
	}

	var b strings.Builder
	b.WriteString("# Written by Gotong for the coding jobs it hands to Codex (codex exec -p gotong).\n")
	b.WriteString("# Gotong writes this file again before each job, so changes here are lost.\n")
	b.WriteString("default_permissions = \"gotong\"\n")
	b.WriteString("web_search = \"disabled\"\n\n")
	b.WriteString("[permissions.gotong.filesystem]\n")
	b.WriteString("\":root\" = \"read\"\n")
	for _, p := range deny {
		fmt.Fprintf(&b, "%s = \"none\"\n", tomlString(p))
	}
	b.WriteString("\":project_roots\" = \"write\"\n")
	return b.String()
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// writeCodexProfile writes the profile in one step, so a job never reads a
// half-written file.
func writeCodexProfile(home, dir string, private []string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	path := filepath.Join(home, codexProfileName+".config.toml")
	tmp, err := os.CreateTemp(home, ".gotong-*.toml")
	if err != nil {
		return err
	}
	if _, err := tmp.WriteString(codexProfile(home, dir, private)); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// tomlString writes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// projectHeader matches a [projects."<path>"] table header in config.toml.
var projectHeader = regexp.MustCompile(`^\s*\[\s*projects\s*\.\s*("(?:[^"\\]|\\.)*"|'[^']*')\s*\]\s*(#.*)?$`)

// trustedLine matches trust_level = "trusted".
var trustedLine = regexp.MustCompile(`^\s*trust_level\s*=\s*["']trusted["']`)

// codexTrusts reports a folder that the user's Codex config marks as
// trusted and that holds dir (or is dir).
func codexTrusts(home, dir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return "", false
	}
	dirs := []string{filepath.Clean(dir), realPath(dir)}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	current := ""
	for sc.Scan() {
		line := sc.Text()
		if m := projectHeader.FindStringSubmatch(line); m != nil {
			current = tomlKey(m[1])
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			current = ""
			continue
		}
		if current == "" || !trustedLine.MatchString(line) {
			continue
		}
		for _, d := range dirs {
			for _, p := range []string{filepath.Clean(current), realPath(current)} {
				if p != "" && filepath.IsAbs(p) && within(d, p) {
					return current, true
				}
			}
		}
	}
	return "", false
}

// tomlKey reads a quoted TOML key.
func tomlKey(q string) string {
	if strings.HasPrefix(q, "'") {
		return strings.Trim(q, "'")
	}
	if s, err := strconv.Unquote(q); err == nil {
		return s
	}
	return strings.Trim(q, `"`)
}

// codexEvent is the part of a `codex exec --json` line we read.
type codexEvent struct {
	Type string `json:"type"`
	Item struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

// parseCodex reads Codex's JSON lines: the last agent message is the
// answer, each finished item is a step, and turn.failed or error means it
// stopped without finishing.
func parseCodex(out []byte) (Result, error) {
	var r Result
	var problem string
	seen := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var ev codexEvent
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		seen = true
		switch ev.Type {
		case "item.completed":
			r.Turns++
			if ev.Item.Type == "agent_message" && strings.TrimSpace(ev.Item.Text) != "" {
				r.Answer = strings.TrimSpace(ev.Item.Text)
			}
		case "turn.failed":
			r.Failed, problem = true, ev.Error.Message
		case "error":
			r.Failed, problem = true, ev.Message
		}
	}
	if !seen {
		return Result{}, errors.New("Codex's answer is not JSON lines")
	}
	if r.Failed && problem != "" {
		problem = strings.TrimFunc(problem, unicode.IsSpace)
		if r.Answer == "" {
			r.Answer = "(stopped: " + problem + ")"
		} else {
			r.Answer += "\n\n(stopped: " + problem + ")"
		}
	}
	return r, nil
}
