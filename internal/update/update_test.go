package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.2.0", "1.1.9", true}, {"1.10.0", "1.9.0", true}, {"2.0.0", "1.99.99", true},
		{"1.2.0", "1.2.0", false}, {"1.1.0", "1.2.0", false}, {"dev", "1.0.0", false}, {"1.2", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// fakeRelease serves /releases/latest and the files of release v, built the way release.yml builds them.
func fakeRelease(t *testing.T, v string, binary []byte, corrupt bool) {
	name := fmt.Sprintf("pullwick_%s_%s_%s", v, runtime.GOOS, runtime.GOARCH)
	var buf bytes.Buffer
	archive := name + ".tar.gz"
	if runtime.GOOS == "windows" {
		archive = name + ".zip"
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(name + "/pullwick.exe")
		w.Write(binary)
		zw.Close()
	} else {
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(&tar.Header{Name: name + "/README.md", Mode: 0o644, Size: 2})
		tw.Write([]byte("hi"))
		tw.WriteHeader(&tar.Header{Name: name + "/pullwick", Mode: 0o755, Size: int64(len(binary))})
		tw.Write(binary)
		tw.Close()
		gz.Close()
	}
	sum := sha256.Sum256(buf.Bytes())
	if corrupt {
		sum[0] ^= 1
	}
	sums := hex.EncodeToString(sum[:]) + "  " + archive + "\n"

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := releaseKey
	releaseKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { releaseKey = oldKey })
	sig := ed25519.Sign(priv, []byte(sums))

	mux := http.NewServeMux()
	mux.HandleFunc("/releases/download/v"+v+"/checksums.txt.sig", func(w http.ResponseWriter, r *http.Request) { w.Write(sig) })
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v"+v, http.StatusFound)
	})
	mux.HandleFunc("/releases/download/v"+v+"/checksums.txt", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sums)) })
	mux.HandleFunc("/releases/download/v"+v+"/"+archive, func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := Releases
	Releases = srv.URL + "/releases"
	t.Cleanup(func() { Releases = old })
}

func TestLatestAndInstall(t *testing.T) {
	fakeRelease(t, "1.2.0", []byte("new binary"), false)
	ctx := context.Background()
	v, err := Latest(ctx)
	if err != nil || v != "1.2.0" {
		t.Fatalf("Latest() = %q, %v", v, err)
	}
	exe := filepath.Join(t.TempDir(), "pullwick")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	if err := Install(ctx, v, exe); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new binary" {
		t.Fatalf("binary not replaced: %q", got)
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	fakeRelease(t, "1.2.0", []byte("tampered"), true)
	exe := filepath.Join(t.TempDir(), "pullwick")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	if err := Install(context.Background(), "1.2.0", exe); err == nil {
		t.Fatal("installed despite checksum mismatch")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old binary" {
		t.Fatalf("old binary changed: %q", got)
	}
}

func TestInstallRejectsWrongKey(t *testing.T) {
	realKey := releaseKey
	fakeRelease(t, "1.2.0", []byte("tampered"), false)
	releaseKey = realKey // the fake release is signed with a different key
	exe := filepath.Join(t.TempDir(), "pullwick")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	if err := Install(context.Background(), "1.2.0", exe); err == nil {
		t.Fatal("installed a release signed with the wrong key")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old binary" {
		t.Fatalf("old binary changed: %q", got)
	}
}

// TestDistSignature runs in the release workflow: the files about to be published must verify with
// the key compiled into the binaries, or no agent could update to them.
func TestDistSignature(t *testing.T) {
	dir := os.Getenv("PULLWICK_DIST")
	if dir == "" {
		t.Skip("PULLWICK_DIST not set")
	}
	sums, err := os.ReadFile(filepath.Join(dir, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, "checksums.txt.sig"))
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySignature(sums, sig); err != nil {
		t.Fatal(err)
	}
}
