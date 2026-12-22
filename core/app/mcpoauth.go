package app

// Signing in to an MCP server with OAuth ("one-tap connections").
//
// Analogy: a hotel key card. You show your ID once at the desk (the app's own
// sign-in page, in your browser); the desk gives Gotong a card (a token) for
// that one door. Gotong keeps the card in its safe (the keychain), renews it
// when it runs out (refresh token), and you can hand it back any time (Sign
// out). Gotong never sees your password.
//
// The flow:
//  1. An app (desktop, web, phone) calls StartMCPSignIn with the server
//     address it uses. Gotong registers itself with the app's sign-in server
//     (dynamic client registration) and returns that server's sign-in link.
//  2. You approve on the app's own page. It sends the browser back to
//     <server address>/v1/oauth/callback with a one-time code and the state.
//  3. FinishMCPSignIn hands the code to the waiting sign-in, which swaps it
//     for a token (with PKCE: the code alone is useless) and connects.
//
// The MCP SDK does the OAuth steps (discovery, registration, PKCE, state and
// issuer checks, the code exchange). This file keeps the result across
// restarts and wires the browser's return to the waiting sign-in.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/web"
)

// SignInTimeout is how long a started sign-in waits for you to approve it.
const SignInTimeout = 10 * time.Minute

// OAuthCallbackPath is where the app's sign-in page sends the browser back.
const OAuthCallbackPath = "/v1/oauth/callback"

// maxSignIns limits sign-ins waiting at the same time.
const maxSignIns = 5

// ErrNotSignedIn: an OAuth server that was never signed in, or signed out.
var ErrNotSignedIn = errors.New("not signed in: press Sign in")

// errSignInAgain: the saved sign-in no longer works (it expired or was
// removed in the app) and Gotong can't renew it without you.
var errSignInAgain = errors.New("the sign-in expired or was removed: press Sign in again")

// oauthState is what Gotong keeps for a signed-in server, in the keychain.
type oauthState struct {
	ClientID     string        `json:"clientId"`
	ClientSecret string        `json:"clientSecret,omitempty"`
	AuthURL      string        `json:"authUrl"`
	TokenURL     string        `json:"tokenUrl"`
	AuthStyle    int           `json:"authStyle,omitempty"`
	RedirectURL  string        `json:"redirectUrl"`
	Token        *oauth2.Token `json:"token"`
	SignedInAt   time.Time     `json:"signedInAt"`
}

func oauthKey(server string) string { return "mcp-" + server + "-oauth" }

func loadOAuth(ks secrets.Store, server string) (*oauthState, error) {
	raw, err := ks.Get(oauthKey(server))
	if err != nil || raw == "" {
		return nil, ErrNotSignedIn
	}
	var st oauthState
	if err := json.Unmarshal([]byte(raw), &st); err != nil || st.Token == nil || st.ClientID == "" {
		return nil, ErrNotSignedIn
	}
	return &st, nil
}

func saveOAuth(ks secrets.Store, server string, st *oauthState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return ks.Set(oauthKey(server), string(b))
}

// oauthSignedIn reports whether server has a saved sign-in.
func oauthSignedIn(ks secrets.Store, server string) bool {
	_, err := loadOAuth(ks, server)
	return err == nil
}

func (st *oauthState) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID: st.ClientID, ClientSecret: st.ClientSecret, RedirectURL: st.RedirectURL,
		Endpoint: oauth2.Endpoint{AuthURL: st.AuthURL, TokenURL: st.TokenURL, AuthStyle: oauth2.AuthStyle(st.AuthStyle)},
	}
}

// savingSource saves each new token (a refresh gives a new one, and some
// sign-in servers give a new refresh token too, so the old one stops
// working: it must be kept).
type savingSource struct {
	ks     secrets.Store
	server string
	base   oauth2.TokenSource

	mu sync.Mutex
	st *oauthState
}

func (s *savingSource) Token() (*oauth2.Token, error) {
	t, err := s.base.Token()
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", errSignInAgain, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Token == nil || t.AccessToken != s.st.Token.AccessToken || t.RefreshToken != s.st.Token.RefreshToken {
		s.st.Token = t
		_ = saveOAuth(s.ks, s.server, s.st) // the token still works for now; the next refresh tries again
	}
	return t, nil
}

func newSavingSource(ctx context.Context, ks secrets.Store, server string, st *oauthState, client *http.Client) *savingSource {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	return &savingSource{ks: ks, server: server, st: st,
		base: oauth2.ReuseTokenSource(st.Token, st.config().TokenSource(ctx, st.Token))}
}

// savedOAuthHandler signs a server's requests with its saved sign-in. It
// never opens a sign-in by itself: when the sign-in can't be renewed, the
// connection fails with errSignInAgain and the app shows "Sign in again".
func savedOAuthHandler(ks secrets.Store, server string, sc mcphost.ServerConfig) (auth.OAuthHandler, error) {
	st, err := loadOAuth(ks, server)
	if err != nil {
		return nil, err
	}
	client := oauthHTTPClient(sc.URL)
	creds := &oauthex.ClientCredentials{ClientID: st.ClientID}
	if st.ClientSecret != "" {
		creds.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: st.ClientSecret}
	}
	return auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		PreregisteredClient: creds,
		RedirectURL:         st.RedirectURL,
		AuthorizationCodeFetcher: func(context.Context, *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return nil, errSignInAgain
		},
		InitialTokenSource: newSavingSource(context.Background(), ks, server, st, client),
		Client:             client,
	})
}

// oauthHTTPClient is used for the sign-in steps: finding the sign-in server,
// registering, and getting tokens. Those addresses come from the MCP server,
// so it may only send Gotong to public addresses, never to this computer, the
// home network or a cloud machine's settings address. A server on this
// computer (a test, or one you run yourself) may use local addresses.
func oauthHTTPClient(serverURL string) *http.Client {
	allowLocal := loopbackURL(serverURL)
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowLocal {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !web.PublicAddr(ap.Addr()) {
				return web.ErrBlockedAddress
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment, DialContext: d.DialContext,
			TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 20 * time.Second,
		},
	}
}

// signIn is one sign-in waiting for the browser to come back.
type signIn struct {
	server  string
	state   string
	created time.Time
	done    chan signInReply // gets one reply
}

type signInReply struct {
	res *auth.AuthorizationResult
	err error
}

type signIns struct {
	mu      sync.Mutex
	byState map[string]*signIn
}

func (s *signIns) add(si *signIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byState == nil {
		s.byState = map[string]*signIn{}
	}
	for k, old := range s.byState {
		if old.server == si.server || time.Since(old.created) > SignInTimeout {
			delete(s.byState, k) // a new sign-in to the same server replaces the old one
			old.done <- signInReply{err: errors.New("a newer sign-in started")}
		}
	}
	if len(s.byState) >= maxSignIns {
		return errors.New("too many sign-ins are waiting; finish or wait for one first")
	}
	s.byState[si.state] = si
	return nil
}

// take removes and returns the sign-in for state (each works once).
func (s *signIns) take(state string) *signIn {
	s.mu.Lock()
	defer s.mu.Unlock()
	si := s.byState[state]
	delete(s.byState, state)
	if si != nil && time.Since(si.created) > SignInTimeout {
		return nil
	}
	return si
}

// SignInStart is StartMCPSignIn's answer: the link to open, or nothing when
// the server connected without a sign-in.
type SignInStart struct {
	URL       string `json:"url,omitempty"`
	Connected bool   `json:"connected,omitempty"`
}

// signInRedirect checks the address an app gave and makes the return address.
// Only the server's own addresses (OAuthBases, set by gotong-server) are
// allowed, so a sign-in can't be sent to another site.
func (a *App) signInRedirect(base string) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	ok := false
	if a.OAuthBases != nil {
		for _, b := range a.OAuthBases() {
			if strings.EqualFold(strings.TrimRight(b, "/"), base) {
				ok = true
			}
		}
	}
	if !ok {
		return "", fmt.Errorf("sign-in: %s is not this server's address; open Gotong through its own address and try again", base)
	}
	return base + OAuthCallbackPath, nil
}

// StartMCPSignIn starts signing in to an OAuth MCP server. base is the
// address the app uses for this Gotong server: the app's sign-in page sends
// the browser back there. The sign-in waits up to SignInTimeout for you.
func (a *App) StartMCPSignIn(name, base string) (SignInStart, error) {
	redirect, err := a.signInRedirect(base)
	if err != nil {
		return SignInStart{}, err
	}
	a.mcpMu.Lock()
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	a.mcpMu.Unlock()
	if err != nil {
		return SignInStart{}, err
	}
	sc, ok := cfg.MCPServers[name]
	switch {
	case !ok:
		return SignInStart{}, fmt.Errorf("no server named %q", name)
	case !sc.OAuth:
		return SignInStart{}, fmt.Errorf("%s doesn't use sign-in; turn on \"Sign in with OAuth\" first", name)
	case sc.Disabled:
		return SignInStart{}, fmt.Errorf("%s is turned off; turn it on first", name)
	}
	r, err := resolveHeaderSecrets(Keychain, name, sc)
	if err != nil {
		return SignInStart{}, err
	}
	client := oauthHTTPClient(sc.URL)
	linkCh := make(chan string, 1)
	fetch := func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		u, err := url.Parse(args.URL)
		if err != nil || u.Query().Get("state") == "" || (u.Scheme != "https" && !loopbackURL(args.URL)) {
			return nil, errors.New("the sign-in server gave a link Gotong can't use")
		}
		si := &signIn{server: name, state: u.Query().Get("state"), created: time.Now(), done: make(chan signInReply, 1)}
		if err := a.signIns.add(si); err != nil {
			return nil, err
		}
		linkCh <- args.URL
		select {
		case rep := <-si.done:
			return rep.res, rep.err
		case <-ctx.Done():
			a.signIns.take(si.state)
			return nil, errors.New("nobody approved the sign-in within 10 minutes; press Sign in again")
		}
	}
	h, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName:              "Gotong",
			ClientURI:               "https://github.com/aslamabdurrohim/gotong",
			RedirectURIs:            []string{redirect},
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
		}},
		RedirectURL:              redirect,
		AuthorizationCodeFetcher: fetch,
		RequestRefreshToken:      true,
		Client:                   client,
		NewTokenSource: func(ctx context.Context, c *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			st := &oauthState{ClientID: c.ClientID, ClientSecret: c.ClientSecret, AuthURL: c.Endpoint.AuthURL,
				TokenURL: c.Endpoint.TokenURL, AuthStyle: int(c.Endpoint.AuthStyle), RedirectURL: c.RedirectURL,
				Token: t, SignedInAt: time.Now()}
			if err := saveOAuth(Keychain, name, st); err != nil {
				return nil, fmt.Errorf("signed in, but the keychain could not keep the sign-in: %v", err)
			}
			return newSavingSource(context.Background(), Keychain, name, st, client), nil
		},
	})
	if err != nil {
		return SignInStart{}, err
	}
	r.OAuthHandler = h
	done := make(chan error, 1)
	go func() {
		err := a.pool.Restart(context.Background(), name, r, a.host, SignInTimeout)
		a.refreshTools()
		done <- err
	}()
	select {
	case link := <-linkCh:
		return SignInStart{URL: link}, nil
	case err := <-done:
		if err != nil {
			return SignInStart{}, err
		}
		return SignInStart{Connected: true}, nil
	case <-time.After(60 * time.Second):
		return SignInStart{}, errors.New("the server's sign-in did not start within a minute; try again later")
	}
}

// FinishMCPSignIn is called when the browser comes back from the sign-in
// page. It returns the server's name for the page you see. A state that is
// unknown, used or older than 10 minutes is refused.
func (a *App) FinishMCPSignIn(state, code, iss, oauthErr string) (string, error) {
	if state == "" {
		return "", errors.New("this sign-in link is missing its state")
	}
	si := a.signIns.take(state)
	if si == nil {
		return "", errors.New("this sign-in is old or was already used; start again in Gotong")
	}
	if oauthErr != "" {
		msg := "the app did not allow the sign-in"
		if oauthErr != "access_denied" {
			msg += " (" + oauthErr + ")"
		}
		si.done <- signInReply{err: errors.New(msg)}
		return si.server, errors.New(msg)
	}
	if code == "" {
		si.done <- signInReply{err: errors.New("the sign-in page sent no code")}
		return si.server, errors.New("the sign-in page sent no code")
	}
	si.done <- signInReply{res: &auth.AuthorizationResult{Code: code, State: state, Iss: iss}}
	return si.server, nil
}

// SignOutMCP forgets a server's sign-in and disconnects it. The app may
// still list Gotong as connected until you remove it there too.
func (a *App) SignOutMCP(name string) (MCPServer, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return MCPServer{}, err
	}
	if _, ok := cfg.MCPServers[name]; !ok {
		return MCPServer{}, fmt.Errorf("no server named %q", name)
	}
	_ = Keychain.Delete(oauthKey(name))
	a.pool.Remove(name, a.host)
	a.pool.Fail(name, ErrNotSignedIn)
	a.refreshTools()
	return a.mcpServer(name)
}
