package app

// The setup check (Settings → Setup check, and once on a new device): one
// list that says what works and what doesn't, in plain words, each with
// where to fix it. It reads what doctor reads, and asks OpenRouter, the
// local model servers and Telegram, so it takes a few seconds.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// SetupCheck is one line of the setup check.
type SetupCheck struct {
	ID     string        `json:"id"`
	Status doctor.Status `json:"status"` // ok, warning, problem
	Title  string        `json:"title"`
	Detail string        `json:"detail,omitempty"`
	// Where to fix it, for the app's Open button: "keys", "local",
	// "mcp", "backup", "agent:<handle>"; "" when only the server's
	// computer can fix it (the doctor command).
	Where string `json:"where,omitempty"`
}

// lowCredit: below this (USD) the check warns that replies may stop soon.
const lowCredit = 1.0

// RunSetupCheck runs every check. Problems come first, then warnings,
// then what works.
func (a *App) RunSetupCheck(ctx context.Context) []SetupCheck {
	var (
		key        SetupCheck
		remote     []llm.Model
		remoteErr  error
		toolModels map[string]bool
		local      LocalModels
		wg         sync.WaitGroup
	)
	wg.Add(3)
	go func() { defer wg.Done(); key = a.checkKey(ctx) }()
	go func() {
		defer wg.Done()
		if a.LLM.APIKey == "" {
			remoteErr = errors.New("no key")
			return
		}
		remote, remoteErr = a.LLM.ListModels(ctx, false)
		if ms, err := a.remoteModels(ctx); err == nil {
			toolModels = map[string]bool{}
			for _, m := range ms {
				toolModels[m.ID] = true
			}
		}
	}()
	go func() { defer wg.Done(); local = a.LocalModels(ctx) }()
	wg.Wait()

	out := []SetupCheck{key}
	out = append(out, a.checkLocal(local)...)
	out = append(out, a.checkAgentModels(remote, remoteErr, toolModels, local)...)
	out = append(out, a.checkTelegram()...)
	for _, f := range a.Diagnose() {
		if f.ID == "openrouter-key" {
			continue // checkKey says more
		}
		c := SetupCheck{ID: f.ID, Status: f.Status, Title: f.Title, Detail: f.Detail}
		switch {
		case strings.HasPrefix(f.ID, "mcp-"):
			c.Where = "mcp"
		case f.ID == "backups":
			c.Where = "backup"
		}
		if f.Fix != nil && f.Status != doctor.OK {
			c.Detail += " Repair: " + f.Fix.Label + " (ask @assistant to diagnose, or run gotong-server doctor on the server)."
		}
		out = append(out, c)
	}
	return sortChecks(out)
}

func sortChecks(cs []SetupCheck) []SetupCheck {
	rank := map[doctor.Status]int{doctor.Problem: 0, doctor.Warn: 1, doctor.OK: 2}
	var sorted []SetupCheck
	for r := 0; r <= 2; r++ {
		for _, c := range cs {
			if rank[c.Status] == r {
				sorted = append(sorted, c)
			}
		}
	}
	return sorted
}

func (a *App) checkKey(ctx context.Context) SetupCheck {
	c := SetupCheck{ID: "openrouter-key", Title: "OpenRouter key", Where: "keys"}
	if a.LLM.APIKey == "" {
		if len(a.LLM.LocalServers()) > 0 {
			c.Status, c.Detail = doctor.Warn, "No key: only local models work. Add a key from openrouter.ai/keys in Settings → Models → Providers to use other models."
		} else {
			c.Status, c.Detail = doctor.Problem, "No key, so agents can't answer. Get one at openrouter.ai/keys and add it in Settings → Models → Providers."
		}
		return c
	}
	k, err := a.LLM.CheckKey(ctx)
	var api *llm.APIError
	switch {
	case errors.As(err, &api) && (api.Status == 401 || api.Status == 403):
		c.Status, c.Detail = doctor.Problem, "OpenRouter refused the key (it is wrong, or was deleted). Make a new one at openrouter.ai/keys and add it in Settings → Models → Providers."
		return c
	case err != nil:
		c.Status, c.Detail = doctor.Warn, "Could not ask OpenRouter about the key: "+err.Error()+". Is this server online?"
		c.Where = ""
		return c
	}
	c.Status, c.Detail = doctor.OK, fmt.Sprintf("The key works. Spent with it: $%.2f.", k.Usage)
	if k.LimitRemaining != nil && *k.LimitRemaining < lowCredit {
		c.Status = doctor.Warn
		c.Detail = fmt.Sprintf("The key works, but only $%.2f of its own limit is left. Raise the limit at openrouter.ai/keys.", *k.LimitRemaining)
	}
	if k.CreditsLeft != nil {
		if *k.CreditsLeft < lowCredit {
			c.Status = doctor.Warn
			c.Detail = fmt.Sprintf("The key works, but only $%.2f of credit is left, so replies may stop soon. Add credit at openrouter.ai/credits.", *k.CreditsLeft)
		} else if c.Status == doctor.OK {
			c.Detail += fmt.Sprintf(" Credit left: $%.2f.", *k.CreditsLeft)
		}
	}
	return c
}

func (a *App) checkLocal(local LocalModels) []SetupCheck {
	var out []SetupCheck
	for _, s := range local.Servers {
		if s.URL == "" {
			continue
		}
		name := "Local models"
		if s.Name != "" {
			name += " (" + s.Name + ")"
		}
		c := SetupCheck{ID: "local:" + s.Name, Title: name, Where: "local"}
		switch {
		case s.Error != "":
			c.Status, c.Detail = doctor.Problem, "The server at "+s.URL+" doesn't answer: "+s.Error+". Is it running (for example `ollama serve`)?"
		case len(s.Models) == 0:
			c.Status, c.Detail = doctor.Warn, "The server at "+s.URL+" answers but has no models. Download one (for example `ollama pull qwen3:8b`)."
		default:
			c.Status, c.Detail = doctor.OK, fmt.Sprintf("%s answers, with %d model(s).", s.URL, len(s.Models))
		}
		if len(s.SmallContext) > 0 {
			c.Status = worse(c.Status, doctor.Warn)
			c.Detail += " Loaded with a small context (agents with tools may lose the start of a chat): " + strings.Join(s.SmallContext, ", ") + "."
		}
		out = append(out, c)
	}
	return out
}

// checkAgentModels finds agents whose model is gone or can't use tools.
func (a *App) checkAgentModels(remote []llm.Model, remoteErr error, toolModels map[string]bool, local LocalModels) []SetupCheck {
	if a.Service == nil {
		return nil
	}
	known := map[string]bool{}
	for _, m := range remote {
		known[m.ID] = true
	}
	localKnown, localDown := map[string]bool{}, map[string]bool{}
	for _, s := range local.Servers {
		if s.Error != "" {
			localDown[s.Name] = true
		}
		for _, id := range s.Models {
			localKnown[id] = true
		}
	}
	var out []SetupCheck
	bad := 0
	for _, ag := range a.Service.Agents() {
		c := SetupCheck{ID: "agent:" + ag.Handle, Title: "@" + ag.Handle + "'s model", Where: "agent:" + ag.Handle}
		model := ag.Model
		if p, id, rest, ok := llm.SplitConn(model); ok {
			c.Status, c.Detail = a.connModelProblem(p, id, rest, model, known, remoteErr)
		} else if llm.IsClaude(model) {
			c.Status, c.Detail = a.claudeModelProblem(model)
		} else if server, _, isLocal := llm.SplitLocal(model); isLocal {
			switch {
			case localDown[server]:
				continue // the local server's own line says so
			case !localKnown[model]:
				c.Status, c.Detail = doctor.Problem, model+" is not on the local model server. Download it there, or pick another model in the agent editor."
			}
		} else if remoteErr == nil {
			switch {
			case !known[model]:
				c.Status, c.Detail = doctor.Problem, model+" is not on OpenRouter (any more). Pick another model in the agent editor."
			case ag.UseTools && toolModels != nil && !toolModels[model]:
				c.Status, c.Detail = doctor.Warn, model+" can't use tools, but tools are on for this agent. Pick a model that can, or turn tools off."
			}
		}
		for _, fb := range ag.Fallbacks {
			if remoteErr == nil && !llm.IsLocal(fb) && !isClaudeModel(fb) && !known[openRouterOwn(fb)] && c.Status == "" {
				c.Status, c.Detail = doctor.Warn, "Its fallback model "+fb+" is not on OpenRouter (any more). Remove it in the agent editor."
			}
		}
		if c.Status != "" {
			out = append(out, c)
			bad++
		}
	}
	if bad == 0 && remoteErr == nil {
		out = append(out, SetupCheck{ID: "agent-models", Status: doctor.OK, Title: "Agents' models",
			Detail: fmt.Sprintf("All %d agents use models that exist.", len(a.Service.Agents()))})
	}
	return out
}

func (a *App) checkTelegram() []SetupCheck {
	if a.tg == nil || a.Service == nil {
		return nil
	}
	var out []SetupCheck
	for _, ag := range a.Service.Agents() {
		st := a.tg.Status(ag.Handle)
		if st.Bot == "" {
			continue
		}
		c := SetupCheck{ID: "telegram:" + ag.Handle, Title: "@" + ag.Handle + "'s Telegram bot", Where: "agent:" + ag.Handle}
		switch {
		case st.Error != "":
			c.Status, c.Detail = doctor.Problem, "@"+st.Bot+": "+st.Error+". Check the token in the agent editor → Telegram."
		case !st.Linked:
			c.Status, c.Detail = doctor.Warn, "@"+st.Bot+" is not linked to your Telegram account yet. The agent editor → Telegram shows the code."
		default:
			c.Status, c.Detail = doctor.OK, "@"+st.Bot+" works and is linked to "+st.Name+"."
		}
		out = append(out, c)
	}
	return out
}

func worse(a, b doctor.Status) doctor.Status {
	rank := map[doctor.Status]int{doctor.OK: 0, doctor.Warn: 1, doctor.Problem: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// claudeModelProblem says what is wrong with an agent's claude/… model
// ("" when nothing is, or when the model list can't be read now).
func (a *App) claudeModelProblem(model string) (doctor.Status, string) {
	if !a.LLM.HasAnthropicKey() {
		return doctor.Problem, model + " needs an Anthropic API key. Add one in Settings → Models → Providers, or pick another model in the agent editor."
	}
	ms, err := a.claudeOptions(context.Background())
	if err != nil {
		return doctor.Problem, "Anthropic did not list the Claude models: " + err.Error() + ". Check the key in Settings → Models → Providers."
	}
	for _, m := range ms {
		if m.ID == model {
			return "", ""
		}
	}
	return doctor.Problem, model + " is not in the list of Claude models your key can use. Pick another model in the agent editor."
}

// connModelProblem says what is wrong with a model on a provider
// connection ("" when nothing is, or when it can't be checked now).
func (a *App) connModelProblem(provider, id, rest, model string, known map[string]bool, remoteErr error) (doctor.Status, string) {
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	switch {
	case i < 0 || conns[i].Provider != provider:
		return doctor.Problem, model + " is on a provider that is not added here (" + id + "). Add it in Settings → Models → Providers, or pick another model in the agent editor."
	case providerKey(a.dir, id) == "":
		return doctor.Problem, conns[i].Name + " has no key. Add one in Settings → Models → Providers."
	}
	switch provider {
	case llm.ProviderOpenRouter:
		if remoteErr == nil && !known[rest] {
			return doctor.Problem, rest + " is not on OpenRouter (any more). Pick another model in the agent editor."
		}
	case llm.ProviderAnthropic:
		ms, err := a.claudeOptionsOn(context.Background(), id)
		if err != nil {
			return doctor.Problem, conns[i].Name + " did not list its models: " + err.Error() + ". Check the key in Settings → Models → Providers."
		}
		for _, m := range ms {
			if m.ID == model {
				return "", ""
			}
		}
		return doctor.Problem, model + " is not in the list of models " + conns[i].Name + " can use. Pick another model in the agent editor."
	default:
		ms, err := a.connOptions(context.Background(), conns[i])
		if err != nil {
			return doctor.Problem, conns[i].Name + " did not list its models: " + err.Error() + ". Check the key in Settings → Models → Providers."
		}
		for _, m := range ms {
			if m.ID == model {
				return "", ""
			}
		}
		return doctor.Problem, model + " is not in the list of models " + conns[i].Name + " can use. Pick another model in the agent editor."
	}
	return "", ""
}
