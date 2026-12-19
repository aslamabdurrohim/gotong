package service

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Installing skills that come from outside (a GitHub repo with SKILL.md
// files): each skill keeps the text files next to its SKILL.md
// (references, templates), and an agent reads one with use_skill and the
// file's path. Gotong never runs them.

// Limits for a skill's files.
const (
	MaxSkillFile      = 200_000   // bytes, one file
	MaxSkillFilesSize = 2_000_000 // bytes, all files of one skill
	MaxSkillFiles     = 100       // files per skill
)

// SkillFile is a file that came with a skill; see store.SkillFile.
type SkillFile = store.SkillFile

// InstallSkill is one skill to install: what its SKILL.md says, plus its
// other files.
type InstallSkill struct {
	Skill Skill
	Files []SkillFile
}

// CheckSkillFile says why a file can't be kept with a skill ("" = it can).
func CheckSkillFile(p string, content []byte) string {
	switch {
	case !validSkillPath(p):
		return "its path is not a plain relative path"
	case len(content) > MaxSkillFile:
		return fmt.Sprintf("too big (%d KB; at most %d KB)", len(content)/1000, MaxSkillFile/1000)
	case !utf8.Valid(content) || strings.ContainsRune(string(content), 0):
		return "not a text file"
	}
	return ""
}

func validSkillPath(p string) bool {
	if p == "" || len(p) > 300 || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || path.Clean(p) != p {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." || part == "." || part == "" || strings.HasPrefix(part, ".git") {
			return false
		}
	}
	return true
}

// CheckInstall checks skills as InstallSkills would, without saving: the
// names of the ones that replace an existing skill, or an error.
func (s *Service) CheckInstall(list []InstallSkill, agents []string) (replaces []string, err error) {
	if len(list) == 0 {
		return nil, errors.New("no skills to install")
	}
	seen := map[string]bool{}
	for i := range list {
		sk := list[i].Skill
		if err := cleanSkill(&sk); err != nil {
			return nil, fmt.Errorf("skill %q: %v", list[i].Skill.Name, err)
		}
		if seen[sk.Name] {
			return nil, fmt.Errorf("two skills are named %q", sk.Name)
		}
		seen[sk.Name] = true
		if err := checkFiles(list[i].Files); err != nil {
			return nil, fmt.Errorf("skill %q: %v", sk.Name, err)
		}
	}
	for _, h := range agents {
		if _, ok := s.Agent(h); !ok {
			return nil, fmt.Errorf("agents: @%s does not exist", h)
		}
	}
	all, err := s.st.ListSkills(context.Background())
	if err != nil {
		return nil, err
	}
	for _, old := range all {
		if seen[old.Name] {
			replaces = append(replaces, old.Name)
		}
	}
	sort.Strings(replaces)
	return replaces, nil
}

func checkFiles(fs []SkillFile) error {
	if len(fs) > MaxSkillFiles {
		return fmt.Errorf("too many files (%d; at most %d)", len(fs), MaxSkillFiles)
	}
	total := 0
	seen := map[string]bool{}
	for _, f := range fs {
		if why := CheckSkillFile(f.Path, []byte(f.Content)); why != "" {
			return fmt.Errorf("file %s: %s", f.Path, why)
		}
		if seen[f.Path] {
			return fmt.Errorf("file %s twice", f.Path)
		}
		seen[f.Path] = true
		total += len(f.Content)
	}
	if total > MaxSkillFilesSize {
		return fmt.Errorf("its files are too big together (%d KB; at most %d KB)", total/1000, MaxSkillFilesSize/1000)
	}
	return nil
}

// InstallSkills saves skills with their files. A skill with the same name
// as an existing one replaces it (an update): its instructions and files
// change, and the agents that used it keep it. agents get every skill.
func (s *Service) InstallSkills(list []InstallSkill, agents []string) ([]SkillView, error) {
	if _, err := s.CheckInstall(list, agents); err != nil {
		return nil, err
	}
	ctx := context.Background()
	all, err := s.st.ListSkills(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string]Skill{}
	for _, sk := range all {
		byName[sk.Name] = sk
	}
	views, _ := s.Skills()
	usedBy := map[string][]string{}
	for _, v := range views {
		usedBy[v.Name] = v.Agents
	}
	var out []SkillView
	for _, in := range list {
		sk := in.Skill
		_ = cleanSkill(&sk)
		who := append(append([]string{}, usedBy[sk.Name]...), agents...)
		var saved SkillView
		if old, ok := byName[sk.Name]; ok {
			sk.ID = old.ID
			saved, err = s.SaveSkill(sk, false, who)
		} else {
			saved, err = s.SaveSkill(sk, true, who)
		}
		if err != nil {
			return out, fmt.Errorf("skill %q: %v", sk.Name, err)
		}
		if err := s.st.SetSkillFiles(ctx, saved.ID, in.Files); err != nil {
			return out, fmt.Errorf("skill %q files: %v", sk.Name, err)
		}
		out = append(out, saved)
	}
	s.emitSkills()
	return out, nil
}

// skillFilesNote lists a skill's files for the agent that loaded it.
func (s *Service) skillFilesNote(sk Skill) string {
	fs, err := s.st.ListSkillFiles(context.Background(), sk.ID)
	if err != nil || len(fs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n---\nFiles that come with this skill. When the instructions point to one, read it with use_skill (name ")
	fmt.Fprintf(&b, "%q, file \"<path>\"). They are text to read; nothing here runs them:", sk.Name)
	for _, f := range fs {
		fmt.Fprintf(&b, "\n- %s (%s)", f.Path, kb(f.Size))
	}
	return b.String()
}

func kb(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1000)
}

// LoadSkillFile returns one file of a skill agent handle may use.
func (s *Service) LoadSkillFile(handle, name, file string) (string, error) {
	s.mu.Lock()
	a, ok := s.agents[handle]
	s.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown agent @%s", handle)
	}
	name = strings.ToLower(strings.TrimSpace(name))
	file = strings.TrimPrefix(strings.TrimSpace(file), "./")
	for _, sk := range s.skillsOf(a) {
		if sk.Name != name {
			continue
		}
		f, err := s.st.SkillFile(context.Background(), sk.ID, file)
		if errors.Is(err, store.ErrNotFound) {
			fs, _ := s.st.ListSkillFiles(context.Background(), sk.ID)
			var paths []string
			for _, x := range fs {
				paths = append(paths, x.Path)
			}
			if len(paths) == 0 {
				return "", fmt.Errorf("skill %q has no files", name)
			}
			return "", fmt.Errorf("skill %q has no file %q; its files: %s", name, file, strings.Join(paths, ", "))
		}
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("File %s of skill %q:\n\n%s", f.Path, sk.Name, f.Content), nil
	}
	return s.LoadSkill(handle, name) // says which skills it has
}
