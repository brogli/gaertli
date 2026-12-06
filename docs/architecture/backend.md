# Backend

The Go side. The **core** works on repos; the **shell** is the desktop app around it. The component
diagram is in [README.md](README.md).

## Structure

- Dependencies point down: only the shell knows windows and Wails; below it everything is plain Go,
  so the WSL core builds without cgo (ADR-2, ADR-3).
- The core API is one interface per bounded context, composed into what a window may call and what
  only the shell calls (ADR-9).
- The shell reaches repos only through the core API. It never runs git for a repo itself.
- Which operation is in progress, and what the app refuses before git runs, is read from git's state
  files alone.
- Settings belong to the shell, also for WSL repos; each core gets the part it needs, such as the
  editor profile, when it connects.
- Opening a window is a shell action, since a core has no windows.
- The shell owns the one app log. A core reports its git commands and editor starts as events, so a
  WSL core's commands land in the same log and debug mode applies to every core at once.

## Calls and events

```mermaid
sequenceDiagram
  participant W as Window
  participant S as Shell
  participant C as Core
  participant G as git
  W->>S: call, through generated bindings
  S->>S: check SHAs, ref names, filters
  S->>C: call, in process or by RPC to a WSL core
  C->>G: run
  G-->>C: output, exit code
  C-->>W: result or core error
  Note over C,G: the watcher sees the git dir change
  C-)S: event
  S-)W: event, only to the windows it concerns
  W->>S: reload by call
```

- **Calls** carry all large data (log rows, file contents). A window can reach only the window part
  of the API.
- **Checked on entry.** A value with a rule is checked once, where the call enters the shell, so no
  core sees a malformed one and git is never handed a revision expression or an option in its place.
- **Events** carry small payloads and tell the UI to reload or update (ADR-8). A WSL core's events
  reach only windows on that distro. Payload types are declared once in Go and generated for
  TypeScript.

| Event              | Meaning                                                                 |
| ------------------ | ----------------------------------------------------------------------- |
| `repo:changed`     | something changed, in scope `refs`, `index`, `worktrees` or `state`     |
| `log:progress`     | more log rows are available, or the load failed                         |
| `job:update`       | a job started, progressed or ended                                      |
| `core:reconnected` | a WSL core restarted; windows on it reload                              |
| `settings:changed` | settings were saved; every window reloads them                          |
| `diff:show`        | the shell retargets an open diff window                                 |
| `command`,`editor` | a git command ran or an editor started; for the app log, never a window |

## Errors

One error type crosses the core boundary, in-process and over RPC alike. It carries:

- a failure class for the code to act on,
- a message key and arguments for the UI to translate (one class reads several ways),
- an English message for the log and as fallback,
- git's command and stderr for the user to inspect.

Failures are recognised from exit codes and the state git leaves, not from message text. Where git
gives no other signal (a failed sign-in, a held lock) its message is matched, which is why git's
messages run in English.

## Log loading and graph

```mermaid
sequenceDiagram
  participant W as Window
  participant C as Core
  participant G as git log
  W->>C: load log
  C->>G: start, one process
  loop while records stream
    G-->>C: commits
    C->>C: assign lanes, append rows in memory
    C-)W: log:progress
    W->>C: read rows
  end
```

- The first rows show at once (QA-PERF-02).
- Lanes are assigned as the commits stream, as lazygit does: a row needs only the previous row's
  lanes and its own commit.
- A lane's colour is decided from the commit's own ref decorations, so it costs no extra git call.
- When a row would leave fewer than two lanes free, the line that has run longest is cut: an arrow
  ends it and its lane is free again. The lines cut toward one commit enter it through one shared
  arrow in a lane free at its row's top, which the spare lanes guarantee unless the row above hid
  lines; then the arrow takes the commit's own lane. Streamed rows are never rewritten, so the cut
  keeps lanes spare for the next row's new lines instead of waiting until all 32 are taken. Most of
  a big history's width is topic branches' lines down to old fork points; a narrow history never
  gets an arrow.
- A row keeps only the lines that start or end at its commit; the lanes passing it are shared with
  the rows around it, and whole rows are built only for the rows a window reads. On a wide history
  the passing lanes would otherwise be most of the log's memory.
- A row keeps its hash and labels, but not its text. The text of the rows near the top and of the
  last windows read is kept; the rest is read back from git by hash, a block of rows at a time, when
  a window shows it. Memory then grows with the history's graph, not its messages.
- The full log and branch filters keep one graph layout checkpoint per block of rows and redraw a
  block's graph from git's parents when shown. A path filter keeps each row's lanes, since git
  rewrites parents across the commits it filters out. A new filter kills the running filtered log.
- A `refs` change restarts the log only if the ref tips differ from those of the last finished load.

## Noticing outside changes

```mermaid
flowchart LR
  gitdir[(Common git dir)] -->|file-system notifications, slow poll| debounce[Debounce]
  files[(Working-tree files)] -->|status poll while the window has focus| compare[Compare with the last poll]
  debounce --> event([repo:changed, one scope])
  compare --> event
  event --> reload[Windows reload]
```

- **Git state.** Per-worktree files live inside the common git dir, so one watch covers a repo's
  worktrees. The slow poll covers missed events and file systems without notifications.
- **Working-tree files** are not watched. The poll pauses four times as long as its last status run
  took, between one and ten seconds, so a slow status runs about a fifth of the time. It compares
  the status output plus the size and modification time of every listed file, since a further edit
  to a listed file leaves the status output unchanged.
- The app's own writes trigger the watcher too; debounce plus reload-after-write makes that
  harmless.

## Cancel

Every git call runs in its own process group. Cancel and a timeout ask the whole group (git, its
hooks, its transport helpers) to stop, as an interrupt in a terminal does, and kill what still runs
after a grace period. The app never deletes a lock file: git's locks carry no owner.

## External editor

- A command template is split into arguments first, then filled in, and no shell runs it.
- The editor starts detached, so it outlives the app.
- Presets are data. On a Windows host a preset opens each file in a window of its own where the
  editor would hand a lone file to its last window, which for a WSL remote window shows a Windows
  path as an empty file.
