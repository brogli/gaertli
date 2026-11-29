// Requirements: FR-DIFF-26, FR-DIFF-27, FR-DIFF-28
// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import type { DiffHunk } from '../../../bindings/github.com/brogli/gaertli/internal/core'
import { previewSide } from '../markdownPreview'
import { type PreviewBlock, previewRows } from '../previewRows'
import { hunk } from '@/testing/fixtures/diff'

// The hunks below are git diff -U0's for each pair of texts.

// Shown is a row as a test reads it: each block as its tag and lines, a
// marked block prefixed with - (old) or + (new).
interface Shown {
  old: string[]
  new: string[]
  marked?: string[]
  message?: true
}

function rows(oldText: string, newText: string, hunks: DiffHunk[]): Shown[] {
  const name = (b: PreviewBlock) => `${b.element.tagName.toLowerCase()} ${b.from}-${b.to}`
  return previewRows(previewSide(oldText), previewSide(newText), hunks).map((row) => {
    const marked = [
      ...row.old.marked.map((b) => `-${name(b)}`),
      ...row.new.marked.map((b) => `+${name(b)}`),
    ]
    return {
      old: row.old.blocks.map(name),
      new: row.new.blocks.map(name),
      ...(marked.length && { marked }),
      ...(row.changeNotVisible && { message: true as const }),
    }
  })
}

describe('previewRows', () => {
  it('marks the paragraph holding a changed line and leaves its neighbours unchanged', () => {
    expect(
      rows(
        '# Title\n\nfirst line\nsecond line\n\nlast\n',
        '# Title\n\nfirst line\nsecond LINE\n\nlast\n',
        [hunk(4, 1, 4, 1)],
      ),
    ).toEqual([
      { old: ['h1 1-1'], new: ['h1 1-1'] },
      { old: ['p 3-4'], new: ['p 3-4'], marked: ['-p 3-4', '+p 3-4'] },
      { old: ['p 6-6'], new: ['p 6-6'] },
    ])
  })

  it('gives an appended paragraph a row of its own with only a new block', () => {
    expect(rows('a\n', 'a\n\nb\n', [hunk(1, 0, 2, 2)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: [], new: ['p 3-3'], marked: ['+p 3-3'] },
    ])
  })

  it('gives a deleted last paragraph a row of its own with only an old block', () => {
    expect(rows('a\n\nb\n', 'a\n', [hunk(2, 2, 1, 0)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: ['p 3-3'], new: [], marked: ['-p 3-3'] },
    ])
  })

  it('pairs a paragraph with the two that replaced it in one row', () => {
    expect(
      rows('a\n\nold para\n\nz\n', 'a\n\nnew one\n\nnew two\n\nz\n', [hunk(3, 1, 3, 3)]),
    ).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: ['p 3-3'], new: ['p 3-3', 'p 5-5'], marked: ['-p 3-3', '+p 3-3', '+p 5-5'] },
      { old: ['p 5-5'], new: ['p 7-7'] },
    ])
  })

  it('makes the list the row and marks only the changed nested item', () => {
    expect(
      rows('- a\n  - b\n  - c\n- d\n', '- a\n  - b\n  - C\n- d\n', [hunk(3, 1, 3, 1)]),
    ).toEqual([{ old: ['ul 1-4'], new: ['ul 1-4'], marked: ['-li 3-3', '+li 3-3'] }])
  })

  it('makes the table the row and marks only the changed table row', () => {
    const table = (last: string) => `| x | y |\n|---|---|\n| 1 | 2 |\n| 3 | ${last} |\n`
    expect(rows(table('4'), table('5'), [hunk(4, 1, 4, 1)])).toEqual([
      { old: ['table 1-4'], new: ['table 1-4'], marked: ['-tr 4-4', '+tr 4-4'] },
    ])
  })

  it('marks the HTML element around a changed summary', () => {
    const details = (summary: string) =>
      `<details>\n<summary>${summary}</summary>\n\nbody\n\n</details>\n`
    expect(rows(details('Old'), details('New'), [hunk(2, 1, 2, 1)])).toEqual([
      { old: ['details 1-4'], new: ['details 1-4'], marked: ['-details 1-4', '+details 1-4'] },
    ])
  })

  it('marks a pure HTML table holding a changed row', () => {
    const table = (cell: string) =>
      `<table>\n<tr><td>a</td></tr>\n<tr><td>${cell}</td></tr>\n</table>\n`
    expect(rows(table('b'), table('c'), [hunk(3, 1, 3, 1)])).toEqual([
      { old: ['table 1-4'], new: ['table 1-4'], marked: ['-table 1-4', '+table 1-4'] },
    ])
  })

  it('marks an HTML element that follows a comment or a dropped element in its block', () => {
    for (const lead of ['<!-- n <b> -->', '<style>p { color: red }</style>']) {
      const text = (cell: string) => `a\n\n${lead}<div>${cell}</div>\n\nz\n`
      expect(rows(text('x'), text('y'), [hunk(3, 1, 3, 1)])).toEqual([
        { old: ['p 1-1'], new: ['p 1-1'] },
        { old: ['div 3-3'], new: ['div 3-3'], marked: ['-div 3-3', '+div 3-3'] },
        { old: ['p 5-5'], new: ['p 5-5'] },
      ])
    }
  })

  it('announces a changed link definition in the row before it', () => {
    expect(
      rows('See [x].\n\n[x]: https://a.example\n', 'See [x].\n\n[x]: https://b.example\n', [
        hunk(3, 1, 3, 1),
      ]),
    ).toEqual([{ old: ['p 1-1'], new: ['p 1-1'], message: true }])
  })

  it('announces a changed comment in the row before it', () => {
    expect(
      rows('a\n\n<!-- note -->\n\nb\n', 'a\n\n<!-- other note -->\n\nb\n', [hunk(3, 1, 3, 1)]),
    ).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'], message: true },
      { old: ['p 5-5'], new: ['p 5-5'] },
    ])
  })

  it('announces a changed link definition that shares its row with a changed paragraph', () => {
    expect(
      rows('See [x].\n\n[x]: https://a.example\n', 'See [x]!\n\n[x]: https://b.example\n', [
        hunk(1, 1, 1, 1),
        hunk(3, 1, 3, 1),
      ]),
    ).toEqual([{ old: ['p 1-1'], new: ['p 1-1'], marked: ['-p 1-1', '+p 1-1'], message: true }])
  })

  it('announces a changed link definition in the same hunk as a changed heading', () => {
    expect(
      rows(
        '# Title\n[x]: https://a.example\n\nSee [x].\n',
        '# Title!\n[x]: https://b.example\n\nSee [x].\n',
        [hunk(1, 2, 1, 2)],
      ),
    ).toEqual([
      { old: ['h1 1-1'], new: ['h1 1-1'], marked: ['-h1 1-1', '+h1 1-1'], message: true },
      { old: ['p 4-4'], new: ['p 4-4'] },
    ])
  })

  it('leaves a blank line added between paragraphs unmarked', () => {
    expect(rows('a\n\nb\n', 'a\n\n\nb\n', [hunk(2, 0, 3, 1)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: ['p 3-3'], new: ['p 4-4'] },
    ])
  })

  it('leaves a blank line added after a list unmarked', () => {
    expect(rows('- a\n- b\n\npara\n', '- a\n- b\n\n\npara\n', [hunk(3, 0, 4, 1)])).toEqual([
      { old: ['ul 1-2'], new: ['ul 1-2'] },
      { old: ['p 4-4'], new: ['p 5-5'] },
    ])
  })

  it('marks two paragraphs joined by a removed blank line', () => {
    expect(rows('a\n\nb\n', 'a\nb\n', [hunk(2, 1, 1, 0)])).toEqual([
      { old: ['p 1-1', 'p 3-3'], new: ['p 1-2'], marked: ['-p 1-1', '-p 3-3', '+p 1-2'] },
    ])
  })

  it('marks a paragraph turned heading by a removed blank line', () => {
    expect(rows('Title\n\n---\n\nbody\n', 'Title\n---\n\nbody\n', [hunk(2, 1, 1, 0)])).toEqual([
      { old: ['p 1-1', 'hr 3-3'], new: ['h2 1-2'], marked: ['-p 1-1', '-hr 3-3', '+h2 1-2'] },
      { old: ['p 5-5'], new: ['p 4-4'] },
    ])
  })

  it('gives an added fence that swallows the rest one row to the end', () => {
    expect(rows('a\n\nb\n\nc\n', 'a\n\n```\nb\n\nc\n', [hunk(2, 0, 3, 1)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: ['p 3-3', 'p 5-5'], new: ['pre 3-6'], marked: ['+code 3-6'] },
    ])
  })

  it('marks changes on the first and the last line', () => {
    expect(rows('a\n\nb\n\nc\n', 'A\n\nb\n\nC\n', [hunk(1, 1, 1, 1), hunk(5, 1, 5, 1)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'], marked: ['-p 1-1', '+p 1-1'] },
      { old: ['p 3-3'], new: ['p 3-3'] },
      { old: ['p 5-5'], new: ['p 5-5'], marked: ['-p 5-5', '+p 5-5'] },
    ])
  })

  it('shows an added file as one row of new blocks', () => {
    expect(rows('', '# T\n\n- x\n- y\n', [hunk(0, 0, 1, 4)])).toEqual([
      { old: [], new: ['h1 1-1', 'ul 3-4'], marked: ['+h1 1-1', '+li 3-3', '+li 4-4'] },
    ])
  })

  it('marks changed front matter as a code block', () => {
    const page = (title: string) => `---\ntitle: ${title}\n---\n\ntext\n`
    expect(rows(page('a'), page('b'), [hunk(2, 1, 2, 1)])).toEqual([
      { old: ['pre 1-3'], new: ['pre 1-3'], marked: ['-code 1-3', '+code 1-3'] },
      { old: ['p 5-5'], new: ['p 5-5'] },
    ])
  })

  it('counts a line with a lone carriage return as one line, as git does', () => {
    expect(rows('a\rb\n\nc\n', 'a\rb\n\nd\n', [hunk(3, 1, 3, 1)])).toEqual([
      { old: ['p 1-1'], new: ['p 1-1'] },
      { old: ['p 3-3'], new: ['p 3-3'], marked: ['-p 3-3', '+p 3-3'] },
    ])
  })
})
