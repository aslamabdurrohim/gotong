package app

// Providers (Settings → Models → Providers): the connections the user
// added, each a provider with a name and a key, like "OpenRouter Work" and
// "OpenRouter Private". A provider can be added more than once so spending
// stays apart. Model IDs name their connection (see llm.ConnModel).
//
// The first OpenRouter and Anthropic connections have the IDs "openrouter"
// and "anthropic" and keep the older key names, so a server set up before
// providers existed shows its keys here without any moving.

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// ProviderView is one connection as the apps see it (never the key).
type ProviderView struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	ProviderName string `json:"providerName"`
	Name         string `json:"name"`
	URL          string `json:"url,omitempty"`
	HasKey       bool   `json:"hasKey"`
	// FromEnv: the key comes from the server's environment
	// (OPENROUTER_API_KEY); it can't be changed or removed in the app.
	FromEnv bool `json:"fromEnv,omitempty"`
	// Models is how many models it offers (0 when unknown); Error says why
	// the list could not be read.
	Models int    `json:"models"`
	Error  string `json:"error,omitempty"`
	// MonthSpentUSD is what agents spent on it this month.
	MonthSpentUSD float64 `json:"monthSpentUsd"`
	// MonthlyCapUSD is its own monthly limit (0 = none).
	MonthlyCapUSD float64 `json:"monthlyCapUsd,omitempty"`
	// Agents are the agents whose model is on it.
	Agents []string `json:"agents"`
}

// providerConns returns the connections, oldest first. The legacy
// OpenRouter and Anthropic keys always show as the connections
// "openrouter" and "anthropic" (also when set from the setup page).
func providerConns(dir string) []config.ProviderConn {
	s, _ := config.LoadSettings(dir)
	out := append([]config.ProviderConn(nil), s.Providers...)
	has := func(id string) bool {
		for _, c := range out {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	var legacy []config.ProviderConn
	if _, err := config.LoadAPIKey(dir, Keychain); err == nil && !has(llm.ProviderOpenRouter) {
		legacy = append(legacy, config.ProviderConn{ID: llm.ProviderOpenRouter, Provider: llm.ProviderOpenRouter, Name: "OpenRouter"})
	}
	if HasAnthropicKey() && !has(llm.ProviderAnthropic) {
		legacy = append(legacy, config.ProviderConn{ID: llm.ProviderAnthropic, Provider: llm.ProviderAnthropic, Name: "Anthropic"})
	}
	return append(legacy, out...)
}

// providerKey reads a connection's key ("" when none). The first
// OpenRouter connection may get it from OPENROUTER_API_KEY.
func providerKey(dir, id string) string {
	if id == llm.ProviderOpenRouter {
		k, _ := config.LoadAPIKey(dir, Keychain)
		return k
	}
	k, err := Keychain.Get(config.ProviderKeySecret(id))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(k)
}

// AnyProviderKey reports whether any connection has a key (the agents can
// start with it). It works before the agents have started.
func AnyProviderKey(dir string) bool {
	for _, c := range providerConns(dir) {
		if providerKey(dir, c.ID) != "" {
			return true
		}
	}
	return false
}

// defaultConn is the connection that serves a provider's short model IDs:
// the one with the provider's own ID, else the first one.
func defaultConn(conns []config.ProviderConn, provider string) (config.ProviderConn, bool) {
	var first *config.ProviderConn
	for i, c := range conns {
		if c.Provider != provider {
			continue
		}
		if c.ID == provider {
			return c, true
		}
		if first == nil {
			first = &conns[i]
		}
	}
	if first != nil {
		return *first, true
	}
	return config.ProviderConn{}, false
}

// applyProviders loads every connection's key into the model client and
// forgets the cached model lists.
func (a *App) applyProviders() {
	conns := providerConns(a.dir)
	var lc []llm.Conn
	for _, c := range conns {
		lc = append(lc, llm.Conn{ID: c.ID, Provider: c.Provider, Key: providerKey(a.dir, c.ID), BaseURL: providerURL(c.Provider, c.URL)})
	}
	a.LLM.SetConns(lc)
	orKey, anKey := "", ""
	if c, ok := defaultConn(conns, llm.ProviderOpenRouter); ok {
		orKey = providerKey(a.dir, c.ID)
	}
	if c, ok := defaultConn(conns, llm.ProviderAnthropic); ok {
		anKey = providerKey(a.dir, c.ID)
	}
	a.LLM.SetAPIKey(orKey)
	a.LLM.SetAnthropicKey(anKey)
	a.modelsMu.Lock()
	a.models, a.connModels = nil, nil
	a.modelsMu.Unlock()
}

// ProviderCatalog lists the providers that can be added.
func (a *App) ProviderCatalog() []llm.ProviderInfo { return llm.Providers }

// Providers lists the connections with their status.
func (a *App) Providers(ctx context.Context) []ProviderView {
	conns := providerConns(a.dir)
	spent := a.monthSpentByConn(conns)
	agents := map[string][]string{}
	if a.Service != nil {
		for _, ag := range a.Service.Agents() {
			id := a.connOfModel(conns, ag.Model)
			agents[id] = append(agents[id], ag.Handle)
		}
	}
	out := make([]ProviderView, len(conns))
	var wg sync.WaitGroup
	for i, c := range conns {
		info, _ := llm.ProviderByID(c.Provider)
		v := ProviderView{ID: c.ID, Provider: c.Provider, ProviderName: info.Name, Name: c.Name, URL: c.URL,
			MonthSpentUSD: spent[c.ID], MonthlyCapUSD: c.MonthlyCapUSD, Agents: agents[c.ID]}
		if v.Agents == nil {
			v.Agents = []string{}
		}
		v.HasKey = providerKey(a.dir, c.ID) != ""
		v.FromEnv = c.ID == llm.ProviderOpenRouter && openRouterKeyFromEnv()
		out[i] = v
		if !v.HasKey {
			continue
		}
		wg.Add(1)
		go func(i int, c config.ProviderConn) { // ask every provider at the same time
			defer wg.Done()
			ms, err := a.connOptions(ctx, c)
			out[i].Models = len(ms)
			if err != nil {
				out[i].Error = err.Error()
			}
		}(i, c)
	}
	wg.Wait()
	return out
}

// AddProvider checks key with the provider and adds a connection.
func (a *App) AddProvider(ctx context.Context, provider, name, key, url string) (ProviderView, error) {
	info, ok := llm.ProviderByID(provider)
	if !ok {
		return ProviderView{}, fmt.Errorf("provider: %q is not one Gotong supports", provider)
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	conns := providerConns(a.dir)
	name, err := checkConnName(conns, "", name)
	if err != nil {
		return ProviderView{}, err
	}
	if url, err = checkProviderAddress(info, url); err != nil {
		return ProviderView{}, err
	}
	if key, err = a.checkProviderKey(ctx, info, key, url); err != nil {
		return ProviderView{}, err
	}
	id := newConnID(conns, provider, name)
	if err := saveProviderKey(a.dir, id, key); err != nil {
		return ProviderView{}, err
	}
	c := config.ProviderConn{ID: id, Provider: provider, Name: name, URL: strings.TrimSpace(url)}
	if err := saveConns(a.dir, append(conns, c)); err != nil {
		return ProviderView{}, err
	}
	a.applyProviders()
	return ProviderView{ID: id, Provider: provider, ProviderName: info.Name, Name: name, URL: c.URL, HasKey: true, Agents: []string{}}, nil
}

// RenameProvider changes a connection's name (its ID, and so its model
// IDs, stay).
func (a *App) RenameProvider(id, name string) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	if i < 0 {
		return fmt.Errorf("no provider %q", id)
	}
	name, err := checkConnName(conns, id, name)
	if err != nil {
		return err
	}
	conns[i].Name = name
	return saveConns(a.dir, conns)
}

// SetProviderKey checks a new key and puts it in place of the old one.
func (a *App) SetProviderKey(ctx context.Context, id, key string) error {
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	if i < 0 {
		return fmt.Errorf("no provider %q", id)
	}
	if id == llm.ProviderOpenRouter && openRouterKeyFromEnv() {
		return errOpenRouterEnv
	}
	info, _ := llm.ProviderByID(conns[i].Provider)
	key, err := a.checkProviderKey(ctx, info, key, conns[i].URL)
	if err != nil {
		return err
	}
	if err := saveProviderKey(a.dir, id, key); err != nil {
		return err
	}
	a.applyProviders()
	return nil
}

// RemoveProvider deletes a connection and its key. Agents on it stop
// working until they get another model (the setup check says so).
func (a *App) RemoveProvider(id string) error {
	if id == llm.ProviderOpenRouter && openRouterKeyFromEnv() {
		return errOpenRouterEnv
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	if i < 0 {
		return fmt.Errorf("no provider %q", id)
	}
	if err := Keychain.Delete(config.ProviderKeySecret(id)); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	if id == llm.ProviderOpenRouter {
		config.RemoveAPIKeyFile(a.dir)
	}
	if err := saveConns(a.dir, append(conns[:i:i], conns[i+1:]...)); err != nil {
		return err
	}
	a.applyProviders()
	return nil
}

var errOpenRouterEnv = errors.New("the server gets this OpenRouter key from the OPENROUTER_API_KEY environment variable: change it there and restart the server")

func openRouterKeyFromEnv() bool { return strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")) != "" }

// checkProviderKey checks the key's form, then asks the provider.
func (a *App) checkProviderKey(ctx context.Context, info llm.ProviderInfo, key, url string) (string, error) {
	key, err := CheckKey(key)
	if err != nil {
		return "", fmt.Errorf("key: %w", err)
	}
	if info.KeyPrefix != "" && !strings.HasPrefix(key, info.KeyPrefix) {
		return "", fmt.Errorf("key: a %s key starts with %s", info.Name, info.KeyPrefix)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch info.API {
	case llm.APIOpenRouter:
		if _, err := a.LLM.CheckKeyWith(ctx, key); err != nil {
			return "", fmt.Errorf("OpenRouter did not accept the key: %w", err)
		}
	case llm.APIAnthropic:
		if err := a.LLM.CheckAnthropicKey(ctx, key); err != nil {
			return "", fmt.Errorf("Anthropic did not accept the key: %w", err)
		}
	case llm.APIChat:
		if err := a.LLM.CheckChatKey(ctx, info.ID, providerURL(info.ID, url), key); err != nil {
			return "", fmt.Errorf("%s did not accept the key: %w", info.Name, err)
		}
	}
	return key, nil
}

// providerURL is the address of a provider's API: the user's (Other), a
// test server's (GOTONG_PROVIDER_URL_<ID>), or "" for the provider's own.
func providerURL(provider, url string) string {
	if url = strings.TrimSpace(url); url != "" {
		return url
	}
	return strings.TrimSpace(os.Getenv("GOTONG_PROVIDER_URL_" + strings.ToUpper(provider)))
}

func saveProviderKey(dir, id, key string) error {
	if id == llm.ProviderOpenRouter {
		return config.SaveAPIKey(dir, Keychain, key)
	}
	return Keychain.Set(config.ProviderKeySecret(id), key)
}

func saveConns(dir string, conns []config.ProviderConn) error {
	s, err := config.LoadSettings(dir)
	if err != nil {
		return err
	}
	s.Providers = conns
	if s.Providers == nil {
		s.Providers = []config.ProviderConn{}
	}
	return config.SaveSettings(dir, s)
}

func connIndex(conns []config.ProviderConn, id string) int {
	for i, c := range conns {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// checkConnName trims a name and refuses an empty one or one another
// connection already has.
func checkConnName(conns []config.ProviderConn, self, name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", errors.New("name: give it a name, like OpenRouter Work")
	}
	if len([]rune(name)) > 40 {
		return "", errors.New("name: use at most 40 letters")
	}
	for _, c := range conns {
		if c.ID != self && strings.EqualFold(c.Name, name) {
			return "", fmt.Errorf("name: %q is taken, pick another name", name)
		}
	}
	return name, nil
}

// newConnID picks the ID: the provider's own when free (then the models
// keep the short IDs), else a short form of the name.
func newConnID(conns []config.ProviderConn, provider, name string) string {
	taken := func(id string) bool {
		if _, isProvider := llm.ProviderByID(id); isProvider && id != provider {
			return true
		}
		return connIndex(conns, id) >= 0
	}
	if !taken(provider) {
		return provider
	}
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > 24 {
		base = strings.Trim(base[:24], "-")
	}
	if base == "" || base == "local" {
		base = provider
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// connOfModel says which connection serves a model ("local…" for local
// servers): short IDs go to the provider's default connection.
func (a *App) connOfModel(conns []config.ProviderConn, model string) string {
	id := llm.ConnOf(model)
	if id == llm.ProviderOpenRouter || (id == llm.ProviderAnthropic && llm.IsClaude(model)) {
		if c, ok := defaultConn(conns, id); ok {
			return c.ID
		}
	}
	return id
}

// monthSpentByConn adds up this month's runs per connection.
func (a *App) monthSpentByConn(conns []config.ProviderConn) map[string]float64 {
	out := map[string]float64{}
	if a.Service == nil {
		return out
	}
	rows, err := a.Service.MonthUsage()
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[a.connOfModel(conns, r.Model)] += r.CostUSD
	}
	return out
}

// connOptions lists one connection's models with its model IDs.
func (a *App) connOptions(ctx context.Context, c config.ProviderConn) ([]ModelOption, error) {
	var ms []ModelOption
	var err error
	switch c.Provider {
	case llm.ProviderOpenRouter:
		var remote []ModelOption
		remote, err = a.remoteModels(ctx)
		ms = make([]ModelOption, len(remote))
		for i, m := range remote {
			m.ID = llm.ConnModel(c.Provider, c.ID, m.ID)
			ms[i] = m
		}
	case llm.ProviderAnthropic:
		ms, err = a.claudeOptionsOn(ctx, c.ID)
	default:
		ms, err = a.cachedConnOptions(c.ID, func() ([]ModelOption, error) { return a.chatOptions(ctx, c) })
	}
	for i := range ms {
		ms[i].Conn, ms[i].ConnName = c.ID, c.Name
	}
	return ms, err
}

// providerOptions lists the models of every connection with a key, in
// the order the connections were added.
func (a *App) providerOptions(ctx context.Context) ([]ModelOption, error) {
	var out []ModelOption
	var firstErr error
	conns := providerConns(a.dir)
	if _, ok := defaultConn(conns, llm.ProviderOpenRouter); !ok && a.LLM.HasKey() {
		// A key given to the client directly (tests, or a key that is not
		// saved anywhere): its models still show.
		conns = append([]config.ProviderConn{{ID: llm.ProviderOpenRouter, Provider: llm.ProviderOpenRouter, Name: "OpenRouter"}}, conns...)
	}
	for _, c := range conns {
		if providerKey(a.dir, c.ID) == "" && !(c.ID == llm.ProviderOpenRouter && a.LLM.HasKey()) {
			continue
		}
		ms, err := a.connOptions(ctx, c)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		out = append(out, ms...)
	}
	return out, firstErr
}

// ProviderUsage is one OpenRouter connection's credits (for its usage
// bars); other providers have only MonthSpentUSD.
func (a *App) ProviderUsage(ctx context.Context, id string) (OpenRouterUsage, error) {
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	if i < 0 {
		return OpenRouterUsage{}, fmt.Errorf("no provider %q", id)
	}
	u := OpenRouterUsage{MonthSpentUSD: a.monthSpentByConn(conns)[id]}
	key := providerKey(a.dir, id)
	u.HasKey = key != ""
	if !u.HasKey || conns[i].Provider != llm.ProviderOpenRouter {
		return u, nil
	}
	k, err := a.LLM.CheckKeyWith(ctx, key)
	if err != nil {
		u.Error = err.Error()
		return u, nil
	}
	fillCredits(&u, k)
	return u, nil
}

// checkProviderAddress: only "Other" takes an address, and it must be a
// web address of an OpenAI-compatible API.
func checkProviderAddress(info llm.ProviderInfo, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !info.NeedsURL {
		return "", nil
	}
	u, err := neturl.Parse(raw)
	if raw == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", errors.New("address: give the API's address, like https://api.example.com/v1")
	}
	return strings.TrimRight(raw, "/"), nil
}

// SetProviderLimit sets a provider's own monthly limit in USD (0 = none).
func (a *App) SetProviderLimit(id string, usd float64) error {
	if usd < 0 || usd > 100000 {
		return errors.New("limit: give an amount from 0 (no limit) to 100000 dollars")
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	conns := providerConns(a.dir)
	i := connIndex(conns, id)
	if i < 0 {
		return fmt.Errorf("no provider %q", id)
	}
	conns[i].MonthlyCapUSD = usd
	return saveConns(a.dir, conns)
}

// providerLimit is Service.SetProviderLimit's reader: the agent's
// provider, its spending this month and its own limit.
func (a *App) providerLimit(handle string) (string, float64, float64) {
	if a.Service == nil {
		return "", 0, 0
	}
	ag, ok := a.Service.Agent(handle)
	if !ok {
		return "", 0, 0
	}
	conns := providerConns(a.dir)
	i := connIndex(conns, a.connOfModel(conns, ag.Model))
	if i < 0 || conns[i].MonthlyCapUSD <= 0 {
		return "", 0, 0
	}
	return conns[i].Name, a.monthSpentByConn(conns)[conns[i].ID], conns[i].MonthlyCapUSD
}
