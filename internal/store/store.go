// Package store keeps all agent state in one SQLite file on the local machine.
package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, no cgo
)

const schema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS repos (
  ws TEXT NOT NULL, name TEXT NOT NULL,
  work_path TEXT NOT NULL DEFAULT '',   -- local working repo; empty = created empty, or received from a peer
  branches TEXT NOT NULL DEFAULT '',    -- comma-separated branch patterns copied from work_path
  deleted INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (ws, name));
CREATE TABLE IF NOT EXISTS tokens (
  id TEXT PRIMARY KEY, hash TEXT NOT NULL UNIQUE,
  ws TEXT NOT NULL,                     -- workspace, or '*' for all
  can_write INTEGER NOT NULL DEFAULT 0,
  peer INTEGER NOT NULL DEFAULT 0,      -- peer tokens may read /_pullwick/state
  note TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL DEFAULT 0,
  revoked INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS peers (name TEXT PRIMARY KEY, url TEXT NOT NULL, token TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, token_id TEXT NOT NULL,
  ws TEXT NOT NULL, repo TEXT NOT NULL, service TEXT NOT NULL, ip TEXT NOT NULL, status INTEGER NOT NULL);
`

// Setting keys.
const (
	KeyMachine    = "machine"    // this device's name, e.g. laptop
	KeyHost       = "host"       // public hostname clients use
	KeyPeerHost   = "peer_host"  // hostname of this machine only, used by peers
	KeyListen     = "listen"     // local listen address
	KeyTunnel     = "tunnel"     // "1" once Cloudflare tunnels are set up
	KeyAutoUpdate = "autoupdate" // "off" keeps the installed version; anything else updates automatically
)

// Store is the agent's SQLite database plus its data directory.
type Store struct {
	db  *sql.DB
	dir string
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// ValidName guards every workspace, repo and machine name that becomes a path or URL segment.
func ValidName(s string) bool {
	return nameRe.MatchString(s) && !strings.Contains(s, "..") && !strings.HasSuffix(s, ".git")
}

// DefaultDir is $PULLWICK_HOME, or ~/.pullwick.
func DefaultDir() string {
	if d := os.Getenv("PULLWICK_HOME"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".pullwick")
}

// Open creates the data directory and database if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "repos"), 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "pullwick.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	// Added in 1.4. SQLite has no ADD COLUMN IF NOT EXISTS.
	if _, err := db.Exec(`ALTER TABLE repos ADD COLUMN protected TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil { // holds peer tokens
		db.Close()
		return nil, err
	}
	return &Store{db: db, dir: dir}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Dir is the data directory.
func (s *Store) Dir() string { return s.dir }

// MirrorPath is the bare repo pullwick serves for ws/name.
func (s *Store) MirrorPath(ws, name string) string {
	return filepath.Join(s.dir, "repos", ws, name+".git")
}

// Now is the clock used for all timestamps, in Unix seconds.
func Now() int64 { return time.Now().Unix() }

// Get returns a setting, or "" if unset.
func (s *Store) Get(key string) string {
	var v string
	s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	return v
}

func (s *Store) Set(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
