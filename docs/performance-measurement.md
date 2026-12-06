# Performance measurements

Memory of the desktop app with the Linux kernel repo (1.51M commits) open and its log loaded: PSS
after the periodic GC, on Linux, 2026-12-06.

| Part                                                   | MiB     |
| ------------------------------------------------------ | ------- |
| Go: live heap                                          | 106     |
| Go: heap held by the runtime                           | 146     |
| Main process: GTK and WebKit UI, native                | 12      |
| Main process: libraries and binary                     | 59      |
| **Main process total**                                 | **222** |
| Frontend (WebKit web process): JS objects, DOM, layout | 133     |
| Frontend: libraries, JIT, other                        | 119     |
| **Frontend total**                                     | **252** |
| WebKit network process                                 | 28      |
| Sandbox helpers                                        | 3       |
| **All processes**                                      | **504** |
