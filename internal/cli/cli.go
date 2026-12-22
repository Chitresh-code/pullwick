// Package cli implements the pullwick command line.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

const usage = `pullwick - private git hosting from the machines you own

Setup (once per machine):
  pullwick setup --machine NAME --host HOST [--peer-host HOST] [--listen ADDR] [--no-tunnel]
  pullwick install | uninstall       run 'pullwick serve' in the background at login
  pullwick serve [--no-tunnel]       run the agent in the foreground

Repos:
  pullwick create WORKSPACE/REPO     new empty repo to push to
  pullwick share WORKSPACE/REPO PATH [--branches main,release/*]
  pullwick unshare WORKSPACE/REPO
  pullwick protect WORKSPACE/REPO [main,release/*]    branches that refuse force push and delete
  pullwick recover WORKSPACE/REPO [COMMIT NEW-BRANCH]  list or restore force-pushed and deleted commits
  pullwick ls

Access:
  pullwick token create WORKSPACE|* [--write] [--expires 30d] [--note TEXT]
  pullwick token ls
  pullwick token revoke ID
  pullwick log [-n 50]

Devices:
  pullwick pair                      prints the command to run on another device
  pullwick peer add NAME URL TOKEN
  pullwick peer ls | peer rm NAME
  pullwick sync                      sync now instead of waiting for the next tick
  pullwick status                    agent, tunnel, peer and repo sync health

Updates:
  pullwick update [--check] [--version X.Y.Z]   install the latest (or a given) release
  pullwick autoupdate on|off         the agent updates itself every 6 hours unless off
  pullwick version                   print the version
`

// app is what every command gets: the local store and a syncer over it.
type app struct {
	st *store.Store
	sy *syncer.Syncer
}

type command func(a *app, args []string) error

var commands = map[string]command{
	"setup":      cmdSetup,
	"serve":      cmdServe,
	"install":    cmdInstall,
	"uninstall":  cmdUninstall,
	"create":     cmdCreate,
	"share":      cmdShare,
	"unshare":    cmdUnshare,
	"protect":    cmdProtect,
	"recover":    cmdRecover,
	"ls":         cmdList,
	"token":      cmdToken,
	"log":        cmdLog,
	"pair":       cmdPair,
	"peer":       cmdPeer,
	"sync":       cmdSync,
	"status":     cmdStatus,
	"update":     cmdUpdate,
	"autoupdate": cmdAutoUpdate,
}

// Version is set at build time with -ldflags "-X github.com/Chitresh-code/pullwick/internal/cli.Version=...".
var Version = "dev"

// version falls back to the module version that `go install ...@vX.Y.Z` records.
func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && Version == "dev" && strings.HasPrefix(bi.Main.Version, "v") {
		return strings.TrimPrefix(bi.Main.Version, "v")
	}
	return Version
}

// ErrUsage means the arguments were wrong; usage has already been printed.
var ErrUsage = errors.New("usage")

// Run executes one pullwick command, e.g. Run([]string{"share", "acme/api", "."}).
func Run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		if len(args) == 0 {
			return ErrUsage
		}
		return nil
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("pullwick", version())
		return nil
	}
	if args[0] == "hook" {
		return runHook(args[1:])
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Print(usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
	st, err := store.Open(store.DefaultDir())
	if err != nil {
		return err
	}
	defer st.Close()
	return cmd(&app{st: st, sy: syncer.New(st)}, args[1:])
}

// parseFlags lets flags appear before or after positional arguments and returns the positionals.
func parseFlags(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos, args = append(pos, args[0]), args[1:]
	}
}

func need(pos []string, n int, synopsis string) error {
	if len(pos) != n {
		return fmt.Errorf("usage: pullwick %s", synopsis)
	}
	return nil
}

func splitRepo(s string) (ws, name string, err error) {
	ws, name, ok := strings.Cut(strings.TrimSuffix(s, ".git"), "/")
	if !ok || !store.ValidName(ws) || !store.ValidName(name) {
		return "", "", fmt.Errorf("%q: expected WORKSPACE/REPO using lowercase letters, digits, '.', '_' or '-'", s)
	}
	return ws, name, nil
}

// parseTTL accepts Go durations plus a day suffix ("30d"); "" or "never" means no expiry.
func parseTTL(s string) (time.Duration, error) {
	if s == "" || s == "never" {
		return 0, nil
	}
	if d, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(d)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("bad day count %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err == nil && d <= 0 {
		err = fmt.Errorf("duration must be positive: %q", s)
	}
	return d, err
}

func (a *app) cloneURL(ws, name string) string {
	return "https://" + a.st.Get(store.KeyHost) + "/" + ws + "/" + name + ".git"
}
