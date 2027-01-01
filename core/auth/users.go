package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Role is what a person may do on the server.
type Role string

// Roles. The owner is the first account and can't be removed.
const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// User is one person who can sign in. The hashes and the 2FA secret never
// leave the server (Info is what apps see).
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Name         string    `json:"name,omitempty"`
	Role         Role      `json:"role"`
	PasswordHash string    `json:"passwordHash,omitempty"`
	PasswordAt   time.Time `json:"passwordAt,omitempty"`
	// TOTPSecret is set once 2FA is on; TOTPPending while it is being set
	// up (until the first code is right).
	TOTPSecret   string    `json:"totpSecret,omitempty"`
	TOTPPending  string    `json:"totpPending,omitempty"`
	TOTPLastStep int64     `json:"totpLastStep,omitempty"`
	BackupCodes  []string  `json:"backupCodes,omitempty"` // hashes of unused codes
	CreatedAt    time.Time `json:"createdAt"`
	Disabled     bool      `json:"disabled,omitempty"`
}

// Info is a person as apps see them.
type Info struct {
	ID              string `json:"id"`
	Username        string `json:"username"`
	Name            string `json:"name,omitempty"`
	Role            Role   `json:"role"`
	TwoFactor       bool   `json:"twoFactor"`
	BackupCodesLeft int    `json:"backupCodesLeft,omitempty"`
}

// Info returns what apps may see of u.
func (u User) Info() Info {
	return Info{ID: u.ID, Username: u.Username, Name: u.Name, Role: u.Role,
		TwoFactor: u.TOTPSecret != "", BackupCodesLeft: len(u.BackupCodes)}
}

// Errors people see. A wrong username and a wrong password get the same
// words, so sign-in doesn't tell which usernames exist.
var (
	ErrWrongLogin = errors.New("wrong username or password")
	ErrNeedCode   = errors.New("enter the 6-digit code from your authenticator app, or a backup code")
	ErrWrongCode  = errors.New("that code is wrong or was already used; wait for the next one")
	ErrNoUser     = errors.New("no such person")
	ErrHasOwner   = errors.New("this server already has an owner account")
)

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,31}$`)

// reserved names can't be usernames: they mean something in mentions.
var reserved = map[string]bool{"you": true, "gotong": true, "everyone": true, "here": true,
	"channel": true, "all": true, "admin": true, "owner": true, "system": true}

// CheckUsername says what is wrong with a new username. taken reports
// names already used by agents or people.
func CheckUsername(name string, taken func(string) bool) error {
	switch {
	case !usernameRE.MatchString(name):
		return errors.New("username: 2 to 32 small letters, digits, - or _, starting with a letter or digit (like sam)")
	case reserved[name]:
		return fmt.Errorf("username: %q is kept for Gotong itself; pick another", name)
	case taken != nil && taken(name):
		return fmt.Errorf("username: @%s is already an agent or a person here; pick another", name)
	}
	return nil
}

// Store keeps the accounts in a JSON file (mode 0600). Safe for concurrent
// use.
type Store struct {
	Path string
	// Now is the clock (tests set it); nil means time.Now.
	Now func() time.Time
	mu  sync.Mutex
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) load() ([]User, error) {
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return []User{}, nil
	}
	if err != nil {
		return nil, err
	}
	var us []User
	if err := json.Unmarshal(b, &us); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path, err)
	}
	return us, nil
}

func (s *Store) save(us []User) error {
	b, err := json.MarshalIndent(us, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// change loads the accounts, lets fn change the one with id, and saves.
func (s *Store) change(id string, fn func(*User) error) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	us, err := s.load()
	if err != nil {
		return User{}, err
	}
	for i := range us {
		if us[i].ID == id {
			if err := fn(&us[i]); err != nil {
				return User{}, err
			}
			return us[i], s.save(us)
		}
	}
	return User{}, ErrNoUser
}

// Any reports whether the server has any account (then sign-in is on).
func (s *Store) Any() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	us, err := s.load()
	return err == nil && len(us) > 0
}

// List returns every account.
func (s *Store) List() ([]User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Owner returns the owner's account.
func (s *Store) Owner() (User, bool) {
	us, err := s.List()
	if err != nil {
		return User{}, false
	}
	for _, u := range us {
		if u.Role == RoleOwner {
			return u, true
		}
	}
	return User{}, false
}

// Get returns the account with id.
func (s *Store) Get(id string) (User, bool) {
	us, err := s.List()
	if err != nil {
		return User{}, false
	}
	for _, u := range us {
		if u.ID == id {
			return u, true
		}
	}
	return User{}, false
}

// ByUsername returns the account with that username.
func (s *Store) ByUsername(name string) (User, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	us, err := s.List()
	if err != nil {
		return User{}, false
	}
	for _, u := range us {
		if u.Username == name {
			return u, true
		}
	}
	return User{}, false
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "usr_" + hex.EncodeToString(b)
}

// CreateOwner makes the first account, the owner. It fails once any
// account exists.
func (s *Store) CreateOwner(username, password string, taken func(string) bool) (User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if err := CheckUsername(username, taken); err != nil {
		return User{}, err
	}
	if err := CheckNewPassword(password, username); err != nil {
		return User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	us, err := s.load()
	if err != nil {
		return User{}, err
	}
	if len(us) > 0 {
		return User{}, ErrHasOwner
	}
	now := s.now().UTC()
	u := User{ID: newID(), Username: username, Role: RoleOwner, PasswordHash: hash, PasswordAt: now, CreatedAt: now}
	return u, s.save(append(us, u))
}

// CheckPassword returns the account when username and password match. It
// takes as long for an unknown username, and a disabled account never
// matches.
func (s *Store) CheckPassword(username, password string) (User, error) {
	u, ok := s.ByUsername(username)
	if !ok || u.PasswordHash == "" {
		checkPassword(dummyHash, password)
		return User{}, ErrWrongLogin
	}
	if !checkPassword(u.PasswordHash, password) || u.Disabled {
		return User{}, ErrWrongLogin
	}
	return u, nil
}

// CheckSecondFactor checks a 2FA code or a backup code for the account and
// uses it up (a TOTP step or a backup code works once). Without 2FA any
// code is fine.
func (s *Store) CheckSecondFactor(id, code string) error {
	_, err := s.change(id, func(u *User) error {
		if u.TOTPSecret == "" {
			return nil
		}
		if strings.TrimSpace(code) == "" {
			return ErrNeedCode
		}
		if step, ok := checkTOTP(u.TOTPSecret, code, s.now(), u.TOTPLastStep); ok {
			u.TOTPLastStep = step
			return nil
		}
		h := hashBackupCode(code)
		for i, b := range u.BackupCodes {
			if subtle.ConstantTimeCompare([]byte(b), []byte(h)) == 1 {
				u.BackupCodes = append(u.BackupCodes[:i:i], u.BackupCodes[i+1:]...)
				return nil
			}
		}
		return ErrWrongCode
	})
	return err
}

// SetPassword replaces an account's password (the caller checked the old
// one or the person's identity).
func (s *Store) SetPassword(id, password string) error {
	u, ok := s.Get(id)
	if !ok {
		return ErrNoUser
	}
	if err := CheckNewPassword(password, u.Username); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.change(id, func(u *User) error {
		u.PasswordHash, u.PasswordAt = hash, s.now().UTC()
		return nil
	})
	return err
}

// StartTwoFactor makes a new 2FA secret, kept aside until ConfirmTwoFactor
// gets a right code from it. It returns the secret and its otpauth link.
func (s *Store) StartTwoFactor(id string) (secret, uri string, err error) {
	secret, err = newTOTPSecret()
	if err != nil {
		return "", "", err
	}
	u, err := s.change(id, func(u *User) error {
		u.TOTPPending = secret
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return secret, totpURI(u.Username, secret), nil
}

// ConfirmTwoFactor turns 2FA on when code is right for the pending secret,
// and returns new backup codes (shown once).
func (s *Store) ConfirmTwoFactor(id, code string) ([]string, error) {
	codes, hashes, err := newBackupCodes()
	if err != nil {
		return nil, err
	}
	_, err = s.change(id, func(u *User) error {
		if u.TOTPPending == "" {
			return errors.New("start turning on 2FA first")
		}
		step, ok := checkTOTP(u.TOTPPending, code, s.now(), 0)
		if !ok {
			return errors.New("code: that is not the code the app shows now; check the phone's clock and try the next one")
		}
		u.TOTPSecret, u.TOTPPending, u.TOTPLastStep, u.BackupCodes = u.TOTPPending, "", step, hashes
		return nil
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// TurnOffTwoFactor removes 2FA and the backup codes.
func (s *Store) TurnOffTwoFactor(id string) error {
	_, err := s.change(id, func(u *User) error {
		u.TOTPSecret, u.TOTPPending, u.TOTPLastStep, u.BackupCodes = "", "", 0, nil
		return nil
	})
	return err
}

// NewBackupCodes replaces the backup codes (2FA must be on).
func (s *Store) NewBackupCodes(id string) ([]string, error) {
	codes, hashes, err := newBackupCodes()
	if err != nil {
		return nil, err
	}
	_, err = s.change(id, func(u *User) error {
		if u.TOTPSecret == "" {
			return errors.New("turn on 2FA first")
		}
		u.BackupCodes = hashes
		return nil
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// ResetLogin removes an account's password and 2FA, for
// "gotong-server reset-login" on the server itself when the owner is locked
// out. The next SetPassword gives it a password again.
func (s *Store) ResetLogin(id string) error {
	_, err := s.change(id, func(u *User) error {
		u.PasswordHash, u.TOTPSecret, u.TOTPPending, u.TOTPLastStep, u.BackupCodes = "", "", "", 0, nil
		return nil
	})
	return err
}

// RemoveAll deletes every account: sign-in is off again. Only for the
// server itself ("gotong-server reset-login --all").
func (s *Store) RemoveAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
