//go:build bench

// Requirements: QA-PERF-02, QA-PERF-03, QA-PERF-06, QA-PERF-07

// Package bench proves the literal performance numbers against the real
// reference repo, through the in-process services.Core: the same call path
// the shell uses, no mock.
//
// The build tag keeps a 100k-commit fixture out of the fast, offline
// default run. tools/trace scans source text, so these test names still
// count as coverage. Run via `task bench`.
package bench

import (
	"runtime"
	"testing"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/services"
	"github.com/brogli/gaertli/tools/mkrepo"
)

// refDir is the reference repo `task bench` builds, relative to this
// package's directory, go test's working directory.
const refDir = "../../.bench/reference-repo"

// openReference builds (or reuses) the reference repo and returns a real
// services.Core with a worktree already open on it.
func openReference(t *testing.T) (*services.Core, core.WorktreeID) {
	t.Helper()
	if err := mkrepo.Build(t.Context(), refDir, mkrepo.Params); err != nil {
		t.Fatal(err)
	}
	c := services.New(func(core.Event) {})
	wt, err := c.OpenWorktree(t.Context(), core.RepoPath(refDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseWorktree(t.Context(), wt.ID) })
	return c, wt.ID
}

func TestFirstLogRowUnder1s(t *testing.T) {
	c, id := openReference(t)
	start := time.Now()
	if err := c.LoadLog(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	elapsed := firstRowAfter(t, c, id, start)
	t.Logf("first row after %s", elapsed)
	if elapsed > time.Second {
		t.Fatalf("QA-PERF-02: first row after %s, want <= 1s", elapsed)
	}
}

// firstRowAfter polls LogRows until the log shows its first row and returns
// the time since start.
func firstRowAfter(t *testing.T, c *services.Core, id core.WorktreeID, start time.Time) time.Duration {
	t.Helper()
	for {
		rows, err := c.LogRows(t.Context(), id, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows.Rows) > 0 {
			return time.Since(start)
		}
		if rows.Done {
			t.Fatal("log finished with zero rows")
		}
	}
}

func TestMemoryUnder500MB(t *testing.T) {
	c, id := openReference(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	peak := peakHeapInuse(func() {
		if err := c.LoadLog(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		waitLogDone(t, c, id)
	})
	runtime.GC()
	runtime.ReadMemStats(&after)
	peakGrowth := int64(peak) - int64(before.HeapInuse)
	grown := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("loading 100k commits: heap peaked %d MB above its start, grew %d MB", peakGrowth>>20, grown>>20)
	if peakGrowth > 500<<20 {
		t.Errorf("QA-PERF-07: heap peaked %d MB above its start while loading, want <= 500", peakGrowth>>20)
	}
	if grown > 500<<20 {
		t.Errorf("QA-PERF-07: heap grew %d MB, want <= 500", grown>>20)
	}
}

// peakHeapInuse runs load and returns the highest heap in use sampled
// meanwhile, every 5 ms: a spike shorter than that can go unseen. Sampling
// stops even if load ends the test.
func peakHeapInuse(load func()) uint64 {
	done := make(chan struct{})
	peak := make(chan uint64, 1)
	go func() {
		var m runtime.MemStats
		var top uint64
		for {
			runtime.ReadMemStats(&m)
			top = max(top, m.HeapInuse)
			select {
			case <-done:
				peak <- top
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	func() {
		defer close(done)
		load()
	}()
	return <-peak
}

func TestRefreshUnder1s(t *testing.T) {
	c, id := openReference(t)
	start := time.Now()
	if err := c.Refresh(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("QA-PERF-06: Refresh took %s, want <= 1s", elapsed)
	}
}

// TestLogRowsWindowLatency checks one LogRows(from, from+50) call's
// stays under 100ms on the fully-loaded reference repo: the Go-side cost a
// single virtual-scroll tick pays, not the whole frame cost.
func TestLogRowsWindowLatency(t *testing.T) {
	c, id := openReference(t)
	if err := c.LoadLog(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	waitLogDone(t, c, id)

	start := time.Now()
	if _, err := c.LogRows(t.Context(), id, 50_000, 50_050); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	t.Logf("LogRows(50000, 50050) latency: %s", elapsed)
	if elapsed > 100*time.Millisecond {
		t.Fatalf("QA-PERF-03: LogRows window took %s, want <= 100ms", elapsed)
	}
}

// waitLogDone polls LogRows until the load finishes.
func waitLogDone(t *testing.T, c *services.Core, id core.WorktreeID) {
	t.Helper()
	for {
		res, err := c.LogRows(t.Context(), id, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		if res.Done {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
