package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/Chitresh-code/pullwick/internal/store"
)

// State is what a machine shares with its peers at /_pullwick/state. Tokens carry hashes only.
type State struct {
	Machine string        `json:"machine"`
	Repos   []store.Repo  `json:"repos"`
	Tokens  []store.Token `json:"tokens"`
}

// StatePath is the peer-only endpoint serving State.
const StatePath = "/_pullwick/state"

// FetchState reads a peer's State.
func FetchState(ctx context.Context, p store.Peer) (State, error) {
	var st State
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL+StatePath, nil)
	if err != nil {
		return st, err
	}
	req.SetBasicAuth("pullwick", p.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return st, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return st, fmt.Errorf("state: HTTP %d", res.StatusCode)
	}
	return st, json.NewDecoder(res.Body).Decode(&st)
}

// SyncState merges repo and token tables from every reachable peer.
// The newest update wins, except that a revoked token stays revoked.
func (s *Syncer) SyncState(ctx context.Context) {
	unlock, err := s.lock(ctx, "_state")
	if err != nil {
		return // the sync that holds the lock is fetching the same state
	}
	defer unlock()
	peers, err := s.st.Peers()
	if err != nil {
		log.Printf("list peers: %v", err)
		return
	}
	for _, p := range peers {
		st, err := FetchState(ctx, p)
		s.logChange("state from "+p.Name, err)
		if err != nil {
			continue
		}
		if err := s.mergeTokens(st.Tokens); err != nil {
			log.Printf("merge tokens from %s: %v", p.Name, err)
		}
		if err := s.mergeRepos(st.Repos); err != nil {
			log.Printf("merge repos from %s: %v", p.Name, err)
		}
	}
}

func (s *Syncer) mergeTokens(in []store.Token) error {
	toks, err := s.st.Tokens()
	if err != nil {
		return err
	}
	local := make(map[string]store.Token, len(toks))
	for _, t := range toks {
		local[t.ID] = t
	}
	for _, t := range in {
		l, ok := local[t.ID]
		if ok && t.UpdatedAt <= l.UpdatedAt && (!t.Revoked || l.Revoked) {
			continue
		}
		t.Revoked = t.Revoked || l.Revoked
		if err := s.st.PutToken(t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Syncer) mergeRepos(in []store.Repo) error {
	for _, r := range in {
		if !store.ValidName(r.WS) || !store.ValidName(r.Name) {
			continue // never trust a peer with path segments
		}
		l, ok := s.st.Repo(r.WS, r.Name)
		if ok && r.UpdatedAt <= l.UpdatedAt {
			continue
		}
		// Keep our own work_path/branches; the rest comes from the peer.
		if r.Protected != "" { // versions before 1.4 do not send it
			l.Protected = r.Protected
		}
		l.WS, l.Name, l.Deleted, l.UpdatedAt = r.WS, r.Name, r.Deleted, r.UpdatedAt
		if err := s.st.PutRepo(l); err != nil {
			return err
		}
	}
	return nil
}
