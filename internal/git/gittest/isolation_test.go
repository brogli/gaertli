// Requirements: QA-MNT-03

package gittest

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/brogli/gaertli/internal/git"
)

func TestIsolationErrorReportsWhenNotIsolated(t *testing.T) {
	env := map[string]string{}
	get := func(key string) string { return env[key] }

	if msg := isolationError(get); !strings.Contains(msg, "gittest.Main") {
		t.Errorf("isolationError(unset) = %q, want a message naming gittest.Main", msg)
	}

	env["GIT_CONFIG_NOSYSTEM"] = "1"
	env["GIT_CONFIG_GLOBAL"] = "/tmp/whatever/.gitconfig"
	if msg := isolationError(get); msg != "" {
		t.Errorf("isolationError(isolated) = %q, want \"\"", msg)
	}
}

func TestNewStaysIsolatedWhenTheEnvironmentPointsAtAnotherRepo(t *testing.T) {
	outside := t.TempDir()
	Run(t, outside, "init")
	t.Setenv("GIT_DIR", filepath.Join(outside, ".git"))
	t.Setenv("GIT_WORK_TREE", outside)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outside, ".git", "index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "gittest.leak")
	t.Setenv("GIT_CONFIG_VALUE_0", "1")

	if err := git.UnsetRepoEnv(); err != nil {
		t.Fatal(err)
	}
	repo := New(t)
	Commit(t, repo.Dir, "f.txt", "x", "inside\n")

	if got := Out(t, outside, "rev-list", "--all", "--count"); got != "0" {
		t.Errorf("outside repo has %s commits, want 0", got)
	}
	if got := Out(t, repo.Dir, "config", "--list"); strings.Contains(got, "gittest.leak") {
		t.Errorf("inherited config key leaked into the test repo:\n%s", got)
	}
}

func TestIsolationErrorReportsAnInheritedRepoLocation(t *testing.T) {
	get := func(key string) string {
		return map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/x", "GIT_DIR": "/other/.git"}[key]
	}

	if msg := isolationError(get); !strings.Contains(msg, "GIT_DIR") {
		t.Errorf("isolationError = %q, want a message naming GIT_DIR", msg)
	}
}
