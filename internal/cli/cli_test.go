package cli

import (
	"testing"
	"time"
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
