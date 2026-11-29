# Requirements — Gärtli

What the app must do. How it is built is in [architecture](../architecture/README.md).

Priorities: **MUST** = the app does this. **SHOULD** = wanted, can slip. Every requirement has an
ID; task plans and tests refer to these IDs.

## Purpose

**Gärtli** is Swiss German for "little garden", where you tend your branches: the git tool that sits
beside your editor.

A desktop GUI for daily git work, used next to a code editor that lacks strong git tooling. It
offers a strong log view, commit comparison, worktree handling, and safe sync actions.

## Goals

- G1: Cover the daily git tasks an IDE makes easy and a lighter editor lacks.
- G2: Make worktrees easy to see, create, and open in the editor.
- G3: Be fast on large repos (about 100k commits).
- G4: Be safe. No silent data loss.
- G5: Behave exactly like the git command line. No surprises.
- G6: Run on Windows and Linux. On Windows, handle repos on the Windows file system and repos inside
  WSL equally well.
- G7: Open source. Others can download, use, and contribute.

## Non-goals

- Not an editor. Not a code review tool.
- Not a replacement for every git command.
- No hosting features (pull requests, issues).
- No own credential handling.

## Users and context

- Users: developers who know git well, with any editor (FR-ED).
- Single user, single machine.
- Git is installed and on the path. The user is already logged in to their remotes through the git
  command line.

## Requirements

- Functional requirements (FR-*), one file per area:
  - [repository.md](functional/repository.md): REPO
  - [log.md](functional/log.md): LOG, CMP
  - [diff.md](functional/diff.md): DIFF
  - [branches.md](functional/branches.md): BR, UPD
  - [worktrees.md](functional/worktrees.md): WT
  - [changes.md](functional/changes.md): CHG, CONF
  - [sync.md](functional/sync.md): SYNC
  - [cherry-pick-revert.md](functional/cherry-pick-revert.md): CP, RV
  - [editor.md](functional/editor.md): ED
  - [ui.md](functional/ui.md): UX
- [quality.md](quality.md): QA
- [distribution.md](distribution.md): DIST, OSS
- [glossary.md](glossary.md): the domain terms used by every document, the code and the UI
  (QA-USE-03).

## Not yet in scope

Clone · interactive rebase (beyond squash and fixup, FR-LOG-14) · stash management (beyond
FR-SYNC-09) · tag management · blame · file history view · submodules · LFS-specific features ·
auto-update · code signing.
