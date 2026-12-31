// Package api is gotong-server's HTTP interface:
//
//	POST /v1/rpc/<Method>   JSON array of arguments → {"result": ...} or {"error": "..."}
//	GET  /v1/events         Server-Sent Events: the same events the desktop UI gets
//	POST /v1/message        the webhook (see package webhook)
//	POST /v1/hook/<token>   start one routine from its trigger link (no device token)
//	GET  /healthz           no auth; {"ok": true, ...}
//
// Every /v1 request needs "Authorization: Bearer <device token>".
// The RPC methods are the exported methods of the backend (the same ones the
// desktop window calls), minus the ones in Hidden.
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/mcpserver"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/webhook"
)

// Hidden methods of the backend are not callable over the network:
// lifecycle and plumbing. Apps set keys with SaveOpenRouterKey, SaveTavilyKey and SaveAnthropicKey,
// which refuse keys that come from the environment and are logged; the
// older key methods stay hidden.
var Hidden = map[string]bool{
	"Start": true, "Close": true, "Svc": true, "App": true,
	"SetAPIKey": true, "SetOpenRouterKey": true, "SetTavilyKey": true, "KeyStatus": true, "SetLocalModelsURL": true,
	"OAuthCallback": true,                                     // an HTTP page (OAuthCallback field), not an RPC
	"PushDecide":    true,                                     // an HTTP endpoint (PushDecide field), not an RPC
	"StopStarting":  true, "Working": true, "CancelAll": true, // the server's graceful stop
}

// Logged methods are written to the server log with the device that called
// them (never their arguments): changes to the server's keys and bots.
var Logged = map[string]bool{"SaveOpenRouterKey": true, "SaveTavilyKey": true, "SaveLocalModelsURL": true, "SaveAnthropicKey": true, "AddProvider": true, "SetProviderKey": true, "RemoveProvider": true,
	"SetTelegramBot": true, "RemoveTelegramBot": true, "UnlinkTelegram": true,
	"LinkTelegramGroup": true, "UnlinkTelegramGroup": true,
	"StartMCPSignIn": true, "SignOutMCP": true, "SetWatchMailPassword": true}

// MaxRPCBody limits an RPC request. Knowledge files are sent through RPC:
// the largest allowed (service.MaxDocumentChars, 2 million characters) can
// take 8 MB in UTF-8 plus JSON escaping, so this leaves room.
const MaxRPCBody = 16 << 20

// Target is what the server exposes; normally *backend.Backend.
type Target interface {
	Svc() (*service.Service, error)
}

// Server serves the API. Set the fields, then use Handler.
type Server struct {
	Target  Target
	Hub     *hub.Hub
	Tokens  *Tokens
	Pairing *Pairing // optional: enables POST /v1/pair
	// Address is optional: the address other devices use (for example the
	// Tailscale HTTPS address), or "" when there is none. NewPairCode sends it
	// with a pairing link, so an app connected through 127.0.0.1 can still
	// show a link (and a QR code) that works on a phone.
	Address func() string
	// OAuthCallback is optional: the page an MCP server's sign-in sends the
	// browser back to (app.OAuthCallbackPath). It has no device token: the
	// one-time state of a sign-in an app started is the proof.
	OAuthCallback http.HandlerFunc
	// PushDecide is optional: Allow / Deny from a push notification. It has
	// no device token: the card's one-time key in the push is the proof.
	PushDecide http.HandlerFunc
	Version    string
	Ping       time.Duration // keep-alive for /v1/events; default 25s
	Log        func(format string, args ...any)
}

var errorType = reflect.TypeOf((*error)(nil)).Elem()

var serverMethodNames = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, n := range ServerMethods {
		m[n] = struct{}{}
	}
	return m
}()

func (s *Server) allowed(name string) bool {
	return name != "" && !Hidden[name]
}

func (s *Server) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, err := s.Target.Svc()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ready": err == nil, "version": s.Version})
	})
	mux.HandleFunc("/v1/pair", s.handlePair) // no token yet: the pairing code is the proof
	mux.HandleFunc("/v1/rpc/", s.auth(s.rpc))
	if s.OAuthCallback != nil {
		mux.HandleFunc("/v1/oauth/callback", s.OAuthCallback)
	}
	if s.PushDecide != nil {
		mux.HandleFunc("/v1/push/decide", s.PushDecide)
	}
	mux.HandleFunc("/v1/events", s.auth(s.events))
	// A routine's trigger link: its token is the key, so no device token.
	mux.HandleFunc("/v1/hook/", func(w http.ResponseWriter, r *http.Request) {
		svc, err := s.Target.Svc()
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		webhook.HookHandler(svc)(w, r)
	})
	// Gotong as an MCP server for other AI apps (same device tokens).
	mcpH := mcpserver.Handler(s.Target.Svc, s.Version)
	mux.HandleFunc("/v1/mcp", s.auth(func(w http.ResponseWriter, r *http.Request, device string) {
		mcpH.ServeHTTP(w, r.WithContext(mcpserver.WithDevice(r.Context(), device)))
	}))
	mux.HandleFunc("/v1/message", s.auth(func(w http.ResponseWriter, r *http.Request, _ string) {
		svc, err := s.Target.Svc()
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		webhook.MessageHandler(svc)(w, r)
	}))
	return noCORS(mux)
}

// noCORS answers preflight requests without allowing any other origin. The
// web app is served by this server (same origin) and the desktop app sends
// its requests from Go, so no other website needs to call the API; without
// CORS headers a page on another site can't read answers or send JSON.
func noCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

func (s *Server) auth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		device, ok := s.Tokens.Check(bearer(r))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or wrong device token (Authorization: Bearer <token>)"})
			return
		}
		next(w, r, device)
	}
}

func (s *Server) rpc(w http.ResponseWriter, r *http.Request, device string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/v1/rpc/")
	m := reflect.ValueOf(s.Target).MethodByName(name)
	_, own := serverMethodNames[name]
	if !own && (!s.allowed(name) || !m.IsValid()) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("no method %q", name)})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRPCBody))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
			"error": fmt.Sprintf("request too large (the limit is %d MB); for knowledge, split the file", MaxRPCBody>>20)})
		return
	}
	var raw []json.RawMessage
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &raw); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be a JSON array of arguments: " + err.Error()})
			return
		}
	}
	if own {
		result, err, _ := s.serverMethod(name, raw, device)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": result})
		return
	}
	mt := m.Type()
	if len(raw) != mt.NumIn() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("%s takes %d argument(s), got %d", name, mt.NumIn(), len(raw))})
		return
	}
	args := make([]reflect.Value, len(raw))
	for i, a := range raw {
		v := reflect.New(mt.In(i))
		if err := json.Unmarshal(a, v.Interface()); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("argument %d: %v", i+1, err)})
			return
		}
		args[i] = v.Elem()
	}
	if Logged[name] {
		s.logf("%s from device %q", name, device)
	}
	var result any
	for _, out := range m.Call(args) {
		if out.Type() == errorType {
			if !out.IsNil() {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": out.Interface().(error).Error()})
				return
			}
			continue
		}
		result = out.Interface()
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, device string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming not supported"})
		return
	}
	ch, cancel := s.Hub.Subscribe()
	defer cancel()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	hello, _ := json.Marshal(map[string]string{"device": device, "version": s.Version})
	fmt.Fprintf(w, "event: server:hello\ndata: %s\n\n", hello)
	fl.Flush()
	s.logf("events: %s connected (%d listening)", device, s.Hub.Count())
	defer s.logf("events: %s disconnected", device)

	ping := s.Ping
	if ping <= 0 {
		ping = 25 * time.Second
	}
	tick := time.NewTicker(ping)
	defer tick.Stop()
	token := bearer(r)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, ok := s.Tokens.Check(token); !ok {
				return // revoked
			}
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case ev, ok := <-ch:
			if !ok {
				return // too slow; the client reconnects and reloads
			}
			data, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Name, data)
			fl.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
