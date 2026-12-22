package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

func (a *app) liveRepo(arg string) (store.Repo, error) {
	ws, name, err := splitRepo(arg)
	if err != nil {
		return store.Repo{}, err
	}
	r, ok := a.st.Repo(ws, name)
	if !ok || r.Deleted {
		return r, fmt.Errorf("%s/%s is not shared", ws, name)
	}
	return r, nil
}

func cmdProtect(a *app, args []string) error {
	if len(args) != 1 && len(args) != 2 {
		return errors.New("usage: pullwick protect WORKSPACE/REPO [BRANCHES]")
	}
	r, err := a.liveRepo(args[0])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		var pats []string
		for _, p := range strings.Split(args[1], ",") {
			p = strings.TrimSpace(p)
			if _, err := gitx.Run(context.Background(), nil, "check-ref-format", "--refspec-pattern", "refs/heads/"+p); err != nil {
				return fmt.Errorf("bad branch pattern %q", p)
			}
			pats = append(pats, p)
		}
		r.Protected = strings.Join(pats, ",")
		r.UpdatedAt = max(store.Now(), r.UpdatedAt+1) // peers only take newer rows
		if err := a.st.PutRepo(r); err != nil {
			return err
		}
	}
	if r.Protected == "" {
		fmt.Printf("%s/%s: every branch is protected\n", r.WS, r.Name)
		return nil
	}
	fmt.Printf("%s/%s: protected branches: %s (main always is)\nOther branches can be force-pushed and deleted.\n", r.WS, r.Name, r.Protected)
	return nil
}

func cmdRecover(a *app, args []string) error {
	if len(args) != 1 && len(args) != 3 {
		return errors.New("usage: pullwick recover WORKSPACE/REPO [COMMIT NEW-BRANCH]")
	}
	r, err := a.liveRepo(args[0])
	if err != nil {
		return err
	}
	ctx, repo := context.Background(), a.st.MirrorPath(r.WS, r.Name)
	if len(args) == 3 {
		commit, err := gitx.Run(ctx, nil, "-C", repo, "rev-parse", "--verify", "-q", "--end-of-options", args[1]+"^{commit}")
		if err != nil {
			return fmt.Errorf("no commit %s in %s/%s", args[1], r.WS, r.Name)
		}
		zero := strings.Repeat("0", len(commit)) // only ever creates, never moves an existing branch
		if _, err := gitx.Run(ctx, nil, "-C", repo, "update-ref", "refs/heads/"+args[2], commit, zero); err != nil {
			return fmt.Errorf("could not create branch %s (does it already exist?): %w", args[2], err)
		}
		if err := syncer.RecordPush(ctx, repo, args[2], zero, commit); err != nil {
			return err
		}
		fmt.Printf("Branch %s now points at %s\n", args[2], commit)
		return nil
	}
	recs, err := syncer.Rewrites(ctx, repo)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "WHEN\tBRANCH\tCHANGE\tOLD COMMIT")
	for _, rec := range recs {
		if rec.Marker() {
			continue
		}
		change := "force push"
		if rec.Deleted() {
			change = "deleted"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", time.UnixMilli(rec.At).Format("2006-01-02 15:04"), rec.Branch, change, rec.Old)
	}
	return tw.Flush()
}

// runHook is called by git during a push served by the agent, from inside the served copy.
func runHook(args []string) error {
	ctx := context.Background()
	if len(args) == 4 && args[0] == "update" {
		return syncer.CheckPush(ctx, ".", os.Getenv("PULLWICK_PROTECTED"), args[1], args[2], args[3])
	}
	if len(args) != 1 || args[0] != "post-receive" {
		return errors.New("hook: only git runs this")
	}
	var errs []error
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		f := strings.SplitN(in.Text(), " ", 3)
		if len(f) != 3 {
			continue
		}
		if branch, ok := strings.CutPrefix(f[2], "refs/heads/"); ok {
			errs = append(errs, syncer.RecordPush(ctx, ".", branch, f[0], f[1]))
		}
	}
	return errors.Join(append(errs, in.Err())...)
}
