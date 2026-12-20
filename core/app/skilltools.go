package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/skillsource"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

type installArgs struct {
	Source string   `json:"source"`
	Skills []string `json:"skills"`
	Agents []string `json:"agents"`
}

// pendingInstall is a download waiting for the owner's answer.
type pendingInstall struct {
	at       time.Time
	found    *skillsource.Found
	agents   []string
	replaces []string
}

const installKeep = time.Hour // how long a download waits for the card's answer

var installs = struct {
	sync.Mutex
	m map[string]pendingInstall // raw tool arguments → download
}{m: map[string]pendingInstall{}}

// skillFetcher downloads repos; GOTONG_GITHUB_API points it at a test server.
func skillFetcher() skillsource.Fetcher {
	return skillsource.Fetcher{API: os.Getenv("GOTONG_GITHUB_API")}
}

func installKey(args json.RawMessage) string { return strings.TrimSpace(string(args)) }

// prepareInstall downloads the repo (or reuses a recent download of the
// same call) and checks that its skills can be installed.
func (a *App) prepareInstall(ctx context.Context, svc func() *service.Service, args json.RawMessage) (pendingInstall, error) {
	s, me, err := builderCaller(ctx, svc)
	if err != nil {
		return pendingInstall{}, err
	}
	key := installKey(args)
	installs.Lock()
	for k, p := range installs.m {
		if time.Since(p.at) > installKeep {
			delete(installs.m, k)
		}
	}
	p, ok := installs.m[key]
	installs.Unlock()
	if ok {
		return p, nil
	}
	var in installArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return pendingInstall{}, fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	src, err := skillsource.ParseSource(in.Source)
	if err != nil {
		return pendingInstall{}, err
	}
	found, err := skillFetcher().Fetch(ctx, src)
	if err != nil {
		return pendingInstall{}, err
	}
	if err := found.Only(in.Skills); err != nil {
		return pendingInstall{}, err
	}
	agents := []string{}
	for _, h := range in.Agents {
		if h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), "@"); h != "" {
			agents = append(agents, h)
		}
	}
	if len(agents) == 0 {
		agents = []string{me.Handle} // nobody named: the agent that installs them
	}
	replaces, err := s.CheckInstall(found.Skills, agents)
	if err != nil {
		return pendingInstall{}, err
	}
	p = pendingInstall{at: time.Now(), found: found, agents: agents, replaces: replaces}
	installs.Lock()
	installs.m[key] = p
	installs.Unlock()
	return p, nil
}

// describeInstall is the approval card's text.
func (a *App) describeInstall(call llm.ToolCall) string {
	installs.Lock()
	p, ok := installs.m[installKey(json.RawMessage(call.Function.Arguments))]
	installs.Unlock()
	if !ok {
		return ""
	}
	f := p.found
	var b strings.Builder
	commit := ""
	if f.Commit != "" {
		commit = " (commit " + f.Commit + ")"
	}
	fmt.Fprintf(&b, "Install %d skill(s) from %s%s for %s.\n", len(f.Skills), f.Source, commit, handlesText(p.agents))
	if len(p.replaces) > 0 {
		fmt.Fprintf(&b, "Replaces your skills with the same name: %s.\n", strings.Join(p.replaces, ", "))
	}
	sk := append([]service.InstallSkill{}, f.Skills...)
	sort.Slice(sk, func(i, j int) bool { return sk[i].Skill.Name < sk[j].Skill.Name })
	for _, s := range sk {
		files := ""
		if n := len(s.Files); n > 0 {
			files = fmt.Sprintf(" [+%d file(s)]", n)
		}
		fmt.Fprintf(&b, "\n• %s%s: %s", s.Skill.Name, files, oneLine(s.Skill.Description, 200))
		for _, w := range f.Warn[s.Skill.Name] {
			fmt.Fprintf(&b, "\n  ⚠ %s", oneLine(w, 200))
		}
	}
	if len(f.Skipped) > 0 {
		fmt.Fprintf(&b, "\n\nLeft out: %s", oneLine(strings.Join(f.Skipped, "; "), 600))
	}
	b.WriteString("\n\nFiles that come with a skill are kept as text for the agent to read; Gotong never runs them.")
	return b.String()
}

func (a *App) addInstallSkillsTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "install_skills",
			Description: "Install skills from a public GitHub repo into Gotong: every folder with a SKILL.md (like github.com/obra/superpowers or anthropics/skills). " +
				"Use this when the user asks to install or add skills from a link. The user sees the list of skills and approves or denies it. " +
				"Installing again updates skills with the same name. Files next to a SKILL.md come along as text the agent reads with use_skill (name, file).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"source": {"type":"string","description":"The GitHub repo: owner/repo, a github.com link, or a link to a folder (…/tree/main/skills/name)"},
				"skills": {"type":"array","items":{"type":"string"},"description":"Optional: only these skill names (default: all in the repo)"},
				"agents": {"type":"array","items":{"type":"string"},"description":"Handles of the agents that get the skills (default: you)"}},
				"required":["source"]}`),
			Timeout: 3 * time.Minute,
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			p, err := a.prepareInstall(ctx, svc, args)
			if err != nil {
				return "", err
			}
			installs.Lock()
			delete(installs.m, installKey(args))
			installs.Unlock()
			views, err := svc().InstallSkills(p.found.Skills, p.agents)
			if err != nil {
				return "", err
			}
			var names []string
			for _, v := range views {
				names = append(names, v.Name)
			}
			sort.Strings(names)
			msg := fmt.Sprintf("Installed %d skill(s) from %s for %s: %s.", len(views), p.found.Source, handlesText(p.agents), strings.Join(names, ", "))
			if len(p.replaces) > 0 {
				msg += " Updated (they were there before): " + strings.Join(p.replaces, ", ") + "."
			}
			if len(p.found.Skipped) > 0 {
				msg += " Left out: " + strings.Join(p.found.Skipped, "; ") + "."
			}
			msg += " Skills written for other apps may name tools Gotong doesn't have (like a Skill or Task tool): use use_skill for skills and your own tools for the rest."
			return msg, nil
		},
	})
}

// addSkillTool adds builtin__use_skill: an agent loads a skill's full
// instructions by name (it only sees names and descriptions until then).
func addSkillTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "use_skill",
			Description: "Load one of your skills by name and get its instructions. Do this before a task that matches a skill's description. " +
				"With file: read one of the files that come with the skill (its instructions list them).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"The skill's name"},` +
				`"file":{"type":"string","description":"Optional: a file of the skill, by its path, e.g. references/steps.md"}},"required":["name"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Name string `json:"name"`
				File string `json:"file"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", err
			}
			s, handle := svc(), agent.AgentFrom(ctx)
			if s == nil || handle == "" {
				return "", errors.New("skills are only available to agents")
			}
			if strings.TrimSpace(in.File) != "" {
				return s.LoadSkillFile(handle, in.Name, in.File)
			}
			return s.LoadSkill(handle, in.Name)
		},
	})
}
