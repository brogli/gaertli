# Performance measurements

A loaded log of the Linux kernel, 1.5 million commits, takes 111 MB of live heap in the core: 73
bytes per commit. A window of 60 rows far from the top comes back in 19 to 38 ms the first time and
in under 0.1 ms after that; QA-PERF-03 allows 100 ms.

Measured on 2026-12-06 with git 2.56.1 on Linux under WSL 2. Windows and a core running inside WSL
are not measured yet.

## Memory of a loaded log

| Repo                           | Commits, all refs | Live heap | Per commit | Load      | Live heap with text in memory |
| ------------------------------ | ----------------- | --------- | ---------- | --------- | ----------------------------- |
| torvalds/linux                 | 1,509,843         | 111 MB    | 73 B       | 16.6 s    | 367 MB (243 B per commit)     |
| vuejs/core                     | 10,147            | 2.5 MB    | 247 B      | 0.12 s    | 3.8 MB (370 B per commit)     |
| Reference repo of `task bench` | 100,000           | 8.8 MB    | 88 B       | 0.4–0.7 s | 20.6 MB (206 B per commit)    |

- **The numbers cover the core's log only**, not the window, the webview or other views.
- **A row keeps its hash, graph lanes and labels.** The text of the rows on screen is read back from
  git. The last column is the same log with every commit's text kept in memory (commit `b206bec`);
  Linux loaded in 16.2 s then.
- **A small repo keeps more per commit**: the text cache, the top of the log plus 16 blocks of 1,024
  rows, costs the same for any repo.
- **The process holds more than the live heap.** Go lets the heap grow to twice the live data before
  it collects ([GC guide](https://go.dev/doc/gc-guide), `GOGC=100`). With text in memory the desktop
  process on Linux held about 480 MB at 350 MB live.

## Log window latency

On torvalds/linux, one `LogRows` call of 60 rows far from the top:

| Call                          | Time         |
| ----------------------------- | ------------ |
| Cold, on a freshly loaded log | 19–38 ms     |
| Warm, the same call again     | under 0.1 ms |

The cold call runs one `git log --no-walk=unsorted --stdin`; git takes about 10 ms of it.

## Reproducing

The repos are blobless clones (`git clone --filter=blob:none`) of torvalds/linux and vuejs/core, and
the reference repo `tools/mkrepo` builds for `task bench`. `git rev-list --all --count` gives the
commit count.

No test in the repo measures this. A throwaway Go test next to those in `tools/bench`, with the
`bench` build tag, does:

1. Open the repo on a core from `services.New`, as the bench tests do.
2. Read `runtime.MemStats.HeapAlloc`, call `LoadLog` and wait until `LogRows` reports the load done.
   The time this takes is the load.
3. Call `runtime.GC()` twice and read `HeapAlloc` again. The difference is the live heap.
4. Time one `LogRows` call of 60 rows at a row far from the top (cold), then the same call again
   (warm).
