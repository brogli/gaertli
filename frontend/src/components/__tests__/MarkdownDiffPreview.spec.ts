// Requirements: FR-DIFF-26, FR-DIFF-27, FR-DIFF-28, FR-DIFF-29
import { mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, type MockInstance, vi } from 'vitest'

vi.mock('dompurify', () => import('@/testing/unsanitized'))

import MarkdownDiffPreview from '../MarkdownDiffPreview.vue'
import { diffFileFixture, hunk } from '@/testing/fixtures/diff'
import type { DiffFile } from '../../../bindings/github.com/brogli/gaertli/internal/core'

const REMOVED = '[class~="bg-(--nb-diff-removed)"]'
const ADDED = '[class~="bg-(--nb-diff-added)"]'
const HIDDEN_UNIFIED = 'in-[.unified]:hidden'

// twoChanges changes the second and the fourth of five paragraphs.
const twoChanges = diffFileFixture({
  path: 'a.md',
  oldContent: 'one\n\ntwo\n\nthree\n\nfour\n\nfive\n',
  newContent: 'one\n\nTWO\n\nthree\n\nFOUR\n\nfive\n',
  hunks: [hunk(3, 1, 3, 1), hunk(7, 1, 7, 1)],
})

const mountPreview = (file: DiffFile, sideBySide = false) =>
  mount(MarkdownDiffPreview, { props: { file, sideBySide } })

const nextFrame = () => new Promise(requestAnimationFrame)

function rowsOf(wrapper: VueWrapper): Element[] {
  return [...wrapper.element.children]
}

// textOf is element's text, whitespace runs as one space.
const textOf = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim()
const texts = (els: Iterable<Element>) => [...els].map(textOf)

describe('MarkdownDiffPreview', () => {
  let scrolled: Element[]
  // An earlier test's preview reveals its first change in a later frame.
  const scrolledIn = (wrapper: VueWrapper) => scrolled.filter((e) => wrapper.element.contains(e))
  let scrollIntoView: MockInstance<Element['scrollIntoView']>
  beforeEach(() => {
    scrolled = []
    scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (
      this: Element,
    ) {
      scrolled.push(this)
    })
  })

  it('marks a changed block removed in its old cell and added in its new cell, in a row of its own', () => {
    const wrapper = mountPreview(twoChanges)

    const rows = rowsOf(wrapper)
    expect(rows.map((r) => r.children.length)).toEqual([2, 2, 2, 2, 2])
    expect(texts(wrapper.element.querySelectorAll(REMOVED))).toEqual(['two', 'four'])
    expect(texts(wrapper.element.querySelectorAll(ADDED))).toEqual(['TWO', 'FOUR'])
    const [old, current] = rows[1]?.children ?? []
    expect(old?.querySelector(REMOVED)?.textContent).toBe('two')
    expect(current?.querySelector(ADDED)?.textContent).toBe('TWO')
  })

  it("unified hides an unchanged row's old cell and shows a changed row's old cell above its new one", async () => {
    const wrapper = mountPreview(twoChanges)
    const rows = rowsOf(wrapper)

    expect(wrapper.classes()).toContain('unified')
    expect(rows.map((r) => r.firstElementChild?.classList.contains(HIDDEN_UNIFIED))).toEqual([
      true,
      false,
      true,
      false,
      true,
    ])
    expect(textOf(rows[1]?.firstElementChild)).toBe('two')

    await wrapper.setProps({ sideBySide: true })

    expect(wrapper.classes()).toContain('side-by-side')
    expect(rowsOf(wrapper)).toEqual(rows)
  })

  it('marks a changed code block whole, not only its code element', () => {
    const wrapper = mountPreview(
      diffFileFixture({
        path: 'a.md',
        oldContent: '```\na\n```\n',
        newContent: '```\nb\n```\n',
        hunks: [hunk(2, 1, 2, 1)],
      }),
    )

    expect(wrapper.element.querySelector(REMOVED)?.tagName).toBe('PRE')
    expect(wrapper.element.querySelector(ADDED)?.tagName).toBe('PRE')
  })

  it('puts a table in a sideways-scrolling box of its own, its changed row marked', () => {
    const wrapper = mountPreview(
      diffFileFixture({
        path: 'a.md',
        oldContent: '| a |\n|---|\n| 1 |\n',
        newContent: '| a |\n|---|\n| 2 |\n',
        hunks: [hunk(3, 1, 3, 1)],
      }),
    )

    const tables = [...wrapper.element.querySelectorAll('table')]
    expect(tables.map((t) => t.parentElement?.className)).toEqual([
      'overflow-x-auto',
      'overflow-x-auto',
    ])
    expect(wrapper.element.querySelector(ADDED)?.tagName).toBe('TR')
  })

  it('announces a change no block shows in the row that holds it', () => {
    const wrapper = mountPreview(
      diffFileFixture({
        path: 'a.md',
        oldContent: 'text\n\n[x]: http://a\n\nmore\n',
        newContent: 'text\n\n[x]: http://b\n\nmore\n',
        hunks: [hunk(3, 1, 3, 1)],
      }),
    )

    expect(
      rowsOf(wrapper).map((r) => r.textContent?.includes('Change not visible in preview')),
    ).toEqual([true, false])
  })

  it('opens on its first change; next and previous change step through the changes, wrapping', async () => {
    const wrapper = mountPreview(twoChanges)
    await nextFrame()
    const step = (dir: 1 | -1) => wrapper.vm.stepChange(dir)

    step(1)
    step(1)
    step(-1)
    step(-1)

    expect(texts(scrolledIn(wrapper))).toEqual([
      'two TWO',
      'four FOUR',
      'two TWO',
      'four FOUR',
      'two TWO',
    ])
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center' })
  })

  it('a reload with new content shows it and leaves the scroll where it is', async () => {
    const wrapper = mountPreview(twoChanges)
    await nextFrame()
    scrolled = []

    await wrapper.setProps({
      file: { ...twoChanges, newContent: 'one\n\nTWO!\n\nthree\n\nFOUR\n\nfive\n' },
    })

    expect(wrapper.text()).toContain('TWO!')
    expect(scrolledIn(wrapper)).toEqual([])
  })
})
