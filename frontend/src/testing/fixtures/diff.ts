import type { DiffFile, DiffHunk } from '../../../bindings/github.com/brogli/gaertli/internal/core'

// diffFileFixture is a DiffFile answer for a text file within the size cap.
export function diffFileFixture(overrides: Partial<DiffFile> = {}): DiffFile {
  return { path: 'a.txt', binary: false, tooLarge: false, ...overrides }
}

// hunk is one git hunk header.
export function hunk(
  oldStart: number,
  oldLines: number,
  newStart: number,
  newLines: number,
): DiffHunk {
  return { oldStart, oldLines, newStart, newLines }
}

const paragraphs = (label: string, count: number) =>
  Array.from({ length: count }, (_, i) => `${label} paragraph ${i + 1}.\n\n`).join('')

// MARKDOWN_UNCHANGED is what both versions of the markdown fixture show
// between their changes: markup the preview must tame, a link and diagrams.
const MARKDOWN_UNCHANGED = `## Markup

<details>
<summary>Open section</summary>

Inside the details.

</details>

<script>window.__pwned = 'script'</script>

<style>body { display: none } h2 { color: rgb(255, 0, 0) }</style>

<div class="fixed inset-0">Overlay</div>

Inline <img src="x" onerror="window.__pwned = 'onerror'" alt="broken"> image.

![remote picture](https://remote.example/pixel.png)

[a link](https://example.com/target)

<img src="data:image/gif;base64,R0lGODlhAQABAAAAACw=" usemap="#m" width="200" height="100"><map name="m"><area shape="rect" coords="0,0,200,100" href="https://example.com/area"></map>

## Loading

<img src="load-relative.png" alt="relative picture"> ![markdown picture](load-markdown.png) <img src="/wails/runtime?object=0&method=x&args=%7B%7D" alt="runtime call">

<img srcset="load-srcset.png 1x" alt="srcset picture" lowsrc="load-lowsrc.png" dynsrc="load-dynsrc.png" longdesc="load-longdesc.html"><picture><source srcset="load-source.png"><img src="load-picture.png" alt="picture"></picture>

<video src="load-video.mp4" poster="load-poster.png"><source src="load-source.mp4"><track src="load-track.vtt">Video fallback.</video><audio src="load-audio.mp3">Audio fallback.</audio>

<table background="load-table.png"><tr><td background="load-cell.png">Cell</td></tr></table>

<input type="image" src="load-input.png" alt="input"> <button formaction="load-formaction">Button</button> <a ping="load-ping" href="load-link">Ping</a> <blockquote cite="load-cite">Quote</blockquote>

<object data="load-object.bin"></object><embed src="load-embed.bin"><iframe src="load-frame.html"></iframe><frameset><frame src="load-frame2.html"></frameset><portal src="load-portal.html"></portal><link rel="stylesheet" href="load-link.css"><meta http-equiv="refresh" content="0;url=load-meta"><base href="https://base.example/">

## Diagrams

\`\`\`mermaid
flowchart LR
  start[Diagram start] --> label["<a href='https://example.com/label'>label link</a>"]
  click start "https://example.com/node" "Node link"
\`\`\`

\`\`\`mermaid
flowchart LR
  broken -->
\`\`\`

\`\`\`mermaid
---
config:
  themeCSS: ".node rect { fill: rgb(1, 2, 3) !important }"
---
flowchart LR
  restyled[Restyled] --> other[Other]
\`\`\`

\`\`\`mermaid
sequenceDiagram
  Client->>Server: Sequence message
\`\`\`

`

// markdownDiffFixture is a markdown file with two changed paragraphs far
// apart, so the preview must scroll to reach either. The hunks are git's
// `git diff -U0` of the two texts.
export function markdownDiffFixture(): DiffFile {
  const text = (first: string, far: string) =>
    `# Guide\n\n${paragraphs('Early', 30)}${first}\n\n${paragraphs('Middle', 30)}` +
    `${far}\n\n${paragraphs('Late', 30)}${MARKDOWN_UNCHANGED}`
  return diffFileFixture({
    path: 'docs/guide.md',
    oldContent: text('The old first paragraph.', 'The old far paragraph.'),
    newContent: text('The new first paragraph.', 'The new far paragraph.'),
    hunks: [hunk(63, 1, 63, 1), hunk(125, 1, 125, 1)],
  })
}
