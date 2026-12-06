// Package mkrepo builds a deterministic reference git repository via git
// fast-import, for perf benchmarking. tools/bench imports Build/Config/
// Params directly; tools/mkrepo/cmd/mkrepo is its CLI entry point.
package mkrepo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"

	"github.com/brogli/gaertli/internal/git"
)

// Config is the reference repo's shape.
type Config struct {
	Commits         int
	FeatureBranches int // open side by side, each merged and restarted in turn
	TagCount        int
	MergeEvery      int // merge a feature branch into main this often
	Worktrees       int
	Seed            int64
}

// Params is docs/requirements/quality.md's reference repo: 100k commits and
// a graph about as wide as git.git's, some 28 lines side by side.
var Params = Config{Commits: 100_000, FeatureBranches: 28, TagCount: 50, MergeEvery: 20, Worktrees: 3, Seed: 42}

const generatorVersion = "v2" // bumped by hand whenever stream's own logic changes

// Fingerprint is Build's cache key: generatorVersion plus every Config
// field, one short deterministic string.
func (cfg Config) Fingerprint() string {
	return fmt.Sprintf("%s-%d-%d-%d-%d-%d-%d", generatorVersion,
		cfg.Commits, cfg.FeatureBranches, cfg.TagCount, cfg.MergeEvery, cfg.Worktrees, cfg.Seed)
}

const fingerprintFile = ".mkrepo-fingerprint"

// runner runs every git call Build makes; a package var, so tests can count
// the calls through its Log.
var runner = git.Runner{}

// Build makes dir a checkout matching cfg: a cache hit if dir already holds
// a ".mkrepo-fingerprint" file equal to cfg.Fingerprint() (no git process
// runs); otherwise wipes dir and cfg.Worktrees sibling directories and
// rebuilds it via git fast-import.
func Build(ctx context.Context, dir string, cfg Config) error {
	if cfg.FeatureBranches > 0 && cfg.MergeEvery <= 0 {
		return fmt.Errorf("mkrepo: %d feature branches need MergeEvery > 0", cfg.FeatureBranches)
	}
	fp := cfg.Fingerprint()
	if current, err := os.ReadFile(filepath.Join(dir, fingerprintFile)); err == nil && string(current) == fp {
		return nil
	}

	// An inherited GIT_DIR would send every call below into another repo.
	if err := git.UnsetRepoEnv(); err != nil {
		return err
	}
	home, err := os.MkdirTemp("", "mkrepo-home")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(home) }()
	run := isolatedGit(ctx, dir, home)

	if err := wipe(dir, cfg.Worktrees); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := run(nil, "init", "--quiet", "--initial-branch=main"); err != nil {
		return err
	}

	var buf bytes.Buffer
	stream(&buf, cfg)
	if err := run(buf.Bytes(), "fast-import", "--quiet"); err != nil {
		return err
	}
	if err := run(nil, "checkout", "--quiet", "main"); err != nil {
		return err
	}
	if err := addWorktrees(run, dir, cfg); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, fingerprintFile), []byte(fp), 0o644)
}

// wipe removes dir and its worktree sibling directories, so a rebuild never
// mixes stale state with the new history.
func wipe(dir string, worktrees int) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for i := 1; i <= worktrees; i++ {
		if err := os.RemoveAll(worktreeDir(dir, i)); err != nil {
			return err
		}
	}
	return nil
}

func worktreeDir(dir string, n int) string {
	return fmt.Sprintf("%s-wt%d", dir, n)
}

// addWorktrees adds cfg.Worktrees sibling worktrees: one on an existing
// feature branch, the rest detached at an older commit on main.
func addWorktrees(run gitFunc, dir string, cfg Config) error {
	for i := 1; i <= cfg.Worktrees; i++ {
		wt := worktreeDir(dir, i)
		args := []string{"worktree", "add", "--quiet"}
		if i == 1 && cfg.FeatureBranches > 0 {
			args = append(args, wt, featureBranchName(1))
		} else {
			args = append(args, "--detach", wt, fmt.Sprintf("main~%d", i))
		}
		if err := run(nil, args...); err != nil {
			return err
		}
	}
	return nil
}

// gitFunc runs git with args in the repo Build makes, stdin piped to it.
type gitFunc func(stdin []byte, args ...string) error

// isolatedGit runs git in dir with HOME and git's global config at home and
// the system config disabled, so Build never reads the developer's own git
// configuration.
func isolatedGit(ctx context.Context, dir, home string) gitFunc {
	env := []string{"HOME=" + home, "GIT_CONFIG_GLOBAL=" + filepath.Join(home, ".gitconfig"), "GIT_CONFIG_NOSYSTEM=1"}
	return func(stdin []byte, args ...string) error {
		_, err := runner.Run(ctx, git.Call{Dir: dir, Args: args, Stdin: stdin, Env: env})
		return err
	}
}

const (
	authorName  = "mkrepo"
	authorEmail = "mkrepo@gaertli.invalid"
	baseTime    = 1_700_000_000 // fixed epoch, deterministic across runs
)

func featureBranchName(n int) string { return fmt.Sprintf("feature-%d", n) }

// stream writes cfg's deterministic git fast-import stream to w, one commit
// per step. Every cfg.MergeEvery steps the longest-open feature branch is
// merged into "main", once it has a commit of its own since its last merge;
// otherwise steps alternate between "main" and the feature branches in
// rotation. A feature branch starts off main's tip with its first commit,
// and again with its first commit after each merge, so cfg.FeatureBranches
// branches stay open side by side across the history, as in a project with
// many long-lived topics. cfg.Seed picks the steps that tag main's tip.
func stream(w io.Writer, cfg Config) {
	rng := rand.New(rand.NewPCG(uint64(cfg.Seed), uint64(cfg.Seed>>32)+1))
	fi := &fastImport{w: w}
	tagAt := schedulePositions(rng, cfg.Commits, cfg.TagCount)

	var queue []string         // feature branches, next to merge first
	fresh := map[string]bool{} // branch -> its next commit starts it off main's tip
	for n := range cfg.FeatureBranches {
		queue = append(queue, featureBranchName(n+1))
		fresh[queue[n]] = true
	}
	tip := map[string]int{} // branch -> its current tip's mark
	tagged := 0

	for i := range cfg.Commits {
		switch {
		case len(queue) > 0 && (i+1)%cfg.MergeEvery == 0 && !fresh[queue[0]]:
			branch := queue[0]
			queue = append(queue[1:], branch)
			tip["main"] = fi.merge("main", "merge "+branch, tip[branch])
			fresh[branch] = true

		case len(queue) > 0 && i%2 == 1:
			branch := featureBranchName(i/2%len(queue) + 1)
			from := ""
			if fresh[branch] {
				from = "main"
				fresh[branch] = false
			}
			tip[branch] = fi.commit(branch, "advance "+branch, from)

		default:
			tip["main"] = fi.commit("main", fmt.Sprintf("commit %d", i), "")
		}

		if tagged < len(tagAt) && i == tagAt[tagged] {
			fi.tag(fmt.Sprintf("v0.%d.0", tagged+1), tip["main"])
			tagged++
		}
	}
}

// schedulePositions returns count strictly increasing, seed-jittered
// positions in [0, total), evenly spread across the range.
func schedulePositions(rng *rand.Rand, total, count int) []int {
	if count == 0 {
		return nil
	}
	step := total / (count + 1)
	positions := make([]int, count)
	prev := -1
	for i := range positions {
		pos := step * (i + 1)
		if step > 1 {
			pos += rng.IntN(step) - step/2
		}
		pos = min(max(pos, prev+1), total-1)
		positions[i] = pos
		prev = pos
	}
	return positions
}

// fastImport writes a git fast-import stream. Own code: no maintained Go
// library builds one under a permissive licence.
type fastImport struct {
	w    io.Writer
	mark int
}

// commit writes one blob and one commit that modifies it, on ref; from, if
// not "", is the ref whose tip ref starts over from (ref's own tip is
// otherwise implicit from the stream so far).
// Returns the commit's own mark.
func (fi *fastImport) commit(ref, message, from string) int {
	parent := ""
	if from != "" {
		parent = "from refs/heads/" + from + "\n"
	}
	return fi.writeCommit(ref, message, parent)
}

// merge writes a merge commit on ref whose first parent is ref's own
// current tip (implicit) and whose second parent is otherMark.
func (fi *fastImport) merge(ref, message string, otherMark int) int {
	return fi.writeCommit(ref, message, fmt.Sprintf("merge :%d\n", otherMark))
}

// writeCommit writes a blob holding message and a commit on ref that sets
// file.txt to it, with parents as its from/merge lines. Returns the
// commit's mark.
func (fi *fastImport) writeCommit(ref, message, parents string) int {
	blobMark := fi.blob(message)
	fi.mark++
	when := baseTime + fi.mark
	data := message + "\n"
	_, _ = fmt.Fprintf(fi.w, "commit refs/heads/%s\nmark :%d\nauthor %s <%s> %d +0000\ncommitter %s <%s> %d +0000\ndata %d\n%s%sM 100644 :%d file.txt\n\n",
		ref, fi.mark, authorName, authorEmail, when, authorName, authorEmail, when, len(data), data, parents, blobMark)
	return fi.mark
}

// blob writes one blob command and returns its mark.
func (fi *fastImport) blob(content string) int {
	fi.mark++
	data := content + "\n"
	_, _ = fmt.Fprintf(fi.w, "blob\nmark :%d\ndata %d\n%s\n", fi.mark, len(data), data)
	return fi.mark
}

// tag writes a lightweight tag ref at commitMark.
func (fi *fastImport) tag(name string, commitMark int) {
	_, _ = fmt.Fprintf(fi.w, "reset refs/tags/%s\nfrom :%d\n\n", name, commitMark)
}
