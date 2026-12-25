package imapwatch

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeIMAP answers like a small IMAP server and records the commands.
func fakeIMAP(t *testing.T, password string, cmds *[]string) func(ctx context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			r := bufio.NewReader(server)
			fmt.Fprint(server, "* OK IMAP ready\r\n")
			h1 := "From: =?UTF-8?Q?Sam_P=C3=A9rez?= <sam@example.com>\r\nSubject: Invoice 42\r\nDate: Thu, 24 Dec 2026 10:00:00 +0700\r\nMessage-ID: <a1@example.com>\r\n\r\n"
			h2 := "From: news@example.com\r\nSubject: Weekly news\r\n\r\n"
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				l = strings.TrimRight(l, "\r\n")
				*cmds = append(*cmds, l)
				tag, rest, _ := strings.Cut(l, " ")
				switch {
				case strings.HasPrefix(rest, "LOGIN"):
					if !strings.Contains(rest, `"`+password+`"`) {
						fmt.Fprintf(server, "%s NO bad login\r\n", tag)
						continue
					}
					fmt.Fprintf(server, "%s OK logged in\r\n", tag)
				case strings.HasPrefix(rest, "EXAMINE"):
					if !strings.Contains(rest, `"INBOX"`) {
						fmt.Fprintf(server, "%s NO no such folder\r\n", tag)
						continue
					}
					fmt.Fprintf(server, "* 2 EXISTS\r\n%s OK [READ-ONLY] done\r\n", tag)
				case strings.HasPrefix(rest, "UID SEARCH"):
					fmt.Fprintf(server, "* SEARCH 7 9\r\n%s OK\r\n", tag)
				case strings.HasPrefix(rest, "UID FETCH"):
					fmt.Fprintf(server, "* 1 FETCH (UID 7 BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)] {%d}\r\n%s)\r\n", len(h1), h1)
					fmt.Fprintf(server, "* 2 FETCH (UID 9 BODY[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)] {%d}\r\n%s)\r\n", len(h2), h2)
					fmt.Fprintf(server, "%s OK fetched\r\n", tag)
				case strings.HasPrefix(rest, "LOGOUT"):
					fmt.Fprintf(server, "* BYE\r\n%s OK\r\n", tag)
					return
				default:
					fmt.Fprintf(server, "%s BAD unknown\r\n", tag)
				}
			}
		}()
		return client, nil
	}
}

func TestRecent(t *testing.T) {
	var cmds []string
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := Recent(ctx, Account{Host: "mail.test", User: "me@example.com", Password: `p"w\d`, Dial: fakeIMAP(t, `p\"w\\d`, &cmds)}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id":"\u003ca1@example.com\u003e"`, `"from":"Sam Pérez \u003csam@example.com\u003e"`, `"subject":"Invoice 42"`, `"id":"uid:9"`, `"subject":"Weekly news"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	all := strings.Join(cmds, "\n")
	// Read-only: EXAMINE, BODY.PEEK, and never STORE or a body.
	if !strings.Contains(all, `EXAMINE "INBOX"`) || !strings.Contains(all, "BODY.PEEK[HEADER.FIELDS") || strings.Contains(all, "STORE") ||
		!strings.Contains(all, "UID SEARCH SINCE 11-Dec-2026") || !strings.Contains(all, "UID FETCH 7,9") {
		t.Errorf("commands = %s", all)
	}

	if _, err := Recent(ctx, Account{Host: "mail.test", User: "me", Password: "wrong", Dial: fakeIMAP(t, "right", new([]string))}, now); err == nil || !strings.Contains(err.Error(), "refused the login") {
		t.Errorf("bad login: %v", err)
	}
	if _, err := Recent(ctx, Account{Host: "mail.test", User: "me", Password: "right", Folder: "Nope", Dial: fakeIMAP(t, "right", new([]string))}, now); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Errorf("bad folder: %v", err)
	}
	if _, err := Recent(ctx, Account{Host: "mail.test", User: "me\r\nA LOGOUT", Password: "x", Dial: fakeIMAP(t, "x", new([]string))}, now); err == nil {
		t.Error("a line break in the user name passed")
	}
}
