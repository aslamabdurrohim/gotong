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
	// DBSize is the database's size now (with its write-ahead log), and
	// BackupsSize all backups together, in bytes. 0 from older servers.
	DBSize      int64 `json:"db_size,omitempty"`
	BackupsSize int64 `json:"backups_size,omitempty"`
}

// Backuper makes, lists and reads the server's database backups.
type Backuper interface {
	Now() (Backup, error)
	List() (Backups, error)
	// Read returns up to max bytes of the backup named name (one from List),
	// starting at offset, and the file's size.
	Read(name string, offset int64, max int) ([]byte, int64, error)
}

// BackupChunk is a piece of a backup file (Data is base64 in JSON).
type BackupChunk struct {
	Data   []byte `json:"data"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"` // the whole file
}

// BackupChunkSize is the most ReadBackup returns at once.
const BackupChunkSize = 2 << 20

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

// ReadBackup returns a piece of a backup, so a device can download it
// (Settings → Backups → Download): call it with offset 0, then with
// offset+len(data) until offset reaches size.
func (c *Backend) ReadBackup(name string, offset int64) (BackupChunk, error) {
	if c.Backups == nil {
		return BackupChunk{}, errNoBackups
	}
	data, size, err := c.Backups.Read(name, offset, BackupChunkSize)
	if err != nil {
		return BackupChunk{}, err
	}
	return BackupChunk{Data: data, Offset: offset, Size: size}, nil
}
