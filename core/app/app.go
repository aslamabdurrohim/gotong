// Package app wires the core together (config → keychain → database →
// LLM client → tools → agent runner → service). Both the CLI and the desktop shell call Start,
// so they always behave the same.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/secrets/oskeyring"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
	"github.com/aslamabdurrohim/gotong/core/telegram"
	"github.com/aslamabdurrohim/gotong/core/tools"
	"github.com/aslamabdurrohim/gotong/core/webhook"
)

// Info describes what was started, for display in the UI.
type Info struct {
	ConfigDir  string            `json:"configDir"`
	MCPServers []string          `json:"mcpServers"`
	MCPErrors  map[string]string `json:"mcpErrors"`
	Tools      []string          `json:"tools"`
}

// App is a running core.
type App struct {
	Service *service.Service
	LLM     *llm.Client
	Info    Info // as started; CurrentInfo has the latest (MCP servers can change)
	pool    *mcphost.Pool
	dir     string
	host    *tools.Multi
	emit    service.Emitter
	infoMu  sync.Mutex
	mcpMu   sync.Mutex
	db      *sqlitestore.DB
	builtin *tools.FuncHost
	web     *webState
	push    *pushState
	tg      *telegram.Bridge
	view    *viewers // which channel each open window shows (no push for those)

	vision visionCache // which local models can see images

	modelsMu sync.Mutex
	models   []ModelOption
	modelsAt time.Time

	settingsMu sync.Mutex // guards settings
	settings   config.Settings
	hook       webhook.Server
	hookErr    string
	stop       context.CancelFunc // stops the routine scheduler
}

// ModelOption is one entry in the model picker.
type ModelOption struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"contextLength"`
	// Prices in USD per million tokens, for display.
	PromptPerM     float64 `json:"promptPerM"`
	CompletionPerM float64 `json:"completionPerM"`
	// Images: the model can see images sent in chat.
	Images bool `json:"images,omitempty"`
}

// Models lists OpenRouter models that support tool calling (cached for an
// hour), then the local server's models, if one is set.
func (a *App) Models(ctx context.Context) ([]ModelOption, error) {
	remote, err := a.remoteModels(ctx)
	local := a.localOptions(ctx)
	if err != nil && len(local) == 0 {
		return nil, err
	}
	return append(append([]ModelOption{}, remote...), local...), nil
}

func (a *App) remoteModels(ctx context.Context) ([]ModelOption, error) {
	a.modelsMu.Lock()
	defer a.modelsMu.Unlock()
	if a.models != nil && time.Since(a.modelsAt) < time.Hour {
		return a.models, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second) // keep the model picker from hanging
	defer cancel()
	ms, err := a.LLM.ListModels(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]ModelOption, 0, len(ms))
	for _, m := range ms {
		out = append(out, ModelOption{
			ID: m.ID, Name: m.Name, ContextLength: m.ContextLength,
			PromptPerM: perMillion(m.Pricing.Prompt), CompletionPerM: perMillion(m.Pricing.Completion),
			Images: m.SupportsImages(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	a.models, a.modelsAt = out, time.Now()
	return out, nil
}

func perMillion(perToken string) float64 {
	v, err := strconv.ParseFloat(perToken, 64)
	if err != nil {
		return 0
	}
	return v * 1e6
}

// Keychain is where Gotong keeps secrets such as the OpenRouter key.
var Keychain secrets.Store = oskeyring.Keyring{Service: "gotong"}

// SaveAPIKey stores the OpenRouter key (in the keychain when possible).
func SaveAPIKey(key string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	return config.SaveAPIKey(dir, Keychain, key)
}

// Start builds everything. The OpenRouter key comes from OPENROUTER_API_KEY
// or the keychain; without one, Start returns config.ErrNoAPIKey so the UI
// can ask for it.
func Start(ctx context.Context, emit service.Emitter) (*App, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, fmt.Errorf("config dir: %w", err)
	}
	key, err := config.LoadAPIKey(dir, Keychain)
	if err != nil {
		// Without an OpenRouter key the agents can still use local models
		// (Ollama, LM Studio) when their address is set.
		s, _ := config.LoadSettings(dir)
		if !errors.Is(err, config.ErrNoAPIKey) || !s.AnyLocal() {
			return nil, err
		}
		key = ""
	}
	agentsFile, err := config.LoadAgents(dir)
	if err != nil {
		return nil, err
	}
	if err := moveSecretsOut(Keychain, dir); err != nil {
		log.Printf("warning: MCP secrets stay in mcp.json: %v", err)
	}
	mcpCfg, err := mcphost.LoadConfig(filepath.Join(dir, "mcp.json"))
	if err != nil {
		return nil, err
	}
	mcpCfg, missing := resolveConfig(Keychain, mcpCfg)

	// OPENROUTER_BASE_URL is optional (tests, or another OpenAI-compatible gateway).
	client := &llm.Client{APIKey: key, BaseURL: os.Getenv("OPENROUTER_BASE_URL"), AppTitle: "Gotong"}

	host := tools.NewMulti()
	var svc *service.Service // set below; the memory tools run only after that
	builtin := tools.Builtins()
	a := &App{LLM: client, dir: dir, host: host, emit: emit, builtin: builtin, web: newWebState(dir), push: newPushState(dir), view: newViewers()}
	a.tg = newTelegram(a)
	addMemoryTools(builtin, func() *service.Service { return svc })
	addKnowledgeTool(builtin, func() *service.Service { return svc })
	addReadFileTool(builtin, func() *service.Service { return svc })
	addProjectTools(builtin, func() *service.Service { return svc })
	addClaudeCodeTool(builtin, func() *service.Service { return svc }, a.claudeCode, dir)
	addSkillTool(builtin, func() *service.Service { return svc })
	a.addBuilderTools(builtin, func() *service.Service { return svc })
	a.addDoctorTools(builtin, func() *service.Service { return svc })
	a.addSkillRoutineTools(builtin, func() *service.Service { return svc })
	a.addInstallSkillsTool(builtin, func() *service.Service { return svc })
	a.addWebTools()
	host.Add("builtin", builtin)
	pool := mcphost.Start(ctx, mcpCfg, 20*time.Second)
	for name, err := range missing {
		pool.Fail(name, err)
	}
	pool.AddTo(host)

	info := Info{ConfigDir: dir, MCPServers: pool.Names(), MCPErrors: map[string]string{}}
	for name, e := range pool.Errors {
		info.MCPErrors[name] = e.Error()
	}
	ts, err := host.List(ctx) // also builds the name → server routing table
	if err != nil {
		info.MCPErrors["(list)"] = err.Error()
	}
	for _, t := range ts {
		info.Tools = append(info.Tools, t.Name)
	}

	db, err := sqlitestore.Open(config.DBPath(dir))
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	runner := &agent.Runner{LLM: client, Tools: host}
	svc, err = service.New(runner, db, agentsFile.Agents, agentsFile.Default, a.pushEmitter(a.tg.Emitter(emit)))
	if err != nil {
		pool.Close()
		db.Close()
		return nil, err
	}
	if open, err := svc.NeedsYou(); err == nil { // already open: no notification after a restart
		for _, k := range open {
			a.push.asks[k.ID] = true
		}
		a.tg.SeenAsks(open)
	}
	settings, err := config.LoadSettings(dir)
	if err != nil {
		info.MCPErrors["(settings)"] = err.Error()
	}
	a.Service, a.Info, a.pool, a.db, a.settings = svc, info, pool, db, settings
	client.SetLocalServers(toLLMServers(settings.Locals()))
	svc.SetLimits(limitsFrom(settings))
	svc.SetImageCheck(a.seesImages)
	svc.SetProjects(a.projects, filepath.Join(dir, "worktrees"))
	svc.SetSummarizer(a.summarizeConversation)
	svc.SetPrecheck(func(ctx context.Context, _ string, call llm.ToolCall) error {
		return a.checkBuilderCall(ctx, func() *service.Service { return svc }, call)
	})
	svc.SetDescribe(a.describeCall)
	schedCtx, stop := context.WithCancel(context.Background())
	a.stop = stop
	svc.StartScheduler(schedCtx, 30*time.Second)
	a.tg.Attach(svc)
	a.tg.Start(schedCtx) // agents' Telegram bots
	_ = a.applyWebhook() // an error is shown in Settings, not fatal
	return a, nil
}

// Close stops MCP servers and closes the database.
func (a *App) Close() {
	if a == nil {
		return
	}
	if a.stop != nil {
		a.stop()
	}
	a.hook.Stop()
	if a.tg != nil {
		a.tg.Close()
	}
	if a.pool != nil {
		a.pool.Close()
	}
	if a.db != nil {
		a.db.Close()
	}
}

// seesImages reports whether an OpenRouter model can see images (from the
// cached model list). Local models are not sent images: most can't see
// them, and the local server doesn't say which can.
func (a *App) seesImages(model string) bool {
	if llm.IsLocal(model) {
		return a.localSeesImages(context.Background(), model)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ms, err := a.remoteModels(ctx)
	if err != nil {
		return false
	}
	for _, m := range ms {
		if m.ID == model {
			return m.Images
		}
	}
	return false
}
