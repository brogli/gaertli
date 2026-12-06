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

- **Row windowing.** The log list and the picker list window their rows with the app's own
  `useWindowedRows`. Rows have a fixed height, so only the rows in view are rendered and nothing is
  kept per row: frontend memory does not grow with the commit count.
- **Why not a library** (checked 2026-12-06).
  [TanStack Virtual](https://github.com/TanStack/virtual/issues/565) has no fixed-size mode: every
  change of the count allocates a `Float64Array` of 2 × count and an `Array` of count. That is 29 MB
  at 1.51M commits, and the count changes on every load progress tick.
  [OpenVue VirtualScroller](https://openvue.dev/virtualscroller) needs an items array of full length
  and owns the scroll element. VueUse
  [`useVirtualList(list, options)`](https://vueuse.org/core/useVirtualList/) also takes a list of
  full length.
- **A very long list scrolls scaled.** Browsers cap an element's layout height at 2^25 px at 100%
  zoom
  ([LayoutUnit](https://github.com/WebKit/WebKit/blob/main/Source/WebCore/platform/LayoutUnit.h) in
  Blink and WebKit), so the spacer is capped at 33,554,432 px. In a longer list, from about 1.4M
  rows at 24 px, `scrollTop` maps linearly to the list offset and rows are drawn at their true pixel
  offset from the viewport top. The browser's cap shrinks with display scaling and differs by
  engine, so the scale is computed from the scroll range the browser actually lays out: the smaller
  of the spacer height and the element's `scrollHeight`, which Chromium reports as its cap for a
  too-tall element. The spacer cap therefore needs no margin. Wheel and scrollbar then move
  proportionally more rows, about 1.08× on the 1.51M-commit Linux log. PageUp and PageDown move by
  one view less a row, since native paging would move a page times the scale and skip commits.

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
