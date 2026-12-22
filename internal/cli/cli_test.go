package cli

import (
	"testing"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
)

func TestParseTTL(t *testing.T) {
	ok := map[string]time.Duration{"": 0, "never": 0, "30d": 30 * 24 * time.Hour, "12h": 12 * time.Hour}
	for in, want := range ok {
		if got, err := parseTTL(in); err != nil || got != want {
			t.Errorf("parseTTL(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"0d", "-1d", "xd", "-5h", "soon"} {
		if _, err := parseTTL(in); err == nil {
			t.Errorf("parseTTL(%q) accepted", in)
		}
	}
}

func TestSplitRepo(t *testing.T) {
	if ws, name, err := splitRepo("acme/svc.git"); err != nil || ws != "acme" || name != "svc" {
		t.Errorf("splitRepo = %q %q %v", ws, name, err)
	}
	for _, in := range []string{"acme", "acme/../x", "../acme/svc", "ACME/svc"} {
		if _, _, err := splitRepo(in); err == nil {
			t.Errorf("splitRepo(%q) accepted", in)
		}
	}
}

func TestRunVersionNeedsNoStore(t *testing.T) {
	t.Setenv("PULLWICK_HOME", "/nonexistent/pullwick")
	if err := Run([]string{"version"}); err != nil {
		t.Fatal(err)
	}
}

func TestSyncSummary(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, c := range []struct {
		at   int64
		msg  string
		want string
	}{
		{0, "", "not synced yet"},
		{988, "", "synced 12s ago"},
		{880, "peer desktop: timeout", "last sync 2m0s ago failed: peer desktop: timeout"},
	} {
		if got := syncSummary(c.at, c.msg, now); got != c.want {
			t.Errorf("syncSummary(%d, %q) = %q, want %q", c.at, c.msg, got, c.want)
		}
	}
}

func TestCreate(t *testing.T) {
	t.Setenv("PULLWICK_HOME", t.TempDir())
	if err := Run([]string{"create", "acme/api"}); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"create", "acme/api"}); err == nil {
		t.Error("created the same repo twice")
	}
	if err := Run([]string{"unshare", "acme/api"}); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"create", "acme/api"}); err == nil {
		t.Error("reused an unshared name whose old commits are still kept")
	}
	if err := Run([]string{"create", "acme/../x"}); err == nil {
		t.Error("accepted an invalid name")
	}
}

func TestProtect(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PULLWICK_HOME", dir)
	for _, args := range [][]string{{"create", "acme/api"}, {"protect", "acme/api", "main, release/*"}, {"protect", "acme/api"}, {"recover", "acme/api"}} {
		if err := Run(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"protect", "acme/none", "main"}, {"protect", "acme/api", "a b"}, {"protect", "acme/api", "main,"}, {"recover", "acme/api", "abc123", "x"}} {
		if err := Run(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if r, _ := st.Repo("acme", "api"); r.Protected != "main,release/*" {
		t.Errorf("protected = %q", r.Protected)
	}
}
