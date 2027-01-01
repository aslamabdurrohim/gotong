package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

const usage = `gotong-cli: Gotong in the terminal

  gotong-cli pair <server address> <code> [name]
        join a Gotong Server with a one-time pairing code (setup page → New
        pairing code, or 'gotong-server pair'). The token is saved for you.
  gotong-cli [-c channel]            chat (default #main; -c @agent for its DM)
  gotong-cli send [-c channel] [-thread id] [-wait 5m] [-quiet] <text>
        send one message, print the agents' answers, then exit (for scripts;
        "-" reads the text from stdin)
  gotong-cli channels | agents       list them
  gotong-cli history [-c channel] [-n 20]
  gotong-cli status                  the server, its version and this device
  gotong-cli forget                  remove the saved server and token
  gotong-cli local                   development: run the core here (no server)
  gotong-cli models <text>           OpenRouter models with tools whose ID has <text>

GOTONG_SERVER and GOTONG_TOKEN, if set, are used instead of the saved ones.
In a chat: /channels, /agents, /c <channel or @agent>, /history [n],
/allow, /always, /deny (a tool waiting for you), /add, /skip (an agent that is
not in the channel), /quit. Ctrl+C stops a
running agent.
`

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "":
		fs := flag.NewFlagSet("chat", flag.ExitOnError)
		ch := fs.String("c", "main", "channel name, id, or @agent for a DM")
		models := fs.String("models", "", "(old flag) same as 'gotong-cli models <text>'")
		fs.Parse(args)
		if *models != "" {
			listModels(*models)
			return
		}
		chat(mustConnect(), *ch)
	case "pair":
		if len(args) < 2 || len(args) > 3 {
			fail(usage)
		}
		name := "terminal"
		if len(args) == 3 {
			name = args[2]
		}
		if err := pair(context.Background(), configPath(), args[0], args[1], name); err != nil {
			fatal(err)
		}
	case "send":
		fs := flag.NewFlagSet("send", flag.ExitOnError)
		ch := fs.String("c", "main", "channel name, id, or @agent for a DM")
		thread := fs.String("thread", "", "reply in this message's thread")
		wait := fs.Duration("wait", 5*time.Minute, "how long to wait for answers (0: don't wait)")
		quiet := fs.Bool("quiet", false, "print only the answers' text")
		fs.Parse(args)
		text := strings.Join(fs.Args(), " ")
		if text == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				fatal(err)
			}
			text = string(b)
		}
		if strings.TrimSpace(text) == "" {
			fail(usage)
		}
		c := mustConnect()
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		replies, err := sendAndWait(ctx, c, *ch, *thread, text, *wait)
		for _, m := range replies {
			if *quiet {
				fmt.Println(m.Text)
			} else {
				fmt.Printf("@%s> %s\n\n", m.Author, m.Text)
			}
		}
		if err != nil {
			fatal(err)
		}
	case "channels", "agents", "status":
		c := mustConnect()
		st, err := status(context.Background(), c)
		if err != nil {
			fatal(err)
		}
		switch cmd {
		case "channels":
			printChannels(os.Stdout, st.Channels)
		case "agents":
			printAgents(os.Stdout, st)
		default:
			_, version, _ := c.Health(context.Background())
			fmt.Printf("Server: %s (version %s)\nReady: %v\n", c.URL, version, st.Ready)
			if cfg, err := loadConfig(configPath()); err == nil && os.Getenv("GOTONG_TOKEN") == "" {
				fmt.Printf("This device: %s\n", cfg.Device)
			}
		}
	case "history":
		fs := flag.NewFlagSet("history", flag.ExitOnError)
		ch := fs.String("c", "main", "channel name, id, or @agent for a DM")
		n := fs.Int("n", 20, "how many messages")
		fs.Parse(args)
		c := mustConnect()
		if err := printHistory(context.Background(), c, os.Stdout, *ch, *n); err != nil {
			fatal(err)
		}
	case "forget":
		if err := os.Remove(configPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			fatal(err)
		}
		fmt.Println("Removed. (Remove the device on the server's setup page too.)")
	case "local":
		runLocal()
	case "models":
		if len(args) != 1 {
			fail(usage)
		}
		listModels(args[0])
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fail(usage)
	}
}

func fail(msg string) {
	fmt.Fprint(os.Stderr, msg)
	os.Exit(2)
}

// --- saved server ---

type config struct {
	Server string `json:"server"`
	Device string `json:"device"`
	Token  string `json:"token"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "gotong", "cli.json")
}

func loadConfig(path string) (config, error) {
	var c config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(b, &c)
	return c, err
}

// saveConfig writes the token only for this user (0600).
func saveConfig(path string, c config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// client returns the API client from the environment or the saved file.
func client(path string) (*api.Client, error) {
	if s, t := os.Getenv("GOTONG_SERVER"), os.Getenv("GOTONG_TOKEN"); s != "" && t != "" {
		return &api.Client{URL: strings.TrimRight(s, "/"), Token: t}, nil
	}
	c, err := loadConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("not connected to a server yet: run 'gotong-cli pair <server address> <code>'")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &api.Client{URL: c.Server, Token: c.Token}, nil
}

func mustConnect() *api.Client {
	c, err := client(configPath())
	if err != nil {
		fatal(err)
	}
	return c
}

// cleanServer checks and tidies a server address ("mac.tail1234.ts.net"
// becomes https://…; a plain host:port is http://).
func cleanServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.Trim(raw, "/") == "" {
		return "", errors.New("give the server's address")
	}
	if !strings.Contains(raw, "://") {
		if strings.Contains(strings.TrimRight(raw, "/"), ":") {
			raw = "http://" + raw
		} else {
			raw = "https://" + raw
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("%q is not a server address (for example https://mac.tail1234.ts.net)", raw)
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// pair uses a one-time code to get a device token and saves it.
func pair(ctx context.Context, path, server, code, name string) error {
	server, err := cleanServer(server)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"code": code, "device": name})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/v1/pair", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Device string `json:"device"`
		Token  string `json:"token"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return fmt.Errorf("the server's answer (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Token == "" {
		if out.Error == "" {
			out.Error = resp.Status
		}
		return errors.New(out.Error)
	}
	if err := saveConfig(path, config{Server: server, Device: out.Device, Token: out.Token}); err != nil {
		return err
	}
	fmt.Printf("Connected to %s as %q. Saved in %s.\n", server, out.Device, path)
	return nil
}

// --- talking to the server ---

func status(ctx context.Context, c *api.Client) (backend.Status, error) {
	var st backend.Status
	err := c.Call(ctx, "Status", &st)
	return st, err
}

// resolve finds a channel: "@agent" is its DM; otherwise a name ("#main",
// "main") or an id.
func resolve(chs []service.Channel, name string) (service.Channel, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = service.MainChannelID
	}
	if h, ok := strings.CutPrefix(name, "@"); ok {
		for _, c := range chs {
			if c.Kind == store.KindDM && strings.EqualFold(c.DMAgent, h) {
				return c, nil
			}
		}
		return service.Channel{}, fmt.Errorf("no direct messages with @%s", h)
	}
	name = strings.TrimPrefix(name, "#")
	for _, c := range chs {
		if c.ID == name || (c.Kind == store.KindChannel && strings.EqualFold(c.Name, name)) {
			return c, nil
		}
	}
	return service.Channel{}, fmt.Errorf("no channel %q (see 'gotong-cli channels')", name)
}

func channelLabel(c service.Channel) string {
	if c.Kind == store.KindDM {
		return "@" + c.DMAgent
	}
	return "#" + c.Name
}

func printChannels(w io.Writer, chs []service.Channel) {
	for _, c := range chs {
		if c.Archived {
			continue
		}
		line := channelLabel(c)
		if c.Kind == store.KindDM {
			line += " (direct messages)"
		} else if c.DefaultAgent != "" {
			line += " (answered by @" + c.DefaultAgent + ")"
		}
		fmt.Fprintln(w, line)
	}
}

func printAgents(w io.Writer, st backend.Status) {
	as := st.Agents
	sort.Slice(as, func(i, j int) bool { return as[i].Handle < as[j].Handle })
	for _, a := range as {
		name := ""
		if a.Name != "" && a.Name != a.Handle {
			name = " " + a.Name
		}
		fmt.Fprintf(w, "@%s%s · %s\n", a.Handle, name, a.Model)
	}
}

func printHistory(ctx context.Context, c *api.Client, w io.Writer, chName string, n int) error {
	st, err := status(ctx, c)
	if err != nil {
		return err
	}
	ch, err := resolve(st.Channels, chName)
	if err != nil {
		return err
	}
	var ms []service.Message
	if err := c.Call(ctx, "History", &ms, ch.ID); err != nil {
		return err
	}
	if n > 0 && len(ms) > n {
		ms = ms[len(ms)-n:]
	}
	for _, m := range ms {
		fmt.Fprintf(w, "%s %s> %s\n", m.CreatedAt.Local().Format("Jan 2 15:04"), who(m), m.Text)
		for _, f := range m.Files {
			fmt.Fprintf(w, "    [file %s]\n", f.Name)
		}
	}
	return nil
}

func who(m service.Message) string {
	switch m.AuthorType {
	case "agent":
		return "@" + m.Author
	case "user":
		return "you"
	}
	return m.Author
}

// sendAndWait sends a message and returns the agents' replies in the same
// conversation. It waits until no agent works there for a moment (agents
// can hand over to each other), or until wait ends.
func sendAndWait(ctx context.Context, c *api.Client, chName, thread, text string, wait time.Duration) ([]service.Message, error) {
	st, err := status(ctx, c)
	if err != nil {
		return nil, err
	}
	ch, err := resolve(st.Channels, chName)
	if err != nil {
		return nil, err
	}
	ectx, stop := context.WithCancel(ctx)
	defer stop()
	var events <-chan api.RemoteEvent
	if wait > 0 { // listen before sending, so no reply is missed
		if events, err = c.Events(ectx); err != nil {
			return nil, err
		}
	}
	var res service.SendResult
	if err := c.Call(ctx, "Send", &res, ch.ID, thread, text); err != nil {
		return nil, err
	}
	if wait <= 0 || len(res.Agents) == 0 || res.Steered {
		return nil, nil
	}
	conv := res.Message.ThreadRootID
	running := map[string]bool{}
	var replies []service.Message
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	// settle: after the last run ended, wait a moment for the next agent
	// of a hand-over to start.
	const settle = 2 * time.Second
	var settled <-chan time.Time
	started := false
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return replies, errors.New("the connection to the server ended")
			}
			switch ev.Name {
			case service.EvRunStart:
				var e service.RunStart
				if json.Unmarshal(ev.Data, &e) == nil && e.ChannelID == ch.ID && e.ThreadRootID == conv {
					running[e.RunID], started, settled = true, true, nil
				}
			case service.EvRunEnd:
				var e service.RunEnd
				if json.Unmarshal(ev.Data, &e) != nil || !running[e.RunID] {
					continue
				}
				delete(running, e.RunID)
				if e.Message != nil {
					replies = append(replies, *e.Message)
				} else if e.Status != "done" {
					replies = append(replies, service.Message{AuthorType: "agent", Author: "gotong",
						Text: fmt.Sprintf("(a reply %s: %s)", e.Status, e.Error)})
				}
				if len(running) == 0 {
					settled = time.After(settle)
				}
			}
		case <-settled:
			if started && len(running) == 0 {
				return replies, nil
			}
		case <-timeout.C:
			return replies, fmt.Errorf("still working after %s; see 'gotong-cli history -c %s' later", wait, channelLabel(ch))
		case <-ctx.Done():
			return replies, ctx.Err()
		}
	}
}

// --- interactive chat ---

type chatState struct {
	mu       sync.Mutex
	c        *api.Client
	ch       service.Channel
	runs     map[string]string // run ID → agent, for runs here
	approval *service.ApprovalRequest
	// notMember is the newest "not in this channel" notice here (/add, /skip).
	notMember *service.Message
}

func chat(c *api.Client, chName string) {
	ctx := context.Background()
	st, err := status(ctx, c)
	if err != nil {
		fatal(err)
	}
	ch, err := resolve(st.Channels, chName)
	if err != nil {
		fatal(err)
	}
	s := &chatState{c: c, ch: ch, runs: map[string]string{}}
	go s.listen(ctx)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	go func() {
		for range sigs {
			s.mu.Lock()
			var ids []string
			for id := range s.runs {
				ids = append(ids, id)
			}
			s.mu.Unlock()
			if len(ids) == 0 {
				fmt.Println("\nbye")
				os.Exit(0)
			}
			for _, id := range ids {
				_ = c.Call(ctx, "Cancel", nil, id)
			}
			fmt.Println("\n(stopped)")
		}
	}()

	fmt.Printf("Connected to %s. In %s. Type a message; /help for commands.\n", c.URL, channelLabel(ch))
	_ = printHistory(ctx, c, os.Stdout, ch.ID, 5)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 1<<20)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "/") {
			if !s.command(ctx, line) {
				return
			}
			continue
		}
		var res service.SendResult
		s.mu.Lock()
		id := s.ch.ID
		s.mu.Unlock()
		if err := c.Call(ctx, "Send", &res, id, "", line); err != nil {
			fmt.Println("error:", err)
		}
	}
}

// command runs a /command; false means quit.
func (s *chatState) command(ctx context.Context, line string) bool {
	cmd, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "/quit", "/exit":
		return false
	case "/help":
		fmt.Print(usage)
	case "/channels", "/agents":
		st, err := status(ctx, s.c)
		if err != nil {
			fmt.Println("error:", err)
		} else if cmd == "/channels" {
			printChannels(os.Stdout, st.Channels)
		} else {
			printAgents(os.Stdout, st)
		}
	case "/c":
		st, err := status(ctx, s.c)
		if err == nil {
			var ch service.Channel
			if ch, err = resolve(st.Channels, arg); err == nil {
				s.mu.Lock()
				s.ch = ch
				s.mu.Unlock()
				fmt.Printf("In %s.\n", channelLabel(ch))
				_ = printHistory(ctx, s.c, os.Stdout, ch.ID, 5)
			}
		}
		if err != nil {
			fmt.Println("error:", err)
		}
	case "/history":
		n := 20
		fmt.Sscan(arg, &n)
		s.mu.Lock()
		id := s.ch.ID
		s.mu.Unlock()
		if err := printHistory(ctx, s.c, os.Stdout, id, n); err != nil {
			fmt.Println("error:", err)
		}
	case "/allow", "/always", "/deny":
		s.mu.Lock()
		a := s.approval
		s.approval = nil
		s.mu.Unlock()
		if a == nil {
			fmt.Println("Nothing is waiting for you.")
			break
		}
		if err := s.c.Call(ctx, "ResolveApproval", nil, a.ID, cmd != "/deny", cmd == "/always"); err != nil {
			fmt.Println("error:", err)
		}
	case "/add", "/skip":
		s.mu.Lock()
		m := s.notMember
		s.notMember = nil
		s.mu.Unlock()
		if m == nil {
			fmt.Println("No agent is waiting to be added.")
			break
		}
		if err := s.c.Call(ctx, "AnswerNotMember", nil, m.ID, cmd == "/add"); err != nil {
			fmt.Println("error:", err)
		}
	default:
		fmt.Println("Unknown command. /help lists them.")
	}
	return true
}

// listen prints what happens in the current conversation (top level).
// It reconnects when the stream ends.
func (s *chatState) listen(ctx context.Context) {
	for {
		events, err := s.c.Events(ctx)
		if err != nil {
			fmt.Println("\n(lost the server:", err, "– trying again)")
			time.Sleep(5 * time.Second)
			continue
		}
		for ev := range events {
			s.show(ev)
		}
		time.Sleep(2 * time.Second)
	}
}

func (s *chatState) show(ev api.RemoteEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.Name {
	case service.EvRunStart:
		var e service.RunStart
		if json.Unmarshal(ev.Data, &e) == nil && e.ChannelID == s.ch.ID && e.ThreadRootID == "" {
			s.runs[e.RunID] = e.Agent
			fmt.Printf("\n@%s> ", e.Agent)
		}
	case service.EvRunDelta:
		var e service.RunDelta
		if json.Unmarshal(ev.Data, &e) == nil && s.runs[e.RunID] != "" {
			fmt.Print(e.Text)
		}
	case service.EvRunTool:
		var e service.RunTool
		if json.Unmarshal(ev.Data, &e) == nil && s.runs[e.RunID] != "" && e.Phase == "start" {
			fmt.Printf("\n  [tool %s]\n", e.Tool)
		}
	case service.EvApproval:
		var e service.ApprovalRequest
		if json.Unmarshal(ev.Data, &e) == nil && s.runs[e.RunID] != "" {
			s.approval = &e
			if e.MadeUpLink != "" {
				// The whole link: you can't approve what you can't see.
				fmt.Printf("\n  @%s wants to open a link it wrote itself (%s): %q\n  /allow or /deny\n", e.Agent, e.Tool, e.MadeUpLink)
				return
			}
			fmt.Printf("\n  @%s wants to use %s %s\n  /allow, /always or /deny\n", e.Agent, e.Tool, oneLine(e.Args, 200))
		}
	case service.EvRunEnd:
		var e service.RunEnd
		if json.Unmarshal(ev.Data, &e) != nil || s.runs[e.RunID] == "" {
			return
		}
		delete(s.runs, e.RunID)
		if e.Status != "done" {
			fmt.Printf("\n  [%s] %s", e.Status, e.Error)
		}
		fmt.Println()
	case service.EvNotice:
		var m service.Message
		if json.Unmarshal(ev.Data, &m) == nil && m.ChannelID == s.ch.ID && m.ThreadRootID == "" && m.NotMember != nil {
			s.notMember = &m
			fmt.Printf("\n  %s\n  /add or /skip\n", m.Text)
		}
	case service.EvMessage:
		var m service.Message
		// Messages from others (another device, a scheduled task) appear too.
		if json.Unmarshal(ev.Data, &m) == nil && m.ChannelID == s.ch.ID && m.ThreadRootID == "" &&
			m.AuthorType != "agent" && m.AuthorType != "user" {
			fmt.Printf("\n%s> %s\n", who(m), m.Text)
		}
	}
}
