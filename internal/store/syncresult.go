package store

import (
	"strconv"
	"strings"
)

// SetSyncResult records that a full sync of ws/name finished now, with its error (nil on success).
// Kept in settings, which is never replicated, so each machine reports its own syncs.
func (s *Store) SetSyncResult(ws, name string, syncErr error) error {
	msg := ""
	if syncErr != nil {
		msg = syncErr.Error()
	}
	return s.Set("sync:"+ws+"/"+name, strconv.FormatInt(Now(), 10)+" "+msg)
}

// SyncResult returns when ws/name last fully synced (0 if never) and that sync's error message ("" if it succeeded).
func (s *Store) SyncResult(ws, name string) (at int64, errMsg string) {
	t, msg, _ := strings.Cut(s.Get("sync:"+ws+"/"+name), " ")
	at, _ = strconv.ParseInt(t, 10, 64)
	return at, msg
}
