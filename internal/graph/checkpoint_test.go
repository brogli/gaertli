// Requirements: QA-PERF-07, FR-LOG-02

package graph

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestRestoredCheckpointReplaysTheSameRows(t *testing.T) {
	for _, hashBytes := range []int{20, 32} {
		commits := randomHistory(5000, 300, hexSHA(hashBytes))
		for _, every := range []int{7, 1024} {
			t.Run(fmt.Sprintf("%d-byte hashes every %d rows", hashBytes, every), func(t *testing.T) {
				rows, cuts := assertReplays(t, commits, every)
				if !slices.ContainsFunc(rows, func(r Row) bool { return r.Overflow > 0 }) || cuts == 0 {
					t.Errorf("history hides no line or cuts none (%d cuts): too narrow to test", cuts)
				}
			})
		}
	}
}

func TestRestoredCheckpointReplaysThisRepositorysHistory(t *testing.T) {
	assertReplays(t, gitHistory(t), 64)
}

func TestMalformedCheckpointIsAnError(t *testing.T) {
	l := NewLayout()
	for _, c := range randomHistory(200, 50, hexSHA(20)) {
		l.Next(c)
	}
	cp := l.Checkpoint()
	for _, bad := range [][]byte{nil, cp[:len(cp)-1], append(slices.Clone(cp), 0), {0, 0, 0xff, 0xff, 0xff, 0xff, 0x0f}} {
		if _, err := RestoreLayout(bad); err == nil {
			t.Errorf("RestoreLayout(%x) succeeded, want an error", bad)
		}
	}
}

// hexSHA names commit i by a hex object name of size bytes.
func hexSHA(size int) func(int) string {
	return func(i int) string { return fmt.Sprintf("%0*x", 2*size, i) }
}

// assertReplays lays out commits, takes a checkpoint every n rows, and
// checks that each restored checkpoint replays its n rows and their cuts
// as streamed. Returns the streamed rows and how many lines were cut.
func assertReplays(t *testing.T, commits []Commit, n int) (rows []Row, cutCount int) {
	t.Helper()
	l := NewLayout()
	var cuts [][]Cut
	var checkpoints [][]byte
	for i, c := range commits {
		if i%n == 0 {
			checkpoints = append(checkpoints, l.Checkpoint())
		}
		rows = append(rows, l.Next(c))
		cuts = append(cuts, slices.Clone(l.Cuts()))
		cutCount += len(l.Cuts())
	}
	for k, cp := range checkpoints {
		r, err := RestoreLayout(cp)
		if err != nil {
			t.Fatalf("checkpoint %d: %v", k, err)
		}
		for i := k * n; i < min((k+1)*n, len(commits)); i++ {
			row := r.Next(commits[i])
			if !sameRow(row, rows[i]) || !slices.Equal(r.Cuts(), cuts[i]) {
				t.Fatalf("row %d replayed from checkpoint %d = %+v cuts %+v, want %+v cuts %+v", i, k, row, r.Cuts(), rows[i], cuts[i])
			}
		}
	}
	return rows, cutCount
}

func sameRow(a, b Row) bool {
	return slices.Equal(a.Ends, b.Ends) && slices.Equal(a.Below, b.Below) &&
		a.Colour == b.Colour && a.Overflow == b.Overflow && a.Lane == b.Lane
}

// gitHistory returns every commit of the repository the test runs in, in
// topological order, local branch tips marked.
func gitHistory(t *testing.T) []Commit {
	t.Helper()
	git := func(args ...string) string {
		out, err := exec.Command("git", args...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(out)
	}
	tips := strings.Fields(git("for-each-ref", "--format=%(objectname)", "refs/heads"))
	var commits []Commit
	for line := range strings.Lines(git("rev-list", "--topo-order", "--parents", "--all")) {
		shas := strings.Fields(line)
		commits = append(commits, Commit{SHA: shas[0], Parents: shas[1:], BranchTip: slices.Contains(tips, shas[0])})
	}
	return commits
}
