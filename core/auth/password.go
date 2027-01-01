// Package auth keeps the people who may sign in to a Gotong server: their
// usernames, password hashes and 2FA secrets, in a file next to the paired
// devices (users.json, mode 0600; not in backups, like devices and keys).
//
// Analogy: the devices file is a key box (each key opens the door); this
// package is the front desk that checks who you are before it hands you a
// key.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id settings (RFC 9106, OWASP): 64 MiB, 2 passes, 2 lanes. A hash
// takes about a tenth of a second, which is nothing for one sign-in and a
// lot for someone trying millions of guesses with a stolen file.
const (
	argonTime    = 2
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 2
	argonKeyLen  = 32
	saltLen      = 16
)

// Password rules.
const (
	MinPassword = 12
	MaxPassword = 256
)

// hashing limits how many hashes run at once: each takes 64 MiB, and a flood
// of sign-in tries must not use up a small server's memory.
var hashing = make(chan struct{}, 2)

// HashPassword returns an encoded argon2id hash of password.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argonKey(password, salt, argonTime, argonMemory, argonThreads)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func argonKey(password string, salt []byte, t, m uint32, p uint8) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, t, m, p, argonKeyLen)
}

// checkPassword reports whether password matches hash. A hash in another
// form never matches.
func checkPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || m > 1<<20 || t == 0 || t > 10 || p == 0 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[4])
	want, err2 := enc.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argonKey(password, salt, t, m, p)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is checked when a username doesn't exist, so a wrong username
// takes as long as a wrong password (the time doesn't tell which usernames
// exist).
var dummyHash, _ = HashPassword("not a real password, only for timing")

// CheckNewPassword says what is wrong with a new password, in words for the
// person ("" = fine).
func CheckNewPassword(password, username string) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < MinPassword:
		return fmt.Errorf("password: use at least %d characters (a few words together are easy to remember)", MinPassword)
	case n > MaxPassword:
		return fmt.Errorf("password: use at most %d characters", MaxPassword)
	case strings.TrimSpace(password) == "":
		return errors.New("password: use letters, digits or words, not only spaces")
	}
	lower := strings.ToLower(password)
	if username != "" && strings.Contains(lower, strings.ToLower(username)) {
		return errors.New("password: don't put your username in it")
	}
	if commonPassword(lower) {
		return errors.New("password: this one is on lists of common passwords; pick another")
	}
	return nil
}

// commonPassword reports whether p is (or is mostly) a well-known password
// or a run of one character.
func commonPassword(p string) bool {
	if strings.Count(p, p[:1]) == len(p) {
		return true // "aaaaaaaaaaaa"
	}
	for _, c := range commonPasswords {
		if p == c || strings.TrimRight(p, "0123456789!.") == c {
			return true
		}
	}
	for _, run := range []string{"0123456789", "1234567890", "qwertyuiop", "abcdefghijkl"} {
		if strings.Contains(run+run, p) {
			return true
		}
	}
	return false
}

// commonPasswords: well-known passwords of 12 or more characters, and short
// ones people make longer with digits ("password123456").
var commonPasswords = []string{
	"password", "passw0rd", "qwerty", "qwertyuiop", "letmein", "welcome", "iloveyou",
	"admin", "administrator", "changeme", "monkey", "dragon", "football", "baseball",
	"sunshine", "princess", "trustno1", "superman", "starwars", "whatever", "master",
	"123456789012", "1q2w3e4r5t6y", "1qaz2wsx3edc", "qazwsxedcrfv", "asdfghjkl", "zxcvbnm",
	"gotong", "gotongroyong", "indonesia", "jakarta", "bismillah", "sayangkamu",
	"passwordpassword", "correcthorsebatterystaple",
}
