package syncer

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
)

func TestProtected(t *testing.T) {
	for _, c := range []struct {
		patterns, branch string
		want             bool
	}{
		{"", "feat", true}, {"dev", "main", true}, {"dev", "feat", false},
		{"main, release/*", "release/1/x", true}, {"release/*", "releases", false},
		{"a*a", "a", false}, {"*", "feat", true},
	} {
		if got := Protected(c.patterns, c.branch); got != c.want {
			t.Errorf("Protected(%q, %q) = %v", c.patterns, c.branch, got)
		}
	}
}

// Two served copies sync from each other by path; pushes are simulated with update-ref + RecordPush.
func TestRewritesBetweenDevices(t *testing.T) {
	ctx, root := context.Background(), t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(ctx, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	path := func(dev string) string { return filepath.Join(root, dev, "ws", "r.git") }
	git("init", "-q", "--bare", "-b", "main", path("a"))
	tree := git("-C", path("a"), "hash-object", "-w", "-t", "tree", "--stdin")
	commit := func(msg string, parents ...string) string {
		args := []string{"-C", path("a"), "-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-m", msg}
		for _, p := range parents {
			args = append(args, "-p", p)
		}
		return git(args...)
	}
	base := commit("base")
	x1 := commit("x1", base)
	x2 := commit("x2", x1)
	x3 := commit("x3", x2)
	y := commit("y", base)
	git("clone", "-q", "--bare", path("a"), path("b"))
	for i, c := range []string{x3, y} { // give b every object, but no branch
		tmp := "refs/tmp/" + string(rune('0'+i))
		git("-C", path("a"), "update-ref", tmp, c)
		git("-C", path("b"), "fetch", "-q", path("a"), tmp)
	}
	zero := strings.Repeat("0", len(base))
	tip := func(dev string) string {
		out, _ := gitx.Run(ctx, nil, "-C", path(dev), "rev-parse", "--verify", "-q", "refs/heads/f")
		return out
	}
	push := func(dev, to string) {
		t.Helper()
		old := tip(dev)
		if to == "" {
			git("-C", path(dev), "update-ref", "-d", "refs/heads/f")
			to = zero
		} else {
			git("-C", path(dev), "update-ref", "refs/heads/f", to)
		}
		if old == "" {
			old = zero
		}
		if err := RecordPush(ctx, path(dev), "f", old, to); err != nil {
			t.Fatal(err)
		}
	}
	sync := func(dev, from string) {
		t.Helper()
		if err := fromPeer(ctx, path(dev), store.Peer{Name: from, URL: filepath.Join(root, from)}, store.Repo{WS: "ws", Name: "r"}); err != nil {
			t.Fatal(err)
		}
		if err := dropDeleted(ctx, path(dev)); err != nil {
			t.Fatal(err)
		}
	}
	// want syncs both ways, starting with the device that did not push, and checks both tips.
	want := func(step, commit string) {
		t.Helper()
		sync("a", "b")
		sync("b", "a")
		sync("a", "b")
		if tip("a") != commit || tip("b") != commit {
			t.Fatalf("%s: a=%q b=%q want %q", step, tip("a"), tip("b"), commit)
		}
		if out := git("-C", path("a"), "for-each-ref", "refs/heads/conflict"); out != "" {
			t.Fatalf("%s: conflict branch: %s", step, out)
		}
	}

	push("a", x1)
	want("create", x1)
	push("a", x2)
	push("a", "")
	want("delete a version the peer never saw", "")
	push("a", x1)
	want("create again at a dropped commit", x1)
	push("a", x2)
	want("fast-forward to a dropped commit", x2)
	push("a", y)
	want("force push", y)
	push("b", x2)
	want("force push back", x2)
	push("b", x1)
	want("reset to an older commit", x1)
	push("a", x2)
	push("a", y)
	push("a", x1)
	push("a", y)
	want("several rewrites between syncs", y)
	push("a", x2)
	want("before a delete race", x2)
	push("a", "")
	push("b", x3)
	want("commit pushed on top of a branch deleted elsewhere survives", x3)

	recs, err := Rewrites(ctx, path("b"))
	if err != nil || len(recs) == 0 {
		t.Fatalf("records not replicated: %v %v", recs, err)
	}
}

func TestParseRewriteRejectsJunk(t *testing.T) {
	c := strings.Repeat("a", 40)
	if _, ok := parseRewrite(c + " 12/" + c + "/feat/x"); !ok {
		t.Error("valid record rejected")
	}
	for _, in := range []string{"", c, c + " x/" + c + "/f", c + " 12/zz/f", c + " 12/" + c, c + " -1/" + c + "/f"} {
		if _, ok := parseRewrite(in); ok {
			t.Errorf("accepted %q", in)
		}
	}
}
