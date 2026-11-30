// Requirements: FR-DIFF-26, FR-DIFF-27, FR-DIFF-28, FR-DIFF-29, FR-DIFF-31, FR-DIFF-32, FR-DIFF-34
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, type MockInstance, vi } from 'vitest'

vi.mock('dompurify', () => import('@/testing/unsanitized'))

const AppService = vi.hoisted(() => ({ OpenURL: vi.fn(() => Promise.resolve()) }))
vi.mock('../../../bindings/github.com/brogli/gaertli/internal/app', () => ({ AppService }))

// mermaid stands in for the library, which happy-dom cannot lay out: render
// answers with the svg a test sets, or rejects with its error.
const mermaid = vi.hoisted(() => ({
  loaded: vi.fn(),
  initialize: vi.fn(),
  render: vi.fn(),
  mermaidAPI: { defaultConfig: { secure: ['secure', 'securityLevel'] } },
}))
vi.mock('mermaid', () => {
  mermaid.loaded()
  return { default: mermaid }
})

import MarkdownDiffPreview from '../MarkdownDiffPreview.vue'
import { diffFileFixture, hunk } from '@/testing/fixtures/diff'
import { clickMenuItem, menuLabels } from '@/testing/contextMenu'
import { mountInBody } from '@/testing/mountInBody'
import { mountNotices } from '@/testing/mountNotices'
import { wailsError } from '@/testing/errors'
import { Code, type DiffFile } from '../../../bindings/github.com/brogli/gaertli/internal/core'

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

const previewOf = (wrapper: VueWrapper) => wrapper.get('[data-test="markdown-preview"]')

function rowsOf(wrapper: VueWrapper): Element[] {
  return [...previewOf(wrapper).element.children]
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

    expect(previewOf(wrapper).classes()).toContain('unified')
    expect(rows.map((r) => r.firstElementChild?.classList.contains(HIDDEN_UNIFIED))).toEqual([
      true,
      false,
      true,
      false,
      true,
    ])
    expect(textOf(rows[1]?.firstElementChild)).toBe('two')

    await wrapper.setProps({ sideBySide: true })

    expect(previewOf(wrapper).classes()).toContain('side-by-side')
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

  it('a reload keeps the change stepped to', async () => {
    const wrapper = mountPreview(twoChanges)
    await nextFrame()
    const first = wrapper.vm.changeLine()
    wrapper.vm.stepChange(1)
    const second = wrapper.vm.changeLine()
    expect(second).not.toBe(first)

    await wrapper.setProps({
      file: { ...twoChanges, newContent: 'one\n\nTWO!\n\nthree\n\nFOUR\n\nfive\n' },
    })
    scrolled = []

    expect(wrapper.vm.changeLine()).toBe(second)
    wrapper.vm.stepChange(-1)
    expect(texts(scrolledIn(wrapper))).toEqual(['two TWO!'])
  })
})

describe('MarkdownDiffPreview diagrams', () => {
  const diagram = (source: string) => '```mermaid\n' + source + '\n```\n'
  const changedDiagram = diffFileFixture({
    path: 'a.md',
    oldContent: diagram('graph old'),
    newContent: diagram('graph new'),
    hunks: [hunk(2, 1, 2, 1)],
  })

  beforeEach(() => {
    vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(() => {})
    mermaid.render.mockImplementation((id: string, source: string) =>
      Promise.resolve({ svg: `<svg id="${id}"><text>${source}</text></svg>` }),
    )
  })
  afterEach(() => {
    vi.clearAllMocks()
    document.documentElement.classList.remove('gaertli-dark')
  })

  async function mountDrawn(file: DiffFile) {
    const wrapper = mountPreview(file)
    await flushPromises()
    return wrapper
  }

  it('loads the diagram library only for a file with a diagram', async () => {
    vi.resetModules()
    await mountDrawn(twoChanges)
    expect(mermaid.loaded).not.toHaveBeenCalled()

    await mountDrawn(changedDiagram)
    expect(mermaid.loaded).toHaveBeenCalled()
  })

  it("draws a mermaid block as mermaid's svg inside the block's mark, its source hidden", async () => {
    const wrapper = await mountDrawn(changedDiagram)

    const added = wrapper.element.querySelector(ADDED)
    expect(added?.tagName).toBe('PRE')
    expect(added?.querySelector('svg')?.textContent).toBe('graph new\n')
    expect(added?.querySelector('code')?.hidden).toBe(true)
    expect(wrapper.element.querySelector(REMOVED)?.querySelector('svg')?.textContent).toBe(
      'graph old\n',
    )
  })

  it('renders mermaid strictly, by hand, with svg labels and no key a diagram could bring its own css or html in', async () => {
    await mountDrawn(changedDiagram)

    expect(mermaid.initialize).toHaveBeenCalledWith(
      expect.objectContaining({
        startOnLoad: false,
        securityLevel: 'strict',
        htmlLabels: false,
        secure: [
          'secure',
          'securityLevel',
          'themeCSS',
          'fontFamily',
          'themeVariables',
          'htmlLabels',
          'dompurifyConfig',
        ],
      }),
    )
  })

  it('leaves no html in a diagram', async () => {
    mermaid.render.mockResolvedValue({
      svg:
        '<svg><text>kept</text><foreignObject><div><form action="/x"><button>b</button></form>' +
        '</div></foreignObject></svg>',
    })
    const wrapper = await mountDrawn(changedDiagram)

    const svg = wrapper.element.querySelector(`${ADDED} svg`)
    expect(svg?.textContent).toBe('kept')
    expect(wrapper.element.querySelector('foreignObject, form, button')).toBeNull()
  })

  it('gives every diagram its own id, across both sides', async () => {
    const same = diagram('graph same')
    await mountDrawn(diffFileFixture({ path: 'a.md', oldContent: same, newContent: same }))

    const ids = mermaid.render.mock.calls.map(([id]) => id)
    expect(ids).toHaveLength(2)
    expect(new Set(ids).size).toBe(2)
  })

  it('takes the dark theme with the dark app, and redraws only the diagrams on a theme switch', async () => {
    document.documentElement.classList.add('gaertli-dark')
    const wrapper = await mountDrawn(changedDiagram)
    const rows = rowsOf(wrapper)
    expect(mermaid.initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: 'dark' }))

    document.documentElement.classList.remove('gaertli-dark')
    await flushPromises()

    expect(mermaid.initialize).toHaveBeenLastCalledWith(
      expect.objectContaining({ theme: 'default' }),
    )
    expect(mermaid.render).toHaveBeenCalledTimes(4)
    expect(rowsOf(wrapper)).toEqual(rows)
    expect(wrapper.element.querySelectorAll('svg')).toHaveLength(2)
  })

  it('a theme switch while diagrams draw leaves one diagram per block, all in the new theme', async () => {
    // Each render draws in the theme mermaid holds as it starts, and answers
    // when the test lets it.
    const pending: (() => void)[] = []
    mermaid.render.mockImplementation(() => {
      const { theme } = mermaid.initialize.mock.lastCall?.[0] ?? {}
      return new Promise((resolve) =>
        pending.push(() => resolve({ svg: `<svg><text>${theme}</text></svg>` })),
      )
    })
    document.documentElement.classList.add('gaertli-dark')
    const wrapper = await mountDrawn(changedDiagram)

    document.documentElement.classList.remove('gaertli-dark')
    await flushPromises()
    while (pending.length) {
      pending.shift()?.()
      await flushPromises()
    }

    const blocks = [...wrapper.element.querySelectorAll('pre')]
    expect(blocks.map((pre) => texts(pre.querySelectorAll('svg')))).toEqual([
      ['default'],
      ['default'],
    ])
  })

  it('leaves a mermaid-marked code element outside a fence as text', async () => {
    const wrapper = await mountDrawn(
      diffFileFixture({
        path: 'a.md',
        oldContent: 'a <code data-lang="mermaid">graph x</code> b\n',
        newContent: 'c <code data-lang="mermaid">graph x</code> d\n',
        hunks: [hunk(1, 1, 1, 1)],
      }),
    )

    expect(texts(wrapper.element.querySelectorAll('p'))).toEqual(['a graph x b', 'c graph x d'])
    expect(wrapper.element.querySelector('svg')).toBeNull()
  })

  it('shows an invalid diagram as its source with the error below it, as text', async () => {
    mermaid.render.mockRejectedValue(new Error('Parse error on line 1: <b>x</b>'))
    const wrapper = await mountDrawn(changedDiagram)

    const added = wrapper.element.querySelector(ADDED)
    expect(added?.querySelector('code')?.hidden).toBe(false)
    expect(added?.querySelector('code')?.textContent).toBe('graph new\n')
    expect(added?.lastElementChild?.textContent).toBe('Parse error on line 1: <b>x</b>')
    expect(added?.querySelector('b, svg')).toBeNull()
  })

  it('leaves no link in a diagram, its target moved to the title', async () => {
    mermaid.render.mockResolvedValue({
      svg:
        '<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a href="https://a.example"><text>a</text></a>' +
        '<a xlink:href="https://b.example"><text>b</text></a></svg>',
    })
    const wrapper = await mountDrawn(changedDiagram)

    const svg = wrapper.element.querySelector(`${ADDED} svg`)
    expect(svg?.querySelectorAll('a')).toHaveLength(2)
    expect(
      [...(svg?.querySelectorAll('a') ?? [])].flatMap((a) => [...a.attributes].map((x) => x.name)),
    ).toEqual(['title', 'title'])
    expect([...(svg?.querySelectorAll('a') ?? [])].map((a) => a.getAttribute('title'))).toEqual([
      'https://a.example',
      'https://b.example',
    ])
  })

  it('a click on a link in a diagram opens its target', async () => {
    mermaid.render.mockResolvedValue({
      svg: '<svg><a href="https://a.example"><text>a</text></a></svg>',
    })
    const wrapper = await mountDrawn(changedDiagram)

    await wrapper.get(`${ADDED} svg text`).trigger('click')

    expect(AppService.OpenURL).toHaveBeenCalledWith('https://a.example')
  })
})

describe('MarkdownDiffPreview links', () => {
  const links = diffFileFixture({
    path: 'a.md',
    oldContent: '',
    newContent:
      '[web](https://example.com/a) [mail](mailto:a@example.com) [heading](#heading) [relative](docs/b.md)\n',
    hunks: [hunk(0, 0, 1, 1)],
  })

  beforeEach(() => {
    vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(() => {})
    AppService.OpenURL.mockReset().mockResolvedValue(undefined)
  })

  const linkIn = (wrapper: VueWrapper, text: string) =>
    wrapper.findAll(`${ADDED} a`).find((a) => a.text() === text)!

  it('a click or a Ctrl+click on a web or mail link opens its target, and the window never navigates', async () => {
    const wrapper = mountPreview(links)

    await linkIn(wrapper, 'web').trigger('click')
    await linkIn(wrapper, 'web').trigger('click', { ctrlKey: true })
    await linkIn(wrapper, 'mail').trigger('click')

    expect(AppService.OpenURL.mock.calls).toEqual([
      ['https://example.com/a'],
      ['https://example.com/a'],
      ['mailto:a@example.com'],
    ])
    expect(wrapper.find('[href]').exists()).toBe(false)
  })

  it('a click on a heading or relative link opens nothing', async () => {
    const wrapper = mountPreview(links)

    await linkIn(wrapper, 'heading').trigger('click')
    await linkIn(wrapper, 'relative').trigger('click')

    expect(AppService.OpenURL).not.toHaveBeenCalled()
  })

  it('a link that fails to open shows an error notice', async () => {
    const body = await mountNotices()
    AppService.OpenURL.mockRejectedValue(wailsError('open the browser: no xdg-open', Code.Internal))
    const wrapper = mountPreview(links)

    await linkIn(wrapper, 'web').trigger('click')
    await flushPromises()

    expect(body.text()).toContain('Something went wrong.')
  })

  it('a right click on a link offers to copy its target', async () => {
    const writeText = vi.fn()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { wrapper, body } = await mountInBody(MarkdownDiffPreview, {
      props: { file: links, sideBySide: false },
    })

    await linkIn(wrapper, 'relative').trigger('contextmenu')
    expect(menuLabels(body)).toEqual(['Copy link address'])
    await clickMenuItem(body, 'Copy link address')

    expect(writeText).toHaveBeenCalledWith('docs/b.md')
  })
})
