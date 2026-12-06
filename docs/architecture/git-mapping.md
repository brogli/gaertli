# How features map to git

Which git command backs which feature, and why in that shape. How git is run at all (no shell,
machine output, never a prompt) is in [conventions/git.md](../conventions/git.md); the shapes below
leave out the flags those rules add everywhere.

## Commands

### Reading

| Feature                   | Git                                                                                                                                        |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| Open repo                 | `rev-parse` for the worktree root, its git dir and the common git dir                                                                      |
| Summary                   | `symbolic-ref HEAD`, `rev-parse HEAD`; the operation in progress from git's state files                                                    |
| Refs                      | `for-each-ref` over heads, remotes and tags, with upstream and ahead/behind; `remote`                                                      |
| Log                       | `log --topo-order --all` without the stash, streamed ([backend.md](backend.md))                                                            |
| Log rows' text            | `log --no-walk=unsorted --stdin` with the rows' hashes, in their order                                                                     |
| Filters                   | the same `log` over the picked refs, with `--author` and `-- <path>`                                                                       |
| Search                    | a hash resolves with `rev-parse`; text is `log --grep` over the active filter, mapped onto loaded rows                                     |
| A commit's details        | `show --name-status` against the first parent                                                                                              |
| Diff content              | both sides from a full-context `diff` (`show` for a commit); hunks from a zero-context diff of the same pair; blobs via `cat-file --batch` |
| Compare commits           | `diff --name-status <a> <b>`, so swapping mirrors the result                                                                               |
| Compare with working tree | `diff --name-status <sha>`                                                                                                                 |
| Status                    | `status --porcelain=v2`, every untracked file listed                                                                                       |

Author and search text are matched literally and without regard to case, never as a pattern.

### Changes and commits

| Feature        | Git                                                                              |
| -------------- | -------------------------------------------------------------------------------- |
| Stage, unstage | `add`, `restore --staged`                                                        |
| Stage lines    | `apply --cached` of a partial patch built from a fresh full-context diff (ADR-7) |
| Discard        | `restore --worktree`; `clean` for untracked files; `apply --reverse` for lines   |
| Commit, amend  | `commit [--amend]`, the message on stdin                                         |
| Reset          | `reset --soft/--mixed/--hard/--keep`                                             |

### Branches and worktrees

| Feature               | Git                                                                            |
| --------------------- | ------------------------------------------------------------------------------ |
| Create branch         | `branch`, or `switch -c` to check it out                                       |
| Checkout              | `switch`; `switch --track` for a remote branch; `switch --detach` for a commit |
| Rename, delete branch | `branch -m`, `branch -d/-D`                                                    |
| Worktrees             | `worktree list`, `worktree add`, `worktree remove [--force]`, `worktree prune` |

### Operations

| Feature               | Git                                                                 |
| --------------------- | ------------------------------------------------------------------- |
| Cherry-pick, revert   | `cherry-pick [-n] [-x]`, `revert [-n]`, several commits in one call |
| Merge a branch        | `merge -s ort --ff --commit --no-squash --no-autostash`             |
| Rebase onto a branch  | `rebase --merge --no-rebase-merges --no-update-refs --no-autostash` |
| Squash, fixup         | an interactive rebase with a prepared todo (below)                  |
| Continue, abort, skip | `<operation> --continue/--abort/--skip`                             |

Merge and rebase name every option, so `merge.*` and `rebase.*` config and a branch's `mergeOptions`
cannot change the result.

### Sync

| Feature             | Git                                                                                                                                                        |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Fetch               | `fetch --prune --no-prune-tags`                                                                                                                            |
| Pull                | `fetch --prune --no-prune-tags`, then what `git pull` would run against the upstream: `rebase --fork-point`, or `merge` with `pull.ff`'s fast-forward mode |
| Stash and integrate | `stash push`, then the pull, merge or rebase, then `stash pop` of exactly that entry                                                                       |
| Push                | `push`; without an upstream `push --set-upstream <remote> refs/heads/<branch>`                                                                             |
| Force push          | `push --force-with-lease --force-if-includes`                                                                                                              |
| Commit-graph        | `commit-graph write --reachable`                                                                                                                           |

- Push reads rejections from git's machine-readable summary. A first push names the branch, so a
  HEAD that moved meanwhile is not pushed.
- A job asks git for progress, which git otherwise reports only to a terminal.
- Git never prompts, so an SSH key with a passphrase and no agent fails. This is a known limit.

## Merge and rebase from the branch picker

- The picked ref goes by its short name when that resolves to exactly it, so the merge message reads
  as on the command line ("Merge branch 'x'"); by its full name when a tag shares the name.
- The result is read from the state git leaves, not from its exit code, which is the same for a
  conflict, a refused fast-forward and a failed hook.
- Comparing HEAD before and after tells up to date, fast-forwarded, merged or rebased apart.

## Resolving a conflict

A conflicted file is read from what git left, never merged a second time.

1. **Sides.** `ls-files -u` gives the file's stages. Stage 2 is always the checked-out side and
   stage 3 the side brought in, in a rebase too. The sides' names come from the operation's state
   files and the refs pointing there.
2. **Kind.** The stages decide it: submodule, rename, deletion on one side, symlink; else the
   content. Binary is what git treats as binary.
3. **Result and sides.** The result is the working file as git wrote it, in the user's conflict
   style, with any edits since. The sides are their blobs in working-tree form. Conflicts are the
   result's marker blocks.
4. **Changes.** Where each change sits in each side comes from git: the result with every block
   filled from one side is diffed against that side, and each side against the base. What then still
   differs is a change only the other side made, which git already applied.
5. **Starting from the base.** Because every change starts at its base version, taking the current
   side everywhere gives the current side's file, and taking every one-side change plus the current
   side in conflicts gives what `merge -X ours` gives.
6. **Line endings.** Text reaches the UI with LF line breaks; saving restores the file's own.
7. **Choosing a side** is `checkout --ours`/`--theirs` and `add`; deleting is `rm`.
8. **Reopening** a resolved file restores its stages from the resolve-undo record `add` leaves; then
   `checkout -m` rewrites the markers. The record outlives the commit that concludes the operation,
   and `checkout -m` would then re-create a conflict on a clean tree, which is why reopening ends
   with the operation.

## Update another branch in the background

`fetch <remote> <upstream-ref>:refs/heads/<branch>`. Git allows this only as a fast-forward and
refuses it for a branch checked out in any worktree, so git is the safety net. Git lists a worktree
that rebases or bisects a branch as detached, so the app reads that state itself to refuse those.

## Squash and fixup

Git's interactive rebase, run without an editor.

```
pick  <oldest selected commit>
fixup <each other selected commit, in order>
exec  git commit --amend --cleanup=verbatim -C <commit carrying the message>
pick  <each remaining commit, in order>
```

- **The core writes the whole todo.** Git gets it through `GIT_SEQUENCE_EDITOR`, which copies it
  using only shell builtins, so it works wherever git runs hooks.
- **The amend sets the message**, not git's fixup handling, so the message is the same whatever
  `commit.cleanup` says, also after a stop and `--continue`.
- **The rebase** runs without autostash (a hidden stash would be a second thing to resolve on a
  conflict). A commit that joined the branch after the check stops the rebase instead of being
  dropped.
