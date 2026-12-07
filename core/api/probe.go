package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// NormalizeURL turns "100.1.2.3:8787" or "http://host:8787/" into
// "http://host:8787".
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter the server address, e.g. http://100.101.102.103:8787")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("not a valid server address: %q", raw)
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), nil
}

// Probe checks that a server answers and accepts the token. It returns the
// server version.
func Probe(ctx context.Context, rawURL, token string) (string, error) {
	u, err := NormalizeURL(rawURL)
	if err != nil {
		return "", err
	}
	c := &Client{URL: u, Token: strings.TrimSpace(token)}
	ready, version, err := c.Health(ctx)
	if err != nil {
		return "", fmt.Errorf("cannot reach %s: %w (is gotong-server running, and is Tailscale on?)", u, err)
	}
	if !ready {
		return version, errors.New("the server is running but its core is not ready (check its OpenRouter key)")
	}
	if c.Token == "" {
		return version, errors.New("enter this device's token (gotong-server token add <device>)")
	}
	var se *StatusError
	if err := c.Call(ctx, "DefaultModel", nil); err != nil {
		if errors.As(err, &se) && se.Code == 401 {
			return version, errors.New("the server refused the token (create one with: gotong-server token add <device>)")
		}
		return version, err
	}
	return version, nil
}

// PairDevice trades a one-time pairing code from the server's setup page
// for this device's token (POST /v1/pair).
func PairDevice(ctx context.Context, rawURL, code, device string) (string, error) {
	u, err := NormalizeURL(rawURL)
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]string{"code": strings.TrimSpace(code), "device": device})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u+"/v1/pair", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("cannot reach %s: %w (is gotong-server running, and is Tailscale on?)", u, err)
	}
	defer res.Body.Close()
	var out struct {
		Token string `json:"token"`
		Error string `json:"error"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode/100 != 2 || out.Token == "" {
		if out.Error == "" {
			out.Error = fmt.Sprintf("the server answered %d", res.StatusCode)
		}
		return "", errors.New(out.Error)
	}
	return out.Token, nil
}
