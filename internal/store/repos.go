package store

// Repo is a shared repository. WorkPath and Branches are local to this machine and never sent to peers.
type Repo struct {
	WS       string `json:"ws"`
	Name     string `json:"name"`
	WorkPath string `json:"-"`
	Branches string `json:"-"`
	// Protected lists branch patterns that refuse force push and delete; empty protects every branch.
	Protected string `json:"protected,omitempty"`
	Deleted   bool   `json:"deleted"`
	UpdatedAt int64  `json:"updated_at"`
}

const repoCols = `ws,name,work_path,branches,protected,deleted,updated_at`

func (s *Store) PutRepo(r Repo) error {
	_, err := s.db.Exec(`INSERT INTO repos(`+repoCols+`) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(ws,name) DO UPDATE SET work_path=excluded.work_path, branches=excluded.branches,
		protected=excluded.protected, deleted=excluded.deleted, updated_at=excluded.updated_at`,
		r.WS, r.Name, r.WorkPath, r.Branches, r.Protected, r.Deleted, r.UpdatedAt)
	return err
}

// Repo returns ws/name, including a deleted one; ok is false if it was never known.
func (s *Store) Repo(ws, name string) (r Repo, ok bool) {
	err := s.db.QueryRow(`SELECT `+repoCols+` FROM repos WHERE ws=? AND name=?`, ws, name).
		Scan(&r.WS, &r.Name, &r.WorkPath, &r.Branches, &r.Protected, &r.Deleted, &r.UpdatedAt)
	return r, err == nil
}

func (s *Store) Repos(includeDeleted bool) ([]Repo, error) {
	q := `SELECT ` + repoCols + ` FROM repos`
	if !includeDeleted {
		q += ` WHERE deleted=0`
	}
	rows, err := s.db.Query(q + ` ORDER BY ws,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Repo
	for rows.Next() {
		var r Repo
		if err := rows.Scan(&r.WS, &r.Name, &r.WorkPath, &r.Branches, &r.Protected, &r.Deleted, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
