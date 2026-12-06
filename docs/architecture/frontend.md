# Frontend

The UI: one Vue app per window, which reaches Go only through the generated bindings.

## State

- Each window is its own WebView with its own stores, so window state is isolated.
- One store per area (`worktrees`, `log`, `branches`, `diff`, `compare`, `changes`, `sync`,
  `conflicts`, `settings`). Stores hold view state only: after a write they reload from Go, never
  update optimistically (QA-COMP-01), and events tell them when to reload. The exception is
  `conflicts`, which keeps the page's copy of the merge drafts and writes it to Go in the
  background.
- Cross-cutting paths exist once: one for confirming risky actions (QA-SAFE-01), one for core errors
  (FR-UX-01), one guard for window shortcuts.
- Selection is the log store's one ordered list; a comparison is derived from it, not stored.
- The zoom lives in the WebView's local storage, which the windows share, and each window applies it
  to itself. Go has no part in it.

## Main window

Views the window's width hides stay mounted, which is how they keep their state.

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

The pickers start no core until a repo is chosen, so no WSL core starts uninvited.

## Diff window

The diff window selects nothing: it shows a target (a commit, a range, a working-tree side, a
conflicted file), and the shell retargets it when another file is opened.

CodeMirror draws the diff view (ADR-7); the markdown preview is the app's own renderer (ADR-10).

- **Scrolling.** Side by side, each pane scrolls on its own, as the merge editor's panes do, so its
  scrollbars and the divider stay in view. The two are kept together through the scroll event and
  trail by a frame. Taking over wheel input instead would block smooth scrolling for the whole diff
  and still miss scrollbar and keyboard scrolling.
- **Search and line numbers** are CodeMirror's own, set up once for the diff view and the merge
  editor. A unified diff's removed lines are widgets, not document text, so search does not find
  them. The search panel's labels are the library's English phrases.
- **The selected change** is the app's own editor state, shared with the merge editor.

## Merge editor

- The core computes the one list of changes ([git-mapping.md](git-mapping.md)); the editor only
  draws it.
- Each change tracks its range through edits and carries an explicit state, open or handled.
- Merge drafts live in the worktree session in the core, in memory only (ADR-4).
