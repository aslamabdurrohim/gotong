package codeagent

import (
	"errors"
	"fmt"
	"strings"
)

// Provider is one coding agent program Gotong can hand a job to. Each one
// runs on the user's own subscription with that program's sign-in, in the
// task's folder, with rules Gotong sets (not the model that asks): it reads
// and edits the task's files and may not change anything outside them.
//
// Analogy: Gotong is the site manager, the providers are subcontractors.
// Each gets the same job sheet, but each needs its own safety briefing,
// because each one's tools work differently.
type Provider struct {
	ID      string // in settings and tool names: "claude", "codex"
	Name    string // for people: "Claude Code"
	Command string // the default program name
	// Sandboxed: the program always runs commands, inside its own sandbox
	// (no network, writes only in the task's folder), so there is no
	// "Allow shell commands" choice. Otherwise AllowShell decides.
	Sandboxed bool
	// ModelHint is an example model name for Settings.
	ModelHint string
	// Login says how to sign in on the server, for Settings.
	Login string
	// NoShell: Gotong runs it without commands (files only), so there is no
	// "Allow shell commands" choice.
	NoShell bool
	// ShellNote is shown under the "run commands" choice in Settings.
	ShellNote string

	// args returns the program's arguments. job is the job text, for a
	// program that takes it as an argument (most read it on stdin).
	args  func(s Settings, dir string, private []string, job string) ([]string, error)
	parse func(stdout []byte) (Result, error)
	// dropEnv are extra variables removed from the program's environment
	// (API keys that would bill an account instead of the subscription).
	dropEnv []string
	// setEnv are variables set for the program ("NAME=value"), such as
	// turning its telemetry off.
	setEnv []string
}

// Claude is Claude Code (`claude -p`).
var Claude = Provider{
	ID: "claude", Name: "Claude Code", Command: DefaultCommand, ModelHint: "opus",
	Login: "run claude once on the server and sign in with your Claude account",
	args: func(s Settings, dir string, private []string, _ string) ([]string, error) {
		return ArgsIn(s, dir, private...), nil
	},
	parse: Parse,
}

// Providers are the coding agents other than Claude Code, in the order
// Settings shows them. (Claude Code keeps its own settings and tool,
// claude_code, from before.)
func Providers() []Provider { return []Provider{Codex, Copilot, Antigravity, Grok, OpenCode} }

// ProviderByID returns a provider from Providers.
func ProviderByID(id string) (Provider, bool) {
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// ToolName is the agent tool that hands jobs to this provider.
func (p Provider) ToolName() string {
	if p.ID == Claude.ID {
		return "claude_code"
	}
	return p.ID
}

// env is the program's environment: the server's, without Gotong's keys
// and the provider's API keys.
func (p Provider) env(parent []string) []string {
	out := Env(parent)
	if len(p.dropEnv) == 0 && len(p.setEnv) == 0 {
		return out
	}
	drop := map[string]bool{}
	for _, k := range p.dropEnv {
		drop[k] = true
	}
	for _, kv := range p.setEnv {
		k, _, _ := strings.Cut(kv, "=")
		drop[k] = true
	}
	keep := out[:0]
	for _, kv := range out {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[strings.ToUpper(k)] {
			keep = append(keep, kv)
		}
	}
	return append(keep, p.setEnv...)
}

func (p Provider) errOff() error {
	if p.ID == Claude.ID {
		return ErrOff
	}
	return fmt.Errorf("%s is turned off. The user can turn it on in Settings → Projects", p.Name)
}

// ErrUnknownProvider is returned for an ID that is not in Providers.
var ErrUnknownProvider = errors.New("unknown coding agent")
