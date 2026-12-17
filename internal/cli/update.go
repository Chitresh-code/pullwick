package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/update"
)

const (
	updateEvery      = 6 * time.Hour
	firstUpdateCheck = 2 * time.Minute // after start, so a bad network at boot does not matter
)

func cmdUpdate(a *app, args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only report whether an update is available")
	want := fs.String("version", "", "install this version instead of the latest, e.g. 1.1.0")
	parseFlags(fs, args)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	latest, err := update.Latest(ctx)
	if err != nil {
		return fmt.Errorf("checking for updates: %w", err)
	}
	cur := version()
	target := *want
	if target == "" {
		if !update.Valid(cur) {
			fmt.Printf("pullwick %s is a development build; the latest release is %s.\nInstall it with: pullwick update --version %s\n", cur, latest, latest)
			return nil
		}
		if !update.Newer(latest, cur) {
			fmt.Printf("pullwick %s is up to date.\n", cur)
			return nil
		}
		target = latest
	}
	if *check {
		fmt.Printf("pullwick %s is available (installed: %s). Run `pullwick update` to install it.\n", latest, cur)
		return nil
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if err := update.Install(ctx, target, exe); err != nil {
		return err
	}
	fmt.Printf("Installed pullwick %s (was %s).\n", target, cur)
	if a.st.Get(store.KeyMachine) != "" {
		fmt.Println("Restart the agent to use it: pullwick install (or restart pullwick serve).")
	}
	if *want != "" && a.st.Get(store.KeyAutoUpdate) != "off" && update.Newer(latest, target) {
		fmt.Printf("Auto-update is on and will move this device to %s. To stay on %s: pullwick autoupdate off\n", latest, target)
	}
	return nil
}

func cmdAutoUpdate(a *app, args []string) error {
	if len(args) == 0 {
		state := "on"
		if a.st.Get(store.KeyAutoUpdate) == "off" {
			state = "off"
		}
		fmt.Println("autoupdate", state)
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return errors.New("usage: pullwick autoupdate on|off")
	}
	if err := a.st.Set(store.KeyAutoUpdate, args[0]); err != nil {
		return err
	}
	fmt.Println("autoupdate", args[0])
	return nil
}

// autoUpdate checks for a new release now and then every updateEvery while ctx lives. It returns
// true once it has installed one, so the caller can restart into it. Only release builds update
// themselves: dev builds and `go install` builds are managed by their owner.
func (a *app) autoUpdate(ctx context.Context) bool {
	if Version == "dev" {
		return false
	}
	wait := firstUpdateCheck
	for {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
		wait = updateEvery
		if a.st.Get(store.KeyAutoUpdate) == "off" {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 5*time.Minute)
		latest, err := update.Latest(c)
		if err == nil && update.Newer(latest, Version) {
			var exe string
			if exe, err = executable(); err == nil {
				err = update.Install(c, latest, exe)
			}
			if err == nil {
				cancel()
				log.Printf("updated pullwick %s -> %s; restarting", Version, latest)
				return true
			}
		}
		cancel()
		if err != nil {
			log.Printf("auto-update: %v", err)
		}
	}
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
