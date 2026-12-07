// Package push sends Web Push notifications (RFC 8030) to the Gotong web
// app on phones and browsers: messages are encrypted for the device
// (RFC 8291, aes128gcm) and signed with the server's VAPID key (RFC 8292).
// It uses only the standard library.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// decodeB64 accepts URL-safe or standard base64, with or without padding
// (browsers differ).
func decodeB64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimSpace(s)), "=")
	return b64.DecodeString(s)
}

// Subscription is what the browser's PushManager.subscribe returns.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// pushHosts are the push services browsers use. Gotong only sends to
// these, so a subscription can't make the server call anything else.
var pushHosts = []string{
	"fcm.googleapis.com", "android.googleapis.com", // Chrome, Edge on Android, Brave
	"web.push.apple.com", ".push.apple.com", // Safari, iPhone Home Screen apps
	"updates.push.services.mozilla.com", ".push.services.mozilla.com", // Firefox
	".notify.windows.com", // Edge on Windows
}

// CheckEndpoint reports whether endpoint is an HTTPS address of a known
// push service.
func CheckEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Port() != "" {
		return errors.New("the push address must be an https address of a push service")
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h || (strings.HasPrefix(h, ".") && strings.HasSuffix(host, h)) {
			return nil
		}
	}
	return fmt.Errorf("unknown push service %s", host)
}

// Validate checks a subscription before it is saved.
func (s Subscription) Validate() error {
	if err := CheckEndpoint(s.Endpoint); err != nil {
		return err
	}
	pub, err := decodeB64(s.Keys.P256dh)
	if err != nil || len(pub) != 65 {
		return errors.New("the subscription's p256dh key is not valid")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("the subscription's p256dh key is not a P-256 key")
	}
	auth, err := decodeB64(s.Keys.Auth)
	if err != nil || len(auth) != 16 {
		return errors.New("the subscription's auth secret is not valid")
	}
	return nil
}

// ---- VAPID (the server's own key) ----

// VAPID is the server's signing key. Browsers get its public part when
// they subscribe; push services check that messages are signed with it.
type VAPID struct {
	key     *ecdsa.PrivateKey
	Subject string // "mailto:…" or "https://…", sent to push services
}

type vapidFile struct {
	D       string `json:"d"` // private scalar, base64url
	Subject string `json:"subject"`
}

// LoadOrCreateVAPID reads the key from path (mode 600), making a new one
// the first time.
func LoadOrCreateVAPID(path string) (*VAPID, error) {
	if data, err := os.ReadFile(path); err == nil {
		var f vapidFile
		if err := json.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		d, err := decodeB64(f.D)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		key, err := ecdsaFromScalar(d)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		return &VAPID{key: key, Subject: f.Subject}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	v := &VAPID{key: key, Subject: "https://github.com/aslamabdurrohim/gotong"}
	d := key.D.FillBytes(make([]byte, 32))
	data, _ := json.Marshal(vapidFile{D: b64.EncodeToString(d), Subject: v.Subject})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	return v, nil
}

func ecdsaFromScalar(d []byte) (*ecdsa.PrivateKey, error) {
	if len(d) != 32 {
		return nil, errors.New("bad key length")
	}
	k := new(ecdsa.PrivateKey)
	k.Curve = elliptic.P256()
	k.D = new(big.Int).SetBytes(d)
	k.X, k.Y = k.Curve.ScalarBaseMult(d) //nolint:staticcheck // needed to rebuild the public key
	if k.X == nil {
		return nil, errors.New("bad key")
	}
	return k, nil
}

// PublicKey is the uncompressed public key, base64url (the browser's
// applicationServerKey).
func (v *VAPID) PublicKey() string {
	pub, _ := v.key.PublicKey.ECDH()
	return b64.EncodeToString(pub.Bytes())
}

// header is the Authorization header for a push to endpoint.
func (v *VAPID) header(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": v.Subject,
	})
	signing := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, v.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	return fmt.Sprintf("vapid t=%s.%s, k=%s", signing, b64.EncodeToString(sig), v.PublicKey()), nil
}

// ---- encryption (RFC 8291) ----

const recordSize = 4096

// Encrypt encrypts payload for the subscription (aes128gcm content coding).
func Encrypt(sub Subscription, payload []byte) ([]byte, error) {
	if len(payload) > recordSize-16-1-86 {
		return nil, errors.New("the notification is too long")
	}
	uaPubBytes, err := decodeB64(sub.Keys.P256dh)
	if err != nil {
		return nil, err
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, err
	}
	authSecret, err := decodeB64(sub.Keys.Auth)
	if err != nil {
		return nil, err
	}
	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encryptWith(payload, uaPub, authSecret, asPriv, salt)
}

func encryptWith(payload []byte, uaPub *ecdh.PublicKey, authSecret []byte, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPub := asPriv.PublicKey().Bytes()
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub.Bytes()...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain := append(append([]byte{}, payload...), 0x02) // last (only) record
	sealed := gcm.Seal(nil, nonce, plain, nil)

	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(recordSize))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(sealed)
	return out.Bytes(), nil
}

// ---- sending ----

// ErrGone means the subscription no longer exists (the user turned
// notifications off or removed the app): forget it.
var ErrGone = errors.New("the device no longer accepts notifications")

// Sender sends notifications.
type Sender struct {
	VAPID  *VAPID
	Client *http.Client // nil: a client with a 15-second timeout
	Now    func() time.Time
}

// Send encrypts payload and posts it to the subscription's push service.
// ttl is how long the service keeps it while the device is offline.
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, ttl time.Duration) error {
	if err := sub.Validate(); err != nil {
		return err
	}
	body, err := Encrypt(sub, payload)
	if err != nil {
		return err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	auth, err := s.VAPID.header(sub.Endpoint, now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	req.Header.Set("Urgency", "normal")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode >= 300:
		return fmt.Errorf("push service: %s %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}
