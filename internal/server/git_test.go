package server

import (
	"strings"
	"testing"

	"github.com/Chitresh-code/pullwick/internal/store"
)

func TestGitConfigLiftsRulesOnlyWithAProtectedList(t *testing.T) {
	s := &Server{hooks: "/h"}
	for protected, lifted := range map[string]bool{"": false, "main": true} {
		env := strings.Join(s.gitConfig(store.Repo{Protected: protected}, false), "\n")
		for _, key := range []string{"receive.denyNonFastForwards", "receive.denyDeletes", "core.hooksPath"} {
			if strings.Contains(env, key) != lifted {
				t.Errorf("protected %q: %s present = %v", protected, key, !lifted)
			}
		}
		if !strings.Contains(env, "uploadpack.hideRefs") {
			t.Error("internal refs shown to clients")
		}
	}
	if env := strings.Join(s.gitConfig(store.Repo{}, true), "\n"); strings.Contains(env, "uploadpack.hideRefs") {
		t.Error("internal refs hidden from peers")
	}
}
