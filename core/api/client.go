package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Client calls a gotong-server. Used by the smoke test and tools; the
// desktop app talks to the server from JavaScript.
type Client struct {
	URL   string // e.g. http://100.64.0.5:8787
	Token string
	HTTP  *http.Client // default http.DefaultClient
}

// RemoteEvent is one event received from /v1/events.
type RemoteEvent struct {
	ID   uint64
	Name string
	Data json.RawMessage
}

// StatusError is a non-2xx answer.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("server: %d %s", e.Code, e.Message) }

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) request(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(res.Body).Decode(&e)
		return nil, &StatusError{Code: res.StatusCode, Message: e.Error}
	}
	return res, nil
}

// Call runs an RPC method. out may be nil; otherwise the result is decoded into it.
func (c *Client) Call(ctx context.Context, method string, out any, args ...any) error {
	if args == nil {
		args = []any{}
	}
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	res, err := c.request(ctx, http.MethodPost, "/v1/rpc/"+method, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return err
	}
	if out == nil || len(r.Result) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result, out)
}

// Events streams events until ctx ends or the server closes the stream; the
// channel is then closed. The first event is "server:hello".
func (c *Client) Events(ctx context.Context) (<-chan RemoteEvent, error) {
	res, err := c.request(ctx, http.MethodGet, "/v1/events", nil)
	if err != nil {
		return nil, err
	}
	out := make(chan RemoteEvent, 256)
	go func() {
		defer close(out)
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		var ev RemoteEvent
		var data []string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.Name != "" {
					ev.Data = json.RawMessage(strings.Join(data, "\n"))
					select {
					case out <- ev:
					case <-ctx.Done():
						return
					}
				}
				ev, data = RemoteEvent{}, nil
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "id: "):
				ev.ID, _ = strconv.ParseUint(line[4:], 10, 64)
			case strings.HasPrefix(line, "event: "):
				ev.Name = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = append(data, line[6:])
			}
		}
	}()
	return out, nil
}

// Health checks /healthz (no token needed).
func (c *Client) Health(ctx context.Context) (ready bool, version string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/healthz", nil)
	if err != nil {
		return false, "", err
	}
	res, err := c.http().Do(req)
	if err != nil {
		return false, "", err
	}
	defer res.Body.Close()
	var h struct {
		OK      bool   `json:"ok"`
		Ready   bool   `json:"ready"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(res.Body).Decode(&h); err != nil {
		return false, "", err
	}
	if !h.OK {
		return false, h.Version, errors.New("server not ok")
	}
	return h.Ready, h.Version, nil
}
