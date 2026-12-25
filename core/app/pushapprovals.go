package app

// Allow / Deny in push notifications. An approval card also goes to the
// devices that get "needs you" pushes, with Allow and Deny buttons. The
// service worker can't read the app's device token, so each push carries a
// one-time key for that card only: tapping a button sends it to
// /v1/push/decide. The key works once, ends after an hour or when the card
// is answered anywhere, and can only answer that one card. Push payloads
// are encrypted for the device (RFC 8291), so only it sees the key.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// pushApproveMax: the input must fit in a notification to be allowed from
// it. You can't approve what you can't see; a longer one gets only Deny.
const pushApproveMax = 300

// pushKeyLife is how long a notification's buttons work.
const pushKeyLife = time.Hour

type pushKey struct {
	approval string
	expires  time.Time
}

type pushAction struct {
	Action string `json:"action"`
	Title  string `json:"title"`
}

// pushDecide is what the service worker sends back with a button.
type pushDecide struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

// approvalPush builds the notification for an approval card, and its key.
func (a *App) approvalPush(r service.ApprovalRequest) (notification, string) {
	what := strings.TrimSpace(r.Detail)
	if what == "" {
		what = strings.TrimSpace(r.Args)
		if what == "{}" {
			what = ""
		}
	}
	n := notification{
		Title: "@" + r.Agent + " wants to use " + toolName(r.Tool) + a.channelSuffix(r.ChannelID),
		Tag:   "approval-" + r.ID, URL: "/",
	}
	key := newPushKey()
	n.Decide = &pushDecide{ID: r.ID, Token: key}
	if utf8.RuneCountInString(what) <= pushApproveMax {
		n.Body = what
		n.Actions = []pushAction{{Action: "allow", Title: "Allow"}, {Action: "deny", Title: "Deny"}}
	} else {
		n.Body = shorten(what, 160) + " The input is too long to show here: open Gotong to see all of it and allow it there."
		n.Actions = []pushAction{{Action: "deny", Title: "Deny"}}
	}
	return n, key
}

func newPushKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// toolName: "builtin__web_search" → "web search", "github__create_issue"
// → "create issue (github)".
func toolName(name string) string {
	server, tool, ok := strings.Cut(name, "__")
	if !ok {
		return strings.ReplaceAll(name, "_", " ")
	}
	tool = strings.ReplaceAll(tool, "_", " ")
	if server == "builtin" {
		return tool
	}
	return tool + " (" + server + ")"
}

// approvalAsked sends the card's notification (not to devices showing that
// conversation now).
func (a *App) approvalAsked(r service.ApprovalRequest) {
	if a.view.watching(r.ChannelID) {
		return
	}
	n, key := a.approvalPush(r)
	p := a.push
	p.mu.Lock()
	if p.keys == nil {
		p.keys = map[string]pushKey{}
	}
	now := time.Now()
	for k, v := range p.keys { // drop old keys
		if now.After(v.expires) {
			delete(p.keys, k)
		}
	}
	p.keys[key] = pushKey{approval: r.ID, expires: now.Add(pushKeyLife)}
	p.mu.Unlock()
	p.notify("asks", n)
}

// approvalDone ends the card's key and quietly replaces its notification.
func (a *App) approvalDone(d service.ApprovalDone) {
	p := a.push
	p.mu.Lock()
	sent := false
	for k, v := range p.keys {
		if v.approval == d.ID {
			delete(p.keys, k)
			sent = true
		}
	}
	p.mu.Unlock()
	if !sent {
		return
	}
	p.notify("asks", notification{Title: "Gotong", Body: approvalResult(d), Tag: "approval-" + d.ID, URL: "/", Silent: true})
}

func approvalResult(d service.ApprovalDone) string {
	switch {
	case d.Reason == "timeout":
		return "No answer in time: not run."
	case d.Reason == "cancelled":
		return "Stopped."
	case d.Allowed:
		return "Allowed."
	}
	return "Denied."
}

// PushDecide answers an approval card from a notification's button. No
// device token: the card's one-time key is the proof.
func (a *App) PushDecide(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writePushJSON(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var in struct {
		ID    string `json:"id"`
		Token string `json:"token"`
		Allow bool   `json:"allow"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		writePushJSON(w, http.StatusBadRequest, "send JSON with id, token and allow")
		return
	}
	if err := a.pushDecide(in.ID, in.Token, in.Allow); err != nil {
		writePushJSON(w, http.StatusForbidden, err.Error())
		return
	}
	res := "Denied."
	if in.Allow {
		res = "Allowed."
	}
	writePushJSON(w, http.StatusOK, res)
}

func (a *App) pushDecide(id, token string, allow bool) error {
	p := a.push
	p.mu.Lock()
	var found *pushKey
	var foundKey string
	for k, v := range p.keys {
		if subtle.ConstantTimeCompare([]byte(k), []byte(token)) == 1 {
			v := v
			found, foundKey = &v, k
		}
	}
	ok := found != nil && found.approval == id && time.Now().Before(found.expires)
	if found != nil && ok {
		delete(p.keys, foundKey) // one use
	}
	p.mu.Unlock()
	if !ok {
		return errors.New("this button no longer works (answered, or too old). Open Gotong")
	}
	if a.Service == nil {
		return errors.New("Gotong isn't ready")
	}
	return a.Service.ResolveApproval(id, allow, false)
}

func writePushJSON(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	key := "result"
	if status != http.StatusOK {
		key = "error"
	}
	_ = json.NewEncoder(w).Encode(map[string]string{key: msg})
}
