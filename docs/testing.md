# Testing strategy

Tests are the proof that a requirement holds (QA-MNT-01, QA-MNT-02).

- **Test first, by requirement.** Each test is written before its code, and its file names the
  requirements it proves. A traceability check fails CI when a MUST requirement has neither a test,
  a manual check below, nor an entry on the list of tests still owed.
- **Real git, never mocked.** Backend tests run real git on scratch repos with a local bare repo as
  the remote, isolated from the user's config, and offline (QA-MNT-03). They run on the latest git
  release, which the Nix shell provides (QA-COMP-03).
- **The cheapest level that proves it.** Unit tests for parsers and the graph layout; integration
  tests for every core method; protocol tests for the WSL transport, against a real core process
  without WSL; component tests with mocked bindings for the UI.
- **Races by dedicated tests.** Shared state that goroutines touch at once (jobs, log loading,
  watching, windows, the WSL connection) has a test that drives those calls in parallel. These tests
  exist only under the race detector, which also runs the rest of the Go suite (QA-REL-04).
- **No guessed time limits** (QA-MNT-06). A test waits for the signal that the awaited thing
  happened, never for a duration a slow runner can exceed. Pure Go concurrency and timers run on a
  fake clock (`testing/synctest`), which also proves that something did not happen. A test with a
  real git process, file or watcher blocks on the code's own signal, or polls without a deadline
  where nothing signals; a hang fails at the test binary's timeout with every goroutine's stack.
  Time bounds remain only where speed is the requirement.
- **End to end only where nothing cheaper reaches.** A mock-backend suite for what a component test
  cannot see (virtual scrolling, cross-view keyboard flow). A real-backend suite, the app in Wails'
  server mode on scratch repos, for an outside change reaching the UI and one flow per family of
  repo-changing actions.
- **Performance on demand**, on a generated 100k-commit repo with a wide graph (QA-PERF).
- **By hand** only what needs a native window, a real WSL distro or an installed package: the smoke
  test below before a risky merge, the checklist below before a release. What the CI or the release
  pipeline enforces needs no check by hand: the pipeline is the proof.

## CI

Every pull request runs all of the automated levels above; `docs/ci.md` says which job runs which
and how to reproduce one. Pushes other than to `main` start no run, since `task ci` runs before each
commit.

## Smoke test

Five minutes on the built app, on Windows and on Linux. Run it before merging a change to the
windows, the webview, the build or a dependency, and on every release candidate. It covers what the
end-to-end suites cannot see: the real webview and the packaged app.

1. Start the app: the last repo opens and its log shows.
2. Double-click a changed file: the diff window opens and shows the diff.
3. Preview a changed markdown file that has a mermaid block: changes are marked and the diagram is
   drawn.
4. Edit a file, stage it, commit: the log shows the commit.
5. Fetch: the jobs menu shows it finish.
6. Windows: open a WSL repo: its log shows.
7. Quit and relaunch: the windows come back.

## Manual checklist

Only what no automated check can see: native windows, a real WSL distro, an installed package. What
a test or the CI proves is not repeated here. Before a release, run the areas it changed.

### Windows and terminals

| ID                           | Check                                                                                                                                   | Platform            |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| FR-REPO-01                   | "Open folder…" shows the native dialog; the picked folder opens.                                                                        | Windows, Linux      |
| FR-REPO-06                   | `gaertli <path>`, `gaertli .` and `gaertli` from cmd, PowerShell, Linux and WSL open or focus the right window and return at once.      | Windows, WSL, Linux |
| FR-WT-08, FR-WT-09, FR-WT-11 | "Open in new window" for a worktree that has a window focuses it. Windows of two repos work side by side; their titles tell them apart. | Windows, Linux      |
| FR-DIFF-12                   | The diff window reopens at its last size, also after being maximised.                                                                   | Windows, Linux      |
| FR-DIFF-08, FR-CONF-05       | No overlay scrollbar hides a diff's last line or a merge-editor action.                                                                 | Linux               |

### WSL

| ID                     | Check                                                                                                                                                                    | Platform |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- |
| QA-PORT-02, QA-PORT-05 | First use of a distro: the consent dialog names it before any copy. Decline leaves no file. Accept opens the repo; git, hooks and the editor run in WSL.                 | Windows  |
| FR-REPO-07             | Folders under `\\wsl.localhost\<distro>\` and `\\wsl$\<distro>\` open on the WSL core, Windows folders locally. Recent repos show their distro, and say when it is gone. | Windows  |
| QA-PORT-02, QA-REL-03  | With a job running and a commit message typed, run `wsl --shutdown`, then act: the window reloads, the jobs menu is idle, the message is kept.                           | Windows  |

### Install and packaging

| ID               | Check                                                                                                                                                                                                                                                                            | Platform       |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| DIST-04          | Installer as a normal user: no admin prompt, Start menu entry, no desktop icon, listed among installed apps. A PATH over 1,024 characters with a `%VAR%` entry gains `<install>\bin` once and stays REG_EXPAND_SZ. Uninstall removes the app and that entry, keeps the settings. | Windows        |
| DIST-04, DIST-11 | Silent install (`/S`) and uninstall (`uninstall.exe /S`) work without a window. While the app runs, both exit with 32 and change nothing (uninstall: `/S _?=<install>`).                                                                                                         | Windows        |
| DIST-01, DIST-05 | Fresh machine with git and the webview runtime: the unpacked zip or tar.gz starts; PATH unchanged.                                                                                                                                                                               | Windows, Linux |
| DIST-01          | Fresh machine with git: the `.deb` or `.rpm` pulls in GTK4 and WebKitGTK, and `gaertli` runs from `PATH`.                                                                                                                                                                        | Linux          |
| DIST-08          | Without WebView2 or WebKitGTK the failure names the cause (Linux: in the terminal). Without git, the app says so at start.                                                                                                                                                       | Windows, Linux |
| DIST-06          | Ubuntu with restricted user namespaces: `aa-status` lists `gaertli` after the `.deb` install and the app shows a repo. The Nix shell warns on 24.04 until the `nix-bwrap` profile from CONTRIBUTING.md is installed.                                                             | Linux          |
| DIST-07          | The plant icon shows in the app menu, the dock or taskbar and Alt+Tab; on Windows also on the installer and the portable exe.                                                                                                                                                    | Windows, Linux |

### Performance

| ID         | Check                                                        | Platform       |
| ---------- | ------------------------------------------------------------ | -------------- |
| QA-PERF-01 | A fresh launch shows a usable window within 2 s (stopwatch). | Windows, Linux |
| QA-PERF-03 | Scrolling the 100k-commit log never freezes visibly.         | Windows, Linux |
