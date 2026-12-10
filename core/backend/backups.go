package backend

import (
	"errors"
	"time"
)

// Backup is one copy of the database on the server.
type Backup struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	At   time.Time `json:"at"`
}

// Backups is what the Settings page shows.
type Backups struct {
	Folder string   `json:"folder"` // where they are, on the server
	Keep   int      `json:"keep"`   // how many are kept (0 = all)
	List   []Backup `json:"list"`   // newest first
}

// Backuper makes and lists the server's database backups.
type Backuper interface {
	Now() (Backup, error)
	List() (Backups, error)
}

var errNoBackups = errors.New("this server can't make backups from the app; run 'gotong-server backup' on the server")

// BackupNow makes a backup of the database right away, next to the daily
// ones (on the server, not on this device).
func (c *Backend) BackupNow() (Backup, error) {
	if c.Backups == nil {
		return Backup{}, errNoBackups
	}
	return c.Backups.Now()
}

// ListBackups returns the server's backups, newest first.
func (c *Backend) ListBackups() (Backups, error) {
	if c.Backups == nil {
		return Backups{}, errNoBackups
	}
	return c.Backups.List()
}
