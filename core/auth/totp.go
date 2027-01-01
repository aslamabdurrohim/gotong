package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 2FA codes are TOTP (RFC 6238), what authenticator apps (Google
// Authenticator, 1Password, Aegis, …) make: HMAC-SHA1, 6 digits, a new code
// every 30 seconds. A code from one step before or after still counts (the
// phone's clock can be a little off), and each step works only once.
const (
	totpPeriod = 30
	totpDigits = 6
	totpSkew   = 1 // steps before and after that still count
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret returns a random 160-bit secret in base32, as the apps read it.
func newTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

// totpCode is the code for one 30-second step.
func totpCode(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000), nil
}

// checkTOTP returns the step a code belongs to, when it is right for now
// and newer than lastStep (so a code seen once can't be used again).
func checkTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	for d := -totpSkew; d <= totpSkew; d++ {
		step := cur + int64(d)
		want, err := totpCode(secret, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, step > lastStep
		}
	}
	return 0, false
}

// totpURI is the otpauth link an authenticator app reads from a QR code.
func totpURI(username, secret string) string {
	label := url.PathEscape("Gotong:" + username)
	q := url.Values{"secret": {secret}, "issuer": {"Gotong"}, "algorithm": {"SHA1"},
		"digits": {fmt.Sprint(totpDigits)}, "period": {fmt.Sprint(totpPeriod)}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Backup codes: ten random codes like "k7pq-2mxd-9w4t", each usable once,
// for when the phone with the authenticator app is lost. Only their hashes
// are kept (they are random enough that SHA-256 is enough).
const backupCodeCount = 10

const backupAlphabet = "23456789abcdefghjkmnpqrstuvwxyz" // no 0/o, 1/l/i

func newBackupCodes() (codes, hashes []string, err error) {
	// Bytes at or above the largest multiple of the alphabet's length are
	// skipped, so every letter is equally likely.
	limit := byte(256 / len(backupAlphabet) * len(backupAlphabet))
	for i := 0; i < backupCodeCount; i++ {
		var s strings.Builder
		for n := 0; n < 12; {
			var b [1]byte
			if _, err := rand.Read(b[:]); err != nil {
				return nil, nil, err
			}
			if b[0] >= limit {
				continue
			}
			if n > 0 && n%4 == 0 {
				s.WriteByte('-')
			}
			s.WriteByte(backupAlphabet[int(b[0])%len(backupAlphabet)])
			n++
		}
		codes = append(codes, s.String())
		hashes = append(hashes, hashBackupCode(s.String()))
	}
	return codes, hashes, nil
}

func hashBackupCode(code string) string {
	norm := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	h := sha256.Sum256([]byte("gotong-backup:" + norm))
	return hex.EncodeToString(h[:])
}
