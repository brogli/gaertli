// Requirements: FR-LOG-05, FR-LOG-32, FR-REPO-04, FR-REPO-05, QA-PERF-06

package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/core/coretest"
	"github.com/brogli/gaertli/internal/git"
	"github.com/brogli/gaertli/internal/git/gittest"
	"github.com/brogli/gaertli/internal/graph"
	"github.com/brogli/gaertli/internal/watch"
)

func TestManagerOpenReusesSessionForSameToplevel(t *testing.T) {
	repo := gittest.New(t)
	sub := filepath.Join(repo.Dir, "sub", "dir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(func(core.Event) {})

	first := openSession(t, m, repo.Dir)
	second := openSession(t, m, sub)

	if first != second {
		t.Errorf("Open on a subdirectory minted a new session, want the same *Worktree")
	}
}

// openSession opens path's session on m and closes it when the test ends.
func openSession(t *testing.T, m *Manager, path string) *Worktree {
	t.Helper()
	wt, err := m.Open(t.Context(), core.RepoPath(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(wt.ID) })
	return wt
}

func TestManagerOpenSharesRepoAcrossLinkedWorktrees(t *testing.T) {
	repo := gittest.New(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gittest.Run(t, repo.Dir, "worktree", "add", "-b", "feature", linked)
	m := NewManager(func(core.Event) {})

	main := openSession(t, m, repo.Dir)
	other := openSession(t, m, linked)

	if main.ID == other.ID {
		t.Errorf("linked worktrees got the same ID %q", main.ID)
	}
	if main.Repo != other.Repo {
		t.Errorf("linked worktrees did not share a *Repo")
	}
}

func TestManagerOpenRejectsNonRepoPathSayingSo(t *testing.T) {
	m := NewManager(func(core.Event) {})
	dir := t.TempDir()

	_, err := m.Open(t.Context(), core.RepoPath(dir))

	ce := coretest.AsError(t, err, core.NotARepo)
	if want := dir + " is not a git repository"; ce.Message != want {
		t.Errorf("Message = %q, want %q", ce.Message, want)
	}
	if ce.Args["path"] != dir {
		t.Errorf("Args[path] = %q, want %q", ce.Args["path"], dir)
	}
	if ce.Key != "notARepo" {
		t.Errorf("Key = %q, want notARepo", ce.Key)
	}
}

func TestManagerOpenRejectsMissingPath(t *testing.T) {
	m := NewManager(func(core.Event) {})
	missing := filepath.Join(t.TempDir(), "missing")

	_, err := m.Open(t.Context(), core.RepoPath(missing))

	ce := coretest.AsError(t, err, core.NotARepo)
	if ce.Args["path"] != missing {
		t.Errorf("Args[path] = %q, want %q", ce.Args["path"], missing)
	}
	if ce.Key != "notARepo" {
		t.Errorf("Key = %q, want notARepo", ce.Key)
	}
}

func TestManagerGetReturnsInternalErrorForUnknownID(t *testing.T) {
	m := NewManager(func(core.Event) {})

	_, err := m.Get("bogus")

	coretest.AssertCode(t, err, core.Internal)
}

func TestWorktreeRunnerEmitsACommandSinkEvent(t *testing.T) {
	repo := gittest.New(t)
	events := make(chan core.Event, 8)
	m := NewManager(func(e core.Event) { events <- e })

	wt := openSession(t, m, repo.Dir)
	coretest.DrainEvents(events) // the poller's own baseline status check

	if _, err := wt.Runner.Run(t.Context(), git.Call{Dir: wt.Path, ReadOnly: true, Args: []string{"status"}}); err != nil {
		t.Fatal(err)
	}

	select {
	case e := <-events:
		if e.Name != "command" || e.Worktree != wt.ID {
			t.Fatalf("event = %+v, want Name \"command\", Worktree %q", e, wt.ID)
		}
		var entry core.CommandRecord
		if err := json.Unmarshal(e.Payload, &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Command != "git status" {
			t.Errorf("entry.Command = %q, want %q", entry.Command, "git status")
		}
	default:
		t.Error("sink received no event")
	}
}

func TestRepoLogBeginLoadIsIdempotent(t *testing.T) {
	r := &Repo{}

	if _, ok := r.LogBeginLoad(ReplayedGraph); !ok {
		t.Fatal("first LogBeginLoad() ok = false, want true")
	}
	if _, ok := r.LogBeginLoad(ReplayedGraph); ok {
		t.Error("second LogBeginLoad() while loading ok = true, want false")
	}

	r.LogFinish(0, nil, nil)
	if _, ok := r.LogBeginLoad(ReplayedGraph); ok {
		t.Error("LogBeginLoad() after LogFinish ok = true, want false (already loaded)")
	}
}

func TestRepoLogSnapshotClampsWindowAndReportsState(t *testing.T) {
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	appendCommits(r.LogAppend, gen, shaA, shaB)

	view := snapshot(t, r, 0, 10)
	if view.Loaded != 2 || view.Done || view.Err != nil {
		t.Fatalf("LogSnapshot = %d rows, loaded=%d, done=%v, err=%v", len(view.Rows), view.Loaded, view.Done, view.Err)
	}
	if len(view.Rows) != 2 {
		t.Fatalf("rows = %d, want 2 (clamped to loaded)", len(view.Rows))
	}

	want := core.Errorf(core.Internal, "boom")
	r.LogFinish(gen, want, nil)
	view = snapshot(t, r, 0, 10)
	if !view.Done || view.Err != want {
		t.Errorf("after LogFinish: done=%v err=%v, want true, %v", view.Done, view.Err, want)
	}
}

func TestRepoLogIndicesOfMapsSHAsToRowIndices(t *testing.T) {
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	appendCommits(r.LogAppend, gen, shaA, shaB, shaC)

	indices, resultGen := r.LogIndicesOf(map[core.SHA]bool{shaC: true, shaA: true, shaD: true})

	if !slices.Equal(indices, []int{0, 2}) {
		t.Errorf("indices = %v, want [0 2] (a and c, in row order; d absent)", indices)
	}
	if resultGen != gen {
		t.Errorf("generation = %d, want %d", resultGen, gen)
	}
}

func TestWorktreeLogIndicesOfPrefersTheFilteredViewWhenActive(t *testing.T) {
	w := &Worktree{Repo: &Repo{}}
	baseGen, _ := w.Repo.LogBeginLoad(ReplayedGraph)
	appendCommits(w.Repo.LogAppend, baseGen, shaA)
	filterGen := w.FilterBegin(core.LogFilter{Path: "x"}, KeptLanes, func() {})
	appendCommits(w.FilterAppend, filterGen, shaB)

	indices, gen, filtered := w.LogIndicesOf(map[core.SHA]bool{shaB: true, shaA: true})

	if !filtered {
		t.Error("filtered = false, want true: a filter is active")
	}
	if !slices.Equal(indices, []int{0}) {
		t.Errorf("indices = %v, want [0]: the filtered view's own row, base's sha is invisible to it", indices)
	}
	if gen != filterGen {
		t.Errorf("generation = %d, want the filtered view's %d", gen, filterGen)
	}
}

func TestWorktreeLogIndicesOfFallsBackToTheBaseLogWithNoFilterActive(t *testing.T) {
	w := &Worktree{Repo: &Repo{}}
	gen, _ := w.Repo.LogBeginLoad(ReplayedGraph)
	appendCommits(w.Repo.LogAppend, gen, shaA)

	indices, resultGen, filtered := w.LogIndicesOf(map[core.SHA]bool{shaA: true})

	if filtered {
		t.Error("filtered = true, want false: no filter active")
	}
	if !slices.Equal(indices, []int{0}) || resultGen != gen {
		t.Errorf("indices = %v, generation = %d, want [0], %d", indices, resultGen, gen)
	}
}

func TestLogBeginReloadFailsWhileALoadIsInFlight(t *testing.T) {
	r := &Repo{}
	gen, ok := r.LogBeginLoad(ReplayedGraph)
	if !ok {
		t.Fatal("LogBeginLoad() ok = false, want true")
	}

	if _, ok := r.LogBeginReload(ReplayedGraph); ok {
		t.Error("LogBeginReload() while a load is in flight ok = true, want false")
	}

	r.LogFinish(gen, nil, nil)
}

// FilterRestart reads and acts on "is a filter active" under one lock, so a
// SetLogFilter landing between a separate read and restart cannot revive a
// filter FilterClear just cleared.
func TestFilterRestartFindsNothingActiveAfterFilterClear(t *testing.T) {
	w := &Worktree{}
	w.FilterBegin(core.LogFilter{Path: "a"}, KeptLanes, func() {})

	w.FilterClear()

	if _, _, ok := w.FilterRestart(func() {}); ok {
		t.Error("FilterRestart() after FilterClear ok = true, want false")
	}
}

// Nor can it restart a filter SetLogFilter already replaced.
func TestFilterRestartRestartsTheCurrentFilterNotAnEarlierOne(t *testing.T) {
	w := &Worktree{}
	w.FilterBegin(core.LogFilter{Path: "a"}, KeptLanes, func() {})
	second := core.LogFilter{Path: "b"}
	gen2 := w.FilterBegin(second, KeptLanes, func() {})

	filter, gen, ok := w.FilterRestart(func() {})

	if !ok {
		t.Fatal("FilterRestart() ok = false, want true")
	}
	if filter.Path != second.Path {
		t.Errorf("FilterRestart() filter = %+v, want the current one %+v", filter, second)
	}
	if gen <= gen2 {
		t.Errorf("FilterRestart() gen = %d, want greater than the current load's %d", gen, gen2)
	}
}

func TestManagerOpenWiresARealRepoWatcher(t *testing.T) {
	repo := gittest.New(t)
	gittest.Commit(t, repo.Dir, "seed.txt", "x", "seed")

	events := make(chan core.Event, 16)
	m := NewManager(func(e core.Event) { events <- e })
	wt := openSession(t, m, repo.Dir)
	coretest.DrainEvents(events)

	gittest.Commit(t, repo.Dir, "seed.txt", "y", "second")

	// above FallbackPollInterval: still passes when fsnotify cannot start and
	// only the fallback poll reports.
	waitForEvent(events, func(e core.Event) bool {
		// a real commit also touches the index; only the refs scope matters here.
		return e.Name == "repo:changed" && e.Repo == wt.Repo.Key && string(e.Payload) == `{"scope":"refs"}`
	})
}

func TestManagerOpenWiresARealWorktreePoller(t *testing.T) {
	orig := watch.PollInterval
	watch.PollInterval = 30 * time.Millisecond
	t.Cleanup(func() { watch.PollInterval = orig })

	repo := gittest.New(t)
	gittest.Commit(t, repo.Dir, "seed.txt", "x", "seed")

	events := make(chan core.Event, 16)
	m := NewManager(func(e core.Event) { events <- e })
	wt := openSession(t, m, repo.Dir)
	coretest.DrainEvents(events)

	if err := os.WriteFile(filepath.Join(repo.Dir, "seed.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	e := waitForEvent(events, func(e core.Event) bool {
		return e.Name == "repo:changed" && e.Worktree == wt.ID && string(e.Payload) == `{"scope":"index"}`
	})
	if e.Repo != "" {
		t.Errorf("Repo = %q, want empty (worktree-targeted)", e.Repo)
	}
}

// waitForEvent returns the first event on events matching cond. desc names
// the awaited event for the stack dump of a go test timeout.
func waitForEvent(events chan core.Event, cond func(core.Event) bool) core.Event {
	for {
		if e := <-events; cond(e) {
			return e
		}
	}
}

// fakeRepoWatcher and fakeWorktreePoller stand in for the real watch types,
// counting Close() without touching fsnotify or git.
type fakeRepoWatcher struct{ closeCount int }

func (f *fakeRepoWatcher) CheckNow()    {}
func (f *fakeRepoWatcher) Close() error { f.closeCount++; return nil }

type fakeWorktreePoller struct{ closeCount int }

func (f *fakeWorktreePoller) Focus()    {}
func (f *fakeWorktreePoller) Blur()     {}
func (f *fakeWorktreePoller) CheckNow() {}
func (f *fakeWorktreePoller) Close()    { f.closeCount++ }

func TestManagerCloseTearsDownThePollerAndTheLastWorktreesWatcher(t *testing.T) {
	repo := gittest.New(t)
	linked := filepath.Join(t.TempDir(), "linked")
	gittest.Run(t, repo.Dir, "worktree", "add", "-b", "feature", linked)

	repoWatcherFake := &fakeRepoWatcher{}
	var pollers []*fakeWorktreePoller
	m := NewManager(func(core.Event) {})
	m.newWatcher = func(string, func(core.ChangeScope)) (repoWatcher, error) { return repoWatcherFake, nil }
	m.newPoller = func(git.Runner, string, func(core.ChangeScope)) worktreePoller {
		p := &fakeWorktreePoller{}
		pollers = append(pollers, p)
		return p
	}

	main := openSession(t, m, repo.Dir)
	other := openSession(t, m, linked)

	m.Close(main.ID)
	if repoWatcherFake.closeCount != 0 {
		t.Errorf("repo watcher Close() called %d times after the first worktree closed, want 0", repoWatcherFake.closeCount)
	}
	if pollers[0].closeCount != 1 {
		t.Errorf("first worktree's poller Close() called %d times, want 1", pollers[0].closeCount)
	}

	m.Close(other.ID)
	if repoWatcherFake.closeCount != 1 {
		t.Errorf("repo watcher Close() called %d times after the last worktree closed, want 1", repoWatcherFake.closeCount)
	}
	if pollers[1].closeCount != 1 {
		t.Errorf("second worktree's poller Close() called %d times, want 1", pollers[1].closeCount)
	}
}

func TestLogSnapshotReturnsEachCommitAsAppended(t *testing.T) {
	tip, sha256 := core.SHA(strings.Repeat("f", 64)), core.SHA(strings.Repeat("e", 64))
	want := []core.LogCommit{
		{
			SHA: tip, ShortSHA: string(tip[:9]), Author: "Ann", AuthorAt: 1700000000, Subject: "tip",
			Refs:         []core.RefLabel{{Name: "main", Kind: core.BranchRef}},
			CheckedOutIn: []string{"/wt"},
			Graph:        core.GraphRow{Edges: []core.GraphEdge{{Lane: 0, Kind: core.OutEdge}}},
		},
		{SHA: sha256, ShortSHA: string(sha256[:7]), Author: "Ann", AuthorAt: 1600000000, Subject: "root", Graph: core.GraphRow{Edges: []core.GraphEdge{{Lane: 0, Kind: core.InEdge}}}},
	}
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	r.LogAppend(gen, want[0], []string{string(sha256)})
	r.LogAppend(gen, want[1], nil)

	if got := snapshot(t, r, 0, 2).Rows; !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v,\nwant %+v", got, want)
	}
	if indices, _ := r.LogIndicesOf(map[core.SHA]bool{sha256: true}); !slices.Equal(indices, []int{1}) {
		t.Errorf("LogIndicesOf(sha256) = %v, want [1]", indices)
	}
}

func TestLogLongerThanOneChunkReadsBackInOrder(t *testing.T) {
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	const n = chunkRows*2 + 1
	for i := range n {
		r.LogAppend(gen, core.LogCommit{SHA: core.SHA(fmt.Sprintf("%040x", i)), Subject: strconv.Itoa(i)}, nil)
	}

	view := snapshot(t, r, chunkRows-1, chunkRows+1)
	if view.Loaded != n || len(view.Rows) != 2 || view.Rows[0].Subject != strconv.Itoa(chunkRows-1) || view.Rows[1].Subject != strconv.Itoa(chunkRows) {
		t.Errorf("rows across the chunk boundary = %+v (loaded %d), want subjects %d, %d of %d", view.Rows, view.Loaded, chunkRows-1, chunkRows, n)
	}
	if indices, _ := r.LogIndicesOf(map[core.SHA]bool{core.SHA(fmt.Sprintf("%040x", n-1)): true}); !slices.Equal(indices, []int{n - 1}) {
		t.Errorf("LogIndicesOf(last) = %v, want [%d]", indices, n-1)
	}
}

// An octopus merge opens three lanes that rows below share until the
// middle one closes at a root, its lane left free: each row's lanes read
// back as laid out.
func TestLogGraphRowsReadBackAsLaidOut(t *testing.T) {
	sha := func(c string) string { return strings.Repeat(c, 40) }
	history := []graph.Commit{
		{SHA: sha("a"), Parents: []string{sha("b"), sha("c"), sha("d")}},
		{SHA: sha("b"), Parents: []string{sha("e")}},
		{SHA: sha("c")},
		{SHA: sha("d"), Parents: []string{sha("e")}},
		{SHA: sha("e")},
	}
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	layout := graph.NewLayout()
	var want []core.GraphRow
	for _, c := range history {
		want = append(want, graphRow(layout.Next(c), nil))
		r.LogAppend(gen, core.LogCommit{SHA: core.SHA(c.SHA)}, c.Parents)
	}

	for i, row := range snapshot(t, r, 0, len(history)).Rows {
		if !reflect.DeepEqual(row.Graph, want[i]) {
			t.Errorf("row %d graph = %+v, want %+v", i, row.Graph, want[i])
		}
	}
}

// A SHA-256 hash ending in 12 zero bytes holds a SHA-1 hash's 20 bytes.
func TestLogIndicesOfMatchesOnlyTheWholeHash(t *testing.T) {
	sha256 := core.SHA(strings.Repeat("a", 40) + strings.Repeat("0", 24))
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	appendCommits(r.LogAppend, gen, sha256)

	for _, sha := range []core.SHA{shaA, "", "aa"} {
		if indices, _ := r.LogIndicesOf(map[core.SHA]bool{sha: true}); len(indices) > 0 {
			t.Errorf("LogIndicesOf(%q) = %v, want none", sha, indices)
		}
	}
}

// More tips than lanes each start a line to one root: a cut line's down
// arrow names the root; the root's one shared up arrow counts the cut lines
// and names the nearest tip they left.
func TestCutLineArrowsNameTheCommitAtTheirOtherEnd(t *testing.T) {
	const tips = 40
	sha := func(i int) string { return fmt.Sprintf("%040x", i+1) }
	root := sha(tips)
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	add := func(c string, parents ...string) { r.LogAppend(gen, core.LogCommit{SHA: core.SHA(c)}, parents) }
	for i := range tips {
		add(sha(i), root)
	}
	add(root)

	var downs []core.SHA
	var ups []core.GraphEdge
	for _, row := range snapshot(t, r, 0, tips+1).Rows {
		for _, e := range row.Graph.Edges {
			switch e.Kind {
			case core.DownEdge:
				downs = append(downs, e.Target)
			case core.UpEdge:
				ups = append(ups, e)
			}
		}
	}
	if len(downs) == 0 || slices.ContainsFunc(downs, func(s core.SHA) bool { return s != core.SHA(root) }) {
		t.Errorf("down arrow targets = %v, want the root %s", downs, root)
	}
	// The tips' lines are cut oldest first: the nearest tip cut is the last.
	if want := core.SHA(sha(len(downs) - 1)); len(ups) != 1 || ups[0].Target != want || ups[0].Lines != len(downs) {
		t.Errorf("up arrows = %+v, want one naming %s for %d lines", ups, want, len(downs))
	}
}

var (
	shaA = core.SHA(strings.Repeat("a", 40))
	shaB = core.SHA(strings.Repeat("b", 40))
	shaC = core.SHA(strings.Repeat("c", 40))
	shaD = core.SHA(strings.Repeat("d", 40))
)

// appendCommits appends a graphless commit per sha through add, a
// Repo.LogAppend or Worktree.FilterAppend.
func appendCommits(add func(int, core.LogCommit, []string), gen int, shas ...core.SHA) {
	for _, sha := range shas {
		add(gen, core.LogCommit{SHA: sha}, nil)
	}
}

// snapshot is r's rows [from, to), with every row's text kept by the log.
func snapshot(t *testing.T, r *Repo, from, to int) LogView {
	t.Helper()
	view, gaps := r.LogSnapshot(from, to)
	if len(gaps) > 0 {
		t.Fatalf("rows [%d, %d) lack text in %d segments", from, to, len(gaps))
	}
	return view
}

// appendNumbered appends n commits, commit i's subject i.
func appendNumbered(r *Repo, gen, n int) {
	for i := range n {
		r.LogAppend(gen, core.LogCommit{SHA: numberedSHA(i), Subject: strconv.Itoa(i)}, nil)
	}
}

func numberedSHA(i int) core.SHA { return core.SHA(fmt.Sprintf("%040x", i+1)) }

// fillRead fills gaps as if read back, each commit's subject "read " and
// its hash, and returns each gap's hashes.
func fillRead(gaps []TextGap) (read [][]string) {
	for _, g := range gaps {
		text := make([]CommitText, len(g.Hashes))
		for i, h := range g.Hashes {
			text[i] = CommitText{Subject: "read " + h}
		}
		g.Fill(text, make([][]string, len(g.Hashes))) // roots, as appendNumbered adds them
		read = append(read, g.Hashes)
	}
	return read
}

// The stream keeps the text of the first segments while there is room;
// later ones are read back by hash once, a segment at a time, and kept
// until less recently used ones push them out.
func TestLogReadsBackTheTextOfSegmentsItDoesNotKeep(t *testing.T) {
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	kept := cachedSegments * segmentRows
	appendNumbered(r, gen, kept+segmentRows+1)

	view, gaps := r.LogSnapshot(kept-1, kept+1)
	read := fillRead(gaps)
	if got := []string{view.Rows[0].Subject, view.Rows[1].Subject}; !slices.Equal(got, []string{strconv.Itoa(kept - 1), "read " + string(numberedSHA(kept))}) {
		t.Errorf("subjects across the last kept segment's end = %q", got)
	}
	if len(read) != 1 || len(read[0]) != segmentRows || read[0][0] != string(numberedSHA(kept)) || read[0][segmentRows-1] != string(numberedSHA(kept+segmentRows-1)) {
		t.Fatalf("%d gaps, want one with the segment's %d hashes in order", len(read), segmentRows)
	}

	if _, gaps := r.LogSnapshot(kept, kept+1); len(gaps) != 0 {
		t.Errorf("the segment read back lacks text again, want it kept")
	}
	// Keeping it pushed out the least recently used: the stream's second last.
	if _, gaps := r.LogSnapshot(kept-2*segmentRows, kept-2*segmentRows+1); len(gaps) != 1 {
		t.Errorf("after one segment more, the second last streamed segment lacks text in %d gaps, want 1", len(gaps))
	}
}

// A reload during the read leaves the window whole in the old generation:
// its rows and the text read for their hashes. The new log keeps none of
// that text.
func TestLogTextReadDuringAReloadStaysWithItsGeneration(t *testing.T) {
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	n := (cachedSegments + 1) * segmentRows
	appendNumbered(r, gen, n+1)
	r.LogFinish(gen, nil, nil)

	view, gaps := r.LogSnapshot(n-1, n)
	newGen, _ := r.LogBeginReload(ReplayedGraph)
	appendNumbered(r, newGen, 1)
	fillRead(gaps)

	if view.Generation != gen || view.Loaded != n+1 || len(view.Rows) != 1 || view.Rows[0].SHA != numberedSHA(n-1) || view.Rows[0].Subject != "read "+string(numberedSHA(n-1)) {
		t.Errorf("view = gen %d, %d loaded, rows %+v; want gen %d, %d loaded, row %d read back", view.Generation, view.Loaded, view.Rows, gen, n+1, n-1)
	}
	if len(r.log.segments) != 0 {
		t.Errorf("the new generation keeps %d segments of text, want none", len(r.log.segments))
	}
}

// A reload between a view and the read of a segment it lacks leaves the
// segment's replayed arrows naming the commits at their other end in the
// view's generation.
func TestReplayedArrowsResolveInTheirViewsGeneration(t *testing.T) {
	const tips = 40
	sha := func(prefix string, i int) string { return fmt.Sprintf("%s%039x", prefix, i) }
	root := sha("f", tips)
	r := &Repo{}
	gen, _ := r.LogBeginLoad(ReplayedGraph)
	start := cachedSegments * segmentRows // the first segment the stream does not keep
	appendNumbered(r, gen, start)
	for i := range tips {
		r.LogAppend(gen, core.LogCommit{SHA: core.SHA(sha("f", i))}, []string{root})
	}
	r.LogAppend(gen, core.LogCommit{SHA: core.SHA(root)}, nil)
	for i := range segmentRows - tips { // into the next segment, so the stream is not filling this one
		r.LogAppend(gen, core.LogCommit{SHA: core.SHA(sha("e", i))}, nil)
	}
	r.LogFinish(gen, nil, nil)

	view, gaps := r.LogSnapshot(start, start+tips+1)
	newGen, _ := r.LogBeginReload(ReplayedGraph)
	appendNumbered(r, newGen, 1)
	if len(gaps) != 1 {
		t.Fatalf("%d gaps, want 1", len(gaps))
	}
	parents := make([][]string, len(gaps[0].Hashes))
	for i := range tips {
		parents[i] = []string{root}
	}
	gaps[0].Fill(make([]CommitText, len(parents)), parents)

	var downs []core.SHA
	var ups []core.GraphEdge
	for _, row := range view.Rows {
		for _, e := range row.Graph.Edges {
			switch e.Kind {
			case core.DownEdge:
				downs = append(downs, e.Target)
			case core.UpEdge:
				ups = append(ups, e)
			}
		}
	}
	if len(downs) == 0 || slices.ContainsFunc(downs, func(s core.SHA) bool { return s != core.SHA(root) }) {
		t.Errorf("down arrow targets = %v, want the root %s", downs, root)
	}
	if want := core.SHA(sha("f", len(downs)-1)); len(ups) != 1 || ups[0].Target != want || ups[0].Lines != len(downs) {
		t.Errorf("up arrows = %+v, want one naming %s for %d lines", ups, want, len(downs))
	}
}

func TestFilterAppendFromAClearedStreamAddsNothing(t *testing.T) {
	w := &Worktree{}
	gen := w.FilterBegin(core.LogFilter{Branches: []core.RefName{"main"}}, ReplayedGraph, func() {})

	w.FilterClear()
	w.FilterAppend(gen, core.LogCommit{SHA: core.SHA(strings.Repeat("a", 40)), ShortSHA: "aaaaaaa"}, nil)

	if n := w.filtered.len(); n != 0 {
		t.Errorf("rows after a late append = %d, want 0", n)
	}
}

func TestAnArrowWithoutACutLineHasNoTarget(t *testing.T) {
	for _, kind := range []graph.EdgeKind{graph.Down, graph.Up} {
		target, lines := (&logState{}).arrowEnd(graph.Edge{Kind: kind, Colour: 3})
		if target != "" || lines != 0 {
			t.Errorf("arrowEnd(kind %v) = %q, %d, want no target", kind, target, lines)
		}
	}
}
