package main

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// Public, read-only MCP servers that need no account or keys:
//   - the official MCP "Everything" reference server (a program run with npx),
//     pinned to a version; it has test tools such as echo;
//   - DeepWiki's remote server (Streamable HTTP), which reads public GitHub repos.
const (
	everythingPkg = "@modelcontextprotocol/server-everything@2.4.0"
	deepwikiURL   = "https://mcp.deepwiki.com/mcp"
)

// toolsOf returns the tools of one MCP server, by model-facing name.
func toolsOf(a *app.App, server string) []string {
	var out []string
	for _, t := range a.CurrentInfo().Tools {
		if strings.HasPrefix(t, server+"__") {
			out = append(out, t)
		}
	}
	return out
}

// onlyTools makes a policy that allows just the given tools without asking
// and sets every other non-built-in tool to Never (so test agents can't
// reach anything else, e.g. the Everything server's printEnv).
func onlyTools(a *app.App, allow ...string) map[string]string {
	p := map[string]string{}
	for _, t := range a.CurrentInfo().Tools {
		if strings.HasPrefix(t, "builtin__") {
			continue
		}
		p[t] = agent.PolicyDeny
	}
	for _, t := range allow {
		p[t] = agent.PolicyAuto
	}
	return p
}

func findTool(ts []string, part string) string {
	for _, t := range ts {
		if strings.Contains(strings.ToLower(t), part) {
			return t
		}
	}
	return ""
}

// usedTool reports whether a run called tool without an error.
func usedTool(evs []evt, tool string) bool {
	for _, e := range evs {
		if t, ok := e.data.(service.RunTool); ok && t.Phase == "end" && t.Tool == tool && !t.IsError {
			return true
		}
	}
	return false
}

func mcpAndSkillScenarios(a *app.App, rec *recorder, mainCh string) {
	svc := a.Service

	check("MCP: add the official Everything server (npx), an agent uses its echo tool", func() error {
		if _, err := exec.LookPath("npx"); err != nil {
			return fmt.Errorf("npx not found (install Node.js): %v", err)
		}
		srv, err := a.SaveMCPServer("everything", mcphost.ServerConfig{Command: "npx", Args: []string{"-y", everythingPkg, "stdio"}}, true)
		if err != nil {
			return err
		}
		if !srv.Running {
			return fmt.Errorf("not connected: %s", srv.Error)
		}
		echo := findTool(toolsOf(a, "everything"), "echo")
		if echo == "" {
			return fmt.Errorf("no echo tool among %v", srv.Tools)
		}
		_, err = svc.SaveAgent(agent.Agent{Handle: "mcptester", Model: config.DefaultModel(), UseTools: true,
			SystemPrompt: "When asked to echo something, call the echo tool and then repeat exactly what it returned.",
			ToolPolicy:   onlyTools(a, echo)}, true)
		if err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@mcptester use the echo tool to echo the text GOTONG-MCP-OK"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		if !usedTool(evs, echo) || !strings.Contains(runEnds(evs)[0].Message.Text, "GOTONG-MCP-OK") {
			return fmt.Errorf("echo used=%v, reply=%q", usedTool(evs, echo), runEnds(evs)[0].Message.Text)
		}
		return nil
	}())

	check("MCP: add DeepWiki (remote URL), an agent reads a public repo's wiki", func() error {
		srv, err := a.SaveMCPServer("deepwiki", mcphost.ServerConfig{URL: deepwikiURL}, true)
		if err != nil {
			return err
		}
		if !srv.Running {
			return fmt.Errorf("not connected: %s", srv.Error)
		}
		structure := findTool(toolsOf(a, "deepwiki"), "read_wiki_structure")
		if structure == "" {
			return fmt.Errorf("no read_wiki_structure tool among %v", srv.Tools)
		}
		cur, _ := svc.Agent("mcptester")
		cur.ToolPolicy = onlyTools(a, structure)
		if _, err := svc.SaveAgent(cur, false); err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@mcptester use the DeepWiki read_wiki_structure tool for the repo modelcontextprotocol/go-sdk and name one of its topics."); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		if !usedTool(evs, structure) {
			return fmt.Errorf("the tool was not called successfully; reply=%q", runEnds(evs)[0].Message.Text)
		}
		return nil
	}())

	check("MCP: removing a server removes its tools; mcp.json keeps the rest", func() error {
		if err := a.DeleteMCPServer("everything"); err != nil {
			return err
		}
		if ts := toolsOf(a, "everything"); len(ts) != 0 {
			return fmt.Errorf("tools still listed: %v", ts)
		}
		list, err := a.MCPServers()
		if err != nil || len(list) != 1 || list[0].Name != "deepwiki" {
			return fmt.Errorf("servers after remove: %+v (%v)", list, err)
		}
		return a.DeleteMCPServer("deepwiki")
	}())

	check("skills: an agent loads a skill with use_skill and follows it", func() error {
		_, err := svc.SaveSkill(service.Skill{Name: "pirate-greeting",
			Description:  "Use when the user asks for a pirate greeting.",
			Instructions: "Greet like a pirate in one short sentence and end your reply with the exact word PIRATEGOTONG."},
			true, []string{"assistant"})
		if err != nil {
			return err
		}
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@assistant give me a pirate greeting"); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		reply := runEnds(evs)[0].Message.Text
		if !usedTool(evs, service.UseSkillTool) || !strings.Contains(reply, "PIRATEGOTONG") {
			return fmt.Errorf("use_skill used=%v, reply=%q", usedTool(evs, service.UseSkillTool), reply)
		}
		return nil
	}())
}
