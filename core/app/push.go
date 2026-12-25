package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/push"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// Push notifications for the web app (phones): when an agent asks @you
// and, if the device wants it, when an agent finishes a reply. Devices
// subscribe from Settings → Notifications; the list is kept in push.json
// (mode 600) and the server's VAPID key in vapid.json.

// PushDevice is one browser or phone that gets notifications.
type PushDevice struct {
	Sub     push.Subscription `json:"sub"`
	Name    string            `json:"name"`
	Asks    bool              `json:"asks"`    // when an agent asks @you
	Replies bool              `json:"replies"` // when an agent finishes a reply
	Added   time.Time         `json:"added"`
}

// PushStatus is what Settings → Notifications shows for one device.
type PushStatus struct {
	PublicKey  string `json:"publicKey"`  // the browser's applicationServerKey
	Subscribed bool   `json:"subscribed"` // this endpoint gets notifications
	Asks       bool   `json:"asks"`
	Replies    bool   `json:"replies"`
	Devices    int    `json:"devices"` // all devices that get notifications
}

type pushState struct {
	dir string

	mu      sync.Mutex
	sender  *push.Sender
	devices []PushDevice
	loaded  bool
	asks    map[string]bool                                               // asks already notified
	keys    map[string]pushKey                                            // approval buttons' one-time keys
	send    func(ctx context.Context, d PushDevice, payload []byte) error // tests replace it
}

func newPushState(dir string) *pushState {
	return &pushState{dir: dir, asks: map[string]bool{}}
}

// load reads the key and device list once (caller holds p.mu).
func (p *pushState) load() error {
	if p.loaded {
		return nil
	}
	v, err := push.LoadOrCreateVAPID(filepath.Join(p.dir, "vapid.json"))
	if err != nil {
		return err
	}
	p.sender = &push.Sender{VAPID: v}
	if data, err := os.ReadFile(filepath.Join(p.dir, "push.json")); err == nil {
		if err := json.Unmarshal(data, &p.devices); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	p.loaded = true
	return nil
}

func (p *pushState) save() error {
	data, err := json.MarshalIndent(p.devices, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.dir, "push.json"), data, 0o600)
}

func (p *pushState) status(endpoint string) (PushStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.load(); err != nil {
		return PushStatus{}, err
	}
	st := PushStatus{PublicKey: p.sender.VAPID.PublicKey(), Devices: len(p.devices)}
	for _, d := range p.devices {
		if d.Sub.Endpoint == endpoint {
			st.Subscribed, st.Asks, st.Replies = true, d.Asks, d.Replies
		}
	}
	return st, nil
}

// PushStatus says whether the device with this push endpoint gets
// notifications ("" = not subscribed yet), with the server's public key.
func (a *App) PushStatus(endpoint string) (PushStatus, error) {
	return a.push.status(endpoint)
}

// PushSubscribe adds (or updates) a device.
func (a *App) PushSubscribe(sub push.Subscription, name string, asks, replies bool) (PushStatus, error) {
	if err := sub.Validate(); err != nil {
		return PushStatus{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Phone"
	}
	if len(name) > 60 {
		name = name[:60]
	}
	p := a.push
	p.mu.Lock()
	if err := p.load(); err != nil {
		p.mu.Unlock()
		return PushStatus{}, err
	}
	d := PushDevice{Sub: sub, Name: name, Asks: asks, Replies: replies, Added: time.Now()}
	replaced := false
	for i := range p.devices {
		if p.devices[i].Sub.Endpoint == sub.Endpoint {
			d.Added = p.devices[i].Added
			p.devices[i], replaced = d, true
		}
	}
	if !replaced {
		if len(p.devices) >= 20 {
			p.mu.Unlock()
			return PushStatus{}, errors.New("at most 20 devices can get notifications; turn some off first")
		}
		p.devices = append(p.devices, d)
	}
	err := p.save()
	p.mu.Unlock()
	if err != nil {
		return PushStatus{}, err
	}
	return a.push.status(sub.Endpoint)
}

// PushUnsubscribe stops notifications for the device with this endpoint.
func (a *App) PushUnsubscribe(endpoint string) error {
	p := a.push
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.load(); err != nil {
		return err
	}
	p.remove(endpoint)
	return p.save()
}

// remove drops a device (caller holds p.mu).
func (p *pushState) remove(endpoint string) {
	keep := p.devices[:0]
	for _, d := range p.devices {
		if d.Sub.Endpoint != endpoint {
			keep = append(keep, d)
		}
	}
	p.devices = keep
}

// PushTest sends a test notification to one device.
func (a *App) PushTest(endpoint string) error {
	p := a.push
	p.mu.Lock()
	if err := p.load(); err != nil {
		p.mu.Unlock()
		return err
	}
	var dev *PushDevice
	for i := range p.devices {
		if p.devices[i].Sub.Endpoint == endpoint {
			d := p.devices[i]
			dev = &d
		}
	}
	p.mu.Unlock()
	if dev == nil {
		return errors.New("this device doesn't get notifications yet; turn them on first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := p.deliver(ctx, *dev, notification{Title: "Gotong", Body: "Notifications work on this device.", Tag: "test"})
	if errors.Is(err, push.ErrGone) {
		return errors.New("the device no longer accepts notifications; turn them on again")
	}
	return err
}

// notification is the JSON the service worker shows (see sw.js).
type notification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag,omitempty"` // a newer one with the same tag replaces it
	URL   string `json:"url,omitempty"` // opened on tap
	// An approval card: its buttons and the one-time key they send back.
	Actions []pushAction `json:"actions,omitempty"`
	Decide  *pushDecide  `json:"decide,omitempty"`
	Silent  bool         `json:"silent,omitempty"` // replaces an older one without a sound
}

func (p *pushState) deliver(ctx context.Context, d PushDevice, n notification) error {
	payload, _ := json.Marshal(n)
	var err error
	if p.send != nil {
		err = p.send(ctx, d, payload)
	} else {
		err = p.sender.Send(ctx, d.Sub, payload, 24*time.Hour)
	}
	if errors.Is(err, push.ErrGone) {
		p.mu.Lock()
		p.remove(d.Sub.Endpoint)
		_ = p.save()
		p.mu.Unlock()
	}
	return err
}

// notify sends n to every device that wants this kind, in the background.
func (p *pushState) notify(kind string, n notification) {
	p.mu.Lock()
	if err := p.load(); err != nil || len(p.devices) == 0 {
		p.mu.Unlock()
		return
	}
	var targets []PushDevice
	for _, d := range p.devices {
		if (kind == "asks" && d.Asks) || (kind == "replies" && d.Replies) {
			targets = append(targets, d)
		}
	}
	p.mu.Unlock()
	for _, d := range targets {
		go func(d PushDevice) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = p.deliver(ctx, d, n) // best effort; gone devices are dropped
		}(d)
	}
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// pushEmitter passes every event on, and turns new @you asks and finished
// agent replies into notifications.
func (a *App) pushEmitter(next service.Emitter) service.Emitter {
	return service.EmitterFunc(func(ev string, data any) {
		next.Emit(ev, data)
		switch ev {
		case service.EvAsks:
			asks, _ := data.([]store.Ask)
			a.push.mu.Lock()
			var fresh []store.Ask
			open := map[string]bool{}
			for _, k := range asks {
				open[k.ID] = true
				if !a.push.asks[k.ID] {
					a.push.asks[k.ID] = true
					fresh = append(fresh, k)
				}
			}
			for id := range a.push.asks { // forget closed ones
				if !open[id] {
					delete(a.push.asks, id)
				}
			}
			a.push.mu.Unlock()
			for _, k := range fresh {
				if a.view.watching(k.ChannelID) {
					continue // you're looking at it
				}
				title := "@" + k.Agent + " needs you"
				if k.Agent == service.ReminderAgent {
					title = "Reminder"
				}
				a.push.notify("asks", notification{
					Title: title + a.channelSuffix(k.ChannelID),
					Body:  shorten(strings.ReplaceAll(k.Text, "@you", ""), 180),
					Tag:   "ask-" + k.ID, URL: "/",
				})
			}
		case service.EvWatchTell:
			if w, ok := data.(service.WatchTold); ok && !a.view.watching(w.ChannelID) {
				a.push.notify("asks", notification{
					Title: fmt.Sprintf("%s: %d new%s", w.Routine, w.Count, a.channelSuffix(w.ChannelID)),
					Body:  shorten(w.First, 180), Tag: "watch-" + w.Routine, URL: "/",
				})
			}
		case service.EvSpendAlert:
			if sa, ok := data.(service.SpendAlert); ok {
				a.push.notify("asks", notification{
					Title: fmt.Sprintf("Spending: %d%% of your monthly limit", sa.Percent),
					Body:  fmt.Sprintf("$%.2f of $%.2f this month.", sa.SpentUSD, sa.CapUSD),
					Tag:   "spend", URL: "/",
				})
			}
		case service.EvApproval:
			if r, ok := data.(service.ApprovalRequest); ok {
				a.approvalAsked(r)
			}
		case service.EvApprovalDone:
			if d, ok := data.(service.ApprovalDone); ok {
				a.approvalDone(d)
			}
		case service.EvRunEnd:
			end, _ := data.(service.RunEnd)
			if end.Status != "done" || end.Message == nil || end.Message.AuthorType != "agent" {
				return
			}
			m := end.Message
			if a.view.watching(m.ChannelID) {
				return // you're looking at it
			}
			a.push.notify("replies", notification{
				Title: "@" + m.Author + " replied" + a.channelSuffix(m.ChannelID),
				Body:  shorten(m.Text, 180),
				Tag:   "reply-" + m.ChannelID, URL: "/",
			})
		}
	})
}

func (a *App) channelSuffix(channelID string) string {
	if a.Service == nil {
		return ""
	}
	chans, _ := a.Service.Channels()
	for _, c := range chans {
		if c.ID == channelID {
			if c.Kind == store.KindDM {
				return " (direct message)"
			}
			return " in #" + c.Name
		}
	}
	return ""
}
