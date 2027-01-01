// Package service is the headless core of Gotong: the "kitchen".
// The desktop shell (Wails), the CLI, and later an HTTP server are only
// "dining rooms" that call this API and listen to its events.
//
// Chats are kept in a store.Store (SQLite in the app). Like Slack, there
// are channels, one DM per agent, and threads under any top-level message.
package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Event names emitted by the service.
const (
	EvMessage  = "chat:message" // a message was added (user or final agent reply)
	EvChannel  = "chat:channel" // a channel was created
	EvRunStart = "run:start"    // an agent started working
	EvRunDelta = "run:delta"    // streamed text from an agent
	EvRunTool  = "run:tool"     // a tool call started or finished
	EvRunEnd   = "run:end"      // an agent finished (ok, error or cancelled)
	EvRunCost  = "run:cost"     // what a working reply has cost so far
)

// RunCost is the payload of EvRunCost.
type RunCost struct {
	RunID   string  `json:"runId"`
	CostUSD float64 `json:"costUsd"`
}

// MainChannelID is the channel created on first start.
const MainChannelID = "main"

// Message and Channel are the store types, re-exported for callers.
type (
	Message = store.Message
	Channel = store.Channel
)

// Emitter delivers events to whoever is listening (UI, CLI, ...).
type Emitter interface {
	Emit(event string, data any)
}

// EmitterFunc adapts a function to Emitter.
type EmitterFunc func(event string, data any)

func (f EmitterFunc) Emit(event string, data any) { f(event, data) }

// RunStart is the payload of EvRunStart.
type RunStart struct {
	Hop          int    `json:"hop,omitempty"` // >0 when another agent asked for this run
	RunID        string `json:"runId"`
	ChannelID    string `json:"channelId"`
	ThreadRootID string `json:"threadRootId,omitempty"`
	Agent        string `json:"agent"`
	AgentName    string `json:"agentName"`
	Research     bool   `json:"research,omitempty"`   // a deep-research reply
	GoalRound    int    `json:"goalRound,omitempty"`  // a round of a goal: this round …
	GoalRounds   int    `json:"goalRounds,omitempty"` // … of at most this many
}

// RunDelta is the payload of EvRunDelta.
type RunDelta struct {
	RunID     string `json:"runId"`
	Text      string `json:"text,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
	// Writing: the model is writing a call to this tool (WritingBytes of
	// arguments so far). Its card comes when the call is complete.
	Writing      string `json:"writing,omitempty"`
	WritingBytes int    `json:"writingBytes,omitempty"`
}

// RunTool is the payload of EvRunTool.
type RunTool struct {
	RunID   string `json:"runId"`
	CallID  string `json:"callId"`
	Tool    string `json:"tool"`
	Args    string `json:"args"`
	Phase   string `json:"phase"` // "start" or "end"
	Result  string `json:"result,omitempty"`
	IsError bool   `json:"isError,omitempty"`
	// Kind "steer": your message MessageID (text in Result), read by the
	// agent at this point of its work; not a tool call.
	Kind      string `json:"kind,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	// Files: pictures the tool returned (phase "end").
	Files []store.FileRef `json:"files,omitempty"`
}

// StepSteer is the Kind of a run step that is a message you sent while
// the agent worked (RunTool, store.ToolStep).
const StepSteer = "steer"

// steerMsg is a message waiting in a steerBox.
type steerMsg struct{ id, text string }
type RunEnd struct {
	RunID   string    `json:"runId"`
	Status  string    `json:"status"` // "done", "failed", "cancelled"
	Error   string    `json:"error,omitempty"`
	Usage   llm.Usage `json:"usage"`
	Steps   int       `json:"steps"`
	Message *Message  `json:"message,omitempty"`

	// unread: the user sent messages to this run that it never read (it
	// ended first); the agent then gets another turn for them.
	unread bool
	// built: agents this run created or changed (builder tools). The
	// chain does not start them when the reply mentions them.
	built []string
}

// EvSteer: a message was given to an agent that was already working.
const EvSteer = "run:steer"

// Steer is the EvSteer payload.
type Steer struct {
	MessageID string `json:"messageId"`
	RunID     string `json:"runId"`
	Agent     string `json:"agent"`
}

// steerBox collects messages for the agent working in one conversation.
type steerBox struct {
	handle, runID string
	msgs          []steerMsg
}

// Service is safe for concurrent use.
type Service struct {
	runner *agent.Runner
	st     store.Store
	emit   Emitter
	active *runTracker      // runs that have not ended, for ActiveRuns
	links  *agent.SeenLinks // links agents may open without asking

	mu         sync.Mutex
	agents     map[string]agent.Agent // by handle
	order      []string               // handles in display order
	defAgent   string
	locks      map[string]*sync.Mutex // one active turn per channel/thread
	steer      map[string]*steerBox   // channel/thread -> the agent working there now
	runs       map[string]context.CancelFunc
	pending    map[string]pendingApproval // approval ID -> waiting run
	limits     Limits
	linkRuns   map[string]time.Time // routine ID -> last run from its link
	busy       map[string]bool      // routine ID -> its last run has not finished
	watchAsk   WatchAsker           // the smart filter's model (set by the app)
	helper     Helper               // the helper model for small jobs (set by the app)
	webReady   func() error         // nil when agents can search the web (set by the app)
	spend      spendState           // spending alerts (guarded by mu)
	translated translations         // translations already made (Translate)
	review     reviewState          // the weekly review (guarded by mu)
	watchCheck WatchChecker         // calls a watcher's tool (set by the app)
	built      map[string][]string  // builder handle -> agents it created/changed in its current run
	stopping   bool                 // the server is stopping: no new agent work (stopping.go)
	working    int                  // messages whose agents are running or waiting their turn
	halted     bool                 // CancelAll: no agent turn starts any more
	precheck   func(ctx context.Context, by string, call llm.ToolCall) error
	describe   func(call llm.ToolCall) string
	// aboutText gives the user's About me text (SetAboutMe).
	aboutText func() string
	// imageCheck reports whether a model can see images (SetImageCheck).
	imageCheck func(model string) bool
	// pdfText turns a PDF into text for a model that can't read PDFs
	// (SetPDFReader); ok false = send the PDF as it is.
	pdfText func(model string, f store.File) (text string, ok bool)
	// filesCleaned is when unsent files were last removed (files.go).
	filesCleaned time.Time

	summarize     Summarizer      // long conversations (summary.go)
	summarizing   map[string]bool // conversation key -> a summary is being made
	providerLimit ProviderLimit   // providers' own monthly limits (nil = none)
	telegramCheck TelegramCheck   // which replies can reach Telegram (nil = none)
	bg            sync.WaitGroup  // background work (summaries)

	now       func() time.Time // for tests; nil means time.Now
	schedOnce sync.Once
	routineMu sync.Mutex // serialises routine saves, deletes and run bookkeeping

	proj projects // coding tasks (tasks.go)

	seq atomic.Int64
}

// Limits keep agent-to-agent conversations from running away.
type Limits struct {
	// MaxHops is how many times agents may pass work to each other
	// (by @mentioning another agent) after one message from you.
	MaxHops int
	// CostCapUSD stops a chain of agent replies started by one message
	// once it has cost this much.
	CostCapUSD float64
	// ApprovalTimeout denies a tool call nobody answered in time.
	ApprovalTimeout time.Duration
	// MonthlyCapUSD stops new agent replies once this calendar month's
	// runs (local time) cost this much. 0 = no limit.
	MonthlyCapUSD float64
}

// DefaultLimits are used unless SetLimits is called.
var DefaultLimits = Limits{MaxHops: 3, CostCapUSD: 0.25, ApprovalTimeout: 10 * time.Minute}

// SetLimits changes the limits for future runs.
func (s *Service) SetLimits(l Limits) {
	s.mu.Lock()
	s.limits = l
	s.mu.Unlock()
}

// New creates a service. Agents come from the store; seed is saved there
// the first time (when the store has no agents yet). defaultHandle answers
// in #main when nobody is @mentioned. On first start it creates #main and
// one DM per agent.
func New(runner *agent.Runner, st store.Store, seed []agent.Agent, defaultHandle string, emit Emitter) (*Service, error) {
	agents, err := st.ListAgents(context.Background())
	if err != nil {
		return nil, fmt.Errorf("load agents: %w", err)
	}
	if len(agents) == 0 {
		for _, a := range seed {
			a.Handle = normalizeHandle(a.Handle)
			if err := st.SaveAgent(context.Background(), a); err != nil {
				return nil, fmt.Errorf("save agent @%s: %w", a.Handle, err)
			}
		}
		agents = seed
	}
	if len(agents) == 0 {
		return nil, errors.New("at least one agent is required")
	}
	if emit == nil {
		emit = EmitterFunc(func(string, any) {})
	}
	active := newRunTracker()
	s := &Service{
		runner:  runner,
		st:      st,
		emit:    active.wrap(emit),
		active:  active,
		links:   &agent.SeenLinks{},
		agents:  map[string]agent.Agent{},
		locks:   map[string]*sync.Mutex{},
		steer:   map[string]*steerBox{},
		runs:    map[string]context.CancelFunc{},
		pending: map[string]pendingApproval{},
		built:   map[string][]string{},

		summarizing: map[string]bool{},
		limits:      DefaultLimits,
	}
	for _, a := range agents {
		h := normalizeHandle(a.Handle)
		if h == "" {
			return nil, fmt.Errorf("agent %q has no handle", a.Name)
		}
		if _, dup := s.agents[h]; dup {
			return nil, fmt.Errorf("duplicate agent handle @%s", h)
		}
		a.Handle = h
		s.agents[h] = a
		s.order = append(s.order, h)
	}
	// Agents saved before bot icons had colors get one now, in order, and
	// keep it.
	for _, h := range s.order {
		a := s.agents[h]
		if agent.ValidColor(a.Color) {
			continue
		}
		a.Color = agent.PickColor(s.usedColorsLocked(h))
		s.agents[h] = a
		_ = st.SaveAgent(context.Background(), a)
	}
	s.defAgent = normalizeHandle(defaultHandle)
	if _, ok := s.agents[s.defAgent]; !ok {
		s.defAgent = s.order[0]
	}
	if err := s.ensureDefaults(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}

func normalizeHandle(h string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
}

// ensureDefaults creates #main and a DM for every agent if missing.
func (s *Service) ensureDefaults(ctx context.Context) error {
	now := time.Now()
	if _, err := s.st.GetChannel(ctx, MainChannelID); errors.Is(err, store.ErrNotFound) {
		err := s.st.CreateChannel(ctx, Channel{ID: MainChannelID, Kind: store.KindChannel, Name: "main",
			DefaultAgent: s.defAgent, CreatedAt: now})
		if err != nil {
			return fmt.Errorf("create #main: %w", err)
		}
	} else if err != nil {
		return err
	}
	for _, h := range s.order {
		id := dmID(h)
		if _, err := s.st.GetChannel(ctx, id); errors.Is(err, store.ErrNotFound) {
			err := s.st.CreateChannel(ctx, Channel{ID: id, Kind: store.KindDM, Name: h, DMAgent: h, CreatedAt: now})
			if err != nil {
				return fmt.Errorf("create DM with @%s: %w", h, err)
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

func dmID(handle string) string { return "dm-" + handle }

// Agents returns the agents in display order.
func (s *Service) Agents() []agent.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agent.Agent, 0, len(s.order))
	for _, h := range s.order {
		out = append(out, s.agents[h])
	}
	return out
}

// Channels lists channels and DMs. DMs of agents that no longer exist are
// left out.
func (s *Service) Channels() ([]Channel, error) {
	all, err := s.st.ListChannels(context.Background())
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := all[:0]
	for _, c := range all {
		if c.Kind == store.KindDM {
			if _, ok := s.agents[c.DMAgent]; !ok {
				continue
			}
		}
		out = append(out, c)
	}
	return out, nil
}

var channelNameRE = regexp.MustCompile(`[^a-z0-9_-]+`)

// CreateChannel adds a channel. The name is cleaned up Slack-style
// ("Daily Report" → "daily-report"). defaultAgent may be empty: then
// only @mentioned agents answer.
func (s *Service) CreateChannel(name, defaultAgent string) (Channel, error) {
	return s.CreateChannelWith(name, defaultAgent, nil)
}

// CreateChannelWith is CreateChannel with the channel's members (agents
// that may answer there; the default agent is one anyway).
func (s *Service) CreateChannelWith(name, defaultAgent string, members []string) (Channel, error) {
	name = strings.Trim(channelNameRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-")
	if name == "" {
		return Channel{}, errors.New("channel name is empty")
	}
	if len(name) > 60 {
		name = name[:60]
	}
	defaultAgent = normalizeHandle(defaultAgent)
	if defaultAgent != "" {
		s.mu.Lock()
		_, ok := s.agents[defaultAgent]
		s.mu.Unlock()
		if !ok {
			return Channel{}, fmt.Errorf("unknown agent @%s", defaultAgent)
		}
	}
	var list []string
	s.mu.Lock()
	for _, h := range members {
		h = normalizeHandle(h)
		if _, ok := s.agents[h]; !ok {
			s.mu.Unlock()
			return Channel{}, fmt.Errorf("members: @%s does not exist", h)
		}
		if h != defaultAgent && !slices.Contains(list, h) {
			list = append(list, h)
		}
	}
	s.mu.Unlock()
	existing, err := s.st.ListChannels(context.Background())
	if err != nil {
		return Channel{}, err
	}
	for _, c := range existing {
		if c.Kind == store.KindChannel && c.Name == name {
			if c.Archived {
				return Channel{}, fmt.Errorf("#%s already exists (archived): unarchive it, or pick another name", name)
			}
			return Channel{}, fmt.Errorf("#%s already exists", name)
		}
	}
	c := Channel{ID: s.newID("ch"), Kind: store.KindChannel, Name: name, DefaultAgent: defaultAgent, CreatedAt: time.Now(), Members: list}
	if err := s.st.CreateChannel(context.Background(), c); err != nil {
		return Channel{}, err
	}
	s.emit.Emit(EvChannel, c)
	return c, nil
}

// History returns the recent top-level messages of a channel.
func (s *Service) History(channelID string) ([]Message, error) {
	return s.st.ListMessages(context.Background(), channelID, 200)
}

// Thread returns a thread's root message and its replies.
func (s *Service) Thread(rootID string) ([]Message, error) {
	return s.st.ListThread(context.Background(), rootID)
}

// SendResult tells the caller what was started.
type SendResult struct {
	Message Message  `json:"message"`
	Agents  []string `json:"agents"` // handles that will answer, in order (may be empty)
	// Steered: the message went to the agent already working in this
	// conversation (Agents[0]) instead of starting a new turn.
	Steered bool `json:"steered,omitempty"`
	// Thread: the message started a thread of its own (a task in a
	// project channel); the agents answer there.
	Thread string `json:"thread,omitempty"`
}

// Send stores a user message and starts the agents that should answer:
//   - @mentioned agents, in mention order, one after another (each sees the
//     replies before it — e.g. "@researcher find X, then @writer summarize");
//   - otherwise, in a DM, the DM's agent;
//   - otherwise the channel's default agent, if it has one.
//
// With threadRootID set, the message is a thread reply: agents see only
// that thread and answer inside it.
func (s *Service) Send(channelID, threadRootID, text string) (SendResult, error) {
	return s.SendAs(channelID, threadRootID, text, "user", "you", "")
}

// SendAs is Send for messages that don't come from you: routines
// (authorType "routine") and the webhook ("webhook"). If agent is set,
// that agent answers even when the text mentions nobody.
func (s *Service) SendAs(channelID, threadRootID, text, authorType, author, agent string) (SendResult, error) {
	return s.sendAs(channelID, threadRootID, text, authorType, author, agent, nil)
}

// sendAs is SendAs; done (if set) is called once the agents it started
// have finished (at once when none start, or when sending fails).
func (s *Service) sendAs(channelID, threadRootID, text, authorType, author, agent string, done func()) (res SendResult, err error) {
	return s.sendMsg(channelID, threadRootID, text, nil, authorType, author, agent, done)
}

// sendMsg is sendAs with files (already stored; see SendFiles).
func (s *Service) sendMsg(channelID, threadRootID, text string, files []store.FileRef, authorType, author, agent string, done func()) (res SendResult, err error) {
	return s.sendMsgOpts(channelID, threadRootID, text, files, authorType, author, agent, done, sendOpts{})
}

// sendOpts change how a message is answered.
type sendOpts struct {
	research bool       // the first agent answers with deep research
	goal     *goalState // the first agent works on this goal in rounds (goal.go)
}

func (s *Service) sendMsgOpts(channelID, threadRootID, text string, files []store.FileRef, authorType, author, agent string, done func(), opts sendOpts) (res SendResult, err error) {
	started := false
	defer func() {
		if done != nil && !started {
			done()
		}
	}()
	ctx := context.Background()
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 {
		return SendResult{}, errors.New("empty message")
	}
	ch, err := s.st.GetChannel(ctx, channelID)
	if err != nil {
		return SendResult{}, fmt.Errorf("channel %q: %w", channelID, err)
	}
	if ch.Archived {
		return SendResult{}, fmt.Errorf("#%s is archived: unarchive it to send messages", ch.Name)
	}
	if threadRootID != "" {
		root, err := s.st.GetMessage(ctx, threadRootID)
		if err != nil {
			return SendResult{}, fmt.Errorf("thread %q: %w", threadRootID, err)
		}
		if root.ChannelID != ch.ID {
			return SendResult{}, errors.New("thread belongs to another channel")
		}
		if root.ThreadRootID != "" { // replying to a reply → same thread
			threadRootID = root.ThreadRootID
		}
	}

	msg := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: authorType, Author: author, Text: text, Status: "done", CreatedAt: time.Now(),
		Files: files,
	}
	if err := s.st.AddMessage(ctx, msg); err != nil {
		return SendResult{}, err
	}
	if authorType == "user" {
		s.answerAsks(ch.ID, threadRootID)
	}
	// In a project channel each new message starts a task: the agents
	// answer in its thread, which gets its own git worktree.
	autoThread := ""
	if ch.Project != "" && threadRootID == "" {
		threadRootID, autoThread = msg.ID, msg.ID
	}

	s.mu.Lock()
	handles, outsiders := s.route(ch, text)
	if agent = normalizeHandle(agent); agent != "" {
		if _, ok := s.agents[agent]; ok {
			// The named agent answers first (a scheduled task's or a
			// webhook's agent), plus members explicitly @mentioned; the
			// channel's default agent does not join in.
			forced := []string{agent}
			outsiders = nil
			for _, h := range s.mentionedLocked(text) {
				if h == agent || ch.Kind == store.KindDM {
					continue
				}
				if isMember(ch, h) {
					forced = append(forced, h)
				} else {
					outsiders = append(outsiders, h)
				}
			}
			handles = forced
		}
	}
	key := ch.ID + "/" + threadRootID
	// A message from you that names no other agent goes to the agent
	// working here now, which reads it before its next step.
	// (A message with files waits for its turn instead: a working agent
	// only reads the text of messages sent to it mid-run.)
	if box := s.steer[key]; box != nil && authorType == "user" && agent == "" && len(files) == 0 && !opts.research && opts.goal == nil {
		named := s.mentionedLocked(text)
		if len(named) == 0 || (len(named) == 1 && named[0] == box.handle) || ch.Kind == store.KindDM {
			box.msgs = append(box.msgs, steerMsg{id: msg.ID, text: text})
			handle, runID := box.handle, box.runID
			s.mu.Unlock()
			s.emit.Emit(EvMessage, msg)
			s.emit.Emit(EvSteer, Steer{MessageID: msg.ID, RunID: runID, Agent: handle})
			return SendResult{Message: msg, Agents: []string{handle}, Steered: true}, nil
		}
	}
	lock := s.locks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[key] = lock
	}
	stopping := s.stopping && len(handles) > 0
	if stopping {
		handles = nil
	} else if len(handles) > 0 {
		s.working++
	}
	s.mu.Unlock()
	s.emit.Emit(EvMessage, msg)
	if stopping {
		s.notice(ch, threadRootID, stoppingNote)
	}
	if len(outsiders) > 0 {
		s.noticeNotMember(ch, threadRootID, "", outsiders)
	}

	if len(handles) > 0 {
		started = true
		go func() {
			defer func() {
				s.mu.Lock()
				s.working--
				s.mu.Unlock()
			}()
			if done != nil {
				defer done()
			}
			lock.Lock() // wait for an earlier turn in this channel/thread
			defer lock.Unlock()
			s.runChainWith(ch, threadRootID, handles, opts)
		}()
	}
	return SendResult{Message: msg, Agents: handles, Thread: autoThread}, nil
}

// Cancel stops a running agent. Unknown IDs are ignored.
func (s *Service) Cancel(runID string) {
	s.mu.Lock()
	cancel := s.runs[runID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

var mentionRE = regexp.MustCompile(`(?:^|[^\w@])@([a-zA-Z0-9_-]+)`)

// codeRE finds code: fenced blocks (```…```) and inline spans (`…`).
var codeRE = regexp.MustCompile("(?s)```.*?(```|$)|`[^`\n]*`")

// withoutCode blanks out code, so "`@assistant`" written as an example
// (in backticks) is not a mention that starts or asks someone.
func withoutCode(text string) string {
	return codeRE.ReplaceAllStringFunc(text, func(c string) string { return strings.Repeat(" ", len(c)) })
}

// route returns the agents to run, in mention order, and the mentioned
// agents that are not in the channel (they don't run). Caller holds s.mu.
func (s *Service) route(ch Channel, text string) (handles, outsiders []string) {
	if ch.Kind == store.KindDM {
		// A DM is one-to-one: only its agent answers. @mentions there are
		// links to other agents' DMs (in the app), not calls.
		if _, ok := s.agents[ch.DMAgent]; ok {
			return []string{ch.DMAgent}, nil
		}
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionRE.FindAllStringSubmatch(withoutCode(text), -1) {
		h := strings.ToLower(m[1])
		if _, ok := s.agents[h]; ok && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if len(out) > 0 {
		// Mentioning only agents that are not here starts no one: the
		// default agent doesn't answer a message meant for someone else.
		return splitMembers(ch, out)
	}
	if _, ok := s.agents[ch.DefaultAgent]; ok {
		return []string{ch.DefaultAgent}, nil
	}
	return nil, nil
}

// runAgent runs one agent turn. hop is 0 for agents you mentioned, and
// counts up when agents pass work to each other.
func (s *Service) runAgent(ch Channel, threadRootID, handle string, hop int) RunEnd {
	return s.runAgentWith(ch, threadRootID, handle, hop, runOpts{})
}

// runOpts change one run (Retry): another model, and the conversation as
// it was before an earlier reply.
type runOpts struct {
	model    string     // "" = the agent's own model
	before   time.Time  // zero = all messages
	research bool       // deep research (see research.go)
	goal     *goalState // a round of a goal (see goal.go)
}

func (s *Service) runAgentWith(ch Channel, threadRootID, handle string, hop int, opts runOpts) RunEnd {
	history, err := s.conversation(ch.ID, threadRootID)
	if !opts.before.IsZero() {
		kept := history[:0:0]
		for _, m := range history {
			if m.CreatedAt.Before(opts.before) {
				kept = append(kept, m)
			}
		}
		history = kept
	}
	sum := s.summaryOf(convKey(ch.ID, threadRootID))

	s.mu.Lock()
	a := s.agents[handle]
	if opts.model != "" {
		a.Model, a.Fallbacks = opts.model, nil
	}
	delete(s.built, handle)
	// In a channel an agent hears of the other members only (it can pass
	// work to them); in a DM of every agent, so it can suggest one.
	others := make([]string, 0, len(s.order))
	for _, h := range s.order {
		if h != handle && (ch.Kind == store.KindDM || isMember(ch, h)) {
			others = append(others, h)
		}
	}
	runID := s.newID("run")
	ctx, cancel := context.WithCancel(context.Background())
	s.runs[runID] = cancel
	key := ch.ID + "/" + threadRootID
	box := &steerBox{handle: handle, runID: runID}
	s.steer[key] = box
	s.mu.Unlock()
	unread := false
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.runs, runID)
		s.mu.Unlock()
	}()
	// closeBox stops steering into this run; messages it never read get
	// another turn (see runChain).
	closeBox := func() {
		s.mu.Lock()
		if s.steer[key] == box {
			delete(s.steer, key)
		}
		unread = len(box.msgs) > 0
		box.msgs = nil
		s.mu.Unlock()
	}

	start := RunStart{RunID: runID, ChannelID: ch.ID, ThreadRootID: threadRootID, Agent: a.Handle, AgentName: a.Name, Hop: hop, Research: opts.research}
	if opts.goal != nil {
		start.GoalRound, start.GoalRounds = opts.goal.round, opts.goal.rounds
	}
	s.emit.Emit(EvRunStart, start)
	if err != nil {
		closeBox()
		end := RunEnd{RunID: runID, Status: "failed", Error: "load history: " + err.Error(), unread: unread}
		s.emit.Emit(EvRunEnd, end)
		return end
	}

	batch := newBatcher(40*time.Millisecond, func(text, reasoning, tool string, toolBytes int) {
		s.emit.Emit(EvRunDelta, RunDelta{RunID: runID, Text: text, Reasoning: reasoning, Writing: tool, WritingBytes: toolBytes})
	})
	a, notes, pins := s.withHints(a, ch, threadRootID)
	if opts.research {
		a = researchAgent(a)
		ctx = agent.WithResearch(ctx)
	}
	if opts.goal != nil {
		a = goalAgent(a, opts.goal)
	}
	started := time.Now()
	var steps []store.ToolStep // kept with the reply (hooks run on this goroutine's run, one call at a time)
	hooks := s.runHooks(a, runID, ch, threadRootID, batch, box, &steps)
	msgs := buildContext(a, others, ch.Kind == store.KindDM, notes, history, sum, s.fileParts(a.Model), pins)
	s.learnLinks(a, history, pins, msgs)
	ctx = agent.WithLinks(withConversation(ctx, ch, threadRootID, a.Model), s.links)
	out, err := s.runner.Run(ctx, a, msgs, hooks)
	batch.stop()
	closeBox()

	end := RunEnd{RunID: runID, Status: "done", Usage: out.Usage, Steps: out.Steps, unread: unread}
	s.mu.Lock()
	end.built = s.built[handle]
	delete(s.built, handle)
	s.mu.Unlock()
	switch {
	case errors.Is(err, context.Canceled):
		end.Status = "cancelled"
	case err != nil:
		end.Status, end.Error = "failed", friendlyError(err.Error())
	}
	model := out.Model
	if model == "" {
		model = a.Model
	}
	run := store.Run{
		ID: runID, Agent: a.Handle, ChannelID: ch.ID, Model: model, Status: end.Status,
		PromptTokens: out.Usage.PromptTokens, CompletionTokens: out.Usage.CompletionTokens,
		CostUSD: out.Usage.Cost, StartedAt: started, FinishedAt: time.Now(),
		Error: end.Error, Limit: out.Limit, Steps: out.Steps, ThreadRootID: threadRootID,
	}
	s.saveReply(&end, &run, ch, threadRootID, a.Handle, replyText(out.Final, end.Status), steps, replyPause(a, out, time.Since(started)))
	// After the reply (the run names it) and before EvRunEnd, so whoever
	// reacts to the end (the Activity view) finds the run.
	_ = s.st.AddRun(context.Background(), run)
	s.emit.Emit(EvRunEnd, end)
	if ch.Project != "" && threadRootID != "" {
		// The task card shows what this reply changed.
		s.emit.Emit(EvTask, TaskEvent{RootID: threadRootID, ChannelID: ch.ID})
	}
	s.maybeSummarize(ch.ID, threadRootID, a.Handle)
	return end
}

// withHints adds to the agent's instructions what this run needs to know:
// its knowledge files, its skills, the builder rules, and the coding task
// of this thread. It also returns the agent's notes and the channel's pins.
func (s *Service) withHints(a agent.Agent, ch Channel, threadRootID string) (agent.Agent, []store.Note, []Message) {
	notes, _ := s.st.ListNotes(context.Background(), a.Handle) // no notes is fine
	docs, _ := s.st.ListDocuments(context.Background(), a.Handle)
	pins, _ := s.st.ListPinned(context.Background(), ch.ID)
	a.SystemPrompt += aboutMeHint(a, s.aboutMe()) + knowledgeHint(docs) + skillHint(a, s.skillsOf(a)) + builderHint(a, ch.Kind == store.KindDM) +
		s.telegramHint(a.Handle, ch.ID)
	if ch.Project != "" && threadRootID != "" && a.UseTools {
		if p, ok := s.Project(ch.Project); ok {
			var task *store.Task
			if t, err := s.st.GetTask(context.Background(), threadRootID); err == nil {
				task = &t
			}
			a.SystemPrompt += taskHint(p, task)
		}
	}
	return a, notes, pins
}

// runHooks connects a run to the app: text and tool cards as they come,
// approval cards, and messages that steer the agent. steps collects the
// tools used, to keep with the reply.
func (s *Service) runHooks(a agent.Agent, runID string, ch Channel, threadRootID string, batch *batcher, box *steerBox, steps *[]store.ToolStep) agent.Hooks {
	return agent.Hooks{
		OnDelta: func(d llm.Delta) {
			if d.Tool != "" {
				batch.writing(d.Tool, d.ToolBytes)
				return
			}
			batch.add(d.Content, d.Reasoning)
		},
		OnToolCall: func(c llm.ToolCall) {
			batch.flush() // keep text and tool cards in order
			s.emit.Emit(EvRunTool, RunTool{RunID: runID, CallID: c.ID, Tool: c.Function.Name, Args: c.Function.Arguments, Phase: "start"})
		},
		OnToolResult: func(c llm.ToolCall, r tools.Result) {
			if agent.IsBrowserPage(c.Function.Name) && !r.IsError {
				s.links.AddFrom(r.Text)
			}
			files := s.saveToolImages(c.Function.Name, r.Images)
			*steps = append(*steps, store.ToolStep{Tool: c.Function.Name, Args: truncate(c.Function.Arguments, 200),
				Result: truncate(r.Text, 300), Failed: r.IsError, Files: files})
			s.emit.Emit(EvRunTool, RunTool{RunID: runID, CallID: c.ID, Tool: c.Function.Name, Args: c.Function.Arguments,
				Phase: "end", Result: truncate(r.Text, 4000), IsError: r.IsError, Files: files})
		},
		SeesImages: s.seesImages(a.Model),
		OnCost: func(usd float64) {
			batch.flush() // the cost comes after the text it paid for
			s.emit.Emit(EvRunCost, RunCost{RunID: runID, CostUSD: usd})
		},
		Approve: func(ctx context.Context, c llm.ToolCall) (bool, error) {
			batch.flush()
			return s.approve(ctx, a, runID, ch, threadRootID, c)
		},
		Steer: func() []string {
			s.mu.Lock()
			msgs := box.msgs
			box.msgs = nil
			s.mu.Unlock()
			// Kept in the reply where the agent read them, so the chat
			// shows your message at that point of the work.
			texts := make([]string, 0, len(msgs))
			for _, m := range msgs {
				texts = append(texts, m.text)
				s.links.AddFrom(m.text)
				*steps = append(*steps, store.ToolStep{Tool: "you", Kind: StepSteer, MessageID: m.id, Result: truncate(m.text, 4000)})
				s.emit.Emit(EvRunTool, RunTool{RunID: runID, CallID: "steer-" + m.id, Tool: "you", Phase: "end",
					Kind: StepSteer, MessageID: m.id, Result: truncate(m.text, 4000)})
			}
			return texts
		},
	}
}

// replyText is what the reply says: the agent's words, or, when there are
// none, the run's status ("(failed)") or a note that it was empty.
func replyText(final, status string) string {
	if strings.TrimSpace(final) != "" {
		return final
	}
	if status != "done" {
		return "(" + status + ")"
	}
	// Still empty after one more try: say so instead of no reply at all.
	return EmptyReplyText
}

// saveReply stores the agent's reply, notes it in end and run, and adds a
// Needs-you item when it mentions @you.
func (s *Service) saveReply(end *RunEnd, run *store.Run, ch Channel, threadRootID, handle, text string, steps []store.ToolStep, pause *store.Pause) {
	reply := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: "agent", Author: handle, Text: text, Status: end.Status, CreatedAt: time.Now(),
		Tools: steps, Files: pictureFiles(steps),
		CostUSD: run.CostUSD, Model: run.Model, Steps: run.Steps, Pause: pause,
	}
	if pause != nil {
		reply.Limit = pause.By
	}
	if err := s.st.AddMessage(context.Background(), reply); err != nil {
		end.Error = strings.TrimSpace(end.Error + " (reply not saved: " + err.Error() + ")")
		run.Error = end.Error
	} else {
		run.MessageID = reply.ID
		if end.Status == "done" && mentionsYou(text) {
			s.addAsk(reply)
		}
	}
	end.Message = &reply
}

// EmptyReplyText is posted when the model answered with no text (small
// local models sometimes only "think").
const EmptyReplyText = "(The model gave an empty answer. Ask again, or give this agent another model.)"

// WaitBackground waits for background work (summaries) to finish.
func (s *Service) WaitBackground() { s.bg.Wait() }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (s *Service) newID(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixMilli(), s.seq.Add(1))
}
