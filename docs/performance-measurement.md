# Performance measurements

Memory of the desktop app with the Linux kernel repo (1.51M commits) open and its log loaded: PSS
after the periodic GC, on Linux, 2026-12-06.

| Part                                                   | MiB     |
| ------------------------------------------------------ | ------- |
| Go: live heap                                          | 42      |
| Go: heap held by the runtime                           | 63      |
| Main process: GTK and WebKit UI, native                | 16      |
| Main process: libraries and binary                     | 45      |
| **Main process total**                                 | **127** |
| Frontend (WebKit web process): JS objects, DOM, layout | 61      |
| Frontend: libraries, JIT, other                        | 113     |
| **Frontend total**                                     | **174** |
| WebKit network process                                 | 19      |
| Sandbox helpers                                        | 2       |
| **All processes**                                      | **321** |
