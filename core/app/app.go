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
	"github.com/aslamabdurrohim/gotong/core/toolresults"
	"github.com/aslamabdurrohim/gotong/core/tools"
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
	Service     *service.Service
	LLM         *llm.Client
	Info        Info // as started; CurrentInfo has the latest (MCP servers can change)
	pool        *mcphost.Pool
	dir         string
	host        *tools.Multi
	emit        service.Emitter
	infoMu      sync.Mutex
	mcpMu       sync.Mutex
	db          *sqlitestore.DB
	builtin     *tools.FuncHost
	speechCache speechCache // the last spoken replies (Listen again costs nothing)
	web         *webState
	pdfs        pdfCache // text that the PDF reader model wrote, per file
	push        *pushState
	tg          *telegram.Bridge
	view        *viewers // which channel each open window shows (no push for those)

	vision visionCache // which local models can see images

	modelsMu   sync.Mutex // guards the model lists below
	models     []ModelOption
	modelsAt   time.Time
	connModels map[string]connList // models of each Anthropic or Chat Completions connection
	modelsDev  modelsDev           // prices and abilities from models.dev

	settingsMu sync.Mutex // guards settings
	settings   config.Settings
	stop       context.CancelFunc // stops the routine scheduler

	// OAuthBases lists this server's own addresses (http://127.0.0.1:8787,
	// its Tailscale address). A sign-in to an MCP server returns only to one
	// of them. gotong-server sets it; nil allows no sign-in.
	OAuthBases func() []string
	signIns    signIns    // sign-ins waiting for the browser
	previews   previewSet // coding tasks' web pages (start_preview)

	toolResults *toolresults.Store // big tool results, saved for the agents to read in parts
	ctxs        contexts           // models' context windows, for the runner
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
	// PDFs: the model reads PDFs itself (see llm.Client.ReadsPDFs).
	PDFs bool `json:"pdfs,omitempty"`
	// Thinks: the model can think first (agent setting Thinking).
	Thinks bool `json:"thinks,omitempty"`
	// Conn is who serves it: a provider connection's ID, or "local…" for
	// a local server; ConnName is its name, for the picker's first step.
	Conn     string `json:"conn,omitempty"`
	ConnName string `json:"connName,omitempty"`
	// PriceUnknown: models.dev has no price for it, so its cost can't be
	// counted. The model list hides these unless asked.
	PriceUnknown bool `json:"priceUnknown,omitempty"`
}

// Models lists OpenRouter models that support tool calling (cached for an
// hour), then the Claude models of the Anthropic key, then the local
// servers' models.
func (a *App) Models(ctx context.Context) ([]ModelOption, error) {
	conns, err := a.providerOptions(ctx) // errors also show in Settings → Models → Providers
	local := a.localOptions(ctx)
	if err != nil && len(conns) == 0 && len(local) == 0 {
		return nil, err
	}
	return append(conns, local...), nil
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
			ID: m.ID, Name: m.Name, ContextLength: m.Context(),
			PromptPerM: perMillion(m.Pricing.Prompt), CompletionPerM: perMillion(m.Pricing.Completion),
			Images: m.SupportsImages(), PDFs: m.SupportsFiles(), Thinks: m.SupportsReasoning(),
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
	key, err := loadKey(dir)
	if err != nil {
		return nil, err
	}
	agentsFile, err := config.LoadAgents(dir)
	if err != nil {
		return nil, err
	}

	// OPENROUTER_BASE_URL is optional (tests, or another OpenAI-compatible gateway).
	client := &llm.Client{APIKey: key, BaseURL: os.Getenv("OPENROUTER_BASE_URL"), AppTitle: "Gotong", AnthropicURL: anthropicURL()}
	host := tools.NewMulti()
	a := &App{LLM: client, dir: dir, host: host, emit: emit, builtin: tools.Builtins(), web: newWebState(dir), push: newPushState(dir), view: newViewers()}
	client.PriceOf = a.chatPrice // Chat Completions providers send no cost
	a.tg = newTelegram(a)
	a.applyProviders()
	var svc *service.Service // set below; the built-in tools run only after that
	a.addBuiltinTools(func() *service.Service { return svc })
	host.Add("builtin", a.builtin)
	pool, err := startMCP(ctx, dir, host)
	if err != nil {
		return nil, err
	}
	info := toolInfo(ctx, dir, pool, host)

	db, err := sqlitestore.Open(config.DBPath(dir))
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	a.toolResults = toolresults.New(dir)
	runner := &agent.Runner{LLM: client, Tools: host, Saved: a.toolResults, ContextOf: a.contextOf}
	svc, err = service.New(runner, db, agentsFile.Agents, agentsFile.Default, a.pushEmitter(a.tg.Emitter(emit)))
	if err != nil {
		pool.Close()
		db.Close()
		return nil, err
	}
	settings, err := config.LoadSettings(dir)
	if err != nil {
		info.MCPErrors["(settings)"] = err.Error()
	}
	a.Service, a.Info, a.pool, a.db, a.settings = svc, info, pool, db, settings
	a.connectService(svc, settings)
	return a, nil
}

// loadKey reads the OpenRouter key. Without one the agents can still use
// local models (Ollama, LM Studio) when their address is set: then the key
// is "".
func loadKey(dir string) (string, error) {
	key, err := config.LoadAPIKey(dir, Keychain)
	if err != nil {
		s, _ := config.LoadSettings(dir)
		if !errors.Is(err, config.ErrNoAPIKey) || !(s.AnyLocal() || AnyProviderKey(dir)) {
			return "", err
		}
		return "", nil
	}
	return key, nil
}

// addBuiltinTools adds Gotong's own tools. svc gives the service, which is
// made after the tools (the tools only run once it is there).
func (a *App) addBuiltinTools(svc func() *service.Service) {
	b := a.builtin
	addMemoryTools(b, svc)
	addKnowledgeTool(b, svc)
	addReadFileTool(b, svc)
	addHelpTool(b)
	addProjectTools(b, svc)
	a.addPreviewTools(b, svc)
	a.addChannelTools(b, svc)
	addClaudeCodeTool(b, svc, a.claudeCode, a.dir)
	addCodingAgentTools(b, svc, a.codingAgent, a.dir)
	addSkillTool(b, svc)
	a.addBuilderTools(b, svc)
	a.addDoctorTools(b, svc)
	a.addSkillRoutineTools(b, svc)
	a.addInstallSkillsTool(b, svc)
	a.addAboutMeTool(b, svc)
	a.addPictureTool(b, svc)
	a.addWebTools()
}

// startMCP starts the MCP servers in mcp.json, with their secrets from the
// keychain (plain secrets still in mcp.json move there first).
func startMCP(ctx context.Context, dir string, host *tools.Multi) (*mcphost.Pool, error) {
	if err := moveSecretsOut(Keychain, dir); err != nil {
		log.Printf("warning: MCP secrets stay in mcp.json: %v", err)
	}
	cfg, err := mcphost.LoadConfig(filepath.Join(dir, "mcp.json"))
	if err != nil {
		return nil, err
	}
	cfg, missing := resolveConfig(Keychain, cfg)
	pool := mcphost.Start(ctx, cfg, 20*time.Second)
	for name, err := range missing {
		pool.Fail(name, err)
	}
	pool.AddTo(host)
	return pool, nil
}

// toolInfo is what the app shows about tools: every tool's name and the
// MCP servers that failed.
func toolInfo(ctx context.Context, dir string, pool *mcphost.Pool, host *tools.Multi) Info {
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
	return info
}

// connectService gives the service what lives in the app (settings,
// projects, checks before approval cards), then starts the scheduler and
// the Telegram bots.
func (a *App) connectService(svc *service.Service, settings config.Settings) {
	if open, err := svc.NeedsYou(); err == nil { // already open: no notification after a restart
		for _, k := range open {
			a.push.asks[k.ID] = true
		}
		a.tg.SeenAsks(open)
	}
	a.LLM.SetLocalServers(toLLMServers(settings.Locals()))
	svc.SetLimits(limitsFrom(settings))
	svc.SetSpendAlerts(settings.SpendAlertMonth, settings.SpendAlertLevel, a.spendAlerted)
	svc.SetImageCheck(a.seesImages)
	svc.SetProviderLimit(a.providerLimit)
	svc.SetTelegramCheck(a.tg.CanReach)
	a.LLM.ReadsPDFs = a.readsPDFs
	a.LLM.PDFEngine = a.pdfEngine
	svc.SetPDFReader(a.pdfText)
	svc.SetProjects(a.projects, filepath.Join(a.dir, "worktrees"))
	svc.SetSummarizer(a.summarizeConversation)
	svc.SetPrecheck(func(ctx context.Context, _ string, call llm.ToolCall) error {
		return a.checkBuilderCall(ctx, func() *service.Service { return svc }, call)
	})
	svc.SetDescribe(a.describeCall)
	svc.SetAboutMe(a.AboutMe)
	svc.SetWatchChecker(a.watchCheck)
	svc.SetWatchAsker(a.watchAsk)
	svc.SetHelper(a.helperAsk)
	svc.SetWebReady(webReady)
	svc.SetReviewer(a.reviewAgent)
	a.syncReview()
	schedCtx, stop := context.WithCancel(context.Background())
	a.stop = stop
	svc.StartScheduler(schedCtx, 30*time.Second)
	a.tg.Attach(svc)
	a.tg.Start(schedCtx) // agents' Telegram bots
	if a.toolResults != nil {
		go a.cleanToolResults(schedCtx)
	}
}

// Close stops MCP servers and closes the database.
func (a *App) Close() {
	if a == nil {
		return
	}
	if a.stop != nil {
		a.stop()
	}
	if a.tg != nil {
		a.tg.Close()
	}
	a.stopAllPreviews()
	if a.pool != nil {
		a.pool.Close()
	}
	if a.db != nil {
		a.db.Close()
	}
}

// readsPDFs reports whether an OpenRouter model reads PDFs itself (from the
// cached model list).
func (a *App) readsPDFs(model string) bool {
	if m, info, ok := a.chatModel(model); ok {
		return info.ReadsFiles && hasString(m.Modalities.Input, "pdf")
	}
	model = openRouterOwn(model)
	if llm.IsLocal(model) {
		return false
	}
	if isClaudeModel(model) {
		return true // every Claude model reads PDFs
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ms, err := a.remoteModels(ctx)
	if err != nil {
		return false
	}
	for _, m := range ms {
		if m.ID == model {
			return m.PDFs
		}
	}
	return false
}

// seesImages reports whether an OpenRouter model can see images (from the
// cached model list). Local models are not sent images: most can't see
// them, and the local server doesn't say which can.
func (a *App) seesImages(model string) bool {
	if m, _, ok := a.chatModel(model); ok {
		return hasString(m.Modalities.Input, "image")
	}
	if p, _, _, ok := llm.SplitConn(model); ok && p != llm.ProviderOpenRouter && p != llm.ProviderAnthropic {
		return false // not on models.dev: don't send pictures it may refuse
	}
	model = openRouterOwn(model)
	if llm.IsLocal(model) {
		return a.localSeesImages(context.Background(), model)
	}
	if isClaudeModel(model) {
		return true // every Claude model sees images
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

// openRouterOwn turns "openrouter@<conn>/<model>" into OpenRouter's own
// model ID (what its model list has); other IDs stay.
func openRouterOwn(model string) string {
	if p, _, rest, ok := llm.SplitConn(model); ok && p == llm.ProviderOpenRouter {
		return rest
	}
	return model
}

// isClaudeModel: claude/… or a model on an Anthropic connection.
func isClaudeModel(model string) bool {
	if llm.IsClaude(model) {
		return true
	}
	p, _, _, ok := llm.SplitConn(model)
	return ok && p == llm.ProviderAnthropic
}

// chatModel finds a Chat Completions provider's model on models.dev.
func (a *App) chatModel(model string) (devModel, llm.ProviderInfo, bool) {
	p, _, rest, ok := llm.SplitConn(model)
	if !ok {
		return devModel{}, llm.ProviderInfo{}, false
	}
	info, _ := llm.ProviderByID(p)
	if info.API != llm.APIChat {
		return devModel{}, info, false
	}
	m, found := a.devModelOf(context.Background(), p, rest)
	return m, info, found
}
