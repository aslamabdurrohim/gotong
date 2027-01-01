package api

import (
	"io"
	"net/http"
	"strings"
	"time"
)

// How long a client may take to send a request body. A slow client (or
// one that stops half-way on purpose) would otherwise hold a connection
// open for as long as it likes; on the internet that adds up. RPC and MCP
// bodies can carry files (up to MaxRPCBody), so they get longer.
var (
	SmallBodyTime = 30 * time.Second
	BigBodyTime   = 5 * time.Minute
)

// bodyDeadline sets a read deadline while a request body arrives, per
// route: small requests (sign-in, pairing, webhooks) get SmallBodyTime,
// uploads through RPC and MCP get BigBodyTime. One server-wide ReadTimeout
// would have to be as long as the biggest upload for every request. The
// deadline is lifted once the body is read, so a long answer is never cut.
func bodyDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No body (a GET like the event stream, an empty POST): nothing
		// to wait for.
		if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}
		d := SmallBodyTime
		if strings.HasPrefix(r.URL.Path, "/v1/rpc/") || r.URL.Path == "/v1/mcp" {
			d = BigBodyTime
		}
		rc := http.NewResponseController(w)
		if err := rc.SetReadDeadline(time.Now().Add(d)); err == nil {
			r.Body = &deadlineBody{ReadCloser: r.Body, rc: rc}
		}
		next.ServeHTTP(w, r)
	})
}

// deadlineBody lifts the read deadline when the body ends (or fails).
type deadlineBody struct {
	io.ReadCloser
	rc   *http.ResponseController
	done bool
}

func (b *deadlineBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !b.done {
		b.done = true
		_ = b.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}
