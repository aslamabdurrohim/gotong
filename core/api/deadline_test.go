package api

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func shortBodyTimes(t *testing.T) {
	small, big := SmallBodyTime, BigBodyTime
	SmallBodyTime, BigBodyTime = 300*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { SmallBodyTime, BigBodyTime = small, big })
}

// A client that starts a body and stops sending is cut off after the
// deadline, instead of holding the connection.
func TestBodyDeadline_SlowBodyIsCut(t *testing.T) {
	shortBodyTimes(t)
	readErr := make(chan error, 1)
	ts := httptest.NewServer(bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		readErr <- err
	})))
	defer ts.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /v1/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"user")
	select {
	case err := <-readErr:
		if err == nil {
			t.Fatal("the half-sent body was read without an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the body after the deadline")
	}
}

// Once the body is read, the deadline is gone: a slow answer (a long RPC)
// is not cancelled, and the next request on the connection works.
func TestBodyDeadline_SlowAnswerIsKept(t *testing.T) {
	shortBodyTimes(t)
	ts := httptest.NewServer(bodyDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		select {
		case <-time.After(700 * time.Millisecond): // longer than the body deadline
			io.WriteString(w, "done")
		case <-r.Context().Done():
			http.Error(w, "cancelled", 500)
		}
	})))
	defer ts.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	for i := 0; i < 2; i++ { // two requests on one kept-alive connection
		fmt.Fprintf(conn, "POST /v1/rpc/Slow HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\n[]")
		res, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(i, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || string(body) != "done" {
			t.Fatalf("request %d: %d %q", i, res.StatusCode, body)
		}
	}
}
