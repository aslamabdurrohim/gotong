package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// ChatService is bound to the frontend. Its exported methods (most come from
// the embedded backend.Backend) can be called from JavaScript as
// "main.ChatService.<Method>". In Remote mode the frontend sends the backend
// calls to gotong-server instead; the connection methods below stay local.
type ChatService struct {
	*backend.Backend
	wails *application.App

	connMu     sync.Mutex
	remoteMu   sync.Mutex
	remote     *api.Client
	stopRemote context.CancelFunc
	connState  ConnState
}

// ServiceStartup runs when the app starts. A startup error (e.g. no API
// key yet) is shown in the UI instead of crashing the app. In Remote mode
// the local core does not start: the server runs agents and routines.
func (c *ChatService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if conn := c.Connection(); conn.Mode == config.ModeRemote {
		c.connectRemote(conn.URL)
		return nil
	}
	c.startLocal(ctx)
	return nil
}

func (c *ChatService) startLocal(ctx context.Context) {
	c.Backend.Start(ctx, service.EmitterFunc(func(event string, data any) {
		c.wails.Event.Emit(event, data)
	}))
}

// ServiceShutdown stops MCP servers and closes the database.
func (c *ChatService) ServiceShutdown() error {
	c.disconnectRemote()
	c.Backend.Close()
	return nil
}

// Connection says whether the app uses its own core or a gotong-server.
type Connection struct {
	Mode  string `json:"mode"` // "local" or "remote"
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

// Connection returns the current mode. The device token stays in Go.
func (c *ChatService) Connection() Connection {
	dir, err := config.Dir()
	if err != nil {
		return Connection{Mode: config.ModeLocal, Error: err.Error()}
	}
	st, err := config.LoadSettings(dir)
	if err != nil {
		return Connection{Mode: config.ModeLocal, Error: err.Error()}
	}
	if !st.Remote() {
		return Connection{Mode: config.ModeLocal, URL: st.RemoteURL}
	}
	conn := Connection{Mode: config.ModeRemote, URL: st.RemoteURL}
	if tok, err := app.Keychain.Get(config.ServerTokenSecret); err != nil || tok == "" {
		if err == nil || errors.Is(err, secrets.ErrNotFound) {
			conn.Error = "no device token saved"
		} else {
			conn.Error = "keychain: " + err.Error()
		}
	}
	return conn
}

// TestConnection checks a server address and token without saving them.
func (c *ChatService) TestConnection(url, token string) (string, error) {
	if token == "" {
		token, _ = app.Keychain.Get(config.ServerTokenSecret)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v, err := api.Probe(ctx, url, token)
	if err != nil {
		return "", err
	}
	return "Connected. Server version " + v + ".", nil
}

// SetConnection switches between Local and Remote mode. For Remote, the
// address and token are checked first; an empty token keeps the saved one.
// The window reloads afterwards.
func (c *ChatService) SetConnection(mode, url, token string) (Connection, error) {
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
	switch mode {
	case config.ModeRemote:
		u, err := api.NormalizeURL(url)
		if err != nil {
			return c.Connection(), err
		}
		if token == "" {
			token, _ = app.Keychain.Get(config.ServerTokenSecret)
		}
		if token == "" {
			return c.Connection(), errors.New("enter this device's token (gotong-server token add <device>)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if _, err := api.Probe(ctx, u, token); err != nil {
			return c.Connection(), err
		}
		if err := app.Keychain.Set(config.ServerTokenSecret, token); err != nil {
			return c.Connection(), errors.New("could not save the token in the keychain: " + err.Error())
		}
		st.Mode, st.RemoteURL = config.ModeRemote, u
		if err := config.SaveSettings(dir, st); err != nil {
			return c.Connection(), err
		}
		c.Backend.Close() // the server runs agents, routines and the webhook now
		c.connectRemote(u)
	case config.ModeLocal:
		st.Mode = config.ModeLocal // keep the URL and token for switching back
		if err := config.SaveSettings(dir, st); err != nil {
			return c.Connection(), err
		}
		c.disconnectRemote()
		if _, err := c.Backend.Svc(); err != nil {
			c.startLocal(context.Background())
		}
	default:
		return c.Connection(), errors.New(`mode must be "local" or "remote"`)
	}
	return c.Connection(), nil
}

// RemoteCall runs a backend method on the server (Remote mode). The window
// calls this instead of the local method, so requests leave from Go: no
// web-view network rules apply and the token never reaches the page.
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
	tok, err := app.Keychain.Get(config.ServerTokenSecret)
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
