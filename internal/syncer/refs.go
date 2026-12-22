package syncer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
)

// ConflictPrefix names branches that hold a peer's diverged version: conflict/<peer>/<branch>.
const ConflictPrefix = "conflict/"

// stallSeconds is how long a peer may send under 1 KB/s before git gives up on it. It is generous
// because a peer is nearly silent while it packs a large repo.
var stallSeconds = "300"

// fromWork copies only the exposed branches, fast-forward only, so pushed commits are never overwritten.
func fromWork(ctx context.Context, mirror string, r store.Repo) error {
	var errs []error
	for _, b := range strings.Split(r.Branches, ",") {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		spec := "refs/heads/" + b + ":refs/heads/" + b
		if _, err := gitx.Run(ctx, nil, "-C", mirror, "fetch", "--no-tags", "--quiet", r.WorkPath, spec); err != nil && !nothingNew(ctx, mirror, r.WorkPath, b) {
			errs = append(errs, fmt.Errorf("branch %s from %s: %w", b, r.WorkPath, err))
		}
	}
	return errors.Join(errs...)
}

// nothingNew reports whether the served copy already has every commit on the working repo's branches
// matching b. Git refuses that fetch as a non-fast-forward, but it only means the owner has not pulled yet.
func nothingNew(ctx context.Context, mirror, work, b string) bool {
	out, err := gitx.Run(ctx, nil, "ls-remote", "--heads", work, "refs/heads/"+b)
	if err != nil || out == "" {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		commit, ref, _ := strings.Cut(line, "\t")
		if !gitx.IsAncestor(ctx, mirror, commit, ref) {
			return false
		}
	}
	return true
}

// fromPeer fetches the peer's branches into refs/peers/<peer>/ and fast-forwards local branches.
// A branch that diverged is kept beside ours as conflict/<peer>/<branch> instead of being overwritten.
func fromPeer(ctx context.Context, mirror string, p store.Peer, r store.Repo) error {
	url := p.URL + "/" + r.WS + "/" + r.Name + ".git"
	ns := "refs/peers/" + p.Name + "/"
	if _, err := gitx.Run(ctx, gitx.BasicAuthEnv(p.Token), "-C", mirror,
		"-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime="+stallSeconds, "fetch", "--no-tags", "--prune", "--quiet", url, "+refs/heads/*:"+ns+"*"); err != nil {
		return err
	}
	out, err := gitx.Run(ctx, nil, "-C", mirror, "for-each-ref", "--format=%(refname) %(objectname)", ns)
	if err != nil || out == "" {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		ref, theirs, _ := strings.Cut(line, " ")
		branch := strings.TrimPrefix(ref, ns)
		if strings.HasPrefix(branch, ConflictPrefix) {
			continue
		}
		diverged, err := mergeRef(ctx, mirror, p.Name, branch, theirs)
		if err != nil {
			return err
		}
		if diverged {
			log.Printf("%s/%s: branch %s diverged from %s, kept theirs as %s%s/%s", r.WS, r.Name, branch, p.Name, ConflictPrefix, p.Name, branch)
		}
	}
	return nil
}

// mergeRef moves our branch to theirs when that is a fast-forward. It reports diverged when it had to
// write (or refresh) a conflict branch instead.
func mergeRef(ctx context.Context, mirror, peer, branch, theirs string) (diverged bool, err error) {
	head := "refs/heads/" + branch
	ours, _ := gitx.Run(ctx, nil, "-C", mirror, "rev-parse", "--verify", "-q", head)
	switch {
	case ours == theirs:
	case ours == "":
		_, err = gitx.Run(ctx, nil, "-C", mirror, "update-ref", head, theirs, strings.Repeat("0", len(theirs)))
	case gitx.IsAncestor(ctx, mirror, ours, theirs):
		_, err = gitx.Run(ctx, nil, "-C", mirror, "update-ref", head, theirs, ours) // compare-and-swap on ours
	case gitx.IsAncestor(ctx, mirror, theirs, ours):
		// we are ahead; the peer fast-forwards from us
	default:
		conflict := "refs/heads/" + ConflictPrefix + peer + "/" + branch
		if existing, _ := gitx.Run(ctx, nil, "-C", mirror, "rev-parse", "--verify", "-q", conflict); existing == theirs {
			return false, nil // already recorded; don't log again every tick
		}
		_, err = gitx.Run(ctx, nil, "-C", mirror, "update-ref", conflict, theirs)
		return err == nil, err
	}
	return false, err
}
