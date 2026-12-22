package server

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cgi"
	"os"
	"strings"
	"time"

	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
)

const (
	svcUpload  = "git-upload-pack"  // fetch / clone / pull
	svcReceive = "git-receive-pack" // push
	maxPush    = 4 << 30
)

// route is a parsed git URL: /<ws>/<name>.git/<rest>.
type route struct{ ws, name, rest, service string }

func parseRoute(r *http.Request) (route, bool) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) != 3 || !strings.HasSuffix(parts[1], ".git") {
		return route{}, false
	}
	rt := route{ws: parts[0], name: strings.TrimSuffix(parts[1], ".git"), rest: parts[2], service: parts[2]}
	if !store.ValidName(rt.ws) || !store.ValidName(rt.name) {
		return route{}, false
	}
	if rt.rest == "info/refs" {
		rt.service = r.URL.Query().Get("service")
	}
	// Smart HTTP only: no dumb-HTTP file access to the repo directory.
	return rt, rt.service == svcUpload || rt.service == svcReceive
}

func (s *Server) serveGit(w http.ResponseWriter, r *http.Request) {
	rt, ok := parseRoute(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	entry := store.AuditEntry{TokenID: "-", WS: rt.ws, Repo: rt.name, Service: rt.service, IP: clientIP(r)}
	t, ok := s.authenticate(w, r)
	if !ok {
		entry.Status = http.StatusUnauthorized
		s.st.Audit(entry)
		return
	}
	sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
	entry.TokenID = t.ID
	defer func() { entry.Status = sw.code; s.st.Audit(entry) }()

	if !t.Allows(rt.ws) {
		http.Error(sw, "token not valid for this workspace", http.StatusForbidden)
		return
	}
	if rt.service == svcReceive && !t.CanWrite {
		http.Error(sw, "token is read-only", http.StatusForbidden)
		return
	}
	repo, ok := s.findRepo(r.Context(), rt.ws, rt.name)
	if !ok {
		http.Error(sw, "repository not found", http.StatusNotFound)
		return
	}

	// info/refs starts every fetch and push: bring in the newest commits first.
	// Peers skip the peer step, otherwise two machines would presync from each other forever.
	if rt.rest == "info/refs" {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		if err := s.sync.SyncRepo(ctx, repo, !t.Peer); err != nil {
			log.Printf("presync %s/%s: %v", rt.ws, rt.name, err)
		}
		cancel()
	}

	cleanup, err := unchunk(sw, r)
	if err != nil {
		http.Error(sw, "reading push: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer cleanup()

	h := &cgi.Handler{
		Path: s.gitBin,
		Args: []string{"http-backend"},
		Root: "/" + rt.ws + "/" + rt.name + ".git",
		Env: append(s.gitConfig(repo, t.Peer),
			"GIT_PROJECT_ROOT="+s.st.MirrorPath(rt.ws, rt.name),
			"GIT_HTTP_EXPORT_ALL=1",
			"REMOTE_USER=token-"+t.ID,
		),
	}
	h.ServeHTTP(sw, r)
}

// gitConfig is the environment that applies the repo's branch rules to one request. The served copy itself
// refuses every rewrite; that is lifted only for repos with a protected list, where the hooks decide instead.
func (s *Server) gitConfig(repo store.Repo, peer bool) []string {
	var kv [][2]string
	for _, ref := range syncer.HiddenRefs {
		kv = append(kv, [2]string{"receive.hideRefs", ref})
		if !peer {
			kv = append(kv, [2]string{"uploadpack.hideRefs", ref})
		}
	}
	if repo.Protected != "" {
		kv = append(kv, [2]string{"receive.denyNonFastForwards", "false"},
			[2]string{"receive.denyDeletes", "false"}, [2]string{"core.hooksPath", s.hooks})
	}
	env := []string{"PULLWICK_BIN=" + s.self, "PULLWICK_PROTECTED=" + repo.Protected, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(kv))}
	for i, c := range kv {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, c[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, c[1]))
	}
	return env
}

// findRepo looks the repo up, pulling peer state once if it is unknown (shared on another machine, not yet replicated).
func (s *Server) findRepo(ctx context.Context, ws, name string) (store.Repo, bool) {
	if r, ok := s.st.Repo(ws, name); ok && !r.Deleted {
		return r, true
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	s.sync.SyncState(c)
	cancel()
	r, ok := s.st.Repo(ws, name)
	return r, ok && !r.Deleted
}

// unchunk spools a chunked request body to a temp file. git sends pushes over 1 MiB chunked,
// and net/http/cgi rejects chunked bodies with 400.
func unchunk(w http.ResponseWriter, r *http.Request) (cleanup func(), err error) {
	if r.Method != http.MethodPost || r.ContentLength >= 0 {
		return func() {}, nil
	}
	f, err := os.CreateTemp("", "pullwick-push-*")
	if err != nil {
		return func() {}, err
	}
	cleanup = func() { f.Close(); os.Remove(f.Name()) }
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxPush))
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		cleanup()
		return func() {}, err
	}
	r.Body, r.ContentLength, r.TransferEncoding = f, n, nil
	return cleanup, nil
}
