# ADR-10: The markdown preview draws git's diff itself

**Status.** Approved.

**Context.** A markdown file reads best rendered, and a review still needs to see what changed
(FR-DIFF-25, FR-DIFF-26). CodeMirror draws text, not rendered documents (ADR-7), and everywhere else
the app shows repo content as text, never as HTML (QA-SEC-04).

**Decision.** The preview is a second renderer, for markdown only and for reading only. Git still
computes the diff: the preview marks every rendered block that holds a line of git's hunks, and
computes no diff of its own. Everything that acts on lines (staging, search, line numbers) stays in
the source. The preview is the one place repo content becomes HTML: it is sanitized first, and a
content security policy lets the window load and run only what ships with the app.

Rejected: a diff of the rendered output (word-level marks, but a second diff engine that can
disagree with git) and showing HTML as text (unsafe HTML is the sanitizer's job; READMEs rely on
harmless HTML).

**Consequences.** A change is marked per block, never per word. A change that renders to nothing has
to be announced, since no block shows it. The sanitizer and the diagram library become a security
boundary, with the policy behind them. The preview's marks need tests of their own; CodeMirror's do
not cover them.
