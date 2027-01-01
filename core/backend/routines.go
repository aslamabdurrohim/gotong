// RPC methods for scheduled tasks ("routines" in code) and watchers.

package backend

import (
	"github.com/aslamabdurrohim/gotong/core/service"
)

// Routines lists scheduled routines.
func (c *Backend) Routines() ([]service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Routines()
}

// SaveRoutine creates (empty ID) or updates a routine.
func (c *Backend) SaveRoutine(r service.Routine) (service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return r, err
	}
	return s.SaveRoutine(r)
}

// DeleteRoutine removes a routine.
func (c *Backend) DeleteRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteRoutine(id)
}

// RunRoutine runs a routine now.
func (c *Backend) RunRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.RunRoutine(id)
}

// NewRoutineLink makes a new trigger link token for a routine (an older
// one stops working). The token is shown only now.
func (c *Backend) NewRoutineLink(id string) (string, error) {
	svc, err := c.Svc()
	if err != nil {
		return "", err
	}
	return svc.NewRoutineLink(id)
}

// RemoveRoutineLink turns a routine's trigger link off.
func (c *Backend) RemoveRoutineLink(id string) error {
	svc, err := c.Svc()
	if err != nil {
		return err
	}
	return svc.RemoveRoutineLink(id)
}

// CheckWatch runs a watcher's check now and shows what it finds, without
// waking an agent or remembering anything (Check now). routineID
// (optional) compares with what that saved watcher has seen.
func (c *Backend) CheckWatch(w service.Watch, routineID string) (service.WatchPreview, error) {
	s, err := c.svc()
	if err != nil {
		return service.WatchPreview{}, err
	}
	return s.CheckWatch(w, routineID)
}

// SetWatchMailPassword keeps an email watcher's password in the server's
// secrets store ("" removes it). It is never sent back.
func (c *Backend) SetWatchMailPassword(host, user, password string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.SetWatchMailPassword(host, user, password)
}

// HasWatchMailPassword says whether an email watcher's password is saved.
func (c *Backend) HasWatchMailPassword(host, user string) (bool, error) {
	a, err := c.appCore()
	if err != nil {
		return false, err
	}
	return a.HasWatchMailPassword(host, user), nil
}
