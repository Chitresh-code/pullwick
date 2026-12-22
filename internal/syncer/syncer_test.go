package syncer

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chitresh-code/pullwick/internal/gitx"
	"github.com/Chitresh-code/pullwick/internal/store"
)

func TestLockGivesUpWhenContextEnds(t *testing.T) {
	s := New(nil)
	unlock, err := s.lock(context.Background(), "ws/repo")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.lock(ctx, "ws/repo"); err == nil {
		t.Fatal("got a lock that is held")
	}
	unlock()
	if _, err := s.lock(context.Background(), "ws/repo"); err != nil {
		t.Fatalf("lock not released: %v", err)
	}
}

// slowWriter sends small pieces with pauses, like a slow link.
type slowWriter struct{ http.ResponseWriter }

func (w slowWriter) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		k := min(len(b), 16<<10)
		m, err := w.ResponseWriter.Write(b[:k])
		n += m
		if err != nil {
			return n, err
		}
		w.ResponseWriter.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		b = b[k:]
	}
	return n, nil
}

func TestFromPeerSlowAndStalled(t *testing.T) {
	old := stallSeconds
	stallSeconds = "2"
	t.Cleanup(func() { stallSeconds = old })
	ctx := context.Background()
	git := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(ctx, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	root := t.TempDir()
	src := filepath.Join(root, "ws", "repo.git")
	git("init", "-q", "-b", "main", src)
	big := make([]byte, 1500<<10) // about 5 s through slowWriter, longer than stallSeconds
	rand.Read(big)
	if err := os.WriteFile(filepath.Join(src, "big"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	git("-C", src, "add", "big")
	git("-C", src, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "big")
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{Path: gitBin, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	repo := store.Repo{WS: "ws", Name: "repo"}
	fetch := func(pack http.HandlerFunc) (string, time.Duration, error) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/git-upload-pack") {
				pack(w, r)
				return
			}
			backend.ServeHTTP(w, r)
		}))
		defer srv.Close()
		mirror := filepath.Join(t.TempDir(), "mirror")
		git("init", "-q", "--bare", "-b", "main", mirror)
		start := time.Now()
		err := fromPeer(ctx, mirror, store.Peer{Name: "p", URL: srv.URL, Token: "x"}, repo)
		return mirror, time.Since(start), err
	}

	mirror, took, err := fetch(func(w http.ResponseWriter, r *http.Request) { backend.ServeHTTP(slowWriter{w}, r) })
	if err != nil {
		t.Fatalf("slow peer: %v", err)
	}
	if took < 3*time.Second {
		t.Fatalf("copy took %v, too fast to show that a slow copy outlives the stall limit", took)
	}
	if got, want := git("-C", mirror, "rev-parse", "main"), git("-C", src, "rev-parse", "main"); got != want {
		t.Errorf("slow peer: main is %s, want %s", got, want)
	}

	if _, took, err = fetch(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // the server notices a hang-up only once the body is read
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}); err == nil || took > 15*time.Second {
		t.Errorf("stalled peer: err %v after %v", err, took)
	}
}
