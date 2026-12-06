// Requirements: FR-LOG-01, FR-LOG-02, FR-LOG-06, FR-LOG-07, FR-LOG-09, QA-PERF-07

package services

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/git/gittest"
	"github.com/brogli/gaertli/internal/session"
)

// keptRows is more rows than a log keeps the text of: the rows from
// keptRows-segment on are read back from git.
const keptRows = 17 * 1024

// Rows past what the log keeps read their text back from git, the same as
// git prints it, in the repo-wide log, a path-filtered and an
// author-filtered view, SHA-1 and SHA-256 alike, next to the labels the log
// keeps; a window spans the last kept segment's end.
func TestLogRowsReadBackTheTextGitPrints(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			gittest.Run(t, dir, "init", "--object-format="+format)
			steps := make([]gittest.Step, keptRows+600)
			for i := range steps {
				steps[i] = gittest.Step{Message: fmt.Sprintf("Commit %d\n\nbody", i), Author: "Ann", Files: map[string]string{"a.txt": strconv.Itoa(i)}}
				if i%100 == 0 {
					steps[i].Author, steps[i].Files = "Bob", map[string]string{"b.txt": strconv.Itoa(i)}
				}
			}
			shas := gittest.History(t, dir, steps...)
			gittest.Run(t, dir, "tag", "v1", string(shas[len(shas)-16*1024-1]))
			want := gitText(t, dir)
			c, id := openWorktree(t, dir)
			loadLog(t, c, id)

			for _, filter := range []core.LogFilter{{}, {Path: "a.txt"}, {Author: "Ann"}} {
				if err := c.SetLogFilter(t.Context(), id, filter); err != nil {
					t.Fatal(err)
				}
				waitForLogRows(t, c, id)
				if filter.Empty() { // the stream has run: a later git process abbreviates longer
					gittest.Run(t, dir, "config", "core.abbrev", "12")
				}
				res, err := c.LogRows(t.Context(), id, 16*1024-2, 16*1024+2)
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range res.Rows {
					text := core.LogCommit{SHA: row.SHA, ShortSHA: row.ShortSHA, Author: row.Author, AuthorAt: row.AuthorAt, Subject: row.Subject}
					if !reflect.DeepEqual(text, want[row.SHA]) {
						t.Errorf("filter %+v: row text = %+v, want %+v", filter, text, want[row.SHA])
					}
				}
				if filter.Empty() && !hasRefLabel(res.Rows, "v1") {
					t.Errorf("rows %+v lack the tag v1", res.Rows)
				}
				if filter.Empty() {
					gittest.Run(t, dir, "config", "--unset", "core.abbrev")
				}
			}
		})
	}
}

// gitText is each commit's text in dir as git log prints it.
func gitText(t *testing.T, dir string) map[core.SHA]core.LogCommit {
	t.Helper()
	text := map[core.SHA]core.LogCommit{}
	for line := range strings.Lines(gittest.Out(t, dir, "log", "--all", "--format=%H%x1f%h%x1f%an%x1f%at%x1f%s")) {
		var c core.LogCommit
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\x1f")
		c.SHA, c.ShortSHA, c.Author, c.Subject = core.SHA(f[0]), f[1], f[2], f[4]
		if _, err := fmt.Sscan(f[3], &c.AuthorAt); err != nil {
			t.Fatal(err)
		}
		text[c.SHA] = c
	}
	return text
}

// A row whose commit git no longer has fails its window with git's error.
func TestLogRowsOfACommitGitLacksFailWithGitsError(t *testing.T) {
	c, id := openWorktree(t, gittest.New(t).Dir)
	streamFakeRecords(t, c, id, buildLogFixture(keptRows), 0)
	loadLog(t, c, id)
	streamFakeRecords(t, c, id, nil, 0) // every hash gone

	_, err := c.LogRows(t.Context(), id, keptRows-1, keptRows)
	if e := core.ErrorOf(err); e == nil || e.Code != core.GitFailed {
		t.Errorf("err = %v, want git's failure", err)
	}
}

// Rows read back past what the log keeps get the graph the stream laid out
// for them: lanes, colours, overflow and arrows with their targets, in the
// repo-wide log, a branch-filtered and a path-filtered view.
func TestLogRowsReadBackTheGraphTheStreamLaidOut(t *testing.T) {
	const branches = 40 // more lines than lanes: lines are cut
	dir := gittest.New(t).Dir
	steps := []gittest.Step{{Message: "root"}}
	for i := 1; i < keptRows+1200; i++ {
		b := i % branches
		step := gittest.Step{Branch: fmt.Sprintf("b%02d", b), Message: strconv.Itoa(i), Files: map[string]string{"a.txt": strconv.Itoa(i)}}
		if i <= branches {
			step.From = "master"
		}
		if b == branches-1 { // left out of the branch and path filters
			step.Files = map[string]string{"b.txt": strconv.Itoa(i)}
		}
		if i%997 == 0 {
			step = gittest.Step{Branch: "master", Merge: step.Branch, Message: "merge " + step.Branch}
		}
		steps = append(steps, step)
	}
	shas := gittest.History(t, dir, steps...)
	for _, i := range []int{3000, 9000, 15000} { // branch tips mid-line recolour it
		gittest.Run(t, dir, "branch", "tip"+strconv.Itoa(i), string(shas[i]))
	}
	c, id := openWorktree(t, dir)
	loadLog(t, c, id)
	wt, err := c.sessions.Get(id)
	if err != nil {
		t.Fatal(err)
	}

	var allButOne []core.RefName
	for b := range branches - 1 {
		allButOne = append(allButOne, core.RefName(fmt.Sprintf("b%02d", b)))
	}
	for _, filter := range []core.LogFilter{{}, {Branches: allButOne}, {Path: "a.txt"}} {
		if !filter.Empty() {
			if err := c.SetLogFilter(t.Context(), id, filter); err != nil {
				t.Fatal(err)
			}
			waitForLogRows(t, c, id)
		}
		want := streamedGraph(t, wt, filter)
		if len(want) < keptRows {
			t.Fatalf("filter %+v: %d rows, want more than the %d the log keeps", filter, len(want), keptRows)
		}
		if filter.Empty() && !hasArrows(want) {
			t.Fatal("the log has no arrows to check")
		}
		// Last segment first: each read back pushes out the one to read next.
		for from := len(want) / 1024 * 1024; from >= 0; from -= 1024 {
			res, err := c.LogRows(t.Context(), id, from, from+1024)
			if err != nil {
				t.Fatal(err)
			}
			for i, row := range res.Rows {
				if !reflect.DeepEqual(row.Graph, want[from+i]) {
					t.Fatalf("filter %+v: row %d graph = %+v,\nwant %+v", filter, from+i, row.Graph, want[from+i])
				}
			}
		}
	}
}

// streamedGraph is the graph rows filter's stream lays out in wt, kept as
// lanes.
func streamedGraph(t *testing.T, wt *session.Worktree, filter core.LogFilter) []core.GraphRow {
	t.Helper()
	lanes := &session.Worktree{Repo: &session.Repo{}}
	gen := lanes.FilterBegin(core.LogFilter{Path: "keeps lanes"}, session.KeptLanes, func() {})
	loaded, err := streamCommits(t.Context(), wt, filter, false,
		func(c core.LogCommit, parents []string) { lanes.FilterAppend(gen, c, parents) }, func(int, bool) {})
	if err != nil {
		t.Fatal(err)
	}
	view, _, _ := lanes.FilterSnapshot(0, loaded)
	rows := make([]core.GraphRow, loaded)
	for i, row := range view.Rows {
		rows[i] = row.Graph
	}
	return rows
}

func hasArrows(rows []core.GraphRow) bool {
	return slices.ContainsFunc(rows, func(row core.GraphRow) bool {
		return slices.ContainsFunc(row.Edges, func(e core.GraphEdge) bool { return e.Kind == core.UpEdge && e.Target != "" })
	})
}
