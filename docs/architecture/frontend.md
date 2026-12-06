# Frontend

## State

- Each window is its own WebView with its own stores, so window state is isolated.
- The generated bindings are the only way to reach Go.
- One store per area (`worktrees`, `log`, `branches`, `diff`, `compare`, `changes`, `sync`,
  `conflicts`, `settings`). Stores hold view state only: after a write they reload from Go, never
  update optimistically (QA-COMP-01), and events tell them when to reload. The exception is
  `conflicts`, which keeps the page's copy of the merge drafts and writes it to Go in the
  background.
- Cross-cutting paths exist once: one for confirming risky actions (QA-SAFE-01), one for core errors
  (FR-UX-01), one guard for window shortcuts.
- Selection is the log store's one ordered list; a comparison is derived from it, not stored.
- The zoom is one for the app (FR-UX-30): it lives in the WebView's local storage, which the windows
  share, and each window applies it to itself. Go has no part in it.

## Main window

Three views, laid out by the window's width: side by side when wide, the log beside a tabbed panel
at medium width, one tabbed view when narrow (FR-UX-08, FR-UX-26). Hidden views stay mounted, so
they keep their scroll position and the typed message.

```
┌──────────────────────────────────────────────────────────────────────────┐
│ [repo ▾] [worktree ▾] [⎇ branch ↑2 ↓1 ▾] Fetch Pull Push  Jobs Refresh ✎ ⚙│
├───────────────────────────┬──────────────────────┬───────────────────────┤
│ Log view                  │ Commit detail view   │ Changes view          │
│ filter bar                │ (selected commit, or │ staged, unstaged,     │
│ graph + virtual list      │ the comparison)      │ untracked, conflicted │
│                           │                      ├───────────────────────┤
│                           │                      │ Commit box            │
└───────────────────────────┴──────────────────────┴───────────────────────┘
```

An operation in progress and a waiting stash show as banners (the operation banner, the waiting
stash banner) below the toolbar; results show as notices. The pickers start no core until a repo is
chosen, so no WSL core starts uninvited.

## Diff window

A separate OS window per main window (FR-DIFF-07) that selects nothing: it shows a target (a commit,
a range, a working-tree side, a conflicted file) and is retargeted by the shell when another file is
opened. Its size is remembered, its position not, since a stored position can land off-screen.

CodeMirror draws the diff view (ADR-7). A markdown file can show as a preview instead, which the app
renders and marks itself (ADR-10).

Side by side, each diff pane scrolls on its own, as the merge editor's panes do, so its scrollbars
and the divider stay in view. The two scroll together through the scroll event and trail by a frame.
Taking over wheel input instead would block smooth scrolling for the whole diff and still miss
scrollbar and keyboard scrolling.

Search and line numbers are CodeMirror's own parts, set up once for the diff view and the merge
editor: the `@codemirror/search` panel at the top of each editor and the line-number gutter.

- Each editor pane has its own search. A unified diff's removed lines are widgets, not document
  text, so search does not find them. The panel's labels are the library's English phrases.
- A right-click on a line number offers "Copy path:line" with the repo-relative path; the left side
  of a renamed file uses the old path.
- The selected change is the app's own editor state, its thin, muted outline and accent gutter mark
  shared with the merge editor. A diff opens with its first change selected and centred, the cursor
  left at the top; a click selects the change under the cursor, and next and previous step from it,
  move the cursor to it and centre it without animation. In unified mode the outline also covers the
  removed block above the change.
- Escape belongs to an open dialog or menu first, then closes the search of the editor it is pressed
  in, else every open search, and the window only when none was open.
- An open search and the cursor's line survive a remount: a refetch with changed content, a mode
  switch, a step to another file. The line kept is the one the user last clicked or stepped to, on
  its side; a left-side line maps to the new side in unified mode.

## Merge editor

Three editors: the current and incoming sides read-only around the editable result (FR-CONF-05).

- The core computes one list of changes: the conflicts and the changes only one side made. A change
  both sides made alike is not listed.
- The result starts with every change at the base version, so nothing enters it until the user takes
  it. Each change tracks its range through edits and carries an explicit state, unresolved or
  resolved; saving waits until all are resolved.
- The panes stay aligned by change boundaries.
- Merge drafts live in the worktree session in the core, in memory only (ADR-4): they outlive the
  diff window and die with the app.
