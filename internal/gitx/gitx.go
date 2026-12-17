// Package gitx runs the git command-line tool.
package gitx

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Run runs git with extra env vars and returns trimmed stdout. Git never prompts for credentials.
func Run(ctx context.Context, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// IsAncestor reports whether commit a is an ancestor of (or equal to) commit b in repo.
func IsAncestor(ctx context.Context, repo, a, b string) bool {
	_, err := Run(ctx, nil, "-C", repo, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// BasicAuthEnv makes git send token as HTTP basic auth. It goes through env so the token
// never appears in a URL or the process list.
func BasicAuthEnv(token string) []string {
	basic := base64.StdEncoding.EncodeToString([]byte("pullwick:" + token))
	return []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic " + basic}
}
