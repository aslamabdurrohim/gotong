// Package telegram links Gotong agents to Telegram bots: each agent can
// have its own bot, and your private chat with that bot is the agent's
// direct message in Gotong.
//
// The server asks Telegram for new messages itself (long polling with
// getUpdates), so it needs no public address or open port.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultAPI is Telegram's Bot API. Tests point a Client at a fake.
const DefaultAPI = "https://api.telegram.org"

// MaxDownload is the largest file a bot may download from Telegram.
const MaxDownload = 20 << 20

// Client calls the Bot API for one bot. The token is part of every URL,
// so errors never include URLs (see redact).
type Client struct {
	Token   string
	BaseURL string // DefaultAPI when empty
	HTTP    *http.Client
}

// User is a Telegram account.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username,omitempty"`
}

// Name is how to show the account: @username, or the first name.
func (u User) Name() string {
	if u.Username != "" {
		return "@" + u.Username
	}
	return u.FirstName
}

// Chat is a private chat, group or channel.
type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"` // "private", "group", "supergroup", "channel"
	Title string `json:"title,omitempty"`
}

// PhotoSize is one size of a photo.
type PhotoSize struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size,omitempty"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// Document is a file sent as a file.
type Document struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	FileSize int64  `json:"file_size,omitempty"`
}

// Voice is a voice note (Telegram records them as OGG/Opus).
type Voice struct {
	FileID   string `json:"file_id"`
	Duration int    `json:"duration,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	FileSize int64  `json:"file_size,omitempty"`
}

// Message is a Telegram message.
type Message struct {
	MessageID int         `json:"message_id"`
	From      *User       `json:"from,omitempty"`
	Chat      Chat        `json:"chat"`
	Date      int64       `json:"date"`
	Text      string      `json:"text,omitempty"`
	Caption   string      `json:"caption,omitempty"`
	ReplyTo   *Message    `json:"reply_to_message,omitempty"`
	Photo     []PhotoSize `json:"photo,omitempty"`
	Document  *Document   `json:"document,omitempty"`
	Voice     *Voice      `json:"voice,omitempty"`
	// MigrateTo: the group became a supergroup with this new chat ID.
	MigrateTo int64 `json:"migrate_to_chat_id,omitempty"`
}

// CallbackQuery is a tap on an inline button.
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data,omitempty"`
}

// Update is one event from getUpdates.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message,omitempty"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
}

// Button is an inline keyboard button that sends Data back when tapped.
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// Keyboard is an inline keyboard: rows of buttons.
type Keyboard struct {
	Rows [][]Button `json:"inline_keyboard"`
}

// Send is a sendMessage request. Text is HTML (see ToHTML).
type Send struct {
	ChatID   int64
	Text     string
	ReplyTo  int // a message ID: the reply is shown under it
	Keyboard *Keyboard
}

// APIError is an error answer from Telegram.
type APIError struct {
	Code        int
	Description string
	RetryAfter  int // seconds, for 429
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram: %s (%d)", e.Description, e.Code)
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 75 * time.Second} // getUpdates waits up to 50 s
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultAPI
}

// redact removes the token from an error, so it never reaches a log or
// the app (Go's HTTP errors include the URL, and the URL has the token).
func (c *Client) redact(err error) error {
	if err == nil || c.Token == "" || !strings.Contains(err.Error(), c.Token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.Token, "<token>"))
}

// Call calls a Bot API method with JSON params and decodes the result.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.post(ctx, method, "application/json", bytes.NewReader(body), out)
}

// SendVoice sends Ogg/Opus audio as a voice message.
func (c *Client) SendVoice(ctx context.Context, chatID int64, ogg []byte, replyTo int) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if replyTo != 0 {
		rp, _ := json.Marshal(map[string]any{"message_id": replyTo, "allow_sending_without_reply": true})
		_ = mw.WriteField("reply_parameters", string(rp))
	}
	fw, err := mw.CreateFormFile("voice", "reply.ogg")
	if err != nil {
		return err
	}
	if _, err := fw.Write(ogg); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	return c.post(ctx, "sendVoice", mw.FormDataContentType(), &buf, nil)
}

func (c *Client) post(ctx context.Context, method, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/bot"+c.Token+"/"+method, body)
	if err != nil {
		return c.redact(err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := c.http().Do(req)
	if err != nil {
		return c.redact(err)
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Code        int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&r); err != nil {
		return fmt.Errorf("telegram: unreadable answer (HTTP %d)", resp.StatusCode)
	}
	if !r.OK {
		if r.Code == 0 {
			r.Code = resp.StatusCode
		}
		return &APIError{Code: r.Code, Description: r.Description, RetryAfter: r.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// GetMe returns the bot's own account; it also checks the token.
func (c *Client) GetMe(ctx context.Context) (User, error) {
	var u User
	err := c.Call(ctx, "getMe", struct{}{}, &u)
	return u, err
}

// DeleteWebhook turns off a webhook, so getUpdates works.
func (c *Client) DeleteWebhook(ctx context.Context) error {
	return c.Call(ctx, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
}

// GetUpdates waits up to timeout seconds for updates after offset.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeout int) ([]Update, error) {
	var u []Update
	err := c.Call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "callback_query"},
	}, &u)
	return u, err
}

// SendMessage sends HTML text. When Telegram can't read the HTML, it
// sends the text again as plain text, so a reply is never lost.
func (c *Client) SendMessage(ctx context.Context, s Send) (Message, error) {
	p := map[string]any{"chat_id": s.ChatID, "text": s.Text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true}}
	if s.ReplyTo != 0 {
		p["reply_parameters"] = map[string]any{"message_id": s.ReplyTo, "allow_sending_without_reply": true}
	}
	if s.Keyboard != nil {
		p["reply_markup"] = s.Keyboard
	}
	var m Message
	err := c.Call(ctx, "sendMessage", p, &m)
	var api *APIError
	if errors.As(err, &api) && api.Code == 400 && strings.Contains(api.Description, "parse entities") {
		delete(p, "parse_mode")
		p["text"] = StripHTML(s.Text)
		err = c.Call(ctx, "sendMessage", p, &m)
	}
	return m, err
}

// EditText changes a message's text and removes its buttons.
func (c *Client) EditText(ctx context.Context, chatID int64, messageID int, html string) error {
	return c.Call(ctx, "editMessageText", map[string]any{
		"chat_id": chatID, "message_id": messageID, "text": html, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}, nil)
}

// AnswerCallback stops the spinner on a tapped button, with a short note.
func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.Call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

// Typing shows "typing…" in the chat for a few seconds.
func (c *Client) Typing(ctx context.Context, chatID int64) error {
	return c.Call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
}

// Download fetches a file by its file_id, up to MaxDownload bytes.
func (c *Client) Download(ctx context.Context, fileID string) ([]byte, error) {
	var f struct {
		FilePath string `json:"file_path"`
		FileSize int64  `json:"file_size"`
	}
	if err := c.Call(ctx, "getFile", map[string]any{"file_id": fileID}, &f); err != nil {
		return nil, err
	}
	if f.FileSize > MaxDownload {
		return nil, errors.New("the file is bigger than 20 MB, the most a Telegram bot can download")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/file/bot"+c.Token+"/"+f.FilePath, nil)
	if err != nil {
		return nil, c.redact(err)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, c.redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram: the file download failed (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, c.redact(err)
	}
	if len(data) > MaxDownload {
		return nil, errors.New("the file is bigger than 20 MB, the most a Telegram bot can download")
	}
	return data, nil
}
