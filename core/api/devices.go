package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Paired devices can manage devices from the app (Settings → Devices), so a
// server on another computer needs its setup page only for the first device.
// A paired device is already the owner (it can set keys and change agents),
// so pairing another one gives it nothing new. The API server answers these
// methods itself: it holds the devices and the pairing codes. Each change is
// logged with the device that made it (never the code).

// DeviceInfo is a paired device as apps see it: never its token or hash.
type DeviceInfo struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	This      bool      `json:"this"` // the device that asked
	// Kind is "login" for a signed-in session (it ends by itself), else "".
	Kind     string    `json:"kind,omitempty"`
	LastUsed time.Time `json:"lastUsed,omitempty"`
}

// ServerMethods are the RPC methods the API server answers itself.
var ServerMethods = []string{"Devices", "NewPairCode", "RemoveDevice"}

// NewPairCodeResult is a new code, with the address other devices use and
// its pairing link when the server knows one.
type NewPairCodeResult struct {
	PairCode
	Address string `json:"address,omitempty"`
	Link    string `json:"link,omitempty"`
}

// MaxOpenPairCodes limits codes made from apps that are waiting at once.
const MaxOpenPairCodes = 5

// serverMethod runs one of ServerMethods; ok is false for other names.
func (s *Server) serverMethod(name string, raw []json.RawMessage, device string) (result any, err error, ok bool) {
	str := func(i int) (string, error) {
		if i >= len(raw) {
			return "", nil
		}
		var v string
		if err := json.Unmarshal(raw[i], &v); err != nil {
			return "", fmt.Errorf("argument %d: %v", i+1, err)
		}
		return strings.TrimSpace(v), nil
	}
	nargs := func(max int) error {
		if len(raw) > max {
			return fmt.Errorf("%s takes at most %d argument(s), got %d", name, max, len(raw))
		}
		return nil
	}
	switch name {
	case "Devices":
		if err := nargs(0); err != nil {
			return nil, err, true
		}
		ds, err := s.Tokens.List()
		if err != nil {
			return nil, err, true
		}
		out := make([]DeviceInfo, 0, len(ds))
		for _, d := range ds {
			out = append(out, DeviceInfo{Name: d.Name, CreatedAt: d.CreatedAt, This: d.Name == device, Kind: d.Kind, LastUsed: d.LastUsed})
		}
		return out, nil, true
	case "NewPairCode":
		if err := nargs(1); err != nil {
			return nil, err, true
		}
		if s.Pairing == nil {
			return nil, errors.New("this server makes pairing codes only on its setup page"), true
		}
		forName, err := str(0)
		if err != nil {
			return nil, err, true
		}
		if len(s.Pairing.Open()) >= MaxOpenPairCodes {
			return nil, fmt.Errorf("%d pairing codes are already waiting; use one or wait until they expire (%d minutes)",
				MaxOpenPairCodes, int(PairCodeTTL/time.Minute)), true
		}
		pc, err := s.Pairing.New(forName)
		if err != nil {
			return nil, err, true
		}
		s.logf("NewPairCode from device %q", device)
		out := NewPairCodeResult{PairCode: pc}
		if s.Address != nil {
			if a := s.Address(); a != "" {
				out.Address, out.Link = a, PairLink(a, pc.Code)
			}
		}
		return out, nil, true
	case "RemoveDevice":
		if err := nargs(1); err != nil {
			return nil, err, true
		}
		target, err := str(0)
		if err != nil {
			return nil, err, true
		}
		if target == "" {
			return nil, errors.New("which device? give its name"), true
		}
		if target == device {
			return nil, errors.New("this is the device you are using; to remove it, use Disconnect in Settings"), true
		}
		if err := s.Tokens.Revoke(target); err != nil {
			return nil, err, true
		}
		s.logf("RemoveDevice %q from device %q", target, device)
		return true, nil, true
	}
	return s.accountMethod(name, raw, device)
}
