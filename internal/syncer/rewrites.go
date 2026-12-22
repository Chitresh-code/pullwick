package syncer

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Chitresh-code/pullwick/internal/gitx"
)

// A Rewrite records that a push moved Branch off Old, by force push or delete. It is stored as the ref
// refs/rewrites/<unix ms>/<new commit>/<branch> pointing at Old, which keeps the dropped commits and
// lets peers fetch the record together with them.
//
// shortcut: records are kept forever, add expiry if repos with many force pushes grow too large.
type Rewrite struct {
	At     int64 // unix milliseconds
	Branch string
	Old    string
	New    string // all zeros for a delete
}

const (
	rewriteNS     = "refs/rewrites/"
	peerRewriteNS = "refs/peer-rewrites/" // a peer's records as last fetched
)

// HiddenRefs are internal: never writable by a push, and shown to peers only.
var HiddenRefs = []string{"refs/peers", "refs/rewrites", "refs/peer-rewrites"}

func (r Rewrite) Deleted() bool { return isZero(r.New) }

// Marker reports a record that only says Old is current again, so nothing was dropped.
func (r Rewrite) Marker() bool { return r.Old == r.New }

func isZero(commit string) bool { return strings.Trim(commit, "0") == "" }

// parseRewrite reads "<old> <at>/<new>/<branch>"; ok is false for anything else a peer may send.
func parseRewrite(line string) (r Rewrite, ok bool) {
	old, name, _ := strings.Cut(line, " ")
	parts := strings.SplitN(name, "/", 3)
	if len(parts) != 3 || len(parts[1]) != len(old) || strings.Trim(parts[1], "0123456789abcdef") != "" {
		return r, false
	}
	at, err := strconv.ParseInt(parts[0], 10, 64)
	return Rewrite{At: at, Branch: parts[2], Old: old, New: parts[1]}, err == nil && at > 0
}

// Rewrites lists a repo's records, newest first.
func Rewrites(ctx context.Context, repo string) ([]Rewrite, error) {
	return listRewrites(ctx, repo)
}

func listRewrites(ctx context.Context, repo string, filter ...string) ([]Rewrite, error) {
	args := append([]string{"-C", repo, "for-each-ref", "--format=%(objectname) %(refname:lstrip=2)"}, filter...)
	out, err := gitx.Run(ctx, nil, append(args, rewriteNS)...)
	if err != nil {
		return nil, err
	}
	var recs []Rewrite
	for _, line := range strings.Split(out, "\n") {
		if r, ok := parseRewrite(line); ok {
			recs = append(recs, r)
		}
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].At > recs[j].At })
	return recs, nil
}

// outdated reports whether tip is a version of branch that a later push dropped: some record dropped it,
// and neither that record nor a newer one made it current again.
func outdated(ctx context.Context, repo string, recs []Rewrite, branch, tip string) (bool, error) {
	if newest(recs, branch) == nil {
		return false, nil
	}
	dropped, err := listRewrites(ctx, repo, "--contains="+tip)
	if err != nil {
		return false, err
	}
	by := newest(dropped, branch)
	if by == nil {
		return false, nil
	}
	for _, r := range recs {
		if r.Branch == branch && r.At >= by.At && !r.Deleted() && gitx.IsAncestor(ctx, repo, tip, r.New) {
			return false, nil
		}
	}
	return true, nil
}

// newest returns the latest record for branch; recs are sorted newest first.
func newest(recs []Rewrite, branch string) *Rewrite {
	for i := range recs {
		if recs[i].Branch == branch {
			return &recs[i]
		}
	}
	return nil
}

// RecordPush stores a Rewrite when a push dropped commits, or brought back a version dropped earlier.
func RecordPush(ctx context.Context, repo, branch, old, new string) error {
	recs, err := listRewrites(ctx, repo)
	if err != nil {
		return err
	}
	if !isZero(new) && (isZero(old) || gitx.IsAncestor(ctx, repo, old, new)) {
		back, err := outdated(ctx, repo, recs, branch, new)
		if err != nil || !back {
			return err
		}
		old = new
	}
	at := time.Now().UnixMilli()
	if last := newest(recs, branch); last != nil {
		at = max(at, last.At+1) // stays the newest even if a peer's clock runs ahead
	}
	ref := fmt.Sprintf("%s%d/%s/%s", rewriteNS, at, new, branch)
	_, err = gitx.Run(ctx, nil, "-C", repo, "update-ref", ref, old)
	return err
}

// importRewrites adds the records fetched from peer to ours.
func importRewrites(ctx context.Context, repo, peer string) error {
	ns := peerRewriteNS + peer + "/"
	out, err := gitx.Run(ctx, nil, "-C", repo, "for-each-ref", "--format=%(objectname) %(refname:lstrip=3)", ns)
	if err != nil || out == "" {
		return err
	}
	recs, err := listRewrites(ctx, repo)
	if err != nil {
		return err
	}
	have := make(map[Rewrite]bool, len(recs))
	for _, r := range recs {
		have[r] = true
	}
	for _, line := range strings.Split(out, "\n") {
		r, ok := parseRewrite(line)
		if !ok || have[r] {
			continue
		}
		_, name, _ := strings.Cut(line, " ")
		if _, err := gitx.Run(ctx, nil, "-C", repo, "update-ref", rewriteNS+name, r.Old); err != nil {
			return err
		}
	}
	return nil
}

// dropDeleted removes local branches that were deleted by a push on any device. Commits added after the
// deleted version keep the branch alive.
func dropDeleted(ctx context.Context, repo string) error {
	recs, err := listRewrites(ctx, repo)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range recs {
		if seen[r.Branch] {
			continue
		}
		seen[r.Branch] = true // recs are newest first, so r is the branch's latest record
		if !r.Deleted() {
			continue
		}
		head := "refs/heads/" + r.Branch
		tip, _ := gitx.Run(ctx, nil, "-C", repo, "rev-parse", "--verify", "-q", head)
		if tip == "" {
			continue
		}
		old, err := outdated(ctx, repo, recs, r.Branch, tip)
		if err != nil {
			return err
		}
		if old {
			if _, err := gitx.Run(ctx, nil, "-C", repo, "update-ref", "-d", head, tip); err != nil {
				return err
			}
		}
	}
	return nil
}

// CheckPush is the update hook: it refuses to rewrite or delete a protected branch, or to delete a tag.
func CheckPush(ctx context.Context, repo, protected, ref, old, new string) error {
	branch, isBranch := strings.CutPrefix(ref, "refs/heads/")
	switch {
	case isZero(old), !isBranch && !isZero(new):
		return nil
	case !isBranch:
		return fmt.Errorf("deleting %s is not allowed", ref)
	case !isZero(new) && gitx.IsAncestor(ctx, repo, old, new):
		return nil
	case Protected(protected, branch):
		return fmt.Errorf("branch %s is protected: no force push or delete", branch)
	}
	return nil
}

// Protected reports whether branch matches the comma-separated patterns. main always does, and so does
// every branch when there are no patterns.
func Protected(patterns, branch string) bool {
	if patterns == "" || branch == "main" {
		return true
	}
	for _, p := range strings.Split(patterns, ",") {
		pre, post, glob := strings.Cut(strings.TrimSpace(p), "*")
		if glob && len(branch) >= len(pre)+len(post) && strings.HasPrefix(branch, pre) && strings.HasSuffix(branch, post) || !glob && branch == pre {
			return true
		}
	}
	return false
}
