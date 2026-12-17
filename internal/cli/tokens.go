package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
)

func cmdToken(a *app, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: pullwick token create|ls|revoke")
	}
	switch args[0] {
	case "create":
		return tokenCreate(a, args[1:])
	case "ls":
		return tokenList(a)
	case "revoke":
		if err := need(args[1:], 1, "token revoke ID"); err != nil {
			return err
		}
		if err := a.st.RevokeToken(args[1]); err != nil {
			return err
		}
		fmt.Println("Revoked here; your other machines pick it up on their next sync (within 30s while online).")
		return nil
	}
	return errors.New("usage: pullwick token create|ls|revoke")
}

func tokenCreate(a *app, args []string) error {
	fs := flag.NewFlagSet("token create", flag.ExitOnError)
	write := fs.Bool("write", false, "allow push")
	expires := fs.String("expires", "30d", "lifetime like 30d or 12h, or 'never'")
	note := fs.String("note", "", "who or what this token is for")
	pos := parseFlags(fs, args)
	if err := need(pos, 1, "token create WORKSPACE|* [--write] [--expires 30d] [--note TEXT]"); err != nil {
		return err
	}
	ws := pos[0]
	if ws != store.AllWorkspaces && !store.ValidName(ws) {
		return fmt.Errorf("bad workspace %q", ws)
	}
	ttl, err := parseTTL(*expires)
	if err != nil {
		return fmt.Errorf("--expires: %w", err)
	}
	plain, t, err := a.st.CreateToken(ws, *write, false, *note, ttl)
	if err != nil {
		return err
	}
	mode := "read-only"
	if *write {
		mode = "read-write"
	}
	fmt.Printf("Token %s (%s, workspace %s). Shown once, copy it now:\n\n  %s\n\n", t.ID, mode, ws, plain)
	fmt.Printf("Clone with: git clone https://%s/%s/<repo>.git\n  username: any value, password: the token above\n",
		a.st.Get(store.KeyHost), ws)
	return nil
}

func tokenList(a *app) error {
	toks, err := a.st.Tokens()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tWORKSPACE\tACCESS\tSTATUS\tEXPIRES\tNOTE")
	for _, t := range toks {
		access := "read"
		switch {
		case t.Peer:
			access = "peer"
		case t.CanWrite:
			access = "read-write"
		}
		status, exp := "active", "never"
		if t.ExpiresAt != 0 {
			exp = time.Unix(t.ExpiresAt, 0).Format("2006-01-02")
			if store.Now() > t.ExpiresAt {
				status = "expired"
			}
		}
		if t.Revoked {
			status = "revoked"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.WS, access, status, exp, t.Note)
	}
	return tw.Flush()
}

func cmdLog(a *app, args []string) error {
	fs := flag.NewFlagSet("log", flag.ExitOnError)
	n := fs.Int("n", 50, "number of entries")
	parseFlags(fs, args)
	entries, err := a.st.AuditLog(*n)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "TIME\tTOKEN\tREPO\tSERVICE\tIP\tSTATUS")
	for _, e := range entries {
		fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\t%s\t%d\n",
			time.Unix(e.At, 0).Format("2006-01-02 15:04:05"), e.TokenID, e.WS, e.Repo, e.Service, e.IP, e.Status)
	}
	return tw.Flush()
}
