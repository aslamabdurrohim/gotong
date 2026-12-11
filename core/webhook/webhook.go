// Package webhook lets other programs on this computer post a message to
// Gotong and wake an agent, e.g. from a script, a cron job or a CI tool:
//
//	curl -X POST http://127.0.0.1:47821/v1/message \
//	  -H "Authorization: Bearer $TOKEN" \
//	  -d '{"channel":"main","agent":"assistant","text":"Build failed on main"}'
//
// It only listens on 127.0.0.1 and needs the secret token.
package webhook

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// DefaultPort is used when no port is configured.
const DefaultPort = 47821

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

// NewToken returns a random secret token.
func NewToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "gtk_" + hex.EncodeToString(b), nil
}

// Handler serves the webhook API for svc, accepting only the given token.
func Handler(svc *service.Service, token string) http.Handler {
	msg := MessageHandler(svc)
	mux := http.NewServeMux()
	mux.Handle("/v1/hook/", HookHandler(svc)) // the link token is the key
	mux.HandleFunc("/v1/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			jsonError(w, http.StatusUnauthorized, "missing or wrong token (Authorization: Bearer <token>)")
			return
		}
		msg(w, r)
	})
	return mux
}

// MessageHandler handles POST /v1/message without checking auth; the caller
// must do that (Handler here, or the server's device tokens).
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

// Server runs the webhook on 127.0.0.1. Safe for concurrent use.
type Server struct {
	mu   sync.Mutex
	srv  *http.Server
	port int
}

// Start listens on 127.0.0.1:port, replacing any running server.
func (s *Server) Start(svc *service.Service, port int, token string) error {
	if token == "" {
		return errors.New("no webhook token")
	}
	if port <= 0 {
		port = DefaultPort
	}
	s.Stop()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("listen on port %d: %w", port, err)
	}
	srv := &http.Server{Handler: Handler(svc, token), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	s.mu.Lock()
	s.srv, s.port = srv, port
	s.mu.Unlock()
	return nil
}

// Stop shuts the server down if it runs.
func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv = nil
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}
}

// Running reports whether the server runs and on which port.
func (s *Server) Running() (bool, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv != nil, s.port
}
