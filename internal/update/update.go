// Package update replaces the running pullwick binary with a release from GitHub Releases.
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Releases is where releases are published. PULLWICK_RELEASES_URL overrides it for mirrors and tests.
var Releases = envOr("PULLWICK_RELEASES_URL", "https://github.com/Chitresh-code/pullwick/releases")

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return strings.TrimRight(v, "/")
	}
	return def
}

// releaseKey is the base64 Ed25519 public key that signs checksums.txt. The private half is the
// RELEASE_SIGNING_KEY secret in GitHub Actions. Installed agents reject releases signed by any other key.
var releaseKey = "3BfmX+HCSyG3DzGzQewA/ctyNDKsVSb081zwVS4BOsY="

const maxArchive = 200 << 20

var client = &http.Client{
	Timeout: 2 * time.Minute,
	// Latest's HEAD request reads the redirect itself: /latest points at /tag/vX.Y.Z.
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.Method == http.MethodHead {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

// Latest returns the newest released version, e.g. "1.2.0".
func Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, Releases+"/latest", nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	_, v, ok := strings.Cut(res.Header.Get("Location"), "/tag/v")
	if !ok || parse(v) == nil {
		return "", fmt.Errorf("no release found (HTTP %d)", res.StatusCode)
	}
	return v, nil
}

// Newer reports whether version a is newer than b. Unparseable versions are never newer.
func Newer(a, b string) bool {
	pa, pb := parse(a), parse(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

// Valid reports whether v is a release version such as "1.2.0".
func Valid(v string) bool { return parse(v) != nil }

// parse turns "1.2.3" into [1 2 3], or nil.
func parse(v string) []int {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// Install downloads version v for this OS and CPU, checks it against the release's signed
// checksums.txt, and replaces the binary at exe. The running process keeps its old code until it restarts.
func Install(ctx context.Context, v, exe string) error {
	if parse(v) == nil {
		return fmt.Errorf("bad version %q", v)
	}
	name := fmt.Sprintf("pullwick_%s_%s_%s", v, runtime.GOOS, runtime.GOARCH)
	archive := name + ".tar.gz"
	bin := "pullwick"
	if runtime.GOOS == "windows" {
		archive, bin = name+".zip", "pullwick.exe"
	}
	base := Releases + "/download/v" + v + "/"
	sums, err := get(ctx, base+"checksums.txt")
	if err != nil {
		return err
	}
	sig, err := get(ctx, base+"checksums.txt.sig")
	if err != nil {
		return fmt.Errorf("release v%s has no usable signature: %w", v, err)
	}
	if err := verifySignature(sums, sig); err != nil {
		return err
	}
	data, err := get(ctx, base+archive)
	if err != nil {
		return err
	}
	if err := verify(sums, archive, data); err != nil {
		return err
	}
	binary, err := extract(data, archive, name+"/"+bin)
	if err != nil {
		return err
	}
	return replace(exe, binary)
}

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", path.Base(url), res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxArchive+1))
	if len(b) > maxArchive {
		return nil, fmt.Errorf("download %s: larger than %d bytes", path.Base(url), maxArchive)
	}
	return b, err
}

// verifySignature checks that sig is releaseKey's Ed25519 signature of sums.
func verifySignature(sums, sig []byte) error {
	key, err := base64.StdEncoding.DecodeString(releaseKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("bad release public key")
	}
	if !ed25519.Verify(key, sums, sig) {
		return errors.New("checksums.txt is not signed by the pullwick release key")
	}
	return nil
}

// verify checks data against the "<sha256>  <file>" line for file in a checksums.txt.
func verify(sums []byte, file string, data []byte) error {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[1] == file {
			got := sha256.Sum256(data)
			if hex.EncodeToString(got[:]) != f[0] {
				return fmt.Errorf("checksum mismatch for %s", file)
			}
			return nil
		}
	}
	return fmt.Errorf("checksums.txt has no entry for %s", file)
}

// extract returns the file at member inside a .tar.gz or .zip archive.
func extract(data []byte, archive, member string) ([]byte, error) {
	if strings.HasSuffix(archive, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		f, err := zr.Open(member)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", archive, err)
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, maxArchive))
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s has no %s", archive, member)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == member {
			return io.ReadAll(io.LimitReader(tr, maxArchive))
		}
	}
}

// replace swaps in the new binary with renames in exe's directory, so a failure leaves the old one.
func replace(exe string, binary []byte) error {
	tmp := exe + ".new"
	if err := os.WriteFile(tmp, binary, 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// Windows cannot overwrite a running .exe but can rename it.
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
