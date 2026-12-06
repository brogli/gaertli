// Requirements: FR-REPO-04, QA-PERF-06

package watch

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/git"
	"github.com/brogli/gaertli/internal/git/gittest"
)

// nonexistentGit makes every call fail before any git runs, so the timer
// tests can run in a synctest bubble: its fake clock advances only while
// every goroutine in it is durably blocked, which one waiting on a child
// process never is.
const nonexistentGit = "/nonexistent/gaertli-test-git"

func TestWorktreePollerObservesAWorkingFileEditDirectly(t *testing.T) {
	setInterval(t, &PollInterval, 30*time.Millisecond)

	repo := gittest.New(t)
	gittest.Commit(t, repo.Dir, "seed.txt", "x", "seed")

	got := make(chan core.ChangeScope, 10)
	p := NewWorktreePoller(git.Runner{}, repo.Dir, func(s core.ChangeScope) { got <- s })
	p.Focus()
	defer p.Close()

	if err := os.WriteFile(filepath.Join(repo.Dir, "seed.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	waitForScope(t, got, core.IndexChanged)
}

// A second edit to a file already listed as changed leaves git status's
// output identical; the poll still reports it, so an open diff catches up.
func TestWorktreePollerSeesAFurtherEditToAnAlreadyChangedFile(t *testing.T) {
	for _, file := range []string{"seed.txt", "untracked.txt"} {
		t.Run(file, func(t *testing.T) {
			repo := gittest.New(t)
			gittest.Commit(t, repo.Dir, "seed.txt", "x", "seed")
			path := filepath.Join(repo.Dir, file)
			if err := os.WriteFile(path, []byte("first edit"), 0o644); err != nil {
				t.Fatal(err)
			}
			var changes atomic.Int32
			p := NewWorktreePoller(git.Runner{}, repo.Dir, func(core.ChangeScope) { changes.Add(1) })
			defer p.Close()
			p.CheckNow() // baseline: the file already changed

			if err := os.WriteFile(path, []byte("second, longer edit"), 0o644); err != nil {
				t.Fatal(err)
			}
			p.CheckNow()

			if changes.Load() != 1 {
				t.Errorf("changes reported = %d, want 1", changes.Load())
			}
		})
	}
}

func TestWorktreePollerPausesFourTimesAsLongAsTheLastPollTook(t *testing.T) {
	for _, tc := range []struct {
		name            string
		took, wantPause time.Duration
	}{
		{"a fast poll", PollInterval / 10, PollInterval},
		{"a slow poll", 2 * PollInterval, 8 * PollInterval},
		{"a poll slower than the longest pause", MaxPollInterval, MaxPollInterval},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var slowOnce sync.Once
				var mu sync.Mutex
				var starts []time.Time
				runner := git.Runner{Git: nonexistentGit, Log: func(git.Entry) {
					mu.Lock()
					starts = append(starts, time.Now())
					mu.Unlock()
					slowOnce.Do(func() { time.Sleep(tc.took) })
				}}
				p := NewWorktreePoller(runner, t.TempDir(), func(core.ChangeScope) {})

				go p.Focus()
				defer p.Close()
				time.Sleep(tc.took + tc.wantPause + PollInterval/2)

				mu.Lock()
				defer mu.Unlock()
				if len(starts) < 2 {
					t.Fatalf("polls started = %d, want a second one", len(starts))
				}
				if pause := starts[1].Sub(starts[0]) - tc.took; pause != tc.wantPause {
					t.Errorf("pause after a poll of %v = %v, want %v", tc.took, pause, tc.wantPause)
				}
			})
		})
	}
}

// A test's Cleanup restores PollInterval while a poller it built may still
// be polling.
func TestWorktreePollerKeepsTheIntervalItWasBuiltWith(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int32
		runner := git.Runner{Git: nonexistentGit, Log: func(git.Entry) { count.Add(1) }}
		p := NewWorktreePoller(runner, t.TempDir(), func(core.ChangeScope) {})
		defer p.Close()
		builtWith := PollInterval
		setInterval(t, &PollInterval, time.Hour)

		p.Focus()
		time.Sleep(2*builtWith + builtWith/2)

		if got := count.Load(); got != 3 {
			t.Errorf("polls = %d, want 3 at the interval the poller was built with", got)
		}
	})
}

func TestBlurStopsPollingAfterTheTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int32
		runner := git.Runner{Git: nonexistentGit, Log: func(git.Entry) { count.Add(1) }}
		p := NewWorktreePoller(runner, t.TempDir(), func(core.ChangeScope) {})
		defer p.Close()

		p.Focus()
		time.Sleep(2*PollInterval + PollInterval/2)
		p.Blur()
		synctest.Wait() // let any poll already in flight finish
		afterBlur := count.Load()
		time.Sleep(2*PollInterval + PollInterval/2)

		if got := count.Load(); got != afterBlur {
			t.Errorf("call count after Blur: %d -> %d, want unchanged", afterBlur, got)
		}
	})
}

// A focus event can reach a worktree's poller after its session closed.
func TestFocusAfterCloseDoesNotPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int32
		runner := git.Runner{Git: nonexistentGit, Log: func(git.Entry) { count.Add(1) }}
		p := NewWorktreePoller(runner, t.TempDir(), func(core.ChangeScope) {})

		p.Close()
		p.Focus()
		time.Sleep(2*PollInterval + PollInterval/2)
		p.Blur() // ends a wrongly started timer, so the bubble can end

		if got := count.Load(); got != 0 {
			t.Errorf("polls after Close = %d, want 0", got)
		}
	})
}
