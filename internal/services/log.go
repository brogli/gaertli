package services

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/git"
	"github.com/brogli/gaertli/internal/graph"
	"github.com/brogli/gaertli/internal/session"
)

// largeRepoRows is the loaded-row threshold above which streamLog writes
// git's own commit-graph file once. Tests lower it with Store; atomic
// because writeCommitGraphIfLarge reads it from a streamLog goroutine that
// can still be running after the test that lowered it has returned.
var largeRepoRows atomic.Int64

func init() { largeRepoRows.Store(20_000) }

const progressInterval = 100 * time.Millisecond

// logTimeout bounds the log stream: the runner's 30s default is too short
// for a large repo.
const logTimeout = 10 * time.Minute

// logFormat is the git log record layout LoadLog streams.
const logFormat = "%H%x1f%h%x1f%P%x1f%an%x1f%at%x1f%D%x1f%s%x00"

// textFormat is logFormat with its parents and refs left empty: LogRows
// reads rows' text back with it.
const textFormat = "%H%x1f%h%x1f%x1f%an%x1f%at%x1f%x1f%s%x00"

// LoadLog implements core.API.
func (c *Core) LoadLog(ctx context.Context, id core.WorktreeID) error {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return err
	}
	gen, ok := wt.Repo.LogBeginLoad()
	if !ok {
		// Another window of this repo loaded it, or is loading it: the
		// caller's window learns the current count the same way.
		view, _ := wt.LogSnapshot(0, 0) // no rows: no gaps
		c.emitLogProgress(wt.Repo.Key, view.Generation, view.Loaded, view.Done, view.Err)
		return nil
	}
	go c.streamLog(context.WithoutCancel(ctx), wt, gen)
	return nil
}

// LogRows implements core.API.
func (c *Core) LogRows(ctx context.Context, id core.WorktreeID, from, to int) (core.LogRowsResult, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return core.LogRowsResult{}, err
	}
	view, gaps := wt.LogSnapshot(from, to)
	if err := fillText(ctx, wt, gaps); err != nil {
		return core.LogRowsResult{}, err
	}
	return core.LogRowsResult{
		Rows: headFor(view.Rows, wt.Path), Loaded: view.Loaded, Done: view.Done, Error: view.Err,
		Generation: view.Generation,
	}, nil
}

// fillText fills gaps with their text, read from git in one call.
func fillText(ctx context.Context, wt *session.Worktree, gaps []session.TextGap) error {
	if len(gaps) == 0 {
		return nil
	}
	var hashes []string
	for _, g := range gaps {
		hashes = append(hashes, g.Hashes...)
	}
	text, err := commitText(ctx, wt, hashes, gaps[0].Abbrev)
	if err != nil {
		return err
	}
	for _, g := range gaps {
		g.Fill(slices.Clone(text[:len(g.Hashes)])) // a kept segment must not hold its neighbours' text
		text = text[len(g.Hashes):]
	}
	return nil
}

// commitText reads the text of the commits hashes names, in their order. A
// hash git lacks fails it with git's error. Short hashes have abbrev digits,
// the length the log's stream gave.
func commitText(ctx context.Context, wt *session.Worktree, hashes []string, abbrev int) ([]session.CommitText, error) {
	text := make([]session.CommitText, 0, len(hashes))
	_, err := wt.Runner.Stream(ctx, git.Call{
		Dir: wt.Path, ReadOnly: true, Background: true, Stdin: []byte(strings.Join(hashes, "\n") + "\n"),
		Args: []string{"log", "--no-walk=unsorted", "--stdin", "--abbrev=" + strconv.Itoa(abbrev), "--format=" + textFormat},
	}, func(record []byte) error {
		c, _, err := parseLogRecord(record)
		if err != nil {
			return err
		}
		if len(text) == len(hashes) || string(c.SHA) != hashes[len(text)] {
			return core.Errorf(core.Internal, "git log read %s out of order", c.SHA)
		}
		text = append(text, session.CommitText{ShortSHA: c.ShortSHA, Author: c.Author, Subject: c.Subject, AuthorAt: c.AuthorAt})
		return nil
	})
	if err != nil {
		return nil, core.ErrorOf(err)
	}
	if len(text) != len(hashes) {
		return nil, core.Errorf(core.Internal, "git log read %d commits, want %d", len(text), len(hashes))
	}
	return text, nil
}

// headFor puts the HEAD label on path's own HEAD commit, before its refs,
// and a WorktreeRef label for each other worktree's after them. The log is
// loaded once per repo, so its decoration names the HEAD of whichever
// worktree ran git log.
func headFor(rows []core.LogCommit, path string) []core.LogCommit {
	out := make([]core.LogCommit, len(rows))
	for i, row := range rows {
		refs := slices.DeleteFunc(slices.Clone(row.Refs), func(r core.RefLabel) bool { return r.Kind == core.HeadRef })
		for _, wt := range row.CheckedOutIn {
			if wt == path {
				refs = slices.Insert(refs, 0, core.RefLabel{Name: "HEAD", Kind: core.HeadRef})
			} else {
				refs = append(refs, core.RefLabel{Name: wt, Kind: core.WorktreeRef})
			}
		}
		row.Refs = refs
		out[i] = row
	}
	return out
}

// ReloadLog implements core.API.
func (c *Core) ReloadLog(ctx context.Context, id core.WorktreeID) error {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return err
	}
	if !wt.Repo.LogReady() {
		return nil
	}
	tips, err := refTips(ctx, wt.Runner, wt.Path)
	if err != nil {
		return err
	}
	if maps.Equal(tips, wt.Repo.LogTips()) {
		return nil // no ref moved
	}
	if gen, ok := wt.Repo.LogBeginReload(); ok {
		go c.streamLog(context.WithoutCancel(ctx), wt, gen)
	} // else a load is already running; it will record fresh tips itself
	c.reloadFilterIfActive(ctx, wt)
	return nil
}

// reloadFilterIfActive restarts wt's own filtered stream after a ref moved,
// the same way SetLogFilter started it. The filtered view is per-worktree
// (unlike the repo-wide log above), so it needs its own restart regardless
// of which window's base reload wins the race, or whether any of them does.
func (c *Core) reloadFilterIfActive(ctx context.Context, wt *session.Worktree) {
	filterCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	filter, gen, ok := wt.FilterRestart(cancel)
	if !ok {
		cancel() // no filter active: nothing to restart
		return
	}
	go c.streamFilteredLog(filterCtx, wt, filter, gen)
}

// LogIndexOf implements core.API.
func (c *Core) LogIndexOf(ctx context.Context, id core.WorktreeID, sha core.SHA) (core.LogIndexResult, error) {
	wt, err := c.sessions.Get(id)
	if err != nil {
		return core.LogIndexResult{}, err
	}
	index, found := wt.LogIndexOf(sha)
	return core.LogIndexResult{Index: index, Found: found}, nil
}

// streamLog loads the repo's log. It runs detached from the calling RPC,
// which returns at once. gen guards every LogAppend/LogFinish against a
// reload that superseded it.
func (c *Core) streamLog(ctx context.Context, wt *session.Worktree, gen int) {
	repo := wt.Repo
	progress := func(loaded int, done bool) { c.emitLogProgress(repo.Key, gen, loaded, done, nil) }
	loaded, logErr := streamCommits(ctx, wt, core.LogFilter{}, true,
		func(commit core.LogCommit, g graph.Row, cuts []graph.Cut) { repo.LogAppend(gen, commit, g, cuts) }, progress)

	var tips map[string]string
	if logErr == nil {
		// a failure only makes the next ReloadLog reload
		tips, _ = refTips(ctx, wt.Runner, wt.Path)
	}
	repo.LogFinish(gen, logErr, tips)
	c.emitLogProgress(repo.Key, gen, loaded, true, logErr)
	if logErr == nil {
		writeCommitGraphIfLarge(ctx, wt, loaded) // after the done signal: never delays the UI
	}
}

// streamCommits runs filter's git log call, parses every record into a
// LogCommit and its graph row (the zero Row if filter is flat), and hands
// each to appendRow with the lines cut at it; progress fires for the first row and then every
// progressInterval, never with done.
func streamCommits(ctx context.Context, wt *session.Worktree, filter core.LogFilter, background bool,
	appendRow func(core.LogCommit, graph.Row, []graph.Cut), progress func(loaded int, done bool),
) (loaded int, err *core.Error) {
	checkedOut, ckErr := worktreeCheckouts(ctx, wt.Runner, wt.Path, background)
	if ckErr != nil {
		return 0, core.ErrorOf(ckErr)
	}

	flat := filter.Flat()
	layout := graph.NewLayout()
	var lastEmit time.Time
	_, runErr := wt.Runner.Stream(ctx, git.Call{
		Dir: wt.Path, ReadOnly: true, Background: background, Timeout: logTimeout, Args: LogArgs(filter),
	}, func(record []byte) error {
		commit, parents, err := parseLogRecord(record)
		if err != nil {
			return err
		}
		commit.CheckedOutIn = checkedOut[commit.SHA]
		var row graph.Row
		var cuts []graph.Cut
		if !flat {
			row = layout.Next(graph.Commit{SHA: string(commit.SHA), Parents: parents, BranchTip: isBranchTip(commit)})
			cuts = layout.Cuts()
		}
		appendRow(commit, row, cuts)
		loaded++
		if loaded == 1 || time.Since(lastEmit) >= progressInterval {
			progress(loaded, false)
			lastEmit = time.Now()
		}
		return nil
	})
	if runErr != nil {
		return loaded, core.ErrorOf(runErr)
	}
	return loaded, nil
}

func isBranchTip(commit core.LogCommit) bool {
	return slices.ContainsFunc(commit.Refs, func(r core.RefLabel) bool { return r.Kind == core.BranchRef })
}

// writeCommitGraphIfLarge writes git's commit-graph file when a load reaches
// largeRepoRows rows and the repo has none: it cuts git log's
// time-to-first-record and peak memory. A failure is ignored: the file is an
// optimisation, not app state.
func writeCommitGraphIfLarge(ctx context.Context, wt *session.Worktree, loaded int) {
	if int64(loaded) < largeRepoRows.Load() {
		return
	}
	if fileExists(filepath.Join(wt.Repo.Key, "objects", "info", "commit-graph")) {
		return
	}
	_, _ = wt.Runner.Run(ctx, git.Call{
		Dir: wt.Path, Background: true, Timeout: logTimeout,
		Args: []string{"commit-graph", "write", "--reachable"},
	})
}

// refTips is the cheap "did anything move" signature: every
// refs/heads|tags|remotes ref's SHA, plus a synthetic "HEAD" entry —
// "ref:<branch>" if HEAD is on a branch (even unborn), or HEAD's own
// resolved SHA if detached, so a plain branch switch counts as a change.
func refTips(ctx context.Context, r git.Runner, dir string) (map[string]string, error) {
	result, err := r.Run(ctx, git.Call{
		Dir: dir, ReadOnly: true, Background: true,
		Args: []string{"for-each-ref", "--format=%(refname)%1f%(objectname)%00", "refs/heads", "refs/tags", "refs/remotes"},
	})
	if err != nil {
		return nil, err
	}
	tips := parseRefTips(result.Stdout)

	branch, detached, err := headBranch(ctx, r, dir)
	if err != nil {
		return nil, err
	}
	if !detached {
		tips["HEAD"] = "ref:" + branch
		return tips, nil
	}
	sha, err := verifyRev(ctx, r, dir, "HEAD")
	if err != nil {
		return nil, err
	}
	tips["HEAD"] = string(sha)
	return tips, nil
}

// parseRefTips parses for-each-ref's "%(refname)%1f%(objectname)%00"
// stream.
func parseRefTips(out []byte) map[string]string {
	tips := map[string]string{}
	for _, record := range nulRecords(out) {
		if name, sha, ok := strings.Cut(record, "\x1f"); ok {
			tips[name] = sha
		}
	}
	return tips
}

func (c *Core) emitLogProgress(repoKey string, gen, loaded int, done bool, err *core.Error) {
	payload, _ := json.Marshal(core.LogProgress{Loaded: loaded, Done: done, Generation: gen, Error: err})
	c.sink(core.Event{Name: "log:progress", Repo: repoKey, Payload: payload})
}

// parseLogRecord parses one logFormat record. Each string it returns is
// its own allocation, never a slice of the record, so a kept commit does not
// keep git's whole record alive.
func parseLogRecord(record []byte) (commit core.LogCommit, parents []string, err error) {
	var fields [7][]byte
	if n := bytes.Count(record, []byte{0x1f}) + 1; n != len(fields) {
		return core.LogCommit{}, nil, core.Errorf(core.Internal, "log record has %d fields, want %d", n, len(fields))
	}
	rest := record
	for i := range len(fields) - 1 {
		fields[i], rest, _ = bytes.Cut(rest, []byte{0x1f})
	}
	fields[len(fields)-1] = rest

	authorAt, convErr := strconv.ParseInt(string(fields[4]), 10, 64)
	if convErr != nil {
		return core.LogCommit{}, nil, core.Errorf(core.Internal, "log record authorAt: %v", convErr)
	}
	sha := core.SHA(fields[0])
	if err := sha.Validate(); err != nil {
		return core.LogCommit{}, nil, err
	}
	commit = core.LogCommit{
		SHA:      sha,
		ShortSHA: string(fields[1][:min(len(fields[1]), len(sha))]),
		Author:   string(fields[3]),
		AuthorAt: authorAt,
		Refs:     parseRefs(string(fields[5])),
		Subject:  string(fields[6]),
	}
	return commit, strings.Fields(string(fields[2])), nil
}

// parseRefs classifies --decorate=full's %D decoration string into labels.
func parseRefs(decoration string) []core.RefLabel {
	if decoration == "" {
		return nil
	}
	var refs []core.RefLabel
	for tok := range strings.SplitSeq(decoration, ", ") {
		switch {
		case tok == "HEAD":
			refs = append(refs, core.RefLabel{Name: "HEAD", Kind: core.HeadRef})
		case strings.HasPrefix(tok, "HEAD -> "):
			refs = append(refs, core.RefLabel{Name: "HEAD", Kind: core.HeadRef}, refFromPath(strings.TrimPrefix(tok, "HEAD -> ")))
		default:
			refs = append(refs, refFromPath(strings.TrimPrefix(tok, "tag: ")))
		}
	}
	return refs
}

var refKinds = []struct {
	prefix string
	kind   core.RefKind
}{
	{"refs/heads/", core.BranchRef}, {"refs/remotes/", core.RemoteRef}, {"refs/tags/", core.TagRef},
}

func refFromPath(path string) core.RefLabel {
	for _, k := range refKinds {
		if name, ok := strings.CutPrefix(path, k.prefix); ok {
			return core.RefLabel{Name: name, Kind: k.kind}
		}
	}
	return core.RefLabel{Name: path}
}

// worktreeCheckouts maps a commit SHA to every worktree path currently at
// that HEAD. Any worktree of the repo lists every worktree of it.
func worktreeCheckouts(ctx context.Context, r git.Runner, dir string, background bool) (map[core.SHA][]string, error) {
	worktrees, err := worktreeList(ctx, r, dir, background)
	if err != nil {
		return nil, err
	}
	checkouts := map[core.SHA][]string{}
	for _, wt := range worktrees {
		if wt.Path != "" && wt.SHA != "" && !wt.Missing {
			checkouts[wt.SHA] = append(checkouts[wt.SHA], wt.Path)
		}
	}
	return checkouts, nil
}
