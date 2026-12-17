package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Token grants git access. Only its SHA-256 hash is stored; the plaintext is shown once at creation.
type Token struct {
	ID        string `json:"id"`
	Hash      string `json:"hash"`
	WS        string `json:"ws"` // workspace, or "*" for all
	CanWrite  bool   `json:"can_write"`
	Peer      bool   `json:"peer"`
	Note      string `json:"note"`
	ExpiresAt int64  `json:"expires_at"` // 0 = never
	Revoked   bool   `json:"revoked"`
	UpdatedAt int64  `json:"updated_at"`
}

// AllWorkspaces is the token scope that covers every workspace.
const AllWorkspaces = "*"

// ErrBadToken is returned for unknown, expired and revoked tokens alike.
var ErrBadToken = errors.New("invalid, expired or revoked token")

const tokenCols = `id,hash,ws,can_write,peer,note,expires_at,revoked,updated_at`

func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

// Allows reports whether the token covers workspace ws.
func (t Token) Allows(ws string) bool { return t.WS == AllWorkspaces || t.WS == ws }

// CreateToken stores a new token and returns its plaintext, which is not kept anywhere.
func (s *Store) CreateToken(ws string, write, peer bool, note string, ttl time.Duration) (string, Token, error) {
	secret := make([]byte, 32)
	id := make([]byte, 4)
	if _, err := rand.Read(secret); err != nil {
		return "", Token{}, err
	}
	if _, err := rand.Read(id); err != nil {
		return "", Token{}, err
	}
	plain := "pw_" + base64.RawURLEncoding.EncodeToString(secret)
	t := Token{ID: hex.EncodeToString(id), Hash: hashToken(plain), WS: ws, CanWrite: write, Peer: peer, Note: note, UpdatedAt: Now()}
	if ttl > 0 {
		t.ExpiresAt = time.Now().Add(ttl).Unix()
	}
	return plain, t, s.PutToken(t)
}

// PutToken inserts or replaces a token row (used for creation and for merging peer state).
func (s *Store) PutToken(t Token) error {
	_, err := s.db.Exec(`INSERT INTO tokens(`+tokenCols+`) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET ws=excluded.ws, can_write=excluded.can_write, peer=excluded.peer, note=excluded.note,
		expires_at=excluded.expires_at, revoked=excluded.revoked, updated_at=excluded.updated_at`,
		t.ID, t.Hash, t.WS, t.CanWrite, t.Peer, t.Note, t.ExpiresAt, t.Revoked, t.UpdatedAt)
	return err
}

func (s *Store) Tokens() ([]Token, error) {
	rows, err := s.db.Query(`SELECT ` + tokenCols + ` FROM tokens ORDER BY updated_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		var t Token
		if err := rows.Scan(&t.ID, &t.Hash, &t.WS, &t.CanWrite, &t.Peer, &t.Note, &t.ExpiresAt, &t.Revoked, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CheckToken returns the active token matching plain, or ErrBadToken.
func (s *Store) CheckToken(plain string) (Token, error) {
	var t Token
	err := s.db.QueryRow(`SELECT `+tokenCols+` FROM tokens WHERE hash=?`, hashToken(plain)).
		Scan(&t.ID, &t.Hash, &t.WS, &t.CanWrite, &t.Peer, &t.Note, &t.ExpiresAt, &t.Revoked, &t.UpdatedAt)
	if err != nil || t.Revoked || (t.ExpiresAt != 0 && Now() > t.ExpiresAt) {
		return Token{}, ErrBadToken
	}
	return t, nil
}

func (s *Store) RevokeToken(id string) error {
	res, err := s.db.Exec(`UPDATE tokens SET revoked=1, updated_at=? WHERE id=?`, Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("no token with id %s", id)
	}
	return nil
}
