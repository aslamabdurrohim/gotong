package app

import (
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/webhook"
)

// WebhookStatus is shown in the Settings view.
type WebhookStatus struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Port    int    `json:"port"`
	URL     string `json:"url"`
	Token   string `json:"token"`
	Error   string `json:"error,omitempty"`
}

// Webhook returns the webhook state, including the token (for copying).
func (a *App) Webhook() WebhookStatus {
	st := WebhookStatus{Enabled: a.settings.WebhookEnabled, Port: a.settings.WebhookPort}
	if st.Port == 0 {
		st.Port = webhook.DefaultPort
	}
	st.Running, _ = a.hook.Running()
	st.URL = fmt.Sprintf("http://127.0.0.1:%d/v1/message", st.Port)
	st.Token, _ = Keychain.Get(config.WebhookTokenSecret)
	st.Error = a.hookErr
	return st
}

// SetWebhook turns the webhook on or off and saves the setting.
func (a *App) SetWebhook(enabled bool, port int) (WebhookStatus, error) {
	if port < 0 || port > 65535 {
		return a.Webhook(), errors.New("port must be between 1 and 65535")
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh // keep fields saved by others (e.g. the connection mode)
	}
	a.settings.WebhookEnabled, a.settings.WebhookPort = enabled, port
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	if err != nil {
		return a.Webhook(), err
	}
	return a.Webhook(), a.applyWebhook()
}

// RegenerateWebhookToken makes a new token; the old one stops working.
func (a *App) RegenerateWebhookToken() (WebhookStatus, error) {
	tok, err := webhook.NewToken()
	if err == nil {
		err = Keychain.Set(config.WebhookTokenSecret, tok)
	}
	if err != nil {
		return a.Webhook(), err
	}
	return a.Webhook(), a.applyWebhook()
}

func (a *App) applyWebhook() error {
	a.hookErr = ""
	if !a.settings.WebhookEnabled {
		a.hook.Stop()
		return nil
	}
	tok, err := Keychain.Get(config.WebhookTokenSecret)
	if errors.Is(err, secrets.ErrNotFound) || tok == "" {
		if tok, err = webhook.NewToken(); err == nil {
			err = Keychain.Set(config.WebhookTokenSecret, tok)
		}
	}
	if err == nil {
		err = a.hook.Start(a.Service, a.settings.WebhookPort, tok)
	}
	if err != nil {
		a.hookErr = err.Error()
	}
	return err
}
