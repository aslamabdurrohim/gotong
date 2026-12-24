package app

// Self-diagnosing for the running server: the diagnose and fix_issue tools
// (for agents that can build agents, normally @assistant) and Health for
// the app's "something is wrong" notice. They use the same checks and
// named repairs as `gotong-server doctor` (core/doctor): agents read
// everything doctor reads (never a key), and change files only through
// those repairs, after an approval card, with a backup first.
//
// Analogy: the agent is a mechanic who may plug in the diagnostic reader
// any time, but may only swap parts from a fixed list, and only after the
// owner says yes to each one. The old part is kept in the boot.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func (a *App) doctorEnv() doctor.Env {
	return doctor.Env{
		Dir: a.dir,
		KeySet: func() bool {
			if a.LLM != nil && a.LLM.APIKey != "" {
				return true
			}
			_, err := config.LoadAPIKey(a.dir, Keychain)
			return err == nil
		},
		DBCheck: sqlitestore.QuickCheck,
		// HealthURL stays empty: this is the running server.
	}
}

// Diagnose runs doctor's checks on this server, plus what only the
// running server knows: MCP servers that failed to start.
func (a *App) Diagnose() []doctor.Finding {
	var out []doctor.Finding
	for _, f := range doctor.Run(a.doctorEnv()) {
		if f.ID == "server" {
			continue // it is running: it is answering this
		}
		out = append(out, f)
	}
	if a.pool != nil {
		errs := a.pool.ErrorsCopy()
		names := make([]string, 0, len(errs))
		for n := range errs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, doctor.Finding{ID: "mcp-server:" + n, Status: doctor.Problem,
				Title:  "MCP server " + n,
				Detail: errs[n].Error() + ". Its tools are missing until it starts. Settings → MCP servers shows it and has Restart.",
				Fix:    doctor.MCPOffFix(n)})
		}
	}
	return out
}

// Health is what the app shows a notice for: the problems only (warnings
// such as an old backup are for diagnose and the doctor command).
func (a *App) Health() []doctor.Finding {
	out := []doctor.Finding{}
	for _, f := range a.Diagnose() {
		if f.Status == doctor.Problem {
			out = append(out, f)
		}
	}
	return out
}

// offeredFixes are the repairs fix_issue may make now, by ID.
func (a *App) offeredFixes(fs []doctor.Finding) map[string]doctor.Fix {
	m := map[string]doctor.Fix{}
	for _, f := range fs {
		if f.Fix != nil {
			m[f.Fix.ID] = *f.Fix
		}
	}
	if u := doctor.UndoFix(a.dir); u != nil {
		m[u.ID] = *u
	}
	return m
}

func formatFindings(fs []doctor.Finding, undo *doctor.Fix) string {
	var b strings.Builder
	mark := map[doctor.Status]string{doctor.OK: "ok", doctor.Warn: "WARNING", doctor.Problem: "PROBLEM"}
	for _, f := range fs {
		fmt.Fprintf(&b, "- %s: %s", mark[f.Status], f.Title)
		if f.Detail != "" {
			b.WriteString(": " + f.Detail)
		}
		b.WriteByte('\n')
		if f.Fix != nil {
			fmt.Fprintf(&b, "  repair (fix_issue %q): %s. %s\n", f.Fix.ID, f.Fix.Label, f.Fix.Change)
		}
	}
	if undo != nil {
		fmt.Fprintf(&b, "\nThe last repair can be undone (fix_issue %q): %s\n", undo.ID, undo.Change)
	}
	return b.String()
}

const diagnoseNote = `
Only the repairs listed above exist; fix_issue asks the owner first and backs up the files. ` +
	`For anything else (an agent's model, a wrong setting, a key), tell the owner what to change and where in the app; ` +
	`for an agent's error, list_agents shows its model and list_models whether that model still exists.`

type fixIssueArgs struct {
	Fix string `json:"fix"`
}

func (a *App) addDoctorTools(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "diagnose",
			Description: "Check Gotong itself when something goes wrong: the data folder, settings.json, mcp.json and its programs, " +
				"agents.json, the OpenRouter key (set or not; never shown), the database, free disk, backups and MCP servers that failed. " +
				"Shows each problem in plain words and the repairs fix_issue can make. Read only.",
		},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			if _, _, err := builderCaller(ctx, svc); err != nil {
				return "", err
			}
			fs := a.Diagnose()
			head := "Everything looks fine."
			switch doctor.Worst(fs) {
			case doctor.Problem:
				head = "Found problems."
			case doctor.Warn:
				head = "No problems, some warnings."
			}
			return head + "\n" + formatFindings(fs, doctor.UndoFix(a.dir)) + diagnoseNote, nil
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "fix_issue",
			Description: "Make one repair that diagnose offered (by its ID, e.g. \"restore:settings.json\"), or \"undo\" to put back the last repair. " +
				"The owner approves it first. The files it changes are backed up first. Call diagnose before, to get the IDs.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{
				"fix": {"type":"string","description":"The repair ID from diagnose, or \"undo\""}},"required":["fix"]}`),
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			if _, _, err := builderCaller(ctx, svc); err != nil {
				return "", err
			}
			fix, err := a.checkFix(args)
			if err != nil {
				return "", err
			}
			var msg string
			if fix.ID == doctor.UndoFixID {
				msg, err = doctor.Undo(a.doctorEnv())
			} else {
				msg, err = doctor.Apply(a.doctorEnv(), fix.ID)
			}
			if err != nil {
				return "", err
			}
			a.reloadSettings()
			if name, ok := strings.CutPrefix(fix.ID, "mcp-off:"); ok {
				a.mcpTurnedOff(name)
			}
			return inAppMessage(msg, fix), nil
		},
	})
}

// checkFix returns the repair a fix_issue call names, if diagnose offers
// it now.
func (a *App) checkFix(args json.RawMessage) (doctor.Fix, error) {
	var in fixIssueArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return doctor.Fix{}, fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	id := strings.TrimSpace(in.Fix)
	offered := a.offeredFixes(a.Diagnose())
	if f, ok := offered[id]; ok {
		return f, nil
	}
	ids := make([]string, 0, len(offered))
	for k := range offered {
		ids = append(ids, fmt.Sprintf("%q", k))
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return doctor.Fix{}, fmt.Errorf("there is no repair %q: diagnose offers none right now. Tell the owner what to change instead", id)
	}
	return doctor.Fix{}, fmt.Errorf("there is no repair %q now. diagnose offers: %s", id, strings.Join(ids, ", "))
}

// describeCall fills an approval card's detail for fix_issue.
func (a *App) describeCall(call llm.ToolCall) string {
	if call.Function.Name == agent.ToolInstallSkills {
		return a.describeInstall(call)
	}
	if call.Function.Name == agent.ToolUpdateAboutMe {
		return a.describeAboutMe()
	}
	if call.Function.Name != agent.ToolFixIssue {
		return ""
	}
	f, err := a.checkFix(json.RawMessage(call.Function.Arguments))
	if err != nil {
		return ""
	}
	return f.Label + ": " + f.Change
}

// reloadSettings reads settings.json again (after a repair) and uses it.
func (a *App) reloadSettings() {
	a.settingsMu.Lock()
	s, err := config.LoadSettings(a.dir)
	if err == nil {
		a.settings = s
	}
	a.settingsMu.Unlock()
	if err != nil || a.Service == nil {
		return
	}
	if a.LLM != nil {
		a.LLM.SetLocalServers(toLLMServers(s.Locals()))
	}
	a.vision.clear()
	a.Service.SetLimits(limitsFrom(s))
}

// inAppMessage rewrites doctor's message for the running server: it reads
// settings.json again at once, so only mcp.json and agents.json wait for a
// restart (a model told "restart" tells the owner to restart for nothing).
func inAppMessage(msg string, fix doctor.Fix) string {
	restart := strings.Contains(fix.ID, "mcp.json") || strings.Contains(fix.ID, "agents.json") ||
		(fix.ID == doctor.UndoFixID && (strings.Contains(fix.Change, "mcp.json") || strings.Contains(fix.Change, "agents.json")))
	note := "It is in use now: no restart needed."
	if restart {
		note = "mcp.json and agents.json are read when the server starts: it uses this after its next restart. If it then fails to start, the old file is put back by itself."
	}
	for _, s := range []string{
		" Restart the server to use it; if it fails to start, the old file is put back by itself.",
		" Restart the server to use it.",
	} {
		msg = strings.Replace(msg, s, "", 1)
	}
	return strings.TrimSpace(msg) + " " + note
}

// mcpTurnedOff stops an MCP server that a repair turned off in mcp.json,
// so its error and tools go away now, not at the next start.
func (a *App) mcpTurnedOff(name string) {
	if a.pool == nil {
		return
	}
	a.mcpMu.Lock()
	a.pool.Remove(name, a.host)
	a.mcpMu.Unlock()
	a.refreshTools()
}
