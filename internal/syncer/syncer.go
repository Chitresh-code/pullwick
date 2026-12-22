// Package syncer keeps each served copy up to date from the local working repo and from peer machines,
// and replicates the repo and token tables between machines.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
)

// Syncer serializes work per repo so the background loop and request-time syncs never race.
type Syncer struct {
	st      *store.Store
	mu      sync.Mutex
	locks   map[string]chan struct{} // holds one value while locked
	lastErr map[string]string
}

func New(st *store.Store) *Syncer {
	return &Syncer{st: st, locks: map[string]chan struct{}{}, lastErr: map[string]string{}}
}

// lock waits for key until ctx ends, so a request never hangs behind a long first copy.
func (s *Syncer) lock(ctx context.Context, key string) (unlock func(), err error) {
	s.mu.Lock()
	l, ok := s.locks[key]
	if !ok {
		l = make(chan struct{}, 1)
		s.locks[key] = l
	}
	s.mu.Unlock()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("another sync of %s is still running: %w", key, ctx.Err())
	}
}

// logChange logs only when the result for key changes, so an offline peer is reported once, not every tick.
func (s *Syncer) logChange(key string, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	prev, seen := s.lastErr[key]
	s.lastErr[key] = msg
	s.mu.Unlock()
	switch {
	case prev == msg:
	case err != nil:
		log.Printf("%s: %v", key, err)
	case seen:
		log.Printf("%s: ok again", key)
	}
}

// EnsureMirror creates the bare repo that is served for ws/name, if missing.
func (s *Syncer) EnsureMirror(ctx context.Context, ws, name string) (string, error) {
	p := s.st.MirrorPath(ws, name)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if _, err := gitx.Run(ctx, nil, "init", "--bare", "-q", "-b", "main", p); err != nil {
		return "", err
	}
	for _, kv := range [][2]string{
		{"http.receivepack", "true"},
		{"receive.denyNonFastForwards", "true"}, // pushes can never rewrite or drop history
		{"receive.denyDeletes", "true"},
	} {
		if _, err := gitx.Run(ctx, nil, "-C", p, "config", kv[0], kv[1]); err != nil {
			return "", err
		}
	}
	return p, nil
}

// SyncRepo updates the served copy from the working repo and, when withPeers is set, from online peers.
func (s *Syncer) SyncRepo(ctx context.Context, r store.Repo, withPeers bool) error {
	unlock, err := s.lock(ctx, r.WS+"/"+r.Name)
	if err != nil {
		return err
	}
	defer unlock()
	mirror, err := s.EnsureMirror(ctx, r.WS, r.Name)
	if err != nil {
		return err
	}
	var errs []error
	if r.WorkPath != "" {
		errs = append(errs, fromWork(ctx, mirror, r))
	}
	if withPeers {
		peers, err := s.st.Peers()
		errs = append(errs, err)
		for _, p := range peers {
			if err := fromPeer(ctx, mirror, p, r); err != nil {
				errs = append(errs, fmt.Errorf("peer %s: %w", p.Name, err))
			}
		}
	}
	errs = append(errs, dropDeleted(ctx, mirror))
	err = errors.Join(errs...)
	if withPeers {
		s.logChange("record sync "+r.WS+"/"+r.Name, s.st.SetSyncResult(r.WS, r.Name, err))
	}
	return err
}

// Run syncs state and every repo, then waits `every`, until ctx ends. State has its own loop so that
// a long repo copy never delays token revocations.
func (s *Syncer) Run(ctx context.Context, every time.Duration) {
	state := func() {
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		s.SyncState(c)
	}
	state() // first, so the repo loop starts with the peers' repo lists
	go func() {
		for wait(ctx, every) {
			state()
		}
	}()
	for {
		repos, err := s.st.Repos(false)
		s.logChange("list repos", err)
		for _, r := range repos {
			// No time limit: a first copy can be large. fromPeer gives up on a peer that stops sending.
			s.logChange("sync "+r.WS+"/"+r.Name, s.SyncRepo(ctx, r, true))
		}
		if !wait(ctx, every) {
			return
		}
	}
}

// wait sleeps for d and reports false when ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
