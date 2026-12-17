package store

// AuditEntry is one git request: who (token), what (repo and service), from where, and the HTTP status.
type AuditEntry struct {
	At                         int64
	TokenID, WS, Repo, Service string
	IP                         string
	Status                     int
}

// Audit records a request. Errors are ignored: a full disk must not block git traffic.
func (s *Store) Audit(e AuditEntry) {
	s.db.Exec(`INSERT INTO audit(at,token_id,ws,repo,service,ip,status) VALUES(?,?,?,?,?,?,?)`,
		Now(), e.TokenID, e.WS, e.Repo, e.Service, e.IP, e.Status)
}

// AuditLog returns the latest n entries, newest first.
func (s *Store) AuditLog(n int) ([]AuditEntry, error) {
	rows, err := s.db.Query(`SELECT at,token_id,ws,repo,service,ip,status FROM audit ORDER BY id DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.At, &e.TokenID, &e.WS, &e.Repo, &e.Service, &e.IP, &e.Status); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
