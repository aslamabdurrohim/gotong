package codetools

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Commands get only what go and git need, never the server's keys: go test
// runs code an agent may have written.
func TestRunEnv(t *testing.T) {
	env := RunEnv([]string{
		"PATH=/bin", "HOME=/h", "GOPATH=/g", "GOFLAGS=-mod=mod", "CGO_ENABLED=0", "LC_ALL=C",
		"OPENROUTER_API_KEY=sk-1", "TAVILY_API_KEY=tv", "ANTHROPIC_API_KEY=a", "GOTONG_HOME=/x",
		"AWS_SECRET_ACCESS_KEY=s", "GITHUB_TOKEN=t", "SSH_AUTH_SOCK=/s", "Path=C:\\w",
		"GOOGLE_API_KEY=g", "GOOGLE_APPLICATION_CREDENTIALS=/k.json", "GO111MODULE=on", "GOPROXY=https://p",
	})
	got := strings.Join(env, "\n")
	for _, keep := range []string{"PATH=/bin", "HOME=/h", "GOPATH=/g", "GOFLAGS=-mod=mod", "CGO_ENABLED=0", "LC_ALL=C", "Path=C:\\w", "GO111MODULE=on", "GOPROXY=https://p"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%s was dropped", keep)
		}
	}
	for _, drop := range []string{"OPENROUTER", "TAVILY", "ANTHROPIC", "GOTONG", "AWS", "GITHUB", "SSH_AUTH", "GOOGLE"} {
		if strings.Contains(got, drop) {
			t.Errorf("%s was passed on:\n%s", drop, got)
		}
	}
}

func TestRunHidesKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses env")
	}
	if _, err := exec.LookPath("env"); err != nil {
		t.Skip("no env program")
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-secret")
	t.Setenv("GOFLAGS", "-count=1")
	out, failed := Dir{Path: t.TempDir()}.Run(context.Background(), "env")
	if failed {
		t.Fatal(out)
	}
	if strings.Contains(out, "sk-secret") || !strings.Contains(out, "GOFLAGS=-count=1") {
		t.Errorf("env = %s", out)
	}
}
