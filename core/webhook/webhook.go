// Package webhook has the server's HTTP handlers that let other programs
// post a message to Gotong and wake an agent, e.g. from a script, a cron job
// or a CI tool:
//
//	curl -X POST https://<server>/v1/message \
//	  -H "Authorization: Bearer <device token>" \
//	  -d '{"channel":"main","agent":"assistant","text":"Build failed on main"}'
//
// and that start a routine from its trigger link (POST /v1/hook/<token>).
// core/api checks the device token before MessageHandler runs.
package webhook

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// MaxBody limits request size.
const MaxBody = 64 << 10

// Request is the JSON body of POST /v1/message.
type Request struct {
	Channel string `json:"channel"` // channel name ("main", "#alerts") or ID; default "main"
	Thread  string `json:"thread"`  // optional thread root message ID
	Agent   string `json:"agent"`   // optional: this agent answers even without an @mention
	Text    string `json:"text"`
	From    string `json:"from"` // optional label shown as the author, default "webhook"
}

// Response is returned with 202 Accepted.
type Response struct {
	MessageID string   `json:"messageId"`
	ChannelID string   `json:"channelId"`
	Agents    []string `json:"agents"`
}

// MessageHandler handles POST /v1/message without checking auth; the caller
// must do that (the server checks the device token).
func MessageHandler(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req Request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
		if err := dec.Decode(&req); err != nil {
			jsonError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		if strings.TrimSpace(req.Text) == "" {
			jsonError(w, http.StatusBadRequest, "text is required")
			return
		}
		chID, err := ResolveChannel(svc, req.Channel)
		if err != nil {
			jsonError(w, http.StatusNotFound, err.Error())
			return
		}
		from := strings.TrimSpace(req.From)
		if from == "" {
			from = "webhook"
		}
		res, err := svc.SendAs(chID, req.Thread, req.Text, "webhook", from, req.Agent)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(Response{MessageID: res.Message.ID, ChannelID: chID, Agents: res.Agents})
	}
}

// HookHandler serves POST /v1/hook/<token>: it starts the routine whose
// trigger link this is, with the request body (any text or JSON, at most
// MaxBody) added to its prompt. The token is the only key, so it needs no
// other auth.
func HookHandler(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		token := strings.TrimPrefix(r.URL.Path, "/v1/hook/")
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
		if err != nil {
			jsonError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body is too large (at most %d KB)", MaxBody>>10))
			return
		}
		run, err := svc.RunRoutineLink(token, string(body))
		switch {
		case errors.Is(err, store.ErrNotFound):
			jsonError(w, http.StatusNotFound, "unknown or removed link")
			return
		case errors.Is(err, service.ErrRoutineBusy):
			jsonError(w, http.StatusConflict, "this routine's previous run is still going; try again when it has finished")
			return
		case errors.Is(err, service.ErrTooSoon):
			w.Header().Set("Retry-After", "10")
			jsonError(w, http.StatusTooManyRequests, err.Error())
			return
		case err != nil:
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(run)
	}
}

// ResolveChannel finds a channel by ID or name ("#main", "main"; "" is
// #main).
func ResolveChannel(svc *service.Service, name string) (string, error) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "#")
	if name == "" {
		return service.MainChannelID, nil
	}
	chs, err := svc.Channels()
	if err != nil {
		return "", err
	}
	for _, c := range chs {
		if c.ID == name || (c.Kind == store.KindChannel && c.Name == strings.ToLower(name)) {
			return c.ID, nil
		}
	}
	return "", fmt.Errorf("no channel %q", name)
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
