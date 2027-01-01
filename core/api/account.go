package api

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/auth"
)

// The account methods apps call (Settings → Account). The API server
// answers them itself, like the device methods: it holds the accounts.

// AccountMethods are the account methods the API server answers.
var AccountMethods = []string{"Me", "SetupSignIn", "ChangePassword", "StartTwoFactor",
	"ConfirmTwoFactor", "TurnOffTwoFactor", "NewBackupCodes", "ConfirmIdentity"}

var accountMethodNames = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, n := range AccountMethods {
		m[n] = struct{}{}
	}
	return m
}()

// Me is who the device belongs to, as apps see it.
type Me struct {
	// SignIn is whether the server has accounts at all; without them the
	// rest is empty and every paired device is the owner.
	SignIn  bool       `json:"signIn"`
	User    *auth.Info `json:"user,omitempty"`
	Device  string     `json:"device"`
	Session string     `json:"session"` // "login" (signed in) or "paired"
}

// TwoFactorSetup is a new 2FA secret to put in an authenticator app: the
// app shows the link as a QR code, and the secret for typing.
type TwoFactorSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// accountMethod runs one of AccountMethods; ok is false for other names.
func (s *Server) accountMethod(name string, raw []json.RawMessage, device string) (result any, err error, ok bool) {
	if _, known := accountMethodNames[name]; !known {
		return nil, nil, false
	}
	if s.Users == nil {
		return nil, errors.New("this server can't keep accounts"), true
	}
	args := make([]string, len(raw))
	for i, a := range raw {
		if err := json.Unmarshal(a, &args[i]); err != nil {
			return nil, fmt.Errorf("argument %d: %v", i+1, err), true
		}
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	if name == "SetupSignIn" {
		return s.setupSignIn(device, arg(0), arg(1))
	}
	if name == "Me" {
		return s.me(device), nil, true
	}
	u, found := s.userOf(device)
	if !found {
		return nil, errors.New("set up sign-in first (Settings → Account)"), true
	}
	switch name {
	case "ChangePassword":
		if _, err := s.Users.CheckPassword(u.Username, arg(0)); err != nil {
			return nil, errors.New("current password: that is not your password"), true
		}
		if err := s.Users.SetPassword(u.ID, arg(1)); err != nil {
			return nil, err, true
		}
		// Other devices signed in with the old password sign in again.
		if err := s.Tokens.RevokeSessions(u.ID, device); err != nil {
			return nil, err, true
		}
		s.logf("account: %s changed their password on device %q; other sessions ended", u.Username, device)
		return true, nil, true
	case "StartTwoFactor":
		if _, err := s.Users.CheckPassword(u.Username, arg(0)); err != nil {
			return nil, errors.New("password: that is not your password"), true
		}
		secret, uri, err := s.Users.StartTwoFactor(u.ID)
		if err != nil {
			return nil, err, true
		}
		return TwoFactorSetup{Secret: secret, URI: uri}, nil, true
	case "ConfirmTwoFactor":
		codes, err := s.Users.ConfirmTwoFactor(u.ID, arg(0))
		if err != nil {
			return nil, err, true
		}
		s.logf("account: %s turned on 2FA", u.Username)
		return codes, nil, true
	case "TurnOffTwoFactor":
		if err := s.Users.TurnOffTwoFactor(u.ID); err != nil {
			return nil, err, true
		}
		s.logf("account: %s turned off 2FA", u.Username)
		return true, nil, true
	case "NewBackupCodes":
		codes, err := s.Users.NewBackupCodes(u.ID)
		if err != nil {
			return nil, err, true
		}
		s.logf("account: %s made new backup codes", u.Username)
		return codes, nil, true
	case "ConfirmIdentity":
		lim := s.limiter()
		key := "confirm:" + u.ID
		if wait := lim.Wait(key); wait > 0 {
			return nil, fmt.Errorf("too many wrong tries: wait %d seconds", int(wait.Seconds())+1), true
		}
		if _, err := s.Users.CheckPassword(u.Username, arg(0)); err != nil {
			lim.Fail(key)
			return nil, errors.New("password: that is not your password"), true
		}
		if err := s.Users.CheckSecondFactor(u.ID, arg(1)); err != nil {
			if !errors.Is(err, auth.ErrNeedCode) {
				lim.Fail(key)
			}
			return nil, err, true
		}
		lim.OK(key)
		s.confirmed.set(device)
		return true, nil, true
	}
	return nil, nil, false
}

func (s *Server) me(device string) Me {
	out := Me{SignIn: s.signInOn(), Device: device, Session: "paired"}
	if d, ok := s.Tokens.Get(device); ok && d.Kind == KindLogin {
		out.Session = "login"
	}
	if u, ok := s.userOf(device); ok {
		info := u.Info()
		out.User = &info
	}
	return out
}

// setupSignIn makes the owner's account from a paired device: every paired
// device is the owner already, so this gives nothing new.
func (s *Server) setupSignIn(device, username, password string) (any, error, bool) {
	taken := func(h string) bool {
		svc, err := s.Target.Svc()
		if err != nil {
			return false
		}
		_, ok := svc.Agent(h)
		return ok
	}
	u, err := s.Users.CreateOwner(username, password, taken)
	if err != nil {
		return nil, err, true
	}
	s.logf("account: owner account %q made on device %q; sign-in is on", u.Username, device)
	// Just made: the person doesn't have to confirm again for a while.
	s.confirmed.set(device)
	return s.me(device), nil, true
}
