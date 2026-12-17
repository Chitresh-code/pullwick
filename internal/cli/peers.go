package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

func cmdPair(a *app, _ []string) error {
	plain, t, err := a.st.CreateToken(store.AllWorkspaces, false, true, "peer", 0)
	if err != nil {
		return err
	}
	fmt.Printf("Run this on another device (token %s, revoke with `pullwick token revoke %s`):\n\n  pullwick peer add %s https://%s %s\n",
		t.ID, t.ID, a.st.Get(store.KeyMachine), a.st.Get(store.KeyPeerHost), plain)
	return nil
}

func cmdPeer(a *app, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: pullwick peer add|ls|rm")
	}
	switch args[0] {
	case "add":
		return peerAdd(a, args[1:])
	case "ls":
		return peerList(a)
	case "rm":
		if err := need(args[1:], 1, "peer rm NAME"); err != nil {
			return err
		}
		return a.st.DeletePeer(args[1])
	}
	return errors.New("usage: pullwick peer add|ls|rm")
}

func peerAdd(a *app, args []string) error {
	if err := need(args, 3, "peer add NAME URL TOKEN"); err != nil {
		return err
	}
	if !store.ValidName(args[0]) {
		return fmt.Errorf("bad peer name %q", args[0])
	}
	p := store.Peer{Name: args[0], URL: args[1], Token: args[2]}
	if err := a.st.PutPeer(p); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := syncer.FetchState(ctx, p); err != nil {
		fmt.Printf("Saved, but %s is not reachable right now: %v\n", p.Name, err)
		return nil
	}
	a.sy.SyncState(ctx)
	fmt.Printf("Paired with %s.\n", p.Name)
	return nil
}

func peerList(a *app) error {
	peers, err := a.st.Peers()
	if err != nil {
		return err
	}
	for _, p := range peers {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		status := "online"
		if _, err := syncer.FetchState(ctx, p); err != nil {
			status = "offline: " + err.Error()
		}
		cancel()
		fmt.Printf("%s\t%s\t%s\n", p.Name, p.URL, status)
	}
	return nil
}

func cmdSync(a *app, _ []string) error {
	ctx := context.Background()
	a.sy.SyncState(ctx)
	repos, err := a.st.Repos(false)
	if err != nil {
		return err
	}
	for _, r := range repos {
		if err := a.sy.SyncRepo(ctx, r, true); err != nil {
			fmt.Printf("%s/%s: %v\n", r.WS, r.Name, err)
		} else {
			fmt.Printf("%s/%s: ok\n", r.WS, r.Name)
		}
	}
	return nil
}
