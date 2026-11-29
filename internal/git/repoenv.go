package git

import (
	"os"
	"os/exec"
	"strings"
)

// UnsetRepoEnv removes from the process environment every variable that makes
// git pick a repository or config other than the one in the working directory
// (GIT_DIR, GIT_INDEX_FILE, GIT_CONFIG_COUNT and its KEY/VALUE pairs, ...),
// as a git-spawned parent such as a hook or rebase --exec exports them. The
// list comes from git itself, so it follows git's version.
func UnsetRepoEnv() error {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		return err
	}
	for name := range strings.FieldsSeq(string(out)) {
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	// GIT_CONFIG_COUNT's entries are not in git's list.
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
			if err := os.Unsetenv(name); err != nil {
				return err
			}
		}
	}
	return nil
}
