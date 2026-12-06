# Performance measurements

Measured 2026-12-06 with git 2.56.1 on Linux under WSL 2; Windows and a core inside WSL not yet.

| Repo                           | Commits   | Live heap (per commit) | Before, text in memory (per commit) |
| ------------------------------ | --------- | ---------------------- | ----------------------------------- |
| torvalds/linux                 | 1,509,843 | 111 MB (73 B)          | 367 MB (243 B)                      |
| vuejs/core                     | 10,147    | 2.5 MB (247 B)         | 3.8 MB (370 B)                      |
| Reference repo of `task bench` | 100,000   | 8.8 MB (88 B)          | 20.6 MB (206 B)                     |

The core's log only; the process holds up to twice the live heap
([Go GC guide](https://go.dev/doc/gc-guide)).

**Log window**: a cold 60-row window on Linux takes 19–38 ms (one `git log --no-walk --stdin`), a
warm one under 0.1 ms; QA-PERF-03 allows 100 ms.

**How measured**: a throwaway `bench`-tagged test in `tools/bench` loads the log via `services.New`
and `LoadLog`. Live heap is `HeapAlloc` after two GCs minus before the load; cold is the first
`LogRows` far from the top on a fresh load. The repos are blobless clones.
