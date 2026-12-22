package syncer

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
)

func TestFromWork(t *testing.T) {
	ctx := context.Background()
	work, mirror := filepath.Join(t.TempDir(), "work"), filepath.Join(t.TempDir(), "mirror")
	git := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(ctx, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	commit := func(msg string) {
		git("-C", work, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", msg)
	}
	git("init", "-q", "-b", "main", work)
	git("init", "-q", "--bare", "-b", "main", mirror)
	commit("one")
	git("-C", work, "branch", "release/1")
	commit("two")
	git("-C", work, "branch", "-f", "release/1", "main")
	sync := func(branches string) error {
		return fromWork(ctx, mirror, store.Repo{WorkPath: work, Branches: branches})
	}

	if err := sync("main,release/*"); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	served := git("-C", mirror, "rev-parse", "main")

	git("-C", work, "reset", "-q", "--hard", "HEAD~1")
	git("-C", work, "branch", "-f", "release/1", "main")
	if err := sync("main,release/*"); err != nil {
		t.Errorf("working repo behind the served copy: %v", err)
	}
	if err := sync("missing"); err == nil {
		t.Error("missing branch not reported")
	}
	commit("diverged")
	if err := sync("main"); err == nil {
		t.Error("diverged branch not reported")
	}
	if got := git("-C", mirror, "rev-parse", "main"); got != served {
		t.Errorf("served branch moved from %s to %s", served, got)
	}
}
