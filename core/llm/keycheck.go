package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// KeyInfo is what OpenRouter says about the key: whether it works, and
// how much it may still spend.
type KeyInfo struct {
	Usage          float64  // USD spent with this key
	Limit          *float64 // the key's own spending limit (nil = none)
	LimitRemaining *float64 // what is left of that limit
	FreeTier       bool     // the account never bought credits
	// Credits left on the account (bought minus used); nil when OpenRouter
	// doesn't tell this key.
	CreditsLeft *float64
	// CreditsTotal and CreditsUsed are the account's credits bought and
	// used (both set when CreditsLeft is).
	CreditsTotal, CreditsUsed float64
}

// CheckKey asks OpenRouter about the key (GET /key, then /credits). A
// wrong key is an *APIError with Status 401.
func (c *Client) CheckKey(ctx context.Context) (KeyInfo, error) {
	return c.CheckKeyWith(ctx, c.apiKey())
}

// CheckKeyWith is CheckKey for another OpenRouter key (a connection's).
func (c *Client) CheckKeyWith(ctx context.Context, key string) (KeyInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var k struct {
		Data struct {
			Usage          float64  `json:"usage"`
			Limit          *float64 `json:"limit"`
			LimitRemaining *float64 `json:"limit_remaining"`
			FreeTier       bool     `json:"is_free_tier"`
		} `json:"data"`
	}
	if err := c.getJSONKey(ctx, key, "/key", &k); err != nil {
		return KeyInfo{}, err
	}
	info := KeyInfo{Usage: k.Data.Usage, Limit: k.Data.Limit, LimitRemaining: k.Data.LimitRemaining, FreeTier: k.Data.FreeTier}
	var cr struct {
		Data struct {
			Total *float64 `json:"total_credits"`
			Used  *float64 `json:"total_usage"`
		} `json:"data"`
	}
	if c.getJSONKey(ctx, key, "/credits", &cr) == nil && cr.Data.Total != nil && cr.Data.Used != nil {
		left := *cr.Data.Total - *cr.Data.Used
		info.CreditsLeft = &left
		info.CreditsTotal, info.CreditsUsed = *cr.Data.Total, *cr.Data.Used
	}
	return info, nil
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	return c.getJSONKey(ctx, c.apiKey(), path, out)
}

func (c *Client) getJSONKey(ctx context.Context, key, path string, out any) error {
	if key == "" {
		return &APIError{Status: http.StatusUnauthorized, Message: "no OpenRouter key"}
	}
	req, err := c.newRequest(ctx, http.MethodGet, endpoint{base: c.baseURL(), key: key}, path, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readHTTPError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}
