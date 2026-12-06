import type { DiffHunk } from '../../bindings/github.com/brogli/gaertli/internal/core'

// PreviewBlock is a rendered block and the blocks nested in it: from and to
// are the first and last 1-based source line its tree holds. element is its
// element, nodes the nodes it shows: a top-level block also shows the nodes
// without lines that follow it.
export interface PreviewBlock {
  from: number
  to: number
  children: PreviewBlock[]
  element: Element
  nodes: Node[]
}

// PreviewSide is one version of the file: its lines as git counts them and
// its top-level blocks in document order.
export interface PreviewSide {
  lines: string[]
  blocks: PreviewBlock[]
}

// Row is a stretch of the file both versions show level: its blocks on each
// side, those a hunk marks, and whether it holds a change no block shows.
export interface Row {
  old: RowSide
  new: RowSide
  changeNotVisible: boolean
}

export interface RowSide {
  blocks: PreviewBlock[]
  marked: PreviewBlock[]
}

// Boundary is a pair of corresponding places between lines: after line old
// in the old version and after line new in the new one.
interface Boundary {
  old: number
  new: number
}

// Lines is a first and last 1-based line, or null for none.
type Lines = [number, number] | null

// Span is where a hunk lies: the boundaries before and after it, and its
// lines on each side. A side on which it has no lines has both boundaries
// after its start line.
interface Span {
  start: Boundary
  end: Boundary
  old: Lines
  new: Lines
}

function span(h: DiffHunk): Span {
  const start = {
    old: h.oldLines ? h.oldStart - 1 : h.oldStart,
    new: h.newLines ? h.newStart - 1 : h.newStart,
  }
  return {
    start,
    end: { old: start.old + h.oldLines, new: start.new + h.newLines },
    old: h.oldLines ? [h.oldStart, start.old + h.oldLines] : null,
    new: h.newLines ? [h.newStart, start.new + h.newLines] : null,
  }
}

// previewRows splits the two versions into rows at the boundaries that git's
// hunks and both sides' blocks allow, and marks the blocks the hunks touch.
// Blocks git cannot pair stay together in one bigger row. Stretches and
// hunks both run in file order, so each stretch looks only at the hunks from
// the first one not wholly before it to the first one wholly after it.
export function previewRows(
  old: PreviewSide,
  current: PreviewSide,
  hunks: readonly DiffHunk[],
): Row[] {
  const spans = hunks.map(span)
  const hidesText = { old: textOutsideBlocks(old), new: textOutsideBlocks(current) }
  let first = 0
  return stretches(old, current, spans).map((s) => {
    while (endsBy(spans[first], s.start)) first++
    let last = first
    while (startsBefore(spans[last], s.end)) last++
    return row(s, spans.slice(first, last), hidesText)
  })
}

// noLater says whether a lies at or before b on both sides.
const noLater = (a: Boundary, b: Boundary): boolean => a.old <= b.old && a.new <= b.new
const endsBy = (h: Span | undefined, b: Boundary): boolean => !!h && noLater(h.end, b)
const startsBefore = (h: Span | undefined, b: Boundary): boolean => !!h && !noLater(b, h.start)

interface Stretch {
  start: Boundary
  end: Boundary
  old: PreviewBlock[]
  new: PreviewBlock[]
}

// stretches cuts the file at every corresponding boundary no top-level block
// spans on either side. A stretch without a block joins the one before it,
// or the next one at the file's start.
function stretches(old: PreviewSide, current: PreviewSide, spans: readonly Span[]): Stretch[] {
  const spannedOld = spanned(old)
  const spannedNew = spanned(current)
  const fileStart = { old: 0, new: 0 }
  const fileEnd = { old: old.lines.length, new: current.lines.length }
  const cuts = corresponding(spans, fileEnd).filter(
    (b) => !spannedOld.has(b.old) && !spannedNew.has(b.new),
  )
  const lastCut = cuts.at(-1)
  const oldBlocks = [...old.blocks]
  const newBlocks = [...current.blocks]
  const result: Stretch[] = []
  for (const end of cuts) {
    const previous = result.at(-1)
    const stretch = {
      start: previous?.end ?? fileStart,
      end,
      old: take(oldBlocks, end.old, end === lastCut),
      new: take(newBlocks, end.new, end === lastCut),
    }
    if (stretch.old.length || stretch.new.length) result.push(stretch)
    else if (previous) previous.end = end
    // With none before, the next stretch starts at the file's start and takes this one in.
  }
  return result.length ? result : [{ start: fileStart, end: fileEnd, old: [], new: [] }]
}

// spanned is every boundary of side that lies inside one of its blocks. It
// stops at the file's end, which a block's lines, forged in repo HTML, can pass.
function spanned(side: PreviewSide): Set<number> {
  const inside = new Set<number>()
  for (const b of side.blocks)
    for (let line = b.from; line < Math.min(b.to, side.lines.length); line++) inside.add(line)
  return inside
}

// corresponding is every boundary pair in order: the file's start and end,
// both ends of each hunk, and every boundary in the unchanged runs between.
function corresponding(spans: readonly Span[], fileEnd: Boundary): Boundary[] {
  const pairs: Boundary[] = []
  const run = (from: Boundary, to: Boundary) => {
    for (let k = 0; k <= Math.min(to.old - from.old, to.new - from.new); k++)
      pairs.push({ old: from.old + k, new: from.new + k })
  }
  let after: Boundary = { old: 0, new: 0 }
  for (const s of spans) {
    run(after, s.start)
    after = s.end
  }
  run(after, fileEnd)
  return pairs
}

// take removes and returns the blocks at the front of queue that start by
// line end, or all of them for the last stretch.
function take(queue: PreviewBlock[], end: number, last: boolean): PreviewBlock[] {
  const n = last ? -1 : queue.findIndex((b) => b.from > end)
  return queue.splice(0, n < 0 ? queue.length : n)
}

// row is stretch's row; nearby are the hunks that can meet it.
function row(
  stretch: Stretch,
  nearby: readonly Span[],
  hidesText: Record<'old' | 'new', (lines: Lines) => boolean>,
): Row {
  const own = nearby.filter(
    (h) =>
      meets(h.old, stretch.start.old + 1, stretch.end.old) ||
      meets(h.new, stretch.start.new + 1, stretch.end.new),
  )
  const oldLines = own.map((h) => h.old)
  const newLines = own.map((h) => h.new)
  let oldMarked = stretch.old.flatMap((b) => deepest(b, oldLines))
  let newMarked = stretch.new.flatMap((b) => deepest(b, newLines))
  const unmarked = own.length > 0 && !oldMarked.length && !newMarked.length
  const changeNotVisible = own.some((h) => hidesText.old(h.old) || hidesText.new(h.new))
  // Blank lines alone changed: they changed the rendering only if the blocks differ in number.
  if (unmarked && !changeNotVisible && stretch.old.length !== stretch.new.length) {
    oldMarked = stretch.old
    newMarked = stretch.new
  }
  return {
    old: { blocks: stretch.old, marked: oldMarked },
    new: { blocks: stretch.new, marked: newMarked },
    changeNotVisible,
  }
}

function meets(lines: Lines, from: number, to: number): boolean {
  return !!lines && lines[0] <= to && lines[1] >= from
}

// deepest is the innermost blocks in block's tree whose lines meet hunks.
function deepest(block: PreviewBlock, hunks: Lines[]): PreviewBlock[] {
  if (!hunks.some((h) => meets(h, block.from, block.to))) return []
  const inner = block.children.flatMap((c) => deepest(c, hunks))
  return inner.length ? inner : [block]
}

// textOutsideBlocks says, for some of side's lines, whether they hold a
// non-blank line no block covers. Like spanned, it stops at the file's end.
function textOutsideBlocks(side: PreviewSide): (lines: Lines) => boolean {
  const covered = new Set<number>()
  for (const b of side.blocks)
    for (let line = b.from; line <= Math.min(b.to, side.lines.length); line++) covered.add(line)
  return (lines) =>
    !!lines &&
    side.lines
      .slice(lines[0] - 1, lines[1])
      .some((t, i) => t.trim() !== '' && !covered.has(lines[0] + i))
}
