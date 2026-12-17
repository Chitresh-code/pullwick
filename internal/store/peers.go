package store

import "strings"

// Peer is another of your machines. Token is a peer token that machine issued with `pullwick pair`.
// shortcut: token stored in plain text in the 0600 database; move to the OS keychain if machines are shared.
type Peer struct{ Name, URL, Token string }

func (s *Store) PutPeer(p Peer) error {
	_, err := s.db.Exec(`INSERT INTO peers(name,url,token) VALUES(?,?,?) ON CONFLICT(name) DO UPDATE SET url=excluded.url, token=excluded.token`,
		p.Name, strings.TrimRight(p.URL, "/"), p.Token)
	return err
}

func (s *Store) DeletePeer(name string) error {
	_, err := s.db.Exec(`DELETE FROM peers WHERE name=?`, name)
	return err
}

func (s *Store) Peers() ([]Peer, error) {
	rows, err := s.db.Query(`SELECT name,url,token FROM peers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Peer
	for rows.Next() {
		var p Peer
		if err := rows.Scan(&p.Name, &p.URL, &p.Token); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
