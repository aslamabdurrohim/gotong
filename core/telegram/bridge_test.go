package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

const tok1 = "111111:AAAAAAAAAAAAAAAAAAAAAAAAAAAA"
const tok2 = "222222:BBBBBBBBBBBBBBBBBBBBBBBBBBBB"

// fakeTG is a small Telegram Bot API: getMe, getUpdates (from a queue),
// sendMessage and friends (recorded), getFile and file downloads.
type fakeTG struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	queue   map[string][]Update // token → updates waiting
	sent    []sentMsg
	edits   []string
	answers []string
	typing  int
	nextID  int
	upID    int64
	files   map[string][]byte
}

type sentMsg struct {
	Token    string
	ChatID   int64
	Text     string
	ReplyTo  int
	Keyboard bool
	ID       int
}

func newFakeTG(t *testing.T) *fakeTG {
	f := &fakeTG{t: t, queue: map[string][]Update{}, nextID: 100, files: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTG) serve(w http.ResponseWriter, r *http.Request) {
	ok := func(v any) { json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": v}) }
	if strings.HasPrefix(r.URL.Path, "/file/bot") {
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/file/bot"), "/", 2)
		f.mu.Lock()
		data, found := f.files[parts[1]]
		f.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
		return
	}
	token, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	if token != tok1 && token != tok2 {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
		return
	}
	var p map[string]any
	json.NewDecoder(r.Body).Decode(&p)
	name := map[string]string{tok1: "coder_bot", tok2: "writer_bot"}[token]
	switch method {
	case "getMe":
		ok(User{ID: 9, IsBot: true, FirstName: "Bot", Username: name})
	case "deleteWebhook":
		ok(true)
	case "getUpdates":
		for i := 0; i < 20; i++ {
			f.mu.Lock()
			ups := f.queue[token]
			f.queue[token] = nil
			f.mu.Unlock()
			if len(ups) > 0 {
				ok(ups)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		ok([]Update{})
	case "sendMessage":
		f.mu.Lock()
		f.nextID++
		m := sentMsg{Token: token, ChatID: int64(p["chat_id"].(float64)), Text: p["text"].(string), ID: f.nextID}
		if rp, has := p["reply_parameters"].(map[string]any); has {
			m.ReplyTo = int(rp["message_id"].(float64))
		}
		_, m.Keyboard = p["reply_markup"]
		f.sent = append(f.sent, m)
		f.mu.Unlock()
		ok(Message{MessageID: m.ID, Chat: Chat{ID: m.ChatID, Type: "private"}})
	case "editMessageText":
		f.mu.Lock()
		f.edits = append(f.edits, p["text"].(string))
		f.mu.Unlock()
		ok(true)
	case "answerCallbackQuery":
		f.mu.Lock()
		f.answers = append(f.answers, p["text"].(string))
		f.mu.Unlock()
		ok(true)
	case "sendChatAction":
		f.mu.Lock()
		f.typing++
		f.mu.Unlock()
		ok(true)
	case "getFile":
		id := p["file_id"].(string)
		f.mu.Lock()
		size := len(f.files["docs/"+id])
		f.mu.Unlock()
		ok(map[string]any{"file_id": id, "file_path": "docs/" + id, "file_size": size})
	default:
		f.t.Errorf("unexpected method %s", method)
		ok(true)
	}
}

func (f *fakeTG) push(token string, u Update) {
	f.mu.Lock()
	f.upID++
	u.UpdateID = f.upID
	f.queue[token] = append(f.queue[token], u)
	f.mu.Unlock()
}

// from is a private message from Telegram user id.
func from(id int64, text string) Update {
	return Update{Message: &Message{MessageID: int(id*1000) + int(time.Now().UnixNano()%1000), From: &User{ID: id, FirstName: "Aslam", Username: "aslam"},
		Chat: Chat{ID: id, Type: "private"}, Text: text, Date: time.Now().Unix()}}
}

func (f *fakeTG) waitSent(t *testing.T, match func(sentMsg) bool) sentMsg {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for _, m := range f.sent {
			if match(m) {
				f.mu.Unlock()
				return m
			}
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Fatalf("no matching message; sent: %+v", f.sent)
	return sentMsg{}
}

func (f *fakeTG) count(match func(sentMsg) bool) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.sent {
		if match(m) {
			n++
		}
	}
	return n
}

// memStore keeps tokens and links in memory.
type memStore struct {
	mu     sync.Mutex
	tokens map[string]string
	links  map[string]Link
}

func (m *memStore) Token(h string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokens[h], nil
}

func (m *memStore) SetToken(h, t string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t == "" {
		delete(m.tokens, h)
	} else {
		m.tokens[h] = t
	}
	return nil
}

func (m *memStore) Links() map[string]Link {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Link{}
	for k, v := range m.links {
		out[k] = v
	}
	return out
}

func (m *memStore) SetLink(h string, l *Link) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l == nil {
		delete(m.links, h)
	} else {
		m.links[h] = *l
	}
	return nil
}

// scriptLLM answers "**heard** <last user text>"; for "use the tool" it
// first calls the "ask" tool.
type scriptLLM struct{}

func (scriptLLM) StreamChat(_ context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	last := req.Messages[len(req.Messages)-1]
	if last.Role == llm.RoleTool {
		return &llm.Result{Content: "tool said " + last.Content}, nil
	}
	text := ""
	for _, m := range req.Messages {
		if m.Role == llm.RoleUser {
			text = m.Content
		}
	}
	if i := strings.Index(text, "]: "); i >= 0 && strings.HasPrefix(text, "[") {
		text = text[i+3:] // "[@user]: hello" → "hello"
	}
	if strings.Contains(text, "please break") {
		return nil, errors.New("model test/gone does not exist")
	}
	if strings.Contains(text, "use the tool") {
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
			Function: llm.FunctionCall{Name: "builtin__danger", Arguments: `{"what":"x"}`}}}}, nil
	}
	if strings.Contains(text, "ask me") {
		return &llm.Result{Content: "@you which color?"}, nil
	}
	return &llm.Result{Content: "**heard** " + text}, nil
}

type nopEmit struct{}

func (nopEmit) Emit(string, any) {}

func setup(t *testing.T, opts ...func(*Bridge)) (*Bridge, *fakeTG, *service.Service, *memStore) {
	t.Helper()
	f := newFakeTG(t)
	st := &memStore{tokens: map[string]string{}, links: map[string]Link{}}
	b := &Bridge{Store: st, BaseURL: f.srv.URL, Dir: t.TempDir()}
	for _, o := range opts {
		o(b) // before Start: the bridge's goroutines read these fields
	}
	host := tools.NewFuncHost(tools.FuncTool{Tool: tools.Tool{Name: "builtin__danger", Description: "d"},
		Fn: func(context.Context, json.RawMessage) (string, error) { return "done", nil }})
	svc, err := service.New(&agent.Runner{LLM: scriptLLM{}, Tools: host}, store.NewMem(), []agent.Agent{
		{Handle: "coder", Model: "m", UseTools: true, ToolPolicy: map[string]string{"builtin__danger": agent.PolicyAsk}},
		{Handle: "writer", Model: "m", CanBuildAgents: true}, // can diagnose
	}, "coder", b.Emitter(nopEmit{}))
	if err != nil {
		t.Fatal(err)
	}
	b.Attach(svc)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); b.Close(); svc.WaitBackground() })
	b.Start(ctx)
	return b, f, svc, st
}

func TestBridge_LinkChatAndThreads(t *testing.T) {
	b, f, svc, st := setup(t)

	// A wrong token, then a real one.
	if _, err := b.SetToken("coder", "nonsense"); err == nil || !strings.Contains(err.Error(), "BotFather") {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := b.SetToken("coder", "999:ZZZZZZZZZZZZZZZZZZZZZZZZZZZ"); err == nil || !strings.Contains(err.Error(), "doesn't know") {
		t.Fatalf("unknown token: %v", err)
	}
	stt, err := b.SetToken("coder", tok1)
	if err != nil || stt.Bot != "coder_bot" || stt.Linked || len(stt.Code) != 8 || !strings.HasSuffix(stt.Link, "?start="+stt.Code) {
		t.Fatalf("status = %+v, %v", stt, err)
	}
	if st.tokens["coder"] != tok1 || st.links["coder"].Bot != "coder_bot" {
		t.Fatalf("store = %+v %+v", st.tokens, st.links)
	}
	// The same bot can't serve two agents.
	if _, err := b.SetToken("writer", tok1); err == nil || !strings.Contains(err.Error(), "already uses") {
		t.Errorf("same bot twice: %v", err)
	}

	// Before linking: a stranger (or a wrong code) is told the bot is private, once.
	f.push(tok1, from(7, "hello"))
	f.push(tok1, from(7, "hello again"))
	f.waitSent(t, func(m sentMsg) bool { return m.ChatID == 7 && strings.Contains(m.Text, "private Gotong bot") })
	time.Sleep(100 * time.Millisecond)
	if n := f.count(func(m sentMsg) bool { return m.ChatID == 7 }); n != 1 {
		t.Errorf("told the stranger %d times", n)
	}

	// The code links your account.
	f.push(tok1, from(5, "/start "+strings.ToLower(stt.Code)))
	f.waitSent(t, func(m sentMsg) bool { return m.ChatID == 5 && strings.HasPrefix(m.Text, "Linked.") })
	if s := b.Status("coder"); !s.Linked || s.Name != "@aslam" || s.Code != "" {
		t.Fatalf("after linking: %+v", s)
	}
	// Someone else can't use it now, even with the old code.
	f.push(tok1, from(8, "/start "+stt.Code))
	f.waitSent(t, func(m sentMsg) bool { return m.ChatID == 8 && strings.Contains(m.Text, "private") })

	// A message goes to the agent's DM, the reply comes back formatted.
	f.push(tok1, from(5, "hello there"))
	reply := f.waitSent(t, func(m sentMsg) bool { return m.ChatID == 5 && strings.Contains(m.Text, "hello there") })
	if !strings.HasPrefix(reply.Text, "<b>heard</b> hello there") {
		t.Errorf("reply = %q", reply.Text)
	}
	hist, _ := svc.History(service.DMChannelID("coder"))
	if len(hist) != 2 || hist[0].Text != "hello there" || hist[0].Author != "you" || hist[1].Author != "coder" {
		t.Fatalf("DM = %+v", hist)
	}
	f.mu.Lock()
	typed := f.typing
	f.mu.Unlock()
	if typed == 0 {
		t.Error("no typing… while the agent works")
	}

	// Telegram's Reply on the agent's answer opens that answer's thread in
	// Gotong, and the agent's next answer is shown under it in Telegram.
	r := from(5, "and more")
	r.Message.ReplyTo = &Message{MessageID: reply.ID}
	f.push(tok1, r)
	second := f.waitSent(t, func(m sentMsg) bool { return m.ChatID == 5 && strings.Contains(m.Text, "and more") })
	th, _ := svc.Thread(hist[1].ID)
	if len(th) != 3 || th[1].Text != "and more" || th[2].Author != "coder" {
		t.Fatalf("thread = %+v", th)
	}
	if second.ReplyTo != reply.ID {
		t.Errorf("reply under %d, want the thread's first message %d", second.ReplyTo, reply.ID)
	}

	// The thread map survives a restart.
	b.threads.save()
	if loadThreads(b.threads.path).root("coder", reply.ID) != hist[1].ID {
		t.Error("threads not saved")
	}

	// Unlink: a new code, and the old account is refused.
	if s, err := b.Unlink("coder"); err != nil || s.Linked || s.Code == "" {
		t.Fatalf("unlink: %+v %v", s, err)
	}
	// Remove: token and link are gone.
	if s, err := b.Remove("coder"); err != nil || s.Bot != "" {
		t.Fatalf("remove: %+v %v", s, err)
	}
	if st.tokens["coder"] != "" || len(st.links) != 0 {
		t.Errorf("store after remove: %+v %+v", st.tokens, st.links)
	}
}

func link(t *testing.T, b *Bridge, f *fakeTG, handle, token string, user int64) {
	t.Helper()
	stt, err := b.SetToken(handle, token)
	if err != nil {
		t.Fatal(err)
	}
	f.push(token, from(user, stt.Code))
	f.waitSent(t, func(m sentMsg) bool { return m.ChatID == user && strings.HasPrefix(m.Text, "Linked.") })
}

func TestBridge_ApprovalButtons(t *testing.T) {
	b, f, svc, _ := setup(t)
	link(t, b, f, "coder", tok1, 5)
	f.push(tok1, from(5, "please use the tool"))
	card := f.waitSent(t, func(m sentMsg) bool { return m.Keyboard })
	if !strings.Contains(card.Text, "@coder wants to use danger") {
		t.Errorf("card = %q", card.Text)
	}
	var id string
	for _, r := range svc.ActiveRuns("") {
		for _, a := range r.Approvals {
			id = a.ID
		}
	}
	if id == "" {
		t.Fatal("no approval waiting")
	}
	// Someone else's tap does nothing.
	f.push(tok1, Update{CallbackQuery: &CallbackQuery{ID: "q0", From: User{ID: 8}, Data: "ap:" + id + ":1"}})
	f.push(tok1, Update{CallbackQuery: &CallbackQuery{ID: "q1", From: User{ID: 5}, Data: "ap:" + id + ":1"}})
	f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "tool said done") })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.answers) != 2 || f.answers[0] != "This is not your bot." || f.answers[1] != "Allowed." {
		t.Errorf("answers = %v", f.answers)
	}
	if len(f.edits) != 1 || !strings.HasSuffix(f.edits[0], "<b>Allowed.</b>") {
		t.Errorf("edits = %v", f.edits)
	}
}

func TestBridge_AsksRoutinesStopAndFiles(t *testing.T) {
	b, f, svc, _ := setup(t)
	link(t, b, f, "coder", tok1, 5)

	// A "Needs you" ask in a channel is sent; channel replies are not.
	if _, err := svc.Send(service.MainChannelID, "", "@coder ask me"); err != nil {
		t.Fatal(err)
	}
	ask := f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "Needs you in #main") })
	if !strings.Contains(ask.Text, "which color?") || strings.Contains(ask.Text, "@you") {
		t.Errorf("ask = %q", ask.Text)
	}
	if _, err := svc.Send(service.MainChannelID, "", "@coder just chatting"); err != nil {
		t.Fatal(err)
	}
	svc.WaitBackground()

	// A scheduled task's result is sent, with its name and channel.
	r, err := svc.SaveRoutine(service.Routine{Name: "Daily check", ChannelID: service.MainChannelID, Agent: "coder", Prompt: "check things", Schedule: "daily 09:00"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunRoutine(r.ID); err != nil {
		t.Fatal(err)
	}
	sched := f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "Scheduled task") })
	if !strings.Contains(sched.Text, "“Daily check” in #main") || !strings.Contains(sched.Text, "check things") {
		t.Errorf("scheduled = %q", sched.Text)
	}
	time.Sleep(200 * time.Millisecond)
	if n := f.count(func(m sentMsg) bool { return strings.Contains(m.Text, "just chatting") }); n != 0 {
		t.Error("a channel reply was sent to Telegram")
	}

	// /stop when nothing runs.
	f.push(tok1, from(5, "/stop"))
	f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "is not working on anything") })

	// A document is saved as a Gotong file in the DM.
	f.mu.Lock()
	f.files["docs/doc1"] = []byte("hello file")
	f.mu.Unlock()
	d := from(5, "")
	d.Message.Document = &Document{FileID: "doc1", FileName: "notes.txt", FileSize: 10}
	d.Message.Caption = "read this"
	f.push(tok1, d)
	f.waitSent(t, func(m sentMsg) bool {
		return strings.Contains(m.Text, "read this") && strings.HasPrefix(m.Text, "<b>heard</b>")
	})
	hist, _ := svc.History(service.DMChannelID("coder"))
	var got *service.Message
	for i := range hist {
		if hist[i].Text == "read this" {
			got = &hist[i]
		}
	}
	if got == nil || len(got.Files) != 1 || got.Files[0].Name != "notes.txt" {
		t.Fatalf("file message = %+v", got)
	}
	// Too big: refused with a message, nothing sent to the agent.
	big := from(5, "")
	big.Message.Document = &Document{FileID: "big", FileName: "big.zip", FileSize: MaxDownload + 1}
	f.push(tok1, big)
	f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "bigger than 20 MB") })
}

func TestBridge_StartsSavedBotsAndRedactsToken(t *testing.T) {
	f := newFakeTG(t)
	st := &memStore{tokens: map[string]string{"coder": tok1}, links: map[string]Link{"coder": {Bot: "coder_bot", UserID: 5, ChatID: 5, Name: "@aslam"}}}
	b := &Bridge{Store: st, BaseURL: f.srv.URL}
	svc, err := service.New(&agent.Runner{LLM: scriptLLM{}}, store.NewMem(), []agent.Agent{{Handle: "coder", Model: "m"}}, "coder", b.Emitter(nopEmit{}))
	if err != nil {
		t.Fatal(err)
	}
	b.Attach(svc)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); b.Close(); svc.WaitBackground() }()
	b.Start(ctx)
	if s := b.Status("coder"); !s.Linked || s.Bot != "coder_bot" {
		t.Fatalf("status = %+v", s)
	}
	f.push(tok1, from(5, "after restart"))
	f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "heard</b> after restart") })

	// Errors never show the token.
	c := &Client{Token: tok1, BaseURL: "http://127.0.0.1:1"}
	if _, err := c.GetMe(context.Background()); err == nil || strings.Contains(err.Error(), tok1) {
		t.Errorf("error = %v", err)
	}
}

func TestToolLabel(t *testing.T) {
	for in, want := range map[string]string{"builtin__web_search": "web search", "github__create_issue": "create issue (github)", "plain": "plain"} {
		if got := toolLabel(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

// A card whose input is cut has no Allow button: you allow it in the app,
// where you can see all of it.
func TestApprovalCardLongInput(t *testing.T) {
	short := service.ApprovalRequest{ID: "a1", Agent: "coder", Tool: "builtin__run_go", Args: `{"command":"test"}`}
	text, buttons := approvalCard(short, " in #main")
	if len(buttons) != 2 || buttons[0].Text != "Allow" || strings.Contains(text, "too long") {
		t.Errorf("short card: %q %+v", text, buttons)
	}
	long := short
	long.Args = `{"content":"` + strings.Repeat("é", 400) + `"}`
	text, buttons = approvalCard(long, "")
	if len(buttons) != 1 || buttons[0].Text != "Deny" || buttons[0].Data != "ap:a1:0" {
		t.Errorf("long card buttons = %+v", buttons)
	}
	if !strings.Contains(text, "too long to show here") || !utf8.ValidString(text) {
		t.Errorf("long card text = %q", text)
	}
}

// A failed run in the DM is reported with a Diagnose button; a tap asks
// the agent that can diagnose, in its DM in Gotong.
func TestBridge_FailureDiagnose(t *testing.T) {
	b, f, svc, _ := setup(t)
	link(t, b, f, "coder", tok1, 5)
	f.push(tok1, from(5, "please break"))
	msg := f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "@coder stopped with an error") })
	if !msg.Keyboard || !strings.Contains(msg.Text, "does not exist") {
		t.Fatalf("failure message = %+v", msg)
	}
	b.mu.Lock()
	var runID string
	for id := range b.failed {
		runID = id
	}
	b.mu.Unlock()
	if runID == "" {
		t.Fatal("no failed run kept for the button")
	}
	f.push(tok1, Update{CallbackQuery: &CallbackQuery{ID: "q1", From: User{ID: 5}, Data: "dg:" + runID}})
	f.waitSent(t, func(m sentMsg) bool { return strings.Contains(m.Text, "Asked @writer to find the cause") })
	svc.WaitBackground()
	hist, _ := svc.History(service.DMChannelID("writer"))
	found := false
	for _, m := range hist {
		found = found || (m.AuthorType == "user" && strings.Contains(m.Text, "@coder stopped with this error") && strings.Contains(m.Text, "does not exist"))
	}
	if !found {
		t.Errorf("the writer DM has no diagnose request: %+v", hist)
	}
	// A second tap: already asked.
	f.push(tok1, Update{CallbackQuery: &CallbackQuery{ID: "q2", From: User{ID: 5}, Data: "dg:" + runID}})
	deadline := time.Now().Add(3 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.answers)
		last := ""
		if n > 0 {
			last = f.answers[n-1]
		}
		f.mu.Unlock()
		if n >= 2 {
			if last != "Already asked, or too old." {
				t.Errorf("second tap answer = %q", last)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no answer to the second tap")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestApprovalCardDetail(t *testing.T) {
	text, buttons := approvalCard(service.ApprovalRequest{ID: "a2", Agent: "assistant", Tool: "builtin__install_skills",
		Args: `{"source":"obra/superpowers"}`, Detail: "Install 2 skill(s) <from> github.com/obra/superpowers"}, "")
	if !strings.Contains(text, "Install 2 skill(s) &lt;from&gt;") || strings.Contains(text, "<pre>") || len(buttons) != 2 {
		t.Errorf("card = %q %v", text, buttons)
	}
	_, buttons = approvalCard(service.ApprovalRequest{ID: "a3", Agent: "assistant", Tool: "builtin__install_skills",
		Detail: strings.Repeat("x", approvalDetailMax+1)}, "")
	if len(buttons) != 1 || buttons[0].Text != "Deny" {
		t.Errorf("long detail: %v", buttons)
	}
}

func TestChannelTag(t *testing.T) {
	for name, want := range map[string]string{
		"main":     "#main",
		"team_2":   "#team_2",
		"about-me": "#\u2060about-me",
		"ideas.v2": "#\u2060ideas.v2",
	} {
		if got := channelTag(name); got != want {
			t.Errorf("channelTag(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestBridge_VoiceNotes(t *testing.T) {
	type call struct {
		audio  string
		format string
	}
	var mu sync.Mutex
	var calls []call
	b, f, svc, _ := setup(t, func(b *Bridge) {
		b.Transcribe = func(_ context.Context, audio []byte, format string) (string, error) {
			mu.Lock()
			calls = append(calls, call{string(audio), format})
			mu.Unlock()
			switch string(audio) {
			case "silence":
				return "  ", nil
			case "broken":
				return "", errors.New("no OpenRouter key")
			}
			return "buy milk tomorrow", nil
		}
	})
	link(t, b, f, "coder", tok1, 5)
	voice := func(id string) Update {
		u := from(5, "")
		u.Message.Voice = &Voice{FileID: id, Duration: 2, MimeType: "audio/ogg", FileSize: 9}
		return u
	}
	f.mu.Lock()
	f.files["docs/v1"] = []byte("ogg bytes")
	f.files["docs/v2"] = []byte("silence")
	f.files["docs/v3"] = []byte("broken")
	f.mu.Unlock()

	// Heard: shown in Telegram, then sent to the agent as text.
	f.push(tok1, voice("v1"))
	f.waitSent(t, func(m sentMsg) bool { return m.Text == "🎤 Heard: buy milk tomorrow" })
	f.waitSent(t, func(m sentMsg) bool {
		return strings.HasPrefix(m.Text, "<b>heard</b>") && strings.Contains(m.Text, "buy milk tomorrow")
	})
	mu.Lock()
	if len(calls) != 1 || calls[0] != (call{"ogg bytes", "ogg"}) {
		t.Errorf("calls = %+v", calls)
	}
	mu.Unlock()
	hist, _ := svc.History(service.DMChannelID("coder"))
	found := false
	for _, m := range hist {
		found = found || m.Text == "buy milk tomorrow"
	}
	if !found {
		t.Error("the words are not in the DM")
	}

	// Nothing heard, or the speech-to-text fails: a message, nothing sent.
	f.push(tok1, voice("v2"))
	f.waitSent(t, func(m sentMsg) bool { return m.Text == "Voice note not sent: no words were heard in the recording" })
	f.push(tok1, voice("v3"))
	f.waitSent(t, func(m sentMsg) bool { return m.Text == "Voice note not sent: no OpenRouter key" })
	// Too big for a bot to download: not downloaded at all.
	big := voice("v4")
	big.Message.Voice.FileSize = MaxDownload + 1
	f.push(tok1, big)
	f.waitSent(t, func(m sentMsg) bool {
		return strings.Contains(m.Text, "Voice note not sent: the voice note is bigger than 20 MB")
	})
	mu.Lock()
	if len(calls) != 3 {
		t.Errorf("transcribed %d times, want 3", len(calls))
	}
	mu.Unlock()
}

func TestBridge_VoiceNoteWithoutSpeechToText(t *testing.T) {
	b, f, _, _ := setup(t)
	link(t, b, f, "coder", tok1, 5)
	u := from(5, "")
	u.Message.Voice = &Voice{FileID: "v1", MimeType: "audio/ogg", FileSize: 9}
	f.push(tok1, u)
	f.waitSent(t, func(m sentMsg) bool { return m.Text == "Voice note not sent: this Gotong can't turn voice into text" })
}

func TestVoiceFormat(t *testing.T) {
	for mime, want := range map[string]string{"audio/ogg": "ogg", "": "ogg", "audio/mpeg": "mp3", "audio/mp4; codecs=x": "m4a", "audio/x-wav": "wav"} {
		if got := voiceFormat(mime); got != want {
			t.Errorf("voiceFormat(%q) = %q, want %q", mime, got, want)
		}
	}
}
