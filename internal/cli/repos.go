package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

func cmdShare(a *app, args []string) error {
	fs := flag.NewFlagSet("share", flag.ExitOnError)
	branches := fs.String("branches", "", "comma-separated branches to expose, globs like release/* allowed (default: current branch)")
	pos := parseFlags(fs, args)
	if err := need(pos, 2, "share WORKSPACE/REPO PATH [--branches ...]"); err != nil {
		return err
	}
	ws, name, err := splitRepo(pos[0])
	if err != nil {
		return err
	}
	ctx := context.Background()
	abs, err := filepath.Abs(pos[1])
	if err != nil {
		return err
	}
	top, err := gitx.Run(ctx, nil, "-C", abs, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("%s is not a git repository", abs)
	}
	if *branches == "" {
		current, _ := gitx.Run(ctx, nil, "-C", top, "symbolic-ref", "--short", "HEAD")
		if current == "" {
			return errors.New("detached HEAD: pass --branches")
		}
		*branches = current
	}

	prev, _ := a.st.Repo(ws, name)
	protected := prev.Protected
	for _, b := range strings.Split(*branches, ",") {
		if b = strings.TrimSpace(b); b != "" && (protected == "" || !syncer.Protected(protected, b)) {
			protected = strings.TrimPrefix(protected+","+b, ",")
		}
	}
	r := store.Repo{WS: ws, Name: name, WorkPath: top, Branches: *branches, Protected: protected, UpdatedAt: max(store.Now(), prev.UpdatedAt+1)}
	if err := a.st.PutRepo(r); err != nil {
		return err
	}
	mirror, err := a.sy.EnsureMirror(ctx, ws, name)
	if err != nil {
		return err
	}
	if b := strings.TrimSpace(strings.Split(*branches, ",")[0]); !strings.Contains(b, "*") {
		if _, err := gitx.Run(ctx, nil, "-C", mirror, "symbolic-ref", "HEAD", "refs/heads/"+b); err != nil {
			return err
		}
	}
	if err := a.sy.SyncRepo(ctx, r, true); err != nil {
		fmt.Println("warning:", err)
	}
	// Lets the owner `git pull pullwick <branch>` to merge commits pushed by collaborators.
	if _, err := gitx.Run(ctx, nil, "-C", top, "remote", "get-url", "pullwick"); err != nil {
		if _, err := gitx.Run(ctx, nil, "-C", top, "remote", "add", "pullwick", mirror); err != nil {
			return err
		}
	}
	fmt.Printf("Shared %s (branches: %s)\n  clone URL: %s\n  Grant access: pullwick token create %s\n",
		top, *branches, a.cloneURL(ws, name), ws)
	return nil
}

func cmdCreate(a *app, args []string) error {
	if err := need(args, 1, "create WORKSPACE/REPO"); err != nil {
		return err
	}
	ws, name, err := splitRepo(args[0])
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a.sy.SyncState(ctx) // the name may already be taken on another device
	if r, ok := a.st.Repo(ws, name); ok {
		if r.Deleted {
			// Every device keeps its copy after unshare, and sync would merge those commits back in.
			return fmt.Errorf("%s/%s was unshared and its old commits are still kept: choose another name", ws, name)
		}
		return fmt.Errorf("%s/%s already exists", ws, name)
	}
	// Mirror first: once the repo is listed, a running agent may try to create it too.
	if _, err := a.sy.EnsureMirror(context.Background(), ws, name); err != nil {
		return err
	}
	if err := a.st.PutRepo(store.Repo{WS: ws, Name: name, Protected: "main", UpdatedAt: store.Now()}); err != nil {
		return err
	}
	url := a.cloneURL(ws, name)
	fmt.Printf("Created %s/%s (empty, default branch main)\n  clone URL: %s\n  Push to it: git remote add origin %s && git push -u origin main\n  Grant access: pullwick token create %s --write\n",
		ws, name, url, url, ws)
	return nil
}

func cmdUnshare(a *app, args []string) error {
	if err := need(args, 1, "unshare WORKSPACE/REPO"); err != nil {
		return err
	}
	ws, name, err := splitRepo(args[0])
	if err != nil {
		return err
	}
	r, ok := a.st.Repo(ws, name)
	if !ok || r.Deleted {
		return fmt.Errorf("%s/%s is not shared", ws, name)
	}
	r.Deleted, r.UpdatedAt = true, max(store.Now(), r.UpdatedAt+1)
	if err := a.st.PutRepo(r); err != nil {
		return err
	}
	// The served copy may hold pushes not yet merged locally, so it is never deleted automatically.
	fmt.Printf("No longer served (on all your machines once they sync). Copy kept at %s\n", a.st.MirrorPath(ws, name))
	return nil
}

func cmdList(a *app, _ []string) error {
	repos, err := a.st.Repos(false)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "REPO\tBRANCHES\tSOURCE\tCLONE URL")
	for _, r := range repos {
		src, br := r.WorkPath, r.Branches
		if src == "" {
			src, br = "(no working repo here)", "-"
		}
		fmt.Fprintf(tw, "%s/%s\t%s\t%s\t%s\n", r.WS, r.Name, br, src, a.cloneURL(r.WS, r.Name))
	}
	return tw.Flush()
}
