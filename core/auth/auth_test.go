package auth

import (
	"encoding/base32"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Errorf("hash = %s", h)
	}
	if !checkPassword(h, "correct horse battery") || checkPassword(h, "correct horse batterz") {
		t.Error("check is wrong")
	}
	h2, _ := HashPassword("correct horse battery")
	if h == h2 {
		t.Error("same hash twice: no salt?")
	}
	for _, bad := range []string{"", "plain", "$argon2i$v=19$m=65536,t=2,p=2$AAAA$AAAA", "$argon2id$v=19$m=999999999,t=2,p=2$AAAA$AAAA"} {
		if checkPassword(bad, "x") {
			t.Errorf("%q matched", bad)
		}
	}
}

func TestCheckNewPassword(t *testing.T) {
	for pw, ok := range map[string]bool{
		"short":                    false,
		"aaaaaaaaaaaa":             false,
		"password123456":           false,
		"123456789012":             false,
		"Samsecretword99":          false, // has the username
		"            ":             false,
		"green tea on the balcony": true,
		"Kopi-Tubruk-Pagi-7":       true,
		strings.Repeat("x1", 129):  false,
	} {
		if err := CheckNewPassword(pw, "sam"); (err == nil) != ok {
			t.Errorf("%q: err = %v, want ok %v", pw, err, ok)
		}
	}
}

// RFC 6238, appendix B (SHA-1), shortened to 6 digits.
func TestTOTPVectors(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037"} {
		got, err := totpCode(secret, unix/30)
		if err != nil || got != want {
			t.Errorf("%d: %s (%v), want %s", unix, got, err, want)
		}
	}
}

func TestCheckTOTP(t *testing.T) {
	secret, _ := newTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	code, _ := totpCode(secret, now.Unix()/30)
	step, ok := checkTOTP(secret, code, now, 0)
	if !ok {
		t.Fatal("the right code failed")
	}
	if _, ok := checkTOTP(secret, code, now, step); ok {
		t.Error("the same code worked twice")
	}
	prev, _ := totpCode(secret, now.Unix()/30-1)
	if _, ok := checkTOTP(secret, prev, now, 0); !ok {
		t.Error("a code from 30 seconds ago failed")
	}
	old, _ := totpCode(secret, now.Unix()/30-3)
	if _, ok := checkTOTP(secret, old, now, 0); ok {
		t.Error("a code from 90 seconds ago worked")
	}
	if _, ok := checkTOTP(secret, "12345", now, 0); ok {
		t.Error("5 digits worked")
	}
	if u := totpURI("sam", secret); !strings.HasPrefix(u, "otpauth://totp/Gotong:sam?") || !strings.Contains(u, "secret="+secret) {
		t.Errorf("uri = %s", u)
	}
}

func TestBackupCodes(t *testing.T) {
	codes, hashes, err := newBackupCodes()
	if err != nil || len(codes) != 10 || len(hashes) != 10 {
		t.Fatal(codes, err)
	}
	seen := map[string]bool{}
	for i, c := range codes {
		if len(c) != 14 || strings.Count(c, "-") != 2 || seen[c] {
			t.Errorf("code %q", c)
		}
		seen[c] = true
		if hashBackupCode(strings.ToUpper(strings.ReplaceAll(c, "-", ""))) != hashes[i] {
			t.Errorf("%q: typed without dashes, in capitals, doesn't match", c)
		}
	}
}

func newStore(t *testing.T, now *time.Time) *Store {
	t.Helper()
	return &Store{Path: filepath.Join(t.TempDir(), "users.json"), Now: func() time.Time { return *now }}
}

func TestOwnerSignIn(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := newStore(t, &now)
	if s.Any() {
		t.Fatal("a new store has accounts")
	}
	agents := func(n string) bool { return n == "assistant" }
	if _, err := s.CreateOwner("assistant", "green tea on the balcony", agents); err == nil {
		t.Error("took an agent's name")
	}
	if _, err := s.CreateOwner("you", "green tea on the balcony", agents); err == nil {
		t.Error("took a reserved name")
	}
	if _, err := s.CreateOwner("Sam", "short", agents); err == nil {
		t.Error("took a short password")
	}
	u, err := s.CreateOwner(" Sam ", "green tea on the balcony", agents)
	if err != nil || u.Username != "sam" || u.Role != RoleOwner {
		t.Fatalf("owner = %+v, %v", u, err)
	}
	if _, err := s.CreateOwner("kim", "green tea on the balcony", agents); err != ErrHasOwner {
		t.Errorf("second owner: %v", err)
	}
	if fi, _ := os.Stat(s.Path); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(s.Path); strings.Contains(string(b), "green tea") {
		t.Error("the password is in the file")
	}

	if _, err := s.CheckPassword("sam", "green tea on the balcony"); err != nil {
		t.Errorf("right password: %v", err)
	}
	if _, err := s.CheckPassword("SAM", "green tea on the balcony"); err != nil {
		t.Errorf("username in capitals: %v", err)
	}
	for _, c := range [][2]string{{"sam", "wrong"}, {"nobody", "green tea on the balcony"}} {
		if _, err := s.CheckPassword(c[0], c[1]); err != ErrWrongLogin {
			t.Errorf("%v: %v", c, err)
		}
	}

	// Without 2FA any code passes; with it, a code is needed, used once.
	if err := s.CheckSecondFactor(u.ID, ""); err != nil {
		t.Error(err)
	}
	secret, uri, err := s.StartTwoFactor(u.ID)
	if err != nil || !strings.Contains(uri, secret) {
		t.Fatal(err)
	}
	if err := s.CheckSecondFactor(u.ID, ""); err != nil {
		t.Error("a pending secret already asks for codes")
	}
	if _, err := s.ConfirmTwoFactor(u.ID, "000000"); err == nil {
		t.Error("confirmed with a wrong code")
	}
	code, _ := totpCode(secret, now.Unix()/30)
	backups, err := s.ConfirmTwoFactor(u.ID, code)
	if err != nil || len(backups) != 10 {
		t.Fatal(err)
	}
	if err := s.CheckSecondFactor(u.ID, code); err != ErrWrongCode {
		t.Errorf("the confirm code works again: %v", err)
	}
	if err := s.CheckSecondFactor(u.ID, ""); err != ErrNeedCode {
		t.Errorf("no code: %v", err)
	}
	now = now.Add(30 * time.Second)
	code, _ = totpCode(secret, now.Unix()/30)
	if err := s.CheckSecondFactor(u.ID, code); err != nil {
		t.Errorf("next code: %v", err)
	}
	if err := s.CheckSecondFactor(u.ID, backups[3]); err != nil {
		t.Errorf("backup code: %v", err)
	}
	if err := s.CheckSecondFactor(u.ID, backups[3]); err != ErrWrongCode {
		t.Errorf("backup code twice: %v", err)
	}
	if got, _ := s.Get(u.ID); got.Info().BackupCodesLeft != 9 || !got.Info().TwoFactor {
		t.Errorf("info = %+v", got.Info())
	}

	if err := s.SetPassword(u.ID, "a new and longer phrase"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckPassword("sam", "green tea on the balcony"); err == nil {
		t.Error("the old password still works")
	}
	if err := s.ResetLogin(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckPassword("sam", "a new and longer phrase"); err == nil {
		t.Error("a reset account still signs in")
	}
	if got, _ := s.Get(u.ID); got.Info().TwoFactor {
		t.Error("reset kept 2FA")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := &Limiter{Free: 3, LockFor: time.Minute, ForgetAfter: 10 * time.Minute, Now: func() time.Time { return now }}
	for i := 0; i < 3; i++ {
		if w := l.Fail("u:sam", "ip:1"); w != 0 {
			t.Fatalf("free try %d waits %v", i, w)
		}
	}
	if l.Wait("u:sam") != 0 {
		t.Error("waits after free tries")
	}
	if w := l.Fail("u:sam"); w != time.Second {
		t.Errorf("4th wrong try waits %v", w)
	}
	if w := l.Fail("u:sam"); w != 2*time.Second || l.Wait("u:sam", "ip:9") != 2*time.Second {
		t.Errorf("5th: %v", w)
	}
	for i := 0; i < 10; i++ {
		l.Fail("u:sam")
	}
	if l.Wait("u:sam") != time.Minute || !l.Locked("u:sam") {
		t.Errorf("not locked: %v", l.Wait("u:sam"))
	}
	if l.Wait("u:kim") != 0 {
		t.Error("another key waits")
	}
	now = now.Add(time.Minute + time.Second)
	if l.Wait("u:sam") != 0 {
		t.Error("still waits after the lock")
	}
	now = now.Add(11 * time.Minute)
	if w := l.Fail("u:sam"); w != 0 {
		t.Errorf("not forgotten: %v", w)
	}
	l.OK("u:sam")
	if len(l.keys) != 1 { // ip:1 is still there
		t.Errorf("keys = %v", l.keys)
	}
}
