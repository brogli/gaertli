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
- **Performance on demand**, on a generated 100k-commit repo (QA-PERF).
- **By hand** only what needs real windows, a real WSL distro or human judgement: the smoke test
  below before a risky merge, the checklist below before a release.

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

Checks with no automated test, by area. Before a release, run the areas it changed, on each platform
a row names. `tools/trace` accepts the IDs listed here without an automated test.

### Repos and windows

| ID                 | Check                                                                                                                                                                                       | Platform            |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| FR-REPO-01         | "Open folder…" shows the native dialog; the picked folder opens.                                                                                                                            | Windows, Linux      |
| FR-REPO-02         | Quit and relaunch: recent repos and open windows are restored.                                                                                                                              | Windows, Linux      |
| FR-REPO-04         | Edit a file in the editor, commit in a terminal: the window updates in time, and at once on focus.                                                                                          | Windows, Linux      |
| FR-REPO-06         | `gaertli <path>`, `gaertli .` and `gaertli` from cmd, PowerShell, Linux and WSL open or focus the right window and return at once. In WSL also `gaertli /mnt/c/<repo>` and `gaertli.exe .`. | Windows, WSL, Linux |
| FR-WT-05           | Pick another worktree in the picker: the window switches in place. Switching back shows fresh state.                                                                                        | Windows, Linux      |
| FR-WT-08, FR-WT-09 | Opening a worktree that has a window focuses it. Titles show worktree and branch.                                                                                                           | all                 |
| FR-WT-11           | Two repos in two windows work at the same time.                                                                                                                                             | Windows, Linux      |

### WSL

| ID                     | Check                                                                                                                                                                    | Platform |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- |
| QA-PORT-02, QA-PORT-05 | First use of a distro: the consent dialog names it before any copy. Decline leaves no file. Accept opens the repo; git, hooks and the editor run in WSL.                 | Windows  |
| FR-REPO-07             | Folders under `\\wsl.localhost\<distro>\` and `\\wsl$\<distro>\` open on the WSL core, Windows folders locally. Recent repos show their distro, and say when it is gone. | Windows  |
| QA-PORT-02, QA-REL-03  | With a job running and a commit message typed, run `wsl --shutdown`, then act: the window reloads, the jobs menu is idle, the message is kept.                           | Windows  |

### Editor

| ID                           | Check                                                                                                                                              | Platform |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| FR-WT-04, FR-ED-01, FR-ED-02 | With a preset and a custom command, "Open in editor" opens the right folder or file from every place that offers it, for a Windows and a WSL repo. | all      |
| FR-UX-01, FR-ED-06           | Editor command not on PATH: "Open in editor" shows a notice naming it; the diff stays. A file-list error's banner stays in view in a long list.    |          |

### Diff window

| ID                                           | Check                                                                                                                                                                        | Platform       |
| -------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| FR-CMP-01, FR-CMP-02, FR-DIFF-07, FR-DIFF-13 | Compare two commits, double-click a file: the diff window opens with file list and diff. Stepping through changes and files works; Escape closes it; another file reuses it. | Windows, Linux |
| FR-DIFF-08                                   | Side by side, long lines: scrolling sideways moves both sides, the longer one past the shorter one's end. Linux: the overlay scrollbar hides no last line.                   |                |
| FR-DIFF-09                                   | Both splitters keep their place across a mode switch, reopening the window and a relaunch.                                                                                   |                |
| FR-DIFF-10                                   | List/tree toggled in the diff window shows in the commit detail view too.                                                                                                    |                |
| FR-DIFF-11                                   | Every theme, both modes: added and removed lines stand out and read well.                                                                                                    |                |
| FR-DIFF-12                                   | Resize, close, reopen three times: same size. Maximise, close, reopen: the earlier size.                                                                                     |                |

### Merge editor

| ID                                                                                                                     | Check                                                                                                                                                                                                                                                                                                                                            | Platform |
| ---------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- |
| FR-CONF-02, FR-CONF-05, FR-CONF-06, FR-CONF-09, FR-CONF-10, FR-CONF-11, FR-CONF-13, FR-CONF-14, FR-CONF-15, FR-CONF-17 | Merge and rebase, long conflicted file: the editor opens by itself and from "Resolve conflicts". Panes stay aligned; no scrollbar hides an action; changed, added and conflicting lines differ in colour. Take sides, apply non-conflicting changes, edit by hand and mark done, save and mark resolved. Closing keeps the edits without asking. | all      |

### Look and feel

| ID        | Check                                                                                                                   | Platform       |
| --------- | ----------------------------------------------------------------------------------------------------------------------- | -------------- |
| FR-UX-18  | Same UI font on Windows and Linux. An error notice is red, top right, in light and dark.                                | Windows, Linux |
| FR-UX-10  | With a non-US system date format, hovering a log date shows that format.                                                |                |
| FR-UX-20  | Dragging any divider selects no text and keeps an existing selection.                                                   |                |
| QA-USE-01 | Commit (Ctrl+K), pull (Ctrl+T), push (Ctrl+Shift+K) and "Compare with working tree" are where an IDE user expects them. | all            |
| QA-USE-02 | Editor presets, ignore-whitespace and the theme picker are at most two steps from the main window.                      | all            |

### Performance

| ID         | Check                                                        | Platform       |
| ---------- | ------------------------------------------------------------ | -------------- |
| QA-PERF-01 | A fresh launch shows a usable window within 2 s (stopwatch). | Windows, Linux |
| QA-PERF-03 | Scrolling the 100k-commit log never freezes visibly.         | Windows, Linux |

### Install and packaging

| ID                           | Check                                                                                                                                                                                                                                                                            | Platform       |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| DIST-04                      | Installer as a normal user: no admin prompt, Start menu entry, no desktop icon, listed among installed apps. A PATH over 1,024 characters with a `%VAR%` entry gains `<install>\bin` once and stays REG_EXPAND_SZ. Uninstall removes the app and that entry, keeps the settings. | Windows        |
| DIST-04, DIST-11             | Silent install (`/S`) and uninstall (`uninstall.exe /S`) work without a window. While the app runs, both exit with 32 and change nothing (uninstall: `/S _?=<install>`); the interactive installer asks to close Gärtli.                                                         | Windows        |
| DIST-05                      | The unpacked zip's `gaertli.exe` starts; PATH unchanged. With its `bin` folder on PATH, the FR-REPO-06 checks pass.                                                                                                                                                              | Windows        |
| DIST-08                      | Without WebView2, Windows shows a message naming it. Without WebKitGTK, the failure shows in the terminal.                                                                                                                                                                       | Windows, Linux |
| DIST-01, DIST-08             | Fresh machine with only git and the webview runtime: the release zip or tar.gz starts.                                                                                                                                                                                           | Windows, Linux |
| DIST-01, DIST-08, FR-REPO-06 | Fresh machine with git: the `.deb` or `.rpm` pulls in GTK4 and WebKitGTK, and `gaertli` runs from `PATH`. Without git, the app says so at start.                                                                                                                                 | Linux          |
| DIST-06                      | Ubuntu with `kernel.apparmor_restrict_unprivileged_userns` = 1, `.deb` installed: `aa-status` lists `gaertli` and the app shows a repo. With the profile unloaded on 24.04 it aborts with `bwrap: setting up uid map: Permission denied`.                                        | Linux          |
| DIST-06                      | Nix shell on Ubuntu 25.04 or later: no warning, the built app starts. On 24.04: one warning naming CONTRIBUTING.md, none with its `nix-bwrap` profile installed.                                                                                                                 | Linux          |
| DIST-07                      | GNOME, `.deb` or `.rpm`: the plant icon shows in the app menu, the dock and Alt+Tab.                                                                                                                                                                                             | Linux          |
| DIST-07                      | The plant icon shows on the installer, the Start menu entry, the taskbar, Alt+Tab, and on the portable `gaertli.exe`.                                                                                                                                                            | Windows        |

### Release

| ID                                | Check                                                                                                                                                                                                                                                                                                                                                     | Platform       |
| --------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| DIST-02, DIST-03, DIST-09         | The release candidate workflow refuses a commit CI has not passed, another branch and a published version. Its draft `vX.Y.Z` targets the built commit and holds every download with the version in its name, `THIRD-PARTY-NOTICES.txt` and matching `SHA256SUMS`; its notes list the merged PRs. The tag appears only on Publish; older drafts are gone. | —              |
| QA-PORT-01, QA-COMP-03, QA-MNT-03 | The release commit's CI is green: Windows and Linux jobs, every check step offline after the install step.                                                                                                                                                                                                                                                | —              |
| QA-PORT-03                        | No feature exists on only one of Windows and Linux, the documented WSL and macOS exceptions aside.                                                                                                                                                                                                                                                        | Windows, Linux |
| QA-PORT-04                        | The release holds no macOS build; the README's macOS build steps name tasks that exist.                                                                                                                                                                                                                                                                   | —              |
| OSS-02, OSS-03                    | The README covers install, first start, editor setup and known limits. Its build-from-source steps alone give an app that starts.                                                                                                                                                                                                                         | —              |
| QA-MNT-01                         | Every behaviour is a requirement before it is built; no tool checks this.                                                                                                                                                                                                                                                                                 | —              |
