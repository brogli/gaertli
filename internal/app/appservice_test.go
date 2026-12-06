// Requirements: FR-DIFF-07, FR-DIFF-34, FR-REPO-02, FR-REPO-07, FR-REPO-08, FR-REPO-10, FR-WT-05, FR-WT-08, FR-WT-09, FR-WT-16, FR-WT-20, QA-PORT-02, QA-PORT-05

package app

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/core/coretest"
	"github.com/brogli/gaertli/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// fakePicker answers with path and ok, and records the dir it was seeded at.
type fakePicker struct {
	path string
	ok   bool
	dir  string
}

func (p *fakePicker) Pick(dir string) (string, bool) {
	p.dir = dir
	return p.path, p.ok
}

func TestPickAndOpenDoesNothingOnCancel(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("A", "/a", "")
	s := &AppService{reg: reg, store: newTestStore(t), notify: &fakeNotifier{}, picker: &fakePicker{}}

	if err := s.PickAndOpen(callFrom(opener.windows[0].ID())); err != nil {
		t.Fatal(err)
	}
	if len(opener.windows) != 1 {
		t.Errorf("windows opened = %d, want still 1 (the calling window, unchanged)", len(opener.windows))
	}
}

// A window showing repo A picks repo B: that window switches to B, no new
// window opens.
func TestPickAndOpenSwitchesTheCallingWindowToThePickedPath(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/a", "/a", "")
	api := fakeAPI{openWorktree: openAsIs}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}, picker: &fakePicker{path: "/picked", ok: true}}
	fw := &fakeCallingWindow{id: opener.windows[0].ID()}

	if err := s.PickAndOpen(context.WithValue(t.Context(), application.WindowKey, fw)); err != nil {
		t.Fatal(err)
	}
	if len(opener.windows) != 1 {
		t.Errorf("windows opened = %d, want 1", len(opener.windows))
	}
	if want := []string{selectionURL("/picked", "")}; !slices.Equal(fw.setURLs, want) {
		t.Errorf("SetURL calls = %v, want %v", fw.setURLs, want)
	}
}

// Window 1 shows A, window 2 shows B; window 1 picks B: window 2 is brought
// forward, window 1 stays on A.
func TestPickAndOpenBringsForwardAWindowAlreadyShowingThePickedPath(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/a", "/a", "")
	reg.OpenOrFocus("/b", "/b", "")
	window2 := opener.windows[1]
	api := fakeAPI{openWorktree: openAsIs}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}, picker: &fakePicker{path: "/b", ok: true}}
	fw := &fakeCallingWindow{id: opener.windows[0].ID()}

	if err := s.PickAndOpen(context.WithValue(t.Context(), application.WindowKey, fw)); err != nil {
		t.Fatal(err)
	}
	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want still 2", len(opener.windows))
	}
	if len(fw.setURLs) != 0 {
		t.Errorf("calling window's SetURL calls = %v, want none (left unchanged)", fw.setURLs)
	}
	if window2.focusCount == 0 {
		t.Error("window 2 was not focused, want it brought forward")
	}
}

func TestOpenPathOpensALocalPath(t *testing.T) {
	reg, opener := newTestRegistry()
	api := fakeAPI{openWorktree: openAsIs}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}}

	s.OpenPath(t.Context(), "/repo-feature")
	if len(opener.windows) != 1 {
		t.Errorf("windows opened = %d, want 1", len(opener.windows))
	}
}

func TestRecentReposListsStoredEntries(t *testing.T) {
	store := newTestStore(t)
	if err := store.Update(func(s *settings.Settings) { s.AddRecent(settings.RecentRepo{Path: "/a"}, time.Now()) }); err != nil {
		t.Fatal(err)
	}
	s := &AppService{store: store}

	got := s.RecentRepos()
	if len(got) != 1 || got[0].Path != "/a" {
		t.Errorf("RecentRepos() = %+v, want one entry for /a", got)
	}
}

func TestRemoveRecentRepoDropsItLeavingOpenWorktreesUnchanged(t *testing.T) {
	store := newTestStore(t)
	if err := store.Update(func(s *settings.Settings) {
		s.RecentRepos = []settings.RecentRepo{{Path: "/a"}, {Path: "/b"}}
		s.OpenWorktrees = []string{"/a"}
	}); err != nil {
		t.Fatal(err)
	}
	s := &AppService{store: store}

	if err := s.RemoveRecentRepo(settings.RecentRepo{Path: "/b"}); err != nil {
		t.Fatal(err)
	}

	got := store.Get()
	if len(got.RecentRepos) != 1 || got.RecentRepos[0].Path != "/a" {
		t.Errorf("RecentRepos = %+v, want only /a", got.RecentRepos)
	}
	if !slices.Equal(got.OpenWorktrees, []string{"/a"}) {
		t.Errorf("OpenWorktrees = %v, want unchanged [/a]", got.OpenWorktrees)
	}
}

// The one folder dialog reaches a distro through its network share; the
// picked path alone decides the core.
func TestOpenFolderOpensAFolderInsideADistroOnItsCore(t *testing.T) {
	for _, picked := range []string{`\\wsl.localhost\Ubuntu\home\u\r`, `\\wsl$\Ubuntu\home\u\r`} {
		t.Run(picked, func(t *testing.T) {
			reg, opener := newTestRegistry()
			serveDistroCores(t, reg, fakeAPI{openWorktree: openAsIs})
			reg.OpenOrFocus("", "", "")
			store := newTestStore(t)
			s := &AppService{
				api: NewForwarder(reg), reg: reg, store: store, notify: &fakeNotifier{},
				picker: &fakePicker{path: picked, ok: true},
			}
			fw := &fakeCallingWindow{id: opener.windows[0].ID()}

			if err := s.PickAndOpen(context.WithValue(t.Context(), application.WindowKey, fw)); err != nil {
				t.Fatal(err)
			}

			if len(opener.windows) != 1 {
				t.Fatalf("windows opened = %d, want still 1", len(opener.windows))
			}
			if want := []string{selectionURL("/home/u/r", "Ubuntu")}; !slices.Equal(fw.setURLs, want) {
				t.Errorf("SetURL calls = %v, want %v", fw.setURLs, want)
			}
			recents := store.Get().RecentRepos
			if len(recents) != 1 || recents[0].Path != "/home/u/r" || recents[0].Distro != "Ubuntu" {
				t.Errorf("recent repos = %+v, want /home/u/r in Ubuntu", recents)
			}
		})
	}
}

func TestOpenFolderOpensALocalFolderOnTheLocalCore(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.SetLocal(fakeAPI{openWorktree: openAsIs})
	reg.OpenOrFocus("", "", "")
	store := newTestStore(t)
	s := &AppService{
		api: NewForwarder(reg), reg: reg, store: store, notify: &fakeNotifier{},
		picker: &fakePicker{path: "/repos/r", ok: true},
	}
	fw := &fakeCallingWindow{id: opener.windows[0].ID()}

	if err := s.PickAndOpen(context.WithValue(t.Context(), application.WindowKey, fw)); err != nil {
		t.Fatal(err)
	}

	if len(opener.windows) != 1 {
		t.Fatalf("windows opened = %d, want still 1", len(opener.windows))
	}
	if want := []string{selectionURL("/repos/r", "")}; !slices.Equal(fw.setURLs, want) {
		t.Errorf("SetURL calls = %v, want %v", fw.setURLs, want)
	}
	if recents := store.Get().RecentRepos; len(recents) != 1 || recents[0].Distro != "" {
		t.Errorf("recent repos = %+v, want /repos/r with no distro", recents)
	}
}

// NewWindow always opens another window with no selection, unlike
// OpenOrFocus("", ...), which would focus one already open.
func TestNewWindowAlwaysOpensAnotherEmptyWindow(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("", "", "")
	s := &AppService{reg: reg}

	s.NewWindow()

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want 2", len(opener.windows))
	}
	if opener.windows[1].url != selectionURL("", "") {
		t.Errorf("new window's url = %q, want the empty selection", opener.windows[1].url)
	}
}

// NewWindow leaves settings' remembered open worktrees unchanged: an
// empty-selection window is not one of them.
func TestNewWindowLeavesOpenWorktreesUnchanged(t *testing.T) {
	reg, _ := newTestRegistry()
	store := newTestStore(t)
	if err := store.Update(func(s *settings.Settings) { s.OpenWorktrees = []string{"/a"} }); err != nil {
		t.Fatal(err)
	}
	s := &AppService{reg: reg, store: store}

	s.NewWindow()

	if got := store.Get().OpenWorktrees; !slices.Equal(got, []string{"/a"}) {
		t.Errorf("OpenWorktrees = %v, want unchanged [/a]", got)
	}
}

func TestOpenPathOpensTheGivenPath(t *testing.T) {
	reg, opener := newTestRegistry()
	api := fakeAPI{openWorktree: openAsIs}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}}

	s.OpenPath(t.Context(), `\\wsl.localhost\Ubuntu-22.04\home\user\project`)
	if len(opener.windows) != 1 {
		t.Fatalf("windows opened = %d, want 1", len(opener.windows))
	}
	if got := opener.windows[0].url; !strings.Contains(got, "distro=Ubuntu-22.04") {
		t.Errorf("window URL = %q, want the Ubuntu-22.04 distro", got)
	}
}

// callFrom is the context of a call from the window with id.
func callFrom(id uint) context.Context {
	return context.WithValue(context.Background(), application.WindowKey, &fakeCallingWindow{id: id})
}

func TestOpenDiffOpensADiffWindowOnTheTarget(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/x/project", "/x/project", "")
	s := &AppService{reg: reg}
	target := DiffTarget{Kind: CommitDiff, Sha: "1111111111a", Path: "f.txt"}

	s.OpenDiff(callFrom(opener.windows[0].ID()), "/x/project", target)

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want the main window and one diff window", len(opener.windows))
	}
	diffWindow := opener.windows[1]
	if want := diffURL("/x/project", target); diffWindow.url != want {
		t.Errorf("url = %q, want %q", diffWindow.url, want)
	}
	if want := "project: 1111111"; diffWindow.title != want {
		t.Errorf("title = %q, want %q", diffWindow.title, want)
	}
}

func TestOpenDiffFromTheSameMainWindowRetargetsItsDiffWindow(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/x/project", "/x/project", "")
	s := &AppService{reg: reg}
	ctx := callFrom(opener.windows[0].ID())
	targets := []DiffTarget{
		{Kind: CommitDiff, Sha: "s", Path: "a"},
		{Kind: RangeDiff, From: "a", To: "b", Path: "b"},
		{Kind: WorkingDiff, Path: "c", Staged: true},
	}

	for _, target := range targets {
		s.OpenDiff(ctx, "/x/project", target)
	}

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want the main window and one diff window", len(opener.windows))
	}
	diffWindow := opener.windows[1]
	if diffWindow.focusCount != 2 {
		t.Errorf("diff window focused %d times, want 2", diffWindow.focusCount)
	}
	want := []emittedEvent{
		{"diff:show", DiffShow{Wt: "/x/project", Target: targets[1]}},
		{"diff:show", DiffShow{Wt: "/x/project", Target: targets[2]}},
	}
	if !slices.Equal(diffWindow.emitted, want) {
		t.Errorf("diff window received %+v, want %+v", diffWindow.emitted, want)
	}
	if want := "project: changes"; diffWindow.title != want {
		t.Errorf("title = %q, want %q", diffWindow.title, want)
	}
}

func TestEachMainWindowHasItsOwnDiffWindow(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/a", "/a", "")
	reg.OpenOrFocus("/b", "/b", "")
	reg.SelectInWindow(opener.windows[1].ID(), "/a", "/a", "")
	s := &AppService{reg: reg}
	target := DiffTarget{Kind: WorkingDiff, Path: "f"}

	for _, mainWindow := range opener.windows[:2] {
		s.OpenDiff(callFrom(mainWindow.ID()), "/a", target)
	}

	if len(opener.windows) != 4 {
		t.Fatalf("windows opened = %d, want two main windows and a diff window each", len(opener.windows))
	}
	for _, diffWindow := range opener.windows[2:] {
		if diffWindow.focusCount != 0 || len(diffWindow.emitted) != 0 {
			t.Errorf("fresh diff window focused %d times, received %v; want neither", diffWindow.focusCount, diffWindow.emitted)
		}
	}
}

// A call from outside any window, such as the second-instance hand-over, carries no window.
func TestWithNoCallingWindowTheDiffWindowIsKeyedByItsWorktree(t *testing.T) {
	reg, opener := newTestRegistry()
	s := &AppService{reg: reg}
	target := DiffTarget{Kind: WorkingDiff, Path: "f"}

	for _, wt := range []core.WorktreeID{"/a", "/a", "/b"} {
		s.OpenDiff(t.Context(), wt, target)
	}

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want one diff window per worktree", len(opener.windows))
	}
	if got := len(opener.windows[0].emitted); got != 1 {
		t.Errorf("/a's diff window received %d events, want 1", got)
	}
}

// The window comes from ctx; a windowless/background call is a no-op.
func TestUpdateWindowTitleSetsTheCallingWindowsTitle(t *testing.T) {
	fw := &fakeCallingWindow{}
	ctx := context.WithValue(t.Context(), application.WindowKey, fw)
	s := &AppService{}

	s.UpdateWindowTitle(ctx, "/x/project", "main")
	if want := []string{"project [main]"}; !slices.Equal(fw.setTitles, want) {
		t.Errorf("SetTitle calls = %v, want %v", fw.setTitles, want)
	}

	s.UpdateWindowTitle(t.Context(), "/x/project", "main")
	if len(fw.setTitles) != 1 {
		t.Errorf("SetTitle calls = %d, want still 1 (no window in ctx)", len(fw.setTitles))
	}
}

// A windowless/background call fails without ever touching OpenWorktree.
func TestSelectWorktreeFailsWithNoCallingWindow(t *testing.T) {
	called := false
	api := fakeAPI{openWorktree: func(context.Context, core.RepoPath) (core.WorktreeInfo, error) {
		called = true
		return core.WorktreeInfo{}, nil
	}}
	s := &AppService{api: api}

	err := s.SelectWorktree(t.Context(), "/x")

	coretest.AssertCode(t, err, core.Internal)
	if called {
		t.Error("OpenWorktree should not be called")
	}
}

// SelectRecentRepo switches straight to the entry's own path when it still
// opens; the fallback is never consulted.
func TestSelectRecentRepoSwitchesToTheEntrysOwnPath(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("A", "/a", "")
	api := fakeAPI{
		openWorktree: openAsIs,
		mainWorktree: func(context.Context, core.RepoPath) (core.Worktree, error) {
			t.Fatal("MainWorktree should not be called")
			return core.Worktree{}, nil
		},
	}
	s := &AppService{api: api, reg: reg, store: newTestStore(t)}

	fw := &fakeCallingWindow{id: opener.windows[0].ID()}
	err := s.SelectRecentRepo(context.WithValue(context.Background(), application.WindowKey, fw), settings.RecentRepo{Path: "/b"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{selectionURL("/b", "")}; !slices.Equal(fw.setURLs, want) {
		t.Errorf("SetURL calls = %v, want %v", fw.setURLs, want)
	}
	if !reg.inUse("/b") {
		t.Error("inUse(/b) = false, want true")
	}
}

// A gone entry (Code NotARepo) with a RepoKey retries at the repo's main
// worktree, found through MainWorktree; a WSL entry's RepoKey and the
// worktree MainWorktree returns both cross in UNC form.
func TestSelectRecentRepoFallsBackToTheMainWorktreeWhenTheEntryIsGone(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("A", "/a", "")
	var mainWorktreeArg core.RepoPath
	var openedPaths []core.RepoPath
	api := fakeAPI{
		openWorktree: func(ctx context.Context, path core.RepoPath) (core.WorktreeInfo, error) {
			openedPaths = append(openedPaths, path)
			if path == `\\wsl.localhost\Ubuntu\home\u\r-old` {
				return core.WorktreeInfo{}, core.Errorf(core.NotARepo, "gone")
			}
			return openAsIs(ctx, path)
		},
		mainWorktree: func(_ context.Context, gitDir core.RepoPath) (core.Worktree, error) {
			mainWorktreeArg = gitDir
			return core.Worktree{Path: "/home/u/r", Main: true}, nil
		},
	}
	s := &AppService{api: api, reg: reg, store: newTestStore(t)}

	err := s.SelectRecentRepo(callFrom(opener.windows[0].ID()), settings.RecentRepo{
		Path: "/home/u/r-old", Distro: "Ubuntu", RepoKey: "/home/u/r/.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := core.RepoPath(`\\wsl.localhost\Ubuntu\home\u\r\.git`); mainWorktreeArg != want {
		t.Errorf("MainWorktree called with %q, want %q", mainWorktreeArg, want)
	}
	if want := []core.RepoPath{
		`\\wsl.localhost\Ubuntu\home\u\r-old`, `\\wsl.localhost\Ubuntu\home\u\r`,
	}; !slices.Equal(openedPaths, want) {
		t.Errorf("OpenWorktree calls = %v, want %v", openedPaths, want)
	}
}

// Without a RepoKey the entry's own error is returned as-is.
func TestSelectRecentRepoReturnsTheErrorWithNoRepoKey(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("A", "/a", "")
	api := fakeAPI{
		openWorktree: func(context.Context, core.RepoPath) (core.WorktreeInfo, error) {
			return core.WorktreeInfo{}, core.Errorf(core.NotARepo, "gone")
		},
		mainWorktree: func(context.Context, core.RepoPath) (core.Worktree, error) {
			t.Fatal("MainWorktree should not be called")
			return core.Worktree{}, nil
		},
	}
	s := &AppService{api: api, reg: reg, store: newTestStore(t)}

	err := s.SelectRecentRepo(callFrom(opener.windows[0].ID()), settings.RecentRepo{Path: "/b"})

	coretest.AssertCode(t, err, core.NotARepo)
}

// A bare repo whose only worktree is also gone: MainWorktree's own failure
// is returned, no second OpenWorktree attempted.
func TestSelectRecentRepoReturnsMainWorktreesErrorOnASecondFailure(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("A", "/a", "")
	openCount := 0
	api := fakeAPI{
		openWorktree: func(context.Context, core.RepoPath) (core.WorktreeInfo, error) {
			openCount++
			return core.WorktreeInfo{}, core.Errorf(core.NotARepo, "gone")
		},
		mainWorktree: func(context.Context, core.RepoPath) (core.Worktree, error) {
			return core.Worktree{}, core.Errorf(core.NotARepo, "no worktree left")
		},
	}
	s := &AppService{api: api, reg: reg, store: newTestStore(t)}

	err := s.SelectRecentRepo(callFrom(opener.windows[0].ID()), settings.RecentRepo{
		Path: "/b", RepoKey: "/bare.git",
	})

	coretest.AssertCode(t, err, core.NotARepo)
	if openCount != 1 {
		t.Errorf("OpenWorktree called %d times, want 1 (no retry with a wrong folder)", openCount)
	}
}

// OpenRecentRepo opens the entry in a window of its own; a window already
// showing another repo is left on it, and the entry moves to the front of
// the recents.
func TestOpenRecentRepoOpensASecondWindow(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/a", "/a", "")
	api := fakeAPI{openWorktree: openAsIs}
	store := newTestStore(t)
	s := &AppService{api: api, reg: reg, store: store, notify: &fakeNotifier{}}

	if err := s.OpenRecentRepo(t.Context(), settings.RecentRepo{Path: "/b"}); err != nil {
		t.Fatal(err)
	}

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want 2", len(opener.windows))
	}
	if got := opener.windows[0].url; got != selectionURL("/a", "") {
		t.Errorf("first window's url = %q, want unchanged at /a", got)
	}
	if recents := store.Get().RecentRepos; len(recents) == 0 || recents[0].Path != "/b" {
		t.Errorf("recents = %+v, want /b at the front", recents)
	}
}

// A window already showing the entry's worktree is focused instead of
// opening a second one.
func TestOpenRecentRepoFocusesAWindowAlreadyShowingTheEntry(t *testing.T) {
	reg, opener := newTestRegistry()
	reg.OpenOrFocus("/a", "/a", "")
	reg.OpenOrFocus("/b", "/b", "")
	windowB := opener.windows[1]
	api := fakeAPI{openWorktree: openAsIs}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}}

	if err := s.OpenRecentRepo(t.Context(), settings.RecentRepo{Path: "/b"}); err != nil {
		t.Fatal(err)
	}

	if len(opener.windows) != 2 {
		t.Fatalf("windows opened = %d, want still 2", len(opener.windows))
	}
	if windowB.focusCount == 0 {
		t.Error("B's window was not focused")
	}
}

// A gone entry (Code NotARepo) with a RepoKey retries at the repo's main
// worktree, as SelectRecentRepo does, and opens a window there.
func TestOpenRecentRepoFallsBackToTheMainWorktreeWhenTheEntryIsGone(t *testing.T) {
	reg, opener := newTestRegistry()
	var mainWorktreeArg core.RepoPath
	api := fakeAPI{
		openWorktree: func(ctx context.Context, path core.RepoPath) (core.WorktreeInfo, error) {
			if path == `\\wsl.localhost\Ubuntu\home\u\r-old` {
				return core.WorktreeInfo{}, core.Errorf(core.NotARepo, "gone")
			}
			return openAsIs(ctx, path)
		},
		mainWorktree: func(_ context.Context, gitDir core.RepoPath) (core.Worktree, error) {
			mainWorktreeArg = gitDir
			return core.Worktree{Path: "/home/u/r", Main: true}, nil
		},
	}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: &fakeNotifier{}}

	err := s.OpenRecentRepo(t.Context(), settings.RecentRepo{
		Path: "/home/u/r-old", Distro: "Ubuntu", RepoKey: "/home/u/r/.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := core.RepoPath(`\\wsl.localhost\Ubuntu\home\u\r\.git`); mainWorktreeArg != want {
		t.Errorf("MainWorktree called with %q, want %q", mainWorktreeArg, want)
	}
	if len(opener.windows) != 1 {
		t.Errorf("windows opened = %d, want 1 (on the main worktree)", len(opener.windows))
	}
}

// Without a RepoKey to retry, OpenRecentRepo returns the failure instead of
// showing it in the native dialog OpenPath would use.
func TestOpenRecentRepoReturnsTheErrorWithoutShowingItNatively(t *testing.T) {
	reg, opener := newTestRegistry()
	api := fakeAPI{openWorktree: func(context.Context, core.RepoPath) (core.WorktreeInfo, error) {
		return core.WorktreeInfo{}, core.Errorf(core.NotARepo, "gone")
	}}
	notify := &fakeNotifier{}
	s := &AppService{api: api, reg: reg, store: newTestStore(t), notify: notify}

	err := s.OpenRecentRepo(t.Context(), settings.RecentRepo{Path: "/b"})

	coretest.AssertCode(t, err, core.NotARepo)
	if len(opener.windows) != 0 {
		t.Errorf("windows opened = %d, want 0", len(opener.windows))
	}
	if notify.calls != 0 {
		t.Errorf("notify.Show calls = %d, want 0", notify.calls)
	}
}

// nativeConsent needs no *application.App: it must work before Wails' own
// App.Run creates its platform layer.
func TestConsentAsksItsQuestionWithoutTheWailsApp(t *testing.T) {
	for _, want := range []bool{true, false} {
		var gotTitle, gotMsg string
		c := nativeConsent{ask: func(title, msg string) bool {
			gotTitle, gotMsg = title, msg
			return want
		}}

		if got := c.Ask("Ubuntu"); got != want {
			t.Errorf("Ask() = %v, want %v", got, want)
		}
		if wantTitle := text(appName, nil); gotTitle != wantTitle {
			t.Errorf("title = %q, want %q", gotTitle, wantTitle)
		}
		if wantMsg := consentMessage("Ubuntu"); gotMsg != wantMsg {
			t.Errorf("message = %q, want %q", gotMsg, wantMsg)
		}
	}
}

func TestListWSLDistrosOnAHostWithoutWSLIsEmptyNotAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows host may have WSL")
	}
	distros, err := (&AppService{}).ListWSLDistros(t.Context())
	if err != nil || len(distros) != 0 {
		t.Errorf("ListWSLDistros = %v, %v; want no distros and no error", distros, err)
	}
}

func TestOpenURLOpensWebAndMailLinksInTheBrowser(t *testing.T) {
	for target, want := range map[string]string{
		"https://example.com/a?b=c#d": "https://example.com/a?b=c#d",
		"http://example.com":          "http://example.com",
		"HTTPS://example.com":         "https://example.com",
		"mailto:someone@example.com":  "mailto:someone@example.com",
	} {
		var opened []string
		s := &AppService{openURL: func(u string) error { opened = append(opened, u); return nil }}
		if err := s.OpenURL(target); err != nil || !slices.Equal(opened, []string{want}) {
			t.Errorf("OpenURL(%q) = %v, opened %q; want %q opened", target, err, opened, want)
		}
	}
}

func TestOpenURLRefusesEveryOtherTarget(t *testing.T) {
	for _, target := range []string{"file:///etc/passwd", "javascript:alert(1)", "ms-settings:", `C:\x`, "docs/a.md", "#heading", "", "http:", "http:///path", "mailto:"} {
		var opened []string
		s := &AppService{openURL: func(u string) error { opened = append(opened, u); return nil }}
		if err := s.OpenURL(target); err == nil || len(opened) != 0 {
			t.Errorf("OpenURL(%q) = %v, opened %q; want an error and nothing opened", target, err, opened)
		}
	}
}
