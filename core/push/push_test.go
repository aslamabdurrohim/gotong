package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// decrypt is what the browser does (RFC 8291), to check Encrypt.
func decrypt(t *testing.T, body []byte, uaPriv *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt, rs, idlen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs != recordSize || idlen != 65 {
		t.Fatalf("header rs=%d idlen=%d", rs, idlen)
	}
	asPub, err := ecdh.P256().NewPublicKey(body[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := uaPriv.ECDH(asPub)
	info := append(append([]byte("WebPush: info\x00"), uaPriv.PublicKey().Bytes()...), asPub.Bytes()...)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if plain[len(plain)-1] != 0x02 {
		t.Fatal("no last-record delimiter")
	}
	return plain[:len(plain)-1]
}

func newDevice(t *testing.T) (Subscription, *ecdh.PrivateKey, []byte) {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	rand.Read(auth)
	var s Subscription
	s.Endpoint = "https://fcm.googleapis.com/fcm/send/abc123"
	s.Keys.P256dh = b64.EncodeToString(priv.PublicKey().Bytes())
	s.Keys.Auth = b64.EncodeToString(auth)
	return s, priv, auth
}

type captureRT struct {
	req    *http.Request
	body   []byte
	status int
}

func (c *captureRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.req = r
	c.body, _ = io.ReadAll(r.Body)
	return &http.Response{StatusCode: c.status, Status: http.StatusText(c.status), Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func TestSendEncryptsAndSigns(t *testing.T) {
	dir := t.TempDir()
	v, err := LoadOrCreateVAPID(filepath.Join(dir, "vapid.json"))
	if err != nil {
		t.Fatal(err)
	}
	v2, err := LoadOrCreateVAPID(filepath.Join(dir, "vapid.json"))
	if err != nil || v2.PublicKey() != v.PublicKey() {
		t.Fatalf("reloaded key differs: %v", err)
	}
	sub, uaPriv, auth := newDevice(t)
	rt := &captureRT{status: http.StatusCreated}
	s := &Sender{VAPID: v, Client: &http.Client{Transport: rt}}
	payload := []byte(`{"title":"@pm needs you","body":"Which priority levels?"}`)
	if err := s.Send(context.Background(), sub, payload, time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := decrypt(t, rt.body, uaPriv, auth); string(got) != string(payload) {
		t.Fatalf("decrypted %q", got)
	}
	h := rt.req.Header
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") != "3600" {
		t.Errorf("headers %v", h)
	}
	// Check the VAPID JWT like a push service would.
	a := h.Get("Authorization")
	if !strings.HasPrefix(a, "vapid t=") || !strings.HasSuffix(a, ", k="+v.PublicKey()) {
		t.Fatalf("authorization %q", a)
	}
	jwt := strings.TrimSuffix(strings.TrimPrefix(a, "vapid t="), ", k="+v.PublicKey())
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatal("jwt parts")
	}
	claimsJSON, _ := b64.DecodeString(parts[1])
	var claims map[string]any
	json.Unmarshal(claimsJSON, &claims)
	if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] == "" {
		t.Errorf("claims %v", claims)
	}
	sig, _ := b64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	pub := &v.key.PublicKey
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("VAPID signature does not verify")
	}

	rt.status = http.StatusGone
	if err := s.Send(context.Background(), sub, payload, time.Hour); !errors.Is(err, ErrGone) {
		t.Errorf("410: %v", err)
	}
}

func TestOnlyKnownPushServices(t *testing.T) {
	for _, ok := range []string{"https://fcm.googleapis.com/fcm/send/x", "https://web.push.apple.com/abc",
		"https://api.push.apple.com/x", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://wns2-par02p.notify.windows.com/w/?token=x"} {
		if err := CheckEndpoint(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://fcm.googleapis.com/x", "https://127.0.0.1/x", "https://evil.example/x",
		"https://fcm.googleapis.com.evil.example/x", "https://notify.windows.com.evil/x", "https://fcm.googleapis.com:8443/x", "https://user@fcm.googleapis.com/x"} {
		if CheckEndpoint(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	sub, _, _ := newDevice(t)
	sub.Keys.Auth = "short"
	if sub.Validate() == nil {
		t.Error("bad auth accepted")
	}
}
