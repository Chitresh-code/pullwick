package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"acme": true, "billing-svc": true, "a.b_c": true,
		"": false, "..": false, "a..b": false, "../x": false, "a/b": false,
		"Acme": false, "-x": false, "repo.git": false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestTokenLifecycle(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	plain, tok, err := st.CreateToken("acme", true, false, "laptop", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.CheckToken(plain)
	if err != nil || got.ID != tok.ID || !got.CanWrite || !got.Allows("acme") || got.Allows("globex") {
		t.Fatalf("CheckToken = %+v, %v", got, err)
	}
	if _, err := st.CheckToken(plain + "x"); err != ErrBadToken {
		t.Errorf("wrong token: err = %v", err)
	}

	if err := st.RevokeToken(tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CheckToken(plain); err != ErrBadToken {
		t.Errorf("revoked token: err = %v", err)
	}

	expiredPlain, expired, _ := st.CreateToken("acme", false, false, "", time.Hour)
	expired.ExpiresAt = Now() - 1
	if err := st.PutToken(expired); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CheckToken(expiredPlain); err != ErrBadToken {
		t.Errorf("expired token: err = %v", err)
	}
}

func TestSyncResult(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if at, msg := st.SyncResult("acme", "api"); at != 0 || msg != "" {
		t.Fatalf("never synced: got %d %q", at, msg)
	}
	st.SetSyncResult("acme", "api", errors.New("peer desktop: timeout"))
	if at, msg := st.SyncResult("acme", "api"); at == 0 || msg != "peer desktop: timeout" {
		t.Fatalf("failed sync: got %d %q", at, msg)
	}
	st.SetSyncResult("acme", "api", nil)
	if at, msg := st.SyncResult("acme", "api"); at == 0 || msg != "" {
		t.Fatalf("ok sync: got %d %q", at, msg)
	}
}

func TestOpenUpgradesReposFrom13(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "pullwick.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE repos (ws TEXT NOT NULL, name TEXT NOT NULL, work_path TEXT NOT NULL DEFAULT '',
		branches TEXT NOT NULL DEFAULT '', deleted INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL, PRIMARY KEY (ws, name));
		INSERT INTO repos VALUES('acme','api','/w','main',0,7)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // the second open finds the column already there
		st, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		want := Repo{WS: "acme", Name: "api", WorkPath: "/w", Branches: "main", UpdatedAt: 7}
		if r, ok := st.Repo("acme", "api"); !ok || r != want {
			t.Errorf("after upgrade: %+v", r)
		}
		st.Close()
	}
}
