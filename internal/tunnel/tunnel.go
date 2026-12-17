// Package tunnel sets up and runs the Cloudflare Tunnels that expose the agent.
//
// Each machine runs two tunnels:
//   - "pullwick", shared by all your machines as replicas: the public host clients use.
//   - "pullwick-<machine>", this machine only: the host your other machines sync from.
package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
)

// SharedName is the tunnel every machine runs as a replica.
const SharedName = "pullwick"

type def struct{ name, host string }

func defs(st *store.Store) []def {
	return []def{
		{SharedName, st.Get(store.KeyHost)},
		{SharedName + "-" + st.Get(store.KeyMachine), st.Get(store.KeyPeerHost)},
	}
}

func dir(st *store.Store) string { return filepath.Join(st.Dir(), "tunnels") }

func interactive(args ...string) *exec.Cmd {
	cmd := exec.Command("cloudflared", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

func exists(name string) (bool, error) {
	out, err := exec.Command("cloudflared", "tunnel", "list", "-o", "json", "-n", name).Output()
	if err != nil {
		return false, fmt.Errorf("cloudflared tunnel list: %w", err)
	}
	var list []struct{ Name string }
	if err := json.Unmarshal(out, &list); err != nil {
		return false, err
	}
	for _, t := range list {
		if t.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// Setup logs in to Cloudflare if needed, creates or joins both tunnels, writes their configs and routes DNS.
// Safe to re-run.
func Setup(st *store.Store) error {
	if _, err := exec.LookPath("cloudflared"); err != nil {
		return fmt.Errorf("cloudflared not found: install it first (brew install cloudflared)")
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".cloudflared", "cert.pem")); err != nil {
		fmt.Println("Log in to Cloudflare and pick the zone for your domain:")
		if err := interactive("tunnel", "login").Run(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir(st), 0o700); err != nil {
		return err
	}
	for _, t := range defs(st) {
		cred := filepath.Join(dir(st), t.name+".json")
		if _, err := os.Stat(cred); err != nil {
			found, err := exists(t.name)
			if err != nil {
				return err
			}
			args := []string{"tunnel", "create", "--cred-file", cred, t.name}
			if found { // created by another of your machines: fetch credentials to run as a replica
				args = []string{"tunnel", "token", "--cred-file", cred, t.name}
			}
			if err := interactive(args...).Run(); err != nil {
				return fmt.Errorf("tunnel %s: %w", t.name, err)
			}
		}
		cfg := fmt.Sprintf("tunnel: %s\ncredentials-file: %s\nno-autoupdate: true\ningress:\n  - service: http://%s\n",
			t.name, cred, st.Get(store.KeyListen))
		if err := os.WriteFile(filepath.Join(dir(st), t.name+".yml"), []byte(cfg), 0o600); err != nil {
			return err
		}
		// Never overwrites an unrelated DNS record: cloudflared reports the clash and setup goes on.
		if err := interactive("tunnel", "route", "dns", t.name, t.host).Run(); err != nil {
			fmt.Printf("warning: DNS route %s -> %s: %v\n", t.host, t.name, err)
		}
	}
	return st.Set(store.KeyTunnel, "1")
}

// Run keeps cloudflared running for both tunnels until ctx ends, restarting it if it exits.
func Run(ctx context.Context, st *store.Store) {
	for _, t := range defs(st) {
		go func(t def) {
			for ctx.Err() == nil {
				cmd := exec.CommandContext(ctx, "cloudflared", "--config", filepath.Join(dir(st), t.name+".yml"), "tunnel", "run", t.name)
				cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
				err := cmd.Run()
				if ctx.Err() != nil {
					return
				}
				log.Printf("tunnel %s exited (%v), restarting in 5s", t.name, err)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
			}
		}(t)
	}
}
