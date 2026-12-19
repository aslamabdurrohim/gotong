package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func fakeGitHub(t *testing.T, files map[string]string) *atomic.Int32 {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: "me-skills-abc1234/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/me/skills/tarball" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GOTONG_GITHUB_API", srv.URL)
	return &hits
}

func TestInstallSkillsTool(t *testing.T) {
	hits := fakeGitHub(t, map[string]string{
		"skills/notes/SKILL.md":       "---\nname: meeting-notes\ndescription: Use for meeting notes\n---\nWrite notes. See template.md.",
		"skills/notes/template.md":    "# Notes template",
		"skills/release/SKILL.md":     "---\nname: release-notes\ndescription: Use for release notes\n---\nList the changes.",
		"skills/release/images/x.png": "\x89PNG\x00",
	})
	svc, fn, ctx := builderSvc(t)
	a := &App{}
	h := tools.NewFuncHost()
	a.addInstallSkillsTool(h, fn)
	call := args(map[string]any{"source": "https://github.com/me/skills", "agents": []string{"writer"}})

	// The check before the card downloads once; the card says what comes.
	if _, err := a.prepareInstall(ctx, fn, call); err != nil {
		t.Fatal(err)
	}
	var c llm.ToolCall
	c.Function.Name = agent.ToolInstallSkills
	c.Function.Arguments = string(call)
	d := a.describeCall(c)
	for _, want := range []string{"Install 2 skill(s) from github.com/me/skills (commit abc1234) for @writer", "• meeting-notes [+1 file(s)]: Use for meeting notes", "Left out: skills/release/images/x.png: not a text file", "never runs them"} {
		if !strings.Contains(d, want) {
			t.Errorf("card lacks %q:\n%s", want, d)
		}
	}
	if v, _ := svc.Skills(); len(v) != 0 {
		t.Fatal("the check saved skills")
	}

	// After "Install": the same download is saved, not fetched again.
	res, err := h.Call(ctx, "install_skills", call)
	if err != nil || res.IsError || !strings.Contains(res.Text, "Installed 2 skill(s)") {
		t.Fatalf("install: %+v %v", res, err)
	}
	if hits.Load() != 1 {
		t.Errorf("downloads = %d, want 1", hits.Load())
	}
	if f, err := svc.LoadSkillFile("writer", "meeting-notes", "template.md"); err != nil || !strings.Contains(f, "# Notes template") {
		t.Errorf("file: %q %v", f, err)
	}

	// Again: an update, and the card says so. No agents named: the caller gets them.
	again := args(map[string]any{"source": "me/skills", "skills": []string{"release-notes"}})
	if _, err := a.prepareInstall(ctx, fn, again); err != nil {
		t.Fatal(err)
	}
	c.Function.Arguments = string(again)
	if d := a.describeCall(c); !strings.Contains(d, "for @assistant") || !strings.Contains(d, "Replaces your skills with the same name: release-notes") {
		t.Errorf("update card:\n%s", d)
	}

	// Mistakes go back to the agent before any card.
	for bad, want := range map[string]string{
		`{"source":"https://gitlab.com/me/skills"}`:  "only GitHub",
		`{"source":"me/nope"}`:                       "private repos",
		`{"source":"me/skills","skills":["ghost"]}`:  "ghost not found",
		`{"source":"me/skills","agents":["nobody"]}`: "@nobody does not exist",
	} {
		if _, err := a.prepareInstall(ctx, fn, []byte(bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", bad, err, want)
		}
	}
	// Only agents that can build agents.
	if _, err := a.prepareInstall(agent.WithAgent(ctx, "writer"), fn, call); err == nil {
		t.Error("an agent without Can build agents installed skills")
	}
}
