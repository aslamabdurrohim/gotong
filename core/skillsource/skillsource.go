// Package skillsource finds skills (SKILL.md files and the text files next
// to them) in a public GitHub repository, for installing them in Gotong.
//
// It downloads the repository once, as a tarball, and reads it in memory:
// nothing is written to disk and nothing in it runs.
package skillsource

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// Limits on what is downloaded and kept.
const (
	MaxDownload   = 50 << 20  // compressed tarball
	MaxUnpacked   = 200 << 20 // all files read from it
	MaxSkills     = 60
	maxSkillMDLen = 400_000
)

// Source is a GitHub repository, maybe a branch or tag and a folder in it.
type Source struct {
	Owner, Repo string
	Ref         string // "" = the default branch
	Path        string // "" = the whole repo
}

func (s Source) String() string {
	out := "github.com/" + s.Owner + "/" + s.Repo
	if s.Ref != "" || s.Path != "" {
		ref := s.Ref
		if ref == "" {
			ref = "HEAD"
		}
		out += "/tree/" + ref
		if s.Path != "" {
			out += "/" + s.Path
		}
	}
	return out
}

var namePart = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

// ParseSource reads "owner/repo", "github.com/owner/repo",
// "https://github.com/owner/repo(.git)", or ".../tree/<ref>/<folder>".
func ParseSource(s string) (Source, error) {
	s = strings.TrimSpace(s)
	bad := fmt.Errorf("source: give a GitHub repo, like obra/superpowers or https://github.com/obra/superpowers (got %q)", s)
	if s == "" {
		return Source{}, bad
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
			return Source{}, fmt.Errorf("source: only GitHub repos can be installed (github.com/owner/repo), not %q", s)
		}
		s = u.Path
	} else {
		s = strings.TrimPrefix(strings.TrimPrefix(s, "www."), "github.com/")
	}
	parts := strings.Split(strings.Trim(s, "/"), "/")
	if len(parts) < 2 {
		return Source{}, bad
	}
	src := Source{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git")}
	if !namePart.MatchString(src.Owner) || !namePart.MatchString(src.Repo) {
		return Source{}, bad
	}
	rest := parts[2:]
	if len(rest) > 0 {
		if (rest[0] != "tree" && rest[0] != "blob") || len(rest) < 2 {
			return Source{}, bad
		}
		src.Ref = rest[1]
		if src.Ref == "HEAD" {
			src.Ref = ""
		}
		p := strings.Join(rest[2:], "/")
		p = strings.TrimSuffix(strings.TrimSuffix(p, "/SKILL.md"), "SKILL.md")
		if p != "" && (path.Clean(p) != p || strings.HasPrefix(p, "..")) {
			return Source{}, bad
		}
		src.Path = p
	}
	if src.Ref != "" && !regexp.MustCompile(`^[A-Za-z0-9_.\-/]{1,200}$`).MatchString(src.Ref) {
		return Source{}, bad
	}
	return src, nil
}

// Found is what a repository holds.
type Found struct {
	Source  Source
	Commit  string // short commit ID of what was downloaded
	Skills  []service.InstallSkill
	Dirs    map[string]string   // skill name → its folder in the repo
	Skipped []string            // what was left out, and why
	Warn    map[string][]string // skill name → signs it could make an agent do harm
}

// Names lists the skills found, sorted.
func (f *Found) Names() []string {
	var out []string
	for _, s := range f.Skills {
		out = append(out, s.Skill.Name)
	}
	sort.Strings(out)
	return out
}

// Only keeps the named skills; an unknown name is an error.
func (f *Found) Only(names []string) error {
	if len(names) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(strings.TrimSpace(n))] = true
	}
	var keep []service.InstallSkill
	for _, s := range f.Skills {
		if want[s.Skill.Name] {
			keep = append(keep, s)
			delete(want, s.Skill.Name)
		}
	}
	if len(want) > 0 {
		var missing []string
		for n := range want {
			missing = append(missing, n)
		}
		sort.Strings(missing)
		return fmt.Errorf("skills: %s not found in %s; it has: %s", strings.Join(missing, ", "), f.Source, strings.Join(f.Names(), ", "))
	}
	f.Skills = keep
	return nil
}

// Fetcher downloads repositories from GitHub.
type Fetcher struct {
	API    string // default https://api.github.com
	Client *http.Client
}

// Fetch downloads src and finds its skills.
func (f Fetcher) Fetch(ctx context.Context, src Source) (*Found, error) {
	api := strings.TrimRight(f.API, "/")
	if api == "" {
		api = "https://api.github.com"
	}
	c := f.Client
	if c == nil {
		c = &http.Client{Timeout: 90 * time.Second}
	}
	u := fmt.Sprintf("%s/repos/%s/%s/tarball", api, url.PathEscape(src.Owner), url.PathEscape(src.Repo))
	if src.Ref != "" {
		u += "/" + src.Ref
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "gotong-skill-install")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub: %v", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		what := "the repo " + src.Owner + "/" + src.Repo
		if src.Ref != "" {
			what += " (branch or tag " + src.Ref + ")"
		}
		return nil, fmt.Errorf("GitHub has no public %s. Check the name; private repos can't be installed", what)
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("GitHub refused the download for now (too many requests from this server). Try again in an hour")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered HTTP %d for %s", resp.StatusCode, src)
	}
	if resp.ContentLength > MaxDownload {
		return nil, fmt.Errorf("the repo is too big to install skills from (%d MB; at most %d MB). Point to the skills folder of a smaller repo", resp.ContentLength>>20, MaxDownload>>20)
	}
	return Find(&limitReader{r: resp.Body, n: MaxDownload}, src)
}

// limitReader fails (instead of stopping quietly) past n bytes.
type limitReader struct {
	r io.Reader
	n int64
}

var errTooBig = errors.New("the repo is too big to install skills from")

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errTooBig
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	return n, err
}

type entry struct {
	path string
	data []byte
}

// Find reads a GitHub tarball (gzip) and finds the skills in it.
func Find(r io.Reader, src Source) (*Found, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("the download is not a tarball: %v", err)
	}
	tr := tar.NewReader(gz)
	found := &Found{Source: src, Dirs: map[string]string{}, Warn: map[string][]string{}}
	var files []entry
	read := int64(0)
	prefix := ""
	if src.Path != "" {
		prefix = src.Path + "/"
	}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading the download: %v", err)
		}
		top, rel, ok := strings.Cut(h.Name, "/")
		if found.Commit == "" {
			// GitHub names the top folder owner-repo-<commit>.
			if i := strings.LastIndex(top, "-"); i >= 0 {
				found.Commit = top[i+1:]
			}
		}
		if !ok || h.Typeflag != tar.TypeReg || rel == "" {
			continue // folders, links and the like: never followed
		}
		if prefix != "" && !strings.HasPrefix(rel, prefix) && rel != src.Path {
			continue
		}
		if hidden(rel) {
			continue
		}
		if h.Size > maxSkillMDLen && path.Base(rel) != "SKILL.md" {
			files = append(files, entry{path: rel}) // too big: noted below, not read
			continue
		}
		read += h.Size
		if read > MaxUnpacked {
			return nil, errTooBig
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxSkillMDLen+1))
		if err != nil {
			return nil, fmt.Errorf("reading the download: %v", err)
		}
		files = append(files, entry{path: rel, data: b})
	}

	// Skill folders: where a SKILL.md is. A file belongs to the deepest one.
	var dirs []string
	md := map[string][]byte{}
	for _, f := range files {
		if path.Base(f.path) == "SKILL.md" {
			d := path.Dir(f.path)
			dirs = append(dirs, d)
			md[d] = f.data
		}
	}
	if len(dirs) == 0 {
		where := "the repo"
		if src.Path != "" {
			where = "folder " + src.Path
		}
		return nil, fmt.Errorf("%s has no SKILL.md files in %s. A skill is a folder with a SKILL.md file", src, where)
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) }) // deepest first
	owned := map[string][]entry{}
	for _, f := range files {
		if path.Base(f.path) == "SKILL.md" {
			continue
		}
		for _, d := range dirs {
			if d == "." || strings.HasPrefix(f.path, d+"/") {
				owned[d] = append(owned[d], f)
				break
			}
		}
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		sk, err := service.ParseSkill(string(md[d]))
		if err != nil {
			found.Skipped = append(found.Skipped, d+"/SKILL.md: "+err.Error())
			continue
		}
		if sk.Name == "" {
			sk.Name = path.Base(d)
		}
		sk.Name = strings.ToLower(strings.TrimSpace(sk.Name))
		if err := service.ValidSkill(sk); err != nil {
			found.Skipped = append(found.Skipped, d+"/SKILL.md: "+err.Error())
			continue
		}
		if _, dup := found.Dirs[sk.Name]; dup {
			found.Skipped = append(found.Skipped, d+"/SKILL.md: another skill is also named "+sk.Name)
			continue
		}
		in := service.InstallSkill{Skill: sk}
		warn := service.ScanSkill(sk)
		total := 0
		fs := owned[d]
		sort.Slice(fs, func(i, j int) bool { return fs[i].path < fs[j].path })
		for _, f := range fs {
			rel := strings.TrimPrefix(f.path, d+"/")
			if d == "." {
				rel = f.path
			}
			why := ""
			switch {
			case f.data == nil:
				why = fmt.Sprintf("too big (at most %d KB)", service.MaxSkillFile/1000)
			case len(in.Files) >= service.MaxSkillFiles:
				why = fmt.Sprintf("more than %d files", service.MaxSkillFiles)
			case total+len(f.data) > service.MaxSkillFilesSize:
				why = fmt.Sprintf("the files of this skill are over %d KB together", service.MaxSkillFilesSize/1000)
			default:
				why = service.CheckSkillFile(rel, f.data)
			}
			if why != "" {
				found.Skipped = append(found.Skipped, f.path+": "+why)
				continue
			}
			total += len(f.data)
			in.Files = append(in.Files, service.SkillFile{Path: rel, Content: string(f.data), Size: len(f.data)})
			for _, w := range service.ScanSkill(service.Skill{Instructions: string(f.data)}) {
				warn = append(warn, rel+": "+w)
			}
		}
		if len(found.Skills) >= MaxSkills {
			found.Skipped = append(found.Skipped, fmt.Sprintf("%s: more than %d skills; install a folder of the repo instead", d, MaxSkills))
			continue
		}
		found.Skills = append(found.Skills, in)
		found.Dirs[sk.Name] = d
		if len(warn) > 0 {
			found.Warn[sk.Name] = warn
		}
	}
	if len(found.Skills) == 0 {
		return nil, fmt.Errorf("no skill in %s could be read: %s", src, strings.Join(found.Skipped, "; "))
	}
	return found, nil
}

// hidden: files in .git, .github and other dot folders are not skills'.
func hidden(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}
