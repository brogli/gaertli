package services

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/git"
	"github.com/brogli/gaertli/internal/jobs"
	"github.com/brogli/gaertli/internal/session"
)

// remoteTimeout is git.Call's own safety-net Timeout for a remote call,
// generous on purpose: the job's own cancel through ctx is the real limit.
const remoteTimeout = time.Hour

// runRemote runs call, a --progress remote call, in wt live, reporting every
// parsed line, and classifies a failed sign-in with remapAuthFailed. A line
// with no percent keeps the last known percent and updates only the
// message, so a status line between two percent phases never blanks the
// job's progress bar.
func runRemote(ctx context.Context, wt *session.Worktree, call git.Call, progress jobs.Progress) (git.Result, error) {
	percent := -1
	call.Dir, call.Timeout = wt.Path, remoteTimeout
	result, err := wt.Runner.StreamErr(ctx, call, func(line []byte) error {
		if p, message, ok := git.ParseProgressLine(line); ok {
			percent = p
			progress(percent, message)
		} else {
			progress(percent, string(line))
		}
		return nil
	})
	return result, remapAuthFailed(err, result)
}

// Fetch implements core.API.
func (c *Core) Fetch(ctx context.Context, id core.WorktreeID, remote string) (string, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return "", err
	}
	jobID := wt.Repo.Jobs().StartForRemote(ctx, core.FetchJob, remote, func(ctx context.Context, progress jobs.Progress) (any, error) {
		return fetch(ctx, wt, remote, progress)
	})
	return string(jobID), nil
}

// fetchTagsEnv is the environment variable fetchTagsConfig sets each
// remote's remote.<name>.tagOpt from.
const fetchTagsEnv = "GAERTLI_FETCH_TAGS"

// fetch is Fetch's job: fetch --prune of remote, or of every remote if "",
// with every tag of each remote whose tagOpt is unset. A failure that is
// only local tags the remote moved ends done, naming them.
func fetch(ctx context.Context, wt *session.Worktree, remote string, progress jobs.Progress) (any, error) {
	remotes := []string{remote}
	if remote == "" {
		var err error
		if remotes, err = remoteNames(ctx, wt.Runner, wt.Path); err != nil {
			return nil, err
		}
	}
	args, err := fetchTagsConfig(ctx, wt.Runner, wt.Path, remotes)
	if err != nil {
		return nil, err
	}
	args = append(args, "fetch", "--porcelain", "--prune", "--progress")
	if remote == "" {
		args = append(args, "--all")
	} else {
		args = append(args, remote)
	}
	result, err := runRemote(ctx, wt, git.Call{Args: args, Env: []string{fetchTagsEnv + "=--tags"}}, progress)
	kept := keptTags(result)
	if err != nil && (len(kept) == 0 || !onlyTagsRejected(err, result)) {
		return nil, err
	}
	return core.FetchResult{KeptTags: kept}, nil
}

// fetchTagsConfig is the git options, to go before "fetch", that set
// remote.<name>.tagOpt to fetchTagsEnv's value for each of remotes that has
// no tagOpt of its own. --config-env, unlike -c, takes a name containing
// "=", which a remote's may.
func fetchTagsConfig(ctx context.Context, r git.Runner, dir string, remotes []string) ([]string, error) {
	var args []string
	for _, name := range remotes {
		key := "remote." + name + ".tagOpt"
		opt, err := configValue(ctx, r, dir, key)
		if err != nil {
			return nil, err
		}
		if opt == "" {
			args = append(args, "--config-env="+key+"="+fetchTagsEnv)
		}
	}
	return args, nil
}

// keptTags are the short names, sorted, of the local tags a fetch
// --porcelain refused to move.
func keptTags(result git.Result) []string {
	var kept []string
	for line := range strings.Lines(string(result.Stdout)) {
		if tag, ok := keptTag(line); ok {
			kept = append(kept, tag)
		}
	}
	slices.Sort(kept)
	return slices.Compact(kept)
}

// keptTag is the short name of the tag a fetch --porcelain line
// ("<flag> <old> <new> <ref>") refused to move, if it is one: flag "!" on
// an existing ref under refs/tags/. A tag fetch never forces, so that is
// always git's "would clobber existing tag".
func keptTag(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) != 4 || fields[0] != "!" || strings.Trim(fields[1], "0") == "" {
		return "", false
	}
	return strings.CutPrefix(fields[3], "refs/tags/")
}

// onlyTagsRejected reports whether a failed fetch --porcelain failed only
// for keptTags: git's own failure, every "!" line a kept tag, and no stderr
// line saying anything else went wrong. With several remotes, git adds
// "error: could not fetch <remote>" for each that had a refused ref.
func onlyTagsRejected(err error, result git.Result) bool {
	if gitFailure(err) == nil {
		return false
	}
	for line := range strings.Lines(string(result.Stdout)) {
		if _, kept := keptTag(line); strings.HasPrefix(line, "!") && !kept {
			return false
		}
	}
	for line := range strings.Lines(string(result.Stderr)) {
		if strings.HasPrefix(line, "fatal:") ||
			strings.HasPrefix(line, "error:") && !strings.HasPrefix(line, "error: could not fetch ") {
			return false
		}
	}
	return true
}

// Pull implements core.API.
func (c *Core) Pull(ctx context.Context, id core.WorktreeID, mode core.PullMode) (string, error) {
	return c.startPull(ctx, id, mode, integrateStep)
}

// PullWithStash implements core.API.
func (c *Core) PullWithStash(ctx context.Context, id core.WorktreeID, mode core.PullMode) (string, error) {
	return c.startPull(ctx, id, mode, integrateWithStash)
}

// startPull starts a pull job: a fetch without a lock, then integrate
// under wt's write lock.
func (c *Core) startPull(ctx context.Context, id core.WorktreeID, mode core.PullMode, integrate func(context.Context, *session.Worktree, []string) error) (string, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return "", err
	}
	integrateArgs, err := pullIntegrateArgs(ctx, wt.Runner, wt.Path, mode)
	if err != nil {
		return "", err
	}
	jobID := wt.Repo.Jobs().Start(ctx, core.PullJob, func(ctx context.Context, progress jobs.Progress) (any, error) {
		if _, err := runRemote(ctx, wt, git.Call{Args: []string{"fetch", "--prune", "--progress"}}, progress); err != nil {
			return nil, err
		}
		wt.Lock()
		defer wt.Unlock()
		return nil, integrate(ctx, wt, integrateArgs)
	})
	return string(jobID), nil
}

// Push implements core.API.
func (c *Core) Push(ctx context.Context, id core.WorktreeID, remote, branch string) (string, error) {
	args := []string{"push", "--porcelain", "--progress"}
	firstPush := remote != ""
	if firstPush {
		// The branch as named by the caller, not HEAD: HEAD may have moved
		// to another branch since the caller last asked (PushTarget or the
		// refs store) which branch to push.
		args = append(args, "--set-upstream", remote, "refs/heads/"+branch)
	}
	return c.startPushJob(ctx, id, core.PushJob, args, firstPush)
}

// ForcePush implements core.API.
func (c *Core) ForcePush(ctx context.Context, id core.WorktreeID) (string, error) {
	// Bare --force-with-lease, never =<ref>:<expect>, which would silently
	// disable --force-if-includes. Plain --force is never offered.
	args := []string{"push", "--porcelain", "--progress", "--force-with-lease", "--force-if-includes"}
	return c.startPushJob(ctx, id, core.ForcePushJob, args, false)
}

// startPushJob starts a push job of kind running args. firstPush marks a
// push that sets a new upstream, for classifyPushRejection.
func (c *Core) startPushJob(ctx context.Context, id core.WorktreeID, kind core.JobKind, args []string, firstPush bool) (string, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return "", err
	}
	jobID := wt.Repo.Jobs().Start(ctx, kind, func(ctx context.Context, progress jobs.Progress) (any, error) {
		result, err := runRemote(ctx, wt, git.Call{Args: args}, progress)
		return nil, classifyPushRejection(err, result, firstPush)
	})
	return string(jobID), nil
}

// PushTarget implements core.API.
func (c *Core) PushTarget(ctx context.Context, id core.WorktreeID) (core.PushTarget, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return core.PushTarget{}, err
	}
	ref, err := currentRef(ctx, wt.Runner, wt.Path)
	if err != nil {
		return core.PushTarget{}, err
	}
	remote, hasUpstream, err := pushRemoteAndUpstream(ctx, wt.Runner, wt.Path, ref)
	if err != nil {
		return core.PushTarget{}, err
	}
	autoSetUpstream, err := pushAutoSetupRemote(ctx, wt.Runner, wt.Path)
	if err != nil {
		return core.PushTarget{}, err
	}
	return core.PushTarget{
		Remote: remote, AutoSetUpstream: autoSetUpstream,
		Branch: core.RefName(ref).Short(), HasUpstream: hasUpstream,
	}, nil
}

// currentRef is HEAD's full ref name (e.g. "refs/heads/main"); a detached
// HEAD is git's own refusal (Code GitFailed).
func currentRef(ctx context.Context, r git.Runner, dir string) (string, error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true, Background: true,
		Args: []string{"symbolic-ref", "--quiet", "HEAD"},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}

// pushRemoteAndUpstream is the remote git would push ref to, and whether ref
// has an upstream configured. Remote is %(push:remotename)'s
// pushRemote/pushDefault/branch.remote, else fallbackPushRemote.
// hasUpstream is %(upstream) non-empty, read fresh so a config-only change
// (e.g. `git branch -u`) shows without waiting on a cached refs store.
func pushRemoteAndUpstream(ctx context.Context, r git.Runner, dir, ref string) (remote string, hasUpstream bool, err error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true, Background: true,
		Args: []string{"for-each-ref", "--format=%(push:remotename)%1f%(upstream)", ref},
	})
	if err != nil {
		return "", false, err
	}
	remote, upstream, _ := strings.Cut(strings.TrimSuffix(string(result.Stdout), "\n"), "\x1f")
	if remote == "" {
		remote, err = fallbackPushRemote(ctx, r, dir)
	}
	return remote, upstream != "", err
}

// fallbackPushRemote is the sole remote, else origin if it exists, else "":
// the fallbacks %(push:remotename) does not apply itself.
func fallbackPushRemote(ctx context.Context, r git.Runner, dir string) (string, error) {
	remotes, err := remoteNames(ctx, r, dir)
	switch {
	case err != nil:
		return "", err
	case len(remotes) == 1:
		return remotes[0], nil
	case slices.Contains(remotes, "origin"):
		return "origin", nil
	}
	return "", nil
}

// pushAutoSetupRemote reads push.autoSetupRemote, false if unset. Unlike
// configValue's bool-or-str, --type=bool rejects a bad value as git's own
// GitFailed refusal instead of passing it through as a string.
func pushAutoSetupRemote(ctx context.Context, r git.Runner, dir string) (bool, error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true, Background: true,
		Args: []string{"config", "--type=bool", "--get", "push.autoSetupRemote"},
	})
	if err != nil && !quietFailure(err, result) {
		return false, err
	}
	return strings.TrimSpace(string(result.Stdout)) == "true", nil
}

// UpdateBranch implements core.API.
func (c *Core) UpdateBranch(ctx context.Context, id core.WorktreeID, branch string) (string, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return "", err
	}
	b, err := branchUpstreamInfo(ctx, wt.Runner, wt.Path, branch)
	if err != nil {
		return "", err
	}
	if b.upstreamRef == "" {
		return "", core.ErrorfArgs(core.NoUpstream, "noUpstream", map[string]string{"branch": branch}, "%q has no upstream configured.", branch)
	}
	if b.checkedOutIn != "" {
		args := map[string]string{"branch": branch, "path": b.checkedOutIn}
		return "", core.ErrorfArgs(core.GitFailed, "branchCheckedOutElsewhere", args, "%q is checked out in %s. Pull it in that worktree.", branch, b.checkedOutIn)
	}
	uses, err := branchesInUse(ctx, wt.Runner, wt.Path, false)
	if err != nil {
		return "", err
	}
	if use, found := uses[branch]; found {
		return "", inUseRefusal(branch, use)
	}

	jobID := wt.Repo.Jobs().StartForBranch(ctx, core.UpdateBranchJob, branch, func(ctx context.Context, progress jobs.Progress) (any, error) {
		if err := fetchIntoLocalBranch(ctx, wt, b, progress); err != nil {
			return nil, err
		}
		return branchMoved(ctx, wt, b)
	})
	return string(jobID), nil
}

// branchMoved reads how far b moved from b.sha in wt.
func branchMoved(ctx context.Context, wt *session.Worktree, b branchUpstream) (any, error) {
	newSHA, err := revParse(ctx, wt.Runner, wt.Path, "refs/heads/"+b.name) // a tag of the same name would win over a bare name
	if err != nil {
		return nil, err
	}
	commits := 0
	if newSHA != b.sha {
		commits, err = revListCount(ctx, wt.Runner, wt.Path, string(b.sha)+".."+string(newSHA))
		if err != nil {
			return nil, err
		}
	}
	outcome := core.BranchUpToDate
	if commits > 0 {
		outcome = core.BranchUpdated
	}
	return core.UpdateBranchResult{Outcome: outcome, From: b.sha, To: newSHA, Commits: commits}, nil
}

// fetchIntoLocalBranch is UpdateBranch's case where b is checked out
// nowhere: fetched straight into it. Fast-forward-only by git's own
// refspec rule; a diverged refusal is reclassified NotFastForward, anything
// else stays plain GitFailed.
func fetchIntoLocalBranch(ctx context.Context, wt *session.Worktree, b branchUpstream, progress jobs.Progress) error {
	args := []string{"fetch", "--progress", b.remote, b.upstreamRef + ":refs/heads/" + b.name}
	result, err := runRemote(ctx, wt, git.Call{Args: args}, progress)
	return classifyDivergedFetch(err, result, b.name)
}

// branchUpstreamFormat reads one branch's SHA, its upstream's remote ("."
// for a local upstream) and ref on that remote, and the worktree it is
// checked out in.
const branchUpstreamFormat = "%(objectname)%1f%(upstream:remotename)%1f%(upstream:remoteref)%1f%(worktreepath)%00"

// branchUpstream is branch name's branchUpstreamFormat record: remote and
// upstreamRef are "" if no upstream is configured, checkedOutIn "" if the
// branch is checked out nowhere.
type branchUpstream struct {
	name, remote, upstreamRef, checkedOutIn string
	sha                                     core.SHA
}

// branchUpstreamInfo reads branch's branchUpstream in one read-only
// for-each-ref call.
func branchUpstreamInfo(ctx context.Context, r git.Runner, dir, branch string) (branchUpstream, error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true,
		Args: []string{"for-each-ref", "--format=" + branchUpstreamFormat, "refs/heads/" + branch},
	})
	if err != nil {
		return branchUpstream{}, err
	}
	records := nulRecords(result.Stdout)
	if len(records) == 0 {
		return branchUpstream{}, core.Errorf(core.Internal, "branch %q not found", branch)
	}
	f := strings.Split(records[0], "\x1f")
	return branchUpstream{name: branch, sha: core.SHA(f[0]), remote: f[1], upstreamRef: f[2], checkedOutIn: f[3]}, nil
}

// revListCount counts the commits in rangeExpr (e.g. "<old>..<new>"), read-only.
func revListCount(ctx context.Context, r git.Runner, dir, rangeExpr string) (int, error) {
	result, err := r.Run(ctx, git.Call{Dir: dir, ReadOnly: true, Args: []string{"rev-list", "--count", rangeExpr}})
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(result.Stdout)))
	if err != nil {
		return 0, core.Errorf(core.Internal, "parsing rev-list --count output: %v", err)
	}
	return n, nil
}

// pullIntegrateArgs maps mode to the merge or rebase call git pull
// --no-rebase or --rebase makes with dir's config. An unknown mode is a
// caller bug: Code Internal.
func pullIntegrateArgs(ctx context.Context, r git.Runner, dir string, mode core.PullMode) ([]string, error) {
	switch mode {
	case core.PullMerge:
		ffArgs, err := pullFFArgs(ctx, r, dir)
		if err != nil {
			return nil, err
		}
		return slices.Concat([]string{"merge", "--no-edit"}, ffArgs, []string{"@{upstream}"}), nil
	case core.PullRebase:
		// An explicit upstream turns the fork point off unless asked for; git
		// pull --rebase uses it to drop commits the upstream rewrote.
		return []string{"rebase", "--fork-point", "@{upstream}"}, nil
	default:
		return nil, core.Errorf(core.Internal, "unknown pull mode %q", mode)
	}
}

// pullFFArgs maps pull.ff to its merge flag. git merge reads merge.ff, not
// pull.ff, and an explicit --no-rebase pull merges even with pull.ff=only,
// so "only" and unset add no flag.
func pullFFArgs(ctx context.Context, r git.Runner, dir string) ([]string, error) {
	pullFF, err := configValue(ctx, r, dir, "pull.ff")
	switch {
	case err != nil:
		return nil, err
	case pullFF == "false":
		return []string{"--no-ff"}, nil
	case pullFF == "true":
		return []string{"--ff"}, nil
	default:
		return nil, nil
	}
}

// configValue reads key from dir's git config, a boolean spelled "true"
// or "false" whatever the file says; "" if unset.
func configValue(ctx context.Context, r git.Runner, dir, key string) (string, error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true, Background: true,
		Args: []string{"config", "--get", "--type=bool-or-str", key},
	})
	if err != nil && !quietFailure(err, result) {
		return "", err
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}

// pushRejectPrefix is --porcelain's own rejected-ref line prefix, always on
// stdout.
const pushRejectPrefix = "!\t"

// classifyPushRejection classifies a rejection from --porcelain's per-ref
// line: NotFastForward when the remote has commits not integrated locally,
// else PushRejected. firstPush marks a push that was setting a new upstream
// (no upstream existed yet): its NotFastForward carries its own message,
// since a first push has no fetched state to blame and no upstream to pull
// from or force-push over.
func classifyPushRejection(err error, result git.Result, firstPush bool) error {
	ce := gitFailure(err)
	if ce == nil {
		return err
	}
	reason, found := rejectReason(result.Stdout)
	if !found {
		return err // refused before any per-ref line: stays GitFailed
	}
	if firstPush {
		switch reason {
		case "fetch first", "non-fast-forward", "stale info", "remote ref updated since checkout":
			ce.Retag(core.NotFastForward, "pushFirstRejected", nil,
				"The remote already has a branch of that name with commits this branch lacks. Nothing was pushed.")
			return err
		}
	}
	switch reason {
	case "fetch first":
		ce.Retag(core.NotFastForward, "pushFetchFirst", nil, "The remote has commits you don't have yet (fetch first). Pull first, or force push.")
	case "non-fast-forward":
		ce.Retag(core.NotFastForward, "pushNotFastForward", nil, "Your branch isn't a fast-forward of the remote (non-fast-forward). Pull first, or force push.")
	case "stale info":
		ce.Retag(core.NotFastForward, "pushStaleInfo", nil, "The remote moved since your last fetch (stale info). Pull first, or force push.")
	case "remote ref updated since checkout":
		ce.Retag(core.NotFastForward, "pushRefUpdatedSinceCheckout", nil, "The remote has commits you fetched but haven't integrated (remote ref updated since checkout). Pull first, or force push.")
	default:
		ce.Retag(core.PushRejected, "pushRejected", map[string]string{"reason": reason}, "The remote refused the push (%s).", reason)
	}
	return err
}

// nonFastForwardFetch marks a fetch into a local branch refused as
// non-fast-forward. fetch has no --porcelain form, so this matches stderr.
const nonFastForwardFetch = "(non-fast-forward)"

// classifyDivergedFetch reclassifies a diverged UpdateBranch fetch as
// NotFastForward. Any other GitFailed refusal is left unchanged.
func classifyDivergedFetch(err error, result git.Result, branch string) error {
	if ce := gitFailure(err); ce != nil && bytes.Contains(result.Stderr, []byte(nonFastForwardFetch)) {
		retagDiverged(ce, branch)
	}
	return err
}

// retagDiverged reclassifies ce, an update of branch that git refused, as
// NotFastForward.
func retagDiverged(ce *core.Error, branch string) {
	ce.Retag(core.NotFastForward, "branchDiverged", map[string]string{"branch": branch}, "%q has diverged from its upstream and can't be fast-forwarded.", branch)
}

// rejectReason extracts <reason> from --porcelain's own
// "!\t<from>:<to>\t[rejected] (<reason>)" line.
func rejectReason(stdout []byte) (string, bool) {
	for line := range strings.SplitSeq(string(stdout), "\n") {
		if !strings.HasPrefix(line, pushRejectPrefix) {
			continue
		}
		start, end := strings.LastIndex(line, "("), strings.LastIndex(line, ")")
		if start >= 0 && end > start {
			return line[start+1 : end], true
		}
	}
	return "", false
}

// authFailurePrefixes are the two known git stderr shapes for a failed
// sign-in — exit 128, shared with every unrelated fatal, so message-prefix
// matching is unavoidable.
var authFailurePrefixes = []string{"fatal: could not read Username for", "fatal: Authentication failed for"}

// remapAuthFailed classifies a failed sign-in. Its message names no URL or
// credential; git's own stderr stays in GitStderr.
func remapAuthFailed(err error, result git.Result) error {
	if ce := gitFailure(err); ce != nil && containsAny(string(result.Stderr), authFailurePrefixes) {
		ce.Retag(core.AuthFailed, "authFailed", nil, "Could not sign in to the remote. Sign in once from a terminal (credential helper, SSH agent or cached login), then try again; Gärtli never asks for, stores or sees credentials.")
	}
	return err
}
