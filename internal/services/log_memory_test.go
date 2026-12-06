// Requirements: QA-PERF-07

package services

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/git/gittest"
	"github.com/brogli/gaertli/internal/testwait"
)

// Linux's and git's own histories keep about 30 lanes open on every row.
// Here every row needs 32, so every row cuts a line: the most cutting a log
// can see.
func TestWideGraphLogKeepsUnder235BytesPerCommit(t *testing.T) {
	const rows = 50_000
	c, id := openWorktree(t, gittest.New(t).Dir)
	streamFakeRecords(t, c, id, wideLogFixture(rows, 32), 0)

	before := heapStats()
	loadLogQuietly(t, c, id)
	after := heapStats()

	if kept := (int64(after.HeapAlloc) - int64(before.HeapAlloc)) / rows; kept > 235 {
		t.Errorf("log keeps %d bytes per commit, want <= 235", kept)
	}
	if allocated := (after.TotalAlloc - before.TotalAlloc) / rows; allocated > 1024 {
		t.Errorf("loading allocated %d bytes per commit, want <= 1024", allocated)
	}
	runtime.KeepAlive(c)
}

// wideLogFixture is n log records in lanes chains, interleaved newest first:
// each commit's parent is lanes rows further down, so every row has lanes
// lines open.
func wideLogFixture(n, lanes int) []byte {
	var buf bytes.Buffer
	for i := range n {
		sha := fmt.Sprintf("%040x", i+1)
		parent := ""
		if i+lanes < n {
			parent = fmt.Sprintf("%040x", i+lanes+1)
		}
		fmt.Fprintf(&buf, "%s\x1f%s\x1f%s\x1fAuthor %d\x1f%d\x1f\x1fCommit %d does something\x00\n",
			sha, sha[:7], parent, i%50, 1700000000+i, i)
	}
	return buf.Bytes()
}

// loadLogQuietly loads id's log and waits for it without holding any row.
func loadLogQuietly(t *testing.T, c *Core, id core.WorktreeID) {
	t.Helper()
	if err := c.LoadLog(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	testwait.Until(func() bool {
		res, err := c.LogRows(t.Context(), id, 0, 0)
		if err != nil || res.Error != nil {
			t.Fatal(err, res.Error)
		}
		return res.Done
	})
}

func heapStats() runtime.MemStats {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m
}
