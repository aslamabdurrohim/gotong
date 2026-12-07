package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/secrets/oskeyring"
)

// The desktop app is a client of a gotong-server: agents, routines, tools
// and data live on the server. ChatService only connects (pairing, the
// device token in the keychain), relays the window's calls to the server
// (RemoteCall) and relays the server's live events to the window. Requests
// leave from Go, so no web-view network rules apply and the token never
// reaches the page.

// keychain keeps this device's server token.
var keychain secrets.Store = oskeyring.Keyring{Service: "gotong"}

// ChatService is bound to the frontend as "main.ChatService.<Method>".
type ChatService struct {
	wails *application.App

	connMu     sync.Mutex
	remoteMu   sync.Mutex
	remote     *api.Client
	stopRemote context.CancelFunc
	connState  ConnState
}

// ServiceStartup connects to the saved server, if there is one.
func (c *ChatService) ServiceStartup(context.Context, application.ServiceOptions) error {
	if conn := c.Connection(); conn.Mode == ModeRemote && conn.Error == "" {
		c.connectRemote(conn.URL)
	}
	return nil
}

// ServiceShutdown stops relaying events.
func (c *ChatService) ServiceShutdown() error {
	c.disconnectRemote()
	return nil
}

// Connection modes the window sees.
const (
	ModeRemote = "remote" // connected to (or set up for) a server
	ModeSetup  = "setup"  // no server yet: the window shows the connect screen
)

// Connection says which server the app uses.
type Connection struct {
	Mode  string `json:"mode"` // "remote" or "setup"
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

// Connection returns the saved server. The device token stays in Go.
func (c *ChatService) Connection() Connection {
	dir, err := config.Dir()
	if err != nil {
		return Connection{Mode: ModeSetup, Error: err.Error()}
	}
	st, err := config.LoadSettings(dir)
	if err != nil {
		return Connection{Mode: ModeSetup, Error: err.Error()}
	}
	if st.RemoteURL == "" {
		return Connection{Mode: ModeSetup}
	}
	conn := Connection{Mode: ModeRemote, URL: st.RemoteURL}
	if tok, err := keychain.Get(config.ServerTokenSecret); err != nil || tok == "" {
		if err == nil || errors.Is(err, secrets.ErrNotFound) {
			conn.Error = "no device token saved"
		} else {
			conn.Error = "keychain: " + err.Error()
		}
	}
	return conn
}

// TestConnection checks a server address and token without saving them
// (an empty token uses the saved one).
func (c *ChatService) TestConnection(url, token string) (string, error) {
	if token == "" {
		token, _ = keychain.Get(config.ServerTokenSecret)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v, err := api.Probe(ctx, url, token)
	if err != nil {
		return "", err
	}
	return "Connected. Server version " + v + ".", nil
}

// Pair connects this app to a server with a one-time pairing code from
// the server's setup page (a device token gts_… works too).
func (c *ChatService) Pair(url, code string) (Connection, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return c.Connection(), errors.New("enter the pairing code from the server's setup page")
	}
	if strings.HasPrefix(code, "gts_") {
		return c.SetConnection(url, code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	token, err := api.PairDevice(ctx, url, code, deviceName())
	if err != nil {
		return c.Connection(), err
	}
	return c.SetConnection(url, token)
}

func deviceName() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return strings.TrimSuffix(h, ".local") + "-app"
	}
	return "desktop-app"
}

// SetConnection checks and saves the server address and token (an empty
// token keeps the saved one), then connects. The window reloads afterwards.
func (c *ChatService) SetConnection(url, token string) (Connection, error) {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	dir, err := config.Dir()
	if err != nil {
		return c.Connection(), err
	}
	st, err := config.LoadSettings(dir)
	if err != nil {
		return c.Connection(), err
	}
	u, err := api.NormalizeURL(url)
	if err != nil {
		return c.Connection(), err
	}
	if token == "" {
		token, _ = keychain.Get(config.ServerTokenSecret)
	}
	if token == "" {
		return c.Connection(), errors.New("enter a pairing code from the server's setup page")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := api.Probe(ctx, u, token); err != nil {
		return c.Connection(), err
	}
	if err := keychain.Set(config.ServerTokenSecret, token); err != nil {
		return c.Connection(), errors.New("could not save the token in the keychain: " + err.Error())
	}
	st.Mode, st.RemoteURL = config.ModeRemote, u
	if err := config.SaveSettings(dir, st); err != nil {
		return c.Connection(), err
	}
	c.connectRemote(u)
	return c.Connection(), nil
}

// Disconnect forgets the server and this device's token (the server still
// lists the device until it is removed on the setup page).
func (c *ChatService) Disconnect() (Connection, error) {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	c.disconnectRemote()
	dir, err := config.Dir()
	if err != nil {
		return c.Connection(), err
	}
	st, err := config.LoadSettings(dir)
	if err != nil {
		return c.Connection(), err
	}
	st.RemoteURL = ""
	if err := config.SaveSettings(dir, st); err != nil {
		return c.Connection(), err
	}
	_ = keychain.Delete(config.ServerTokenSecret)
	return c.Connection(), nil
}

// RemoteCall runs a backend method on the server.
func (c *ChatService) RemoteCall(method string, args []json.RawMessage) (json.RawMessage, error) {
	c.remoteMu.Lock()
	cl := c.remote
	c.remoteMu.Unlock()
	if cl == nil {
		return nil, errors.New("not connected to a server")
	}
	if args == nil {
		args = []json.RawMessage{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out json.RawMessage
	anyArgs := make([]any, len(args))
	for i, a := range args {
		anyArgs[i] = a
	}
	if err := cl.Call(ctx, method, &out, anyArgs...); err != nil {
		var se *api.StatusError
		if errors.As(err, &se) {
			return nil, errors.New(se.Message)
		}
		return nil, errors.New("cannot reach the server: " + err.Error())
	}
	if out == nil {
		out = json.RawMessage("null")
	}
	return out, nil
}

// RemoteState returns the latest server connection state.
func (c *ChatService) RemoteState() ConnState {
	c.remoteMu.Lock()
	defer c.remoteMu.Unlock()
	return c.connState
}

// ConnState is sent to the window as "conn:state".
type ConnState struct {
	Up    bool   `json:"up"`
	Error string `json:"error,omitempty"`
	Fatal bool   `json:"fatal,omitempty"` // e.g. token refused: retrying will not help
}

// connectRemote starts relaying the server's events to the window,
// reconnecting with back-off. "conn:state" tells the window about it.
func (c *ChatService) connectRemote(url string) {
	c.disconnectRemote()
	tok, err := keychain.Get(config.ServerTokenSecret)
	if err != nil || tok == "" {
		c.emitConn(ConnState{Error: "no device token saved", Fatal: true})
		return
	}
	cl := &api.Client{URL: url, Token: tok}
	ctx, cancel := context.WithCancel(context.Background())
	c.remoteMu.Lock()
	c.remote, c.stopRemote = cl, cancel
	c.remoteMu.Unlock()
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			evs, err := cl.Events(ctx)
			var se *api.StatusError
			if errors.As(err, &se) && se.Code == 401 {
				c.emitConn(ConnState{Error: "the server refused this device's token", Fatal: true})
				return
			}
			if err == nil {
				for ev := range evs {
					if ev.Name == "server:hello" {
						wait = time.Second
						c.emitConn(ConnState{Up: true})
						continue
					}
					c.wails.Event.Emit(ev.Name, ev.Data)
				}
				err = errors.New("connection lost")
			}
			if ctx.Err() != nil {
				return
			}
			log.Printf("server events: %v", err)
			c.emitConn(ConnState{Error: err.Error()})
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait *= 2; wait > 15*time.Second {
				wait = 15 * time.Second
			}
		}
	}()
}

func (c *ChatService) disconnectRemote() {
	c.remoteMu.Lock()
	defer c.remoteMu.Unlock()
	if c.stopRemote != nil {
		c.stopRemote()
	}
	c.remote, c.stopRemote = nil, nil
}

func (c *ChatService) emitConn(st ConnState) {
	c.remoteMu.Lock()
	c.connState = st
	c.remoteMu.Unlock()
	if c.wails != nil {
		c.wails.Event.Emit("conn:state", st)
	}
}
