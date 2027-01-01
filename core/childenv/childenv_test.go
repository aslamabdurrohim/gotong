package childenv

import (
	"slices"
	"testing"
)

// parent holds every secret Gotong may have in its environment, in mixed
// case, next to ordinary variables.
var parent = []string{
	"PATH=/usr/bin", "HOME=/home/sam", "LANG=en_US.UTF-8",
	"OPENROUTER_API_KEY=sk-or-secret", "tavily_api_key=tvly-secret",
	"GOTONG_TOKEN=gts_secret", "GOTONG_HOME=/data", "Gotong_Model=x",
	"ANTHROPIC_API_KEY=sk-ant-secret",
}

func TestWithout(t *testing.T) {
	got := Without(parent)
	want := []string{"PATH=/usr/bin", "HOME=/home/sam", "LANG=en_US.UTF-8", "ANTHROPIC_API_KEY=sk-ant-secret"}
	if !slices.Equal(got, want) {
		t.Errorf("Without = %v, want %v", got, want)
	}
	got = Without(parent, "anthropic_api_key", "HOME")
	if !slices.Equal(got, []string{"PATH=/usr/bin", "LANG=en_US.UTF-8"}) {
		t.Errorf("Without with extra = %v", got)
	}
	if !Secret("gotong_token") || Secret("PATH") {
		t.Error("Secret")
	}
}
