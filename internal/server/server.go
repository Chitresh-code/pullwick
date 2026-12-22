// Package server is the agent's HTTP handler: git smart-HTTP for clients and peers, plus the peer state endpoint.
package server

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

// HealthPath answers "ok <machine>" without auth.
const HealthPath = "/_pullwick/health"

type Server struct {
	st     *store.Store
	sync   *syncer.Syncer
	gitBin string
	self   string // this binary, run by the git hooks
	hooks  string // core.hooksPath for pushes that may rewrite branches
}

func New(st *store.Store, sy *syncer.Syncer) (*Server, error) {
	g, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	hooks := filepath.Join(st.Dir(), "hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		return nil, err
	}
	for _, h := range []string{"update", "post-receive"} {
		script := "#!/bin/sh\nexec \"$PULLWICK_BIN\" hook " + h + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(hooks, h), []byte(script), 0o700); err != nil {
			return nil, err
		}
	}
	return &Server{st: st, sync: sy, gitBin: g, self: self, hooks: hooks}, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case HealthPath:
		w.Write([]byte("ok " + s.st.Get(store.KeyMachine) + "\n"))
	case syncer.StatePath:
		s.serveState(w, r)
	default:
		s.serveGit(w, r)
	}
}

// authenticate checks HTTP basic auth (any username, token as password) and writes 401 on failure.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (store.Token, bool) {
	if _, pass, ok := r.BasicAuth(); ok {
		if t, err := s.st.CheckToken(pass); err == nil {
			return t, true
		}
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="pullwick"`)
	http.Error(w, "pullwick: token required (use any username, the token as password)", http.StatusUnauthorized)
	return store.Token{}, false
}

// serveState gives peers the repo list and token hashes so either machine can serve any request.
func (s *Server) serveState(w http.ResponseWriter, r *http.Request) {
	t, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	if !t.Peer {
		http.Error(w, "peer token required", http.StatusForbidden)
		return
	}
	repos, err1 := s.st.Repos(true)
	toks, err2 := s.st.Tokens()
	if err1 != nil || err2 != nil {
		http.Error(w, "state read failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(syncer.State{Machine: s.st.Get(store.KeyMachine), Repos: repos, Tokens: toks})
}

// clientIP trusts CF-Connecting-IP because the listener is loopback-only and fed by cloudflared.
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
