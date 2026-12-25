// Package imapwatch reads the newest mail headers of one mailbox folder
// over IMAP, for a watcher. It only reads: the folder is opened with
// EXAMINE (read-only) and headers are fetched with BODY.PEEK, so nothing is
// marked as read. Only From, Subject, Date and Message-ID are fetched, never
// a message body.
package imapwatch

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Account is where to read.
type Account struct {
	Host     string
	Port     int // 993 when 0
	User     string
	Password string
	Folder   string // INBOX when ""
	// Dial is for tests (a plain connection); nil = TLS to Host:Port.
	Dial func(ctx context.Context) (net.Conn, error)
}

// Mail is one message's headers.
type Mail struct {
	ID      string `json:"id"` // Message-ID, or "uid:<n>"
	From    string `json:"from"`
	Subject string `json:"subject"`
	Date    string `json:"date,omitempty"`
}

// MaxMails is how many of the newest messages are read.
const MaxMails = 50

// Days: only messages from the last this many days are looked at.
const Days = 14

// Recent returns the newest messages' headers (newest last) as a JSON list.
func Recent(ctx context.Context, a Account, now time.Time) (string, error) {
	if a.Port == 0 {
		a.Port = 993
	}
	if a.Folder == "" {
		a.Folder = "INBOX"
	}
	if strings.ContainsAny(a.User+a.Password+a.Folder, "\r\n\x00") {
		return "", errors.New("the user name, password or folder has a line break")
	}
	conn, err := dial(ctx, a)
	if err != nil {
		return "", fmt.Errorf("connect to %s: %w", a.Host, err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	}
	c := &client{r: bufio.NewReaderSize(conn, 64<<10), w: conn}
	if line, _, err := c.readLine(); err != nil || !strings.HasPrefix(line, "* OK") {
		return "", fmt.Errorf("%s didn't greet like an IMAP server", a.Host)
	}
	if _, err := c.cmd("LOGIN " + quote(a.User) + " " + quote(a.Password)); err != nil {
		return "", errors.New("the mail server refused the login (check the user name and the app password)")
	}
	if _, err := c.cmd("EXAMINE " + quote(a.Folder)); err != nil {
		return "", fmt.Errorf("no folder %q: %v", a.Folder, err)
	}
	since := now.AddDate(0, 0, -Days).Format("2-Jan-2006")
	lines, err := c.cmd("UID SEARCH SINCE " + since)
	if err != nil {
		return "", err
	}
	var uids []int
	for _, l := range lines {
		if strings.HasPrefix(l.text, "* SEARCH") {
			for _, f := range strings.Fields(strings.TrimPrefix(l.text, "* SEARCH")) {
				if n, err := strconv.Atoi(f); err == nil {
					uids = append(uids, n)
				}
			}
		}
	}
	if len(uids) > MaxMails {
		uids = uids[len(uids)-MaxMails:]
	}
	out := []Mail{}
	if len(uids) > 0 {
		set := make([]string, len(uids))
		for i, u := range uids {
			set[i] = strconv.Itoa(u)
		}
		lines, err = c.cmd("UID FETCH " + strings.Join(set, ",") + " (UID BODY.PEEK[HEADER.FIELDS (FROM SUBJECT DATE MESSAGE-ID)])")
		if err != nil {
			return "", err
		}
		for _, l := range lines {
			if l.literal == "" {
				continue
			}
			out = append(out, parseHeaders(l.text, l.literal))
		}
	}
	_, _ = c.cmd("LOGOUT")
	b, err := json.Marshal(out)
	return string(b), err
}

func dial(ctx context.Context, a Account) (net.Conn, error) {
	if a.Dial != nil {
		return a.Dial(ctx)
	}
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 20 * time.Second}, Config: &tls.Config{ServerName: a.Host, MinVersion: tls.VersionTLS12}}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(a.Host, strconv.Itoa(a.Port)))
}

var uidRE = regexp.MustCompile(`UID (\d+)`)

func parseHeaders(fetchLine, raw string) Mail {
	m := Mail{}
	if u := uidRE.FindStringSubmatch(fetchLine); u != nil {
		m.ID = "uid:" + u[1]
	}
	msg, err := mail.ReadMessage(strings.NewReader(strings.TrimRight(raw, "\r\n") + "\r\n\r\n"))
	if err != nil {
		return m
	}
	dec := new(mime.WordDecoder)
	word := func(s string) string {
		if d, err := dec.DecodeHeader(s); err == nil {
			s = d
		}
		return strings.Join(strings.Fields(s), " ")
	}
	if id := strings.TrimSpace(msg.Header.Get("Message-Id")); id != "" {
		m.ID = id
	}
	m.From, m.Subject, m.Date = word(msg.Header.Get("From")), word(msg.Header.Get("Subject")), strings.TrimSpace(msg.Header.Get("Date"))
	return m
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

type client struct {
	r   *bufio.Reader
	w   io.Writer
	tag int
}

// line is one response line; literal holds a {n} literal's bytes.
type line struct {
	text, literal string
}

// readLine reads one line, and the literal it ends with, if any.
func (c *client) readLine() (string, string, error) {
	s, err := c.r.ReadString('\n')
	if err != nil {
		return "", "", err
	}
	s = strings.TrimRight(s, "\r\n")
	if i := strings.LastIndex(s, "{"); i >= 0 && strings.HasSuffix(s, "}") {
		n, err := strconv.Atoi(s[i+1 : len(s)-1])
		if err == nil && n >= 0 && n <= 1<<20 {
			buf := make([]byte, n)
			if _, err := io.ReadFull(c.r, buf); err != nil {
				return "", "", err
			}
			rest, err := c.r.ReadString('\n') // the end of the response (")")
			if err != nil {
				return "", "", err
			}
			return s + strings.TrimRight(rest, "\r\n"), string(buf), nil
		}
	}
	return s, "", nil
}

// cmd sends one command and reads until its tagged answer.
func (c *client) cmd(command string) ([]line, error) {
	c.tag++
	tag := "g" + strconv.Itoa(c.tag)
	if _, err := io.WriteString(c.w, tag+" "+command+"\r\n"); err != nil {
		return nil, err
	}
	var out []line
	for {
		text, lit, err := c.readLine()
		if err != nil {
			return out, err
		}
		if strings.HasPrefix(text, tag+" ") {
			status := strings.TrimPrefix(text, tag+" ")
			if strings.HasPrefix(status, "OK") {
				return out, nil
			}
			return out, errors.New(strings.TrimSpace(status))
		}
		out = append(out, line{text: text, literal: lit})
	}
}
