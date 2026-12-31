// Package backend is everything the Gotong UI can ask the core to do. The
// desktop app binds it to the window (local mode) and gotong-server exposes
// the same methods over HTTP (server mode), so both behave the same.
package backend

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/agentfiles"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/push"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// Backend wraps a running core. Its exported methods are the UI's API.
// Lifecycle methods (Start, Close, Svc, App) are hidden from the network by
// api.Hidden.
type Backend struct {
	// Version is this build's version (gotong-server sets it).
	Version string
	update  updateCache
	// Backups makes and lists database backups; gotong-server sets it.
	// Nil means this build can't (then BackupNow says so).
	Backups Backuper
	// OAuthBases lists this server's own addresses, for MCP sign-ins (see
	// app.App.OAuthBases); gotong-server sets it. Nil allows no sign-in.
	OAuthBases func() []string

	mu       sync.Mutex
	emit     service.Emitter
	core     *app.App
	startErr error
}

var errNotReady = errors.New("not ready")

// Start starts the core. A startup error (e.g. no API key yet) is kept and
// reported by Status instead of failing.
func (c *Backend) Start(ctx context.Context, emit service.Emitter) {
	core, err := app.Start(ctx, emit)
	if core != nil {
		core.OAuthBases = func() []string {
			if c.OAuthBases == nil {
				return nil
			}
			return c.OAuthBases()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.emit, c.core, c.startErr = emit, core, err
}

// Close stops MCP servers, routines and the database.
func (c *Backend) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.core.Close()
	c.core = nil
}

// StopStarting starts a graceful stop: no new agent work; the work in
// progress goes on (see service.StopStarting). Without a running core it
// does nothing.
func (c *Backend) StopStarting() {
	if s, err := c.svc(); err == nil {
		s.StopStarting()
	}
}

// Working is how much agent work is still running or waiting its turn.
func (c *Backend) Working() int {
	if s, err := c.svc(); err == nil {
		return s.Working()
	}
	return 0
}

// CancelAll stops every running agent reply.
func (c *Backend) CancelAll() {
	if s, err := c.svc(); err == nil {
		s.CancelAll()
	}
}

// Svc returns the running service.
func (c *Backend) Svc() (*service.Service, error) { return c.svc() }

// App returns the running core.
func (c *Backend) App() (*app.App, error) { return c.appCore() }

func (c *Backend) svc() (*service.Service, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core.Service, nil
}

// Status is everything the UI needs on load.
type Status struct {
	Ready    bool              `json:"ready"`
	NeedsKey bool              `json:"needsKey"` // ask the user for an OpenRouter key
	Error    string            `json:"error,omitempty"`
	Info     app.Info          `json:"info"`
	Agents   []agent.Agent     `json:"agents"`
	Channels []service.Channel `json:"channels"`
}

// Status returns the startup state, agents, tools and channels.
func (c *Backend) Status() Status {
	c.mu.Lock()
	core, startErr := c.core, c.startErr
	c.mu.Unlock()
	if core == nil {
		st := Status{NeedsKey: errors.Is(startErr, config.ErrNoAPIKey)}
		if startErr != nil {
			st.Error = startErr.Error()
		}
		return st
	}
	st := Status{Ready: true, Info: core.CurrentInfo(), Agents: core.Service.Agents()}
	chs, err := core.Service.Channels()
	if err != nil {
		st.Error = err.Error()
	}
	st.Channels = chs
	return st
}

// SetAPIKey saves the OpenRouter key (in the macOS Keychain) and starts the
// core. Only works before the core has started.
func (c *Backend) SetAPIKey(key string) (Status, error) {
	if _, err := c.svc(); err == nil {
		return c.Status(), errors.New("already running")
	}
	if err := app.SaveAPIKey(key); err != nil {
		return c.Status(), err
	}
	c.mu.Lock()
	emit := c.emit
	c.mu.Unlock()
	c.Start(context.Background(), emit)
	return c.Status(), nil
}

// KeyStatus says which keys are set (never the keys). For the server's local
// setup page; not callable over the network.
func (c *Backend) KeyStatus() app.KeyStatus {
	dir, _ := config.Dir()
	return app.Keys(dir)
}

// SetOpenRouterKey saves the OpenRouter key: it starts the core when it was
// waiting for a key, or switches the running core to the new key. Not
// callable over the network.
func (c *Backend) SetOpenRouterKey(key string) (Status, error) {
	key, err := app.CheckKey(key)
	if err != nil {
		return c.Status(), err
	}
	a, err := c.appCore()
	if err != nil { // not started yet
		return c.SetAPIKey(key)
	}
	return c.Status(), a.SetOpenRouterKey(key)
}

// SetLocalModelsURL sets the local model server (Ollama, LM Studio) from
// the setup page. Without an OpenRouter key this starts the agents with
// local models only. Not callable over the network.
func (c *Backend) SetLocalModelsURL(raw string) (Status, error) {
	if a, err := c.appCore(); err == nil {
		_, err := a.SetLocalModels(context.Background(), raw)
		return c.Status(), err
	}
	dir, err := config.Dir()
	if err != nil {
		return c.Status(), err
	}
	if _, err := app.SaveLocalURL(dir, raw); err != nil {
		return c.Status(), err
	}
	c.mu.Lock()
	emit := c.emit
	c.mu.Unlock()
	c.Start(context.Background(), emit)
	return c.Status(), nil
}

// CreateChannel adds a channel. defaultAgent may be empty.
func (c *Backend) CreateChannel(name, defaultAgent string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.CreateChannel(name, defaultAgent)
}

// ArchiveChannel hides a channel and makes it read-only.
func (c *Backend) ArchiveChannel(id string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.ArchiveChannel(id)
}

// UnarchiveChannel brings an archived channel back.
func (c *Backend) UnarchiveChannel(id string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.UnarchiveChannel(id)
}

// ListFiles returns one page of the file library: files sent in any
// channel (or channelID), newest first, filtered by name. before is the
// previous page's Next (0 for the first page).
func (c *Backend) ListFiles(name, channelID string, before int64) (service.FilePage, error) {
	s, err := c.svc()
	if err != nil {
		return service.FilePage{}, err
	}
	return s.ListFiles(name, channelID, before)
}

// ListAgentFiles lists the files your agents wrote in their work folders
// (MCP workspace folders, project folders and coding tasks' worktrees),
// newest first and grouped by folder. name filters by file name (any
// case). Hidden files, .git and node_modules are left out, and links are
// never followed (Files → Agent files).
func (c *Backend) ListAgentFiles(name string) ([]agentfiles.FolderFiles, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.ListAgentFiles(name), nil
}

// GetAgentFile returns one file from an agent folder (folder is the
// folder's path from ListAgentFiles, path is the file's path in it), to
// show or save it, up to 10 MB. It only reads.
func (c *Backend) GetAgentFile(folder, path string) (agentfiles.Content, error) {
	a, err := c.appCore()
	if err != nil {
		return agentfiles.Content{}, err
	}
	return a.GetAgentFile(folder, path)
}

// MarkRead marks a channel as read (on every device).
func (c *Backend) MarkRead(channelID string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.MarkRead(channelID)
}

// UnreadCounts returns new agent messages per channel since it was read.
func (c *Backend) UnreadCounts() (map[string]int, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.UnreadCounts()
}

// TeamTemplates lists the ready-made teams (team files) Gotong ships with.
func (c *Backend) TeamTemplates() ([]service.TeamTemplate, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.TeamTemplates()
}

// DeleteChannel removes a channel and all its messages for good.
func (c *Backend) DeleteChannel(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteChannel(id)
}

// History returns the recent top-level messages of a channel.
func (c *Backend) History(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.History(channelID)
}

// Thread returns a thread's root message and replies.
func (c *Backend) Thread(rootID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Thread(rootID)
}

// ExportChannel returns a channel or DM as Markdown, with all its messages
// and threads (channel options → Export to Markdown). The app saves it as
// a .md file.
func (c *Backend) ExportChannel(channelID string) (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportChannel(channelID)
}

// Send posts a message to a channel, or to a thread when threadRootID is
// set. Replies arrive as events.
func (c *Backend) Send(channelID, threadRootID, text string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Send(channelID, threadRootID, text)
}

// SendFiles is Send with files uploaded with UploadFile (the text may be
// empty then).
func (c *Backend) SendFiles(channelID, threadRootID, text string, fileIDs []string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.SendFiles(channelID, threadRootID, text, fileIDs)
}

// UploadFile stores a file (standard base64) for a message you are about
// to send with SendFiles: images, PDFs and text files, up to 10 MB.
func (c *Backend) UploadFile(name, dataBase64 string) (store.FileRef, error) {
	s, err := c.svc()
	if err != nil {
		return store.FileRef{}, err
	}
	return s.UploadFile(name, dataBase64)
}

// FileContent is a file with its data in standard base64.
type FileContent struct {
	store.FileRef
	Data string `json:"data"`
}

// GetFile returns a file sent in a message, to show or save it.
func (c *Backend) GetFile(id string) (FileContent, error) {
	s, err := c.svc()
	if err != nil {
		return FileContent{}, err
	}
	f, err := s.GetFile(id)
	if err != nil {
		return FileContent{}, err
	}
	return FileContent{FileRef: f.FileRef, Data: base64.StdEncoding.EncodeToString(f.Data)}, nil
}

// Retry asks the agent that wrote a reply to answer again, once, with
// another model.
func (c *Backend) Retry(messageID, model string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.Retry(messageID, model)
}

// EditMessage changes the text of a message you sent.
func (c *Backend) EditMessage(id, text string) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.EditMessage(id, text)
}

// Activity returns what an agent did in the last 7 days: totals and runs,
// with why runs failed or stopped.
func (c *Backend) Activity(handle string) (service.AgentActivity, error) {
	s, err := c.svc()
	if err != nil {
		return service.AgentActivity{}, err
	}
	return s.Activity(handle, time.Now())
}

// React adds your reaction (one of Reactions) to a message, or removes it.
func (c *Backend) React(id, emoji string) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.React(id, emoji)
}

// Reactions lists the emoji you can react with.
func (c *Backend) Reactions() []string { return service.Reactions }

// Pin pins a message in its channel, or unpins it.
func (c *Backend) Pin(id string, pin bool) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.Pin(id, pin)
}

// Pinned returns a channel's pinned messages, oldest pin first.
func (c *Backend) Pinned(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Pinned(channelID)
}

// DeleteMessage deletes a message you sent, with its files.
func (c *Backend) DeleteMessage(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteMessage(id)
}

// Cancel stops a running agent.
func (c *Backend) Cancel(runID string) {
	if s, err := c.svc(); err == nil {
		s.Cancel(runID)
	}
}

// ActiveRuns lists the agents working right now in a channel ("" = all
// channels), so an app that opens or reconnects mid-run can show them.
func (c *Backend) ActiveRuns(channelID string) ([]service.ActiveRun, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.ActiveRuns(channelID), nil
}

// SaveAgent creates (isNew) or updates an agent.
func (c *Backend) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
	s, err := c.svc()
	if err != nil {
		return a, err
	}
	return s.SaveAgent(a, isNew)
}

// DeleteAgent removes an agent (its old messages stay).
func (c *Backend) DeleteAgent(handle string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteAgent(handle)
}

// ResolveApproval answers a tool approval card.
func (c *Backend) ResolveApproval(id string, allow, always bool) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.ResolveApproval(id, allow, always)
}

// Models lists OpenRouter models that support tools, for the model picker.
func (c *Backend) Models() ([]app.ModelOption, error) {
	c.mu.Lock()
	core := c.core
	c.mu.Unlock()
	if core == nil {
		return nil, errNotReady
	}
	return core.Models(context.Background())
}

// DefaultModel is pre-filled for new agents.
func (c *Backend) DefaultModel() string { return config.DefaultModel() }

// Usage summarises tokens and cost for the Usage view.
func (c *Backend) Usage() (service.UsageReport, error) {
	s, err := c.svc()
	if err != nil {
		return service.UsageReport{}, err
	}
	return s.Usage(time.Now())
}

// Search finds messages in all channels and threads.
func (c *Backend) Search(query string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Search(query)
}

// NeedsYou returns the agent replies that wait for you (they mention @you).
func (c *Backend) NeedsYou() ([]service.Ask, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.NeedsYou()
}

// DismissAsk closes one without answering it.
func (c *Backend) DismissAsk(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DismissAsk(id)
}

// Notes returns an agent's saved notes.
func (c *Backend) Notes(handle string) ([]store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Notes(handle)
}

// AddNote saves a note for an agent.
func (c *Backend) AddNote(handle, text string) (store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return store.Note{}, err
	}
	return s.AddNote(handle, text)
}

// NoteHistory returns an agent's memory history, newest first.
func (c *Backend) NoteHistory(handle string) ([]store.NoteChange, error) {
	s, err := c.Svc()
	if err != nil {
		return nil, err
	}
	return s.NoteHistory(handle, 100)
}

// UndoNoteChange reverses one change in an agent's memory history.
func (c *Backend) UndoNoteChange(handle, changeID string) (store.NoteChange, error) {
	s, err := c.Svc()
	if err != nil {
		return store.NoteChange{}, err
	}
	return s.UndoNoteChange(handle, changeID)
}

// DeleteNote removes one of an agent's notes.
func (c *Backend) DeleteNote(handle, id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteNote(handle, id)
}

// ExportAgents returns all agents as JSON.
func (c *Backend) ExportAgents() (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportAgents()
}

// ImportAgents creates or updates agents from JSON.
func (c *Backend) ImportAgents(data string) (int, error) {
	s, err := c.svc()
	if err != nil {
		return 0, err
	}
	return s.ImportAgents(data)
}

// Routines lists scheduled routines.
func (c *Backend) Routines() ([]service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Routines()
}

// SaveRoutine creates (empty ID) or updates a routine.
func (c *Backend) SaveRoutine(r service.Routine) (service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return r, err
	}
	return s.SaveRoutine(r)
}

// DeleteRoutine removes a routine.
func (c *Backend) DeleteRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteRoutine(id)
}

// RunRoutine runs a routine now.
func (c *Backend) RunRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.RunRoutine(id)
}

// Documents lists an agent's knowledge files.
func (c *Backend) Documents(handle string) ([]store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Documents(handle)
}

// AddDocument saves a text file as knowledge for an agent.
func (c *Backend) AddDocument(handle, name, text string) (store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return store.Document{}, err
	}
	return s.AddDocument(handle, name, text)
}

// DeleteDocument removes a knowledge file.
func (c *Backend) DeleteDocument(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteDocument(id)
}

func (c *Backend) appCore() (*app.App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core, nil
}

// ---- Web search ----

// WebStatus reports the web search setup and this month's searches.
func (c *Backend) WebStatus() (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.WebStatus(), nil
}

// SetTavilyKey saves the Tavily key; an empty key removes it. Not callable
// over the network: on a server use "gotong-server set-tavily-key".
func (c *Backend) SetTavilyKey(key string) (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.SetTavilyKey(key)
}

// Keys says which keys are set on the server: only yes or no, never a key
// or part of one. Callable over the network, so the apps can show it.
func (c *Backend) Keys() app.KeyStatus {
	return c.KeyStatus()
}

// SaveOpenRouterKey sets or replaces the OpenRouter key from an app. A
// paired device is the owner (it can already add MCP servers, which run
// programs here), so it may set the key; it can never read it back. When
// the agents were waiting for a key, this starts them.
func (c *Backend) SaveOpenRouterKey(key string) (Status, error) {
	if c.KeyStatus().OpenRouterFromEnv {
		return c.Status(), errors.New("the server gets its OpenRouter key from the OPENROUTER_API_KEY environment variable: change it there and restart the server")
	}
	return c.SetOpenRouterKey(key)
}

// ClaudeStatus says whether Claude models (with the user's Anthropic API
// key) are on, and how many models the key can use. Never the key.
func (c *Backend) ClaudeStatus() app.ClaudeStatus {
	if a, err := c.appCore(); err == nil {
		return a.ClaudeStatus(context.Background())
	}
	return app.ClaudeStatus{HasKey: app.HasAnthropicKey()}
}

// SaveAnthropicKey checks the Anthropic API key with Anthropic and saves
// it; an empty key removes it. Like the OpenRouter key, a paired device
// may set it but never read it back. On a new server that waits for its
// OpenRouter key, this starts the agents (they can use Claude models).
func (c *Backend) SaveAnthropicKey(key string) (app.ClaudeStatus, error) {
	if a, err := c.appCore(); err == nil {
		return a.SetAnthropicKey(context.Background(), key)
	}
	if err := app.SaveAnthropicKey(context.Background(), key); err != nil {
		return c.ClaudeStatus(), err
	}
	if app.HasAnthropicKey() {
		c.mu.Lock()
		emit := c.emit
		c.mu.Unlock()
		c.Start(context.Background(), emit)
	}
	return c.ClaudeStatus(), nil
}

// SaveLocalModelsURL sets the local model server's address from an app.
// It is for a new server that waits for its OpenRouter key: with only
// local models (local/…), the agents start without one. On a running
// server it does the same as SetLocalModels.
func (c *Backend) SaveLocalModelsURL(url string) (Status, error) {
	return c.SetLocalModelsURL(url)
}

// SaveTavilyKey sets the Tavily (web search) key from an app; an empty key
// removes it. Works before the agents have started, too.
func (c *Backend) SaveTavilyKey(key string) (app.KeyStatus, error) {
	if c.KeyStatus().TavilyFromEnv {
		return c.KeyStatus(), errors.New("the server gets its Tavily key from the TAVILY_API_KEY environment variable: change it there and restart the server")
	}
	if a, err := c.appCore(); err == nil {
		_, err := a.SetTavilyKey(key)
		return c.KeyStatus(), err
	}
	err := app.SaveTavilyKey(key)
	return c.KeyStatus(), err
}

// TestWebSearch runs one real search to check the key.
func (c *Backend) TestWebSearch() (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.TestWebSearch(context.Background())
}

// SetWebReadModel sets the model read_page uses for long pages.
func (c *Backend) SetWebReadModel(model string) (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.SetWebReadModel(model)
}

// PDFReader returns how PDFs are read for models that can't read them.
func (c *Backend) PDFReader() (app.PDFReaderStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PDFReaderStatus{}, err
	}
	return a.PDFReader(), nil
}

// SetPDFReader sets it: mode "" (free reader), "ocr" or "model" (with a
// model that reads PDFs).
func (c *Backend) SetPDFReader(mode, model string) (app.PDFReaderStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PDFReaderStatus{}, err
	}
	return a.SetPDFReader(mode, model)
}

// Health lists the problems the server finds in itself (the doctor
// checks, plus MCP servers that failed): the app shows a notice with
// Diagnose. Empty when all is well.
func (c *Backend) Health() ([]doctor.Finding, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.Health(), nil
}

// AboutMe returns the user's About me text, which agents read.
func (c *Backend) AboutMe() (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.AboutMe(), nil
}

// SetAboutMe saves the About me text ("" clears it).
func (c *Backend) SetAboutMe(text string) (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.SetAboutMe(text)
}

// TeamLimits returns the limits on agents passing work to each other.
func (c *Backend) TeamLimits() (app.TeamLimits, error) {
	a, err := c.appCore()
	if err != nil {
		return app.TeamLimits{}, err
	}
	return a.TeamLimits(), nil
}

// SetTeamLimits changes them (hand-offs and cost per message).
func (c *Backend) SetTeamLimits(l app.TeamLimits) (app.TeamLimits, error) {
	a, err := c.appCore()
	if err != nil {
		return app.TeamLimits{}, err
	}
	return a.SetTeamLimits(l)
}

// ExportTeam writes all agents, skills, channels and routines as one
// Markdown team file.
func (c *Backend) ExportTeam(name string) (string, error) {
	svc, err := c.Svc()
	if err != nil {
		return "", err
	}
	return svc.ExportTeam(name)
}

// ImportTeam reads a team file (JSON, or an older Markdown one); with
// apply false it only previews.
func (c *Backend) ImportTeam(text string, apply bool) (service.TeamReport, error) {
	svc, err := c.Svc()
	if err != nil {
		return service.TeamReport{}, err
	}
	return svc.ImportTeam(text, apply)
}

// NewRoutineLink makes a new trigger link token for a routine (an older
// one stops working). The token is shown only now.
func (c *Backend) NewRoutineLink(id string) (string, error) {
	svc, err := c.Svc()
	if err != nil {
		return "", err
	}
	return svc.NewRoutineLink(id)
}

// RemoveRoutineLink turns a routine's trigger link off.
func (c *Backend) RemoveRoutineLink(id string) error {
	svc, err := c.Svc()
	if err != nil {
		return err
	}
	return svc.RemoveRoutineLink(id)
}

// PushStatus says whether the device with this push endpoint gets
// notifications, with the server's public key for subscribing.
func (c *Backend) PushStatus(endpoint string) (app.PushStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PushStatus{}, err
	}
	return a.PushStatus(endpoint)
}

// PushSubscribe turns notifications on for a device (web app).
func (c *Backend) PushSubscribe(sub push.Subscription, name string, asks, replies bool) (app.PushStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PushStatus{}, err
	}
	return a.PushSubscribe(sub, name, asks, replies)
}

// PushUnsubscribe turns notifications off for a device.
func (c *Backend) PushUnsubscribe(endpoint string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.PushUnsubscribe(endpoint)
}

// SetViewing tells the server which channel a window shows ("" when it is
// hidden), so you get no notifications for the conversation on screen.
func (c *Backend) SetViewing(viewer, channelID, threadRootID string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	a.SetViewing(viewer, channelID, threadRootID)
	return nil
}

// PushTest sends a test notification to a device.
func (c *Backend) PushTest(endpoint string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.PushTest(endpoint)
}

// LocalModels returns the local model server's address and its models.
func (c *Backend) LocalModels() (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.LocalModels(context.Background()), nil
}

// SetLocalModels sets the local model server's address ("" = off).
func (c *Backend) SetLocalModels(url string) (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.SetLocalModels(context.Background(), url)
}

// SetLocalServers sets all local model servers: the first one (no name;
// its models are local/…) and others with a short name (local@name/…).
func (c *Backend) SetLocalServers(servers []config.LocalServer) (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.SetLocalServers(context.Background(), servers)
}

// ---- MCP servers ----

// MCPServers lists the MCP servers in mcp.json with their status and tools.
func (c *Backend) MCPServers() ([]app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return core.MCPServers()
}

// SaveMCPServer adds (isNew) or changes an MCP server and connects it.
func (c *Backend) SaveMCPServer(name string, cfg mcphost.ServerConfig, isNew bool) (app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return app.MCPServer{}, err
	}
	return core.SaveMCPServer(name, cfg, isNew)
}

// RestartMCPServer reconnects an MCP server.
func (c *Backend) RestartMCPServer(name string) (app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return app.MCPServer{}, err
	}
	return core.RestartMCPServer(name)
}

// DeleteMCPServer stops an MCP server and removes it from mcp.json.
func (c *Backend) DeleteMCPServer(name string) error {
	core, err := c.appCore()
	if err != nil {
		return err
	}
	return core.DeleteMCPServer(name)
}

// ---- skills ----

// Skills lists skills with the agents that may use them.
func (c *Backend) Skills() ([]service.SkillView, error) {
	svc, err := c.svc()
	if err != nil {
		return nil, err
	}
	return svc.Skills()
}

// SaveSkill adds (isNew) or changes a skill and sets the agents that may use it.
func (c *Backend) SaveSkill(sk service.Skill, isNew bool, agents []string) (service.SkillView, error) {
	svc, err := c.svc()
	if err != nil {
		return service.SkillView{}, err
	}
	return svc.SaveSkill(sk, isNew, agents)
}

// DeleteSkill removes a skill from Gotong and from every agent.
func (c *Backend) DeleteSkill(id string) error {
	svc, err := c.svc()
	if err != nil {
		return err
	}
	return svc.DeleteSkill(id)
}

// ParseSkill reads a SKILL.md file's text (for importing), with warnings
// about anything risky in it. Nothing is saved.
func (c *Backend) ParseSkill(markdown string) (service.SkillView, error) {
	return service.ImportSkill(markdown)
}

// SkillMarkdown writes a skill as SKILL.md text (for exporting).
func (c *Backend) SkillMarkdown(sk service.Skill) string {
	return service.SkillMarkdown(sk)
}

// CheckWatch runs a watcher's check now and shows what it finds, without
// waking an agent or remembering anything (Check now). routineID
// (optional) compares with what that saved watcher has seen.
func (c *Backend) CheckWatch(w service.Watch, routineID string) (service.WatchPreview, error) {
	s, err := c.svc()
	if err != nil {
		return service.WatchPreview{}, err
	}
	return s.CheckWatch(w, routineID)
}

// SetWatchMailPassword keeps an email watcher's password in the server's
// secrets store ("" removes it). It is never sent back.
func (c *Backend) SetWatchMailPassword(host, user, password string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.SetWatchMailPassword(host, user, password)
}

// HasWatchMailPassword says whether an email watcher's password is saved.
func (c *Backend) HasWatchMailPassword(host, user string) (bool, error) {
	a, err := c.appCore()
	if err != nil {
		return false, err
	}
	return a.HasWatchMailPassword(host, user), nil
}

// Save puts a message in your Saved list or takes it off.
func (c *Backend) Save(id string, save bool) (service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return service.Message{}, err
	}
	return s.Save(id, save)
}

// Saved returns your saved messages, newest saved first.
func (c *Backend) Saved() ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Saved()
}
