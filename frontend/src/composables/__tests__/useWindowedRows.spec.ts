// Requirements: FR-LOG-01, QA-PERF-07
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { useWindowedRows } from '../useWindowedRows'

const ROW_HEIGHT = 24
// The test setup gives every element a client height of 600.
const VIEWPORT = 600
const LINUX_COMMITS = 1_509_840

// mountRows mounts a scroll element windowing count rows and returns the
// element and the composable's result.
async function mountRows(initialCount: number) {
  const count = ref(initialCount)
  let windowed!: ReturnType<typeof useWindowedRows>
  const wrapper = mount(
    defineComponent({
      setup() {
        const scrollElement = ref<HTMLElement | null>(null)
        windowed = useWindowedRows({
          count: () => count.value,
          rowHeight: ROW_HEIGHT,
          overscan: 2,
          scrollElement,
        })
        return () => h('div', { ref: scrollElement })
      },
    }),
  )
  await nextTick()
  return { count, el: wrapper.get<HTMLElement>('div').element, windowed }
}

async function scrollTo(el: HTMLElement, top: number): Promise<void> {
  el.scrollTop = top
  el.dispatchEvent(new Event('scroll'))
  await nextTick()
}

// firstVisible is the first rendered row whose bottom is below the
// viewport's top.
function firstVisible(
  el: HTMLElement,
  rows: { index: number; start: number }[],
): number | undefined {
  return rows.find((row) => row.start + ROW_HEIGHT > el.scrollTop)?.index
}

describe('useWindowedRows', () => {
  it('gives a small list its true height and each row its own offset', async () => {
    const { el, windowed } = await mountRows(1000)
    await scrollTo(el, 2400)

    expect(windowed.height.value).toBe(1000 * ROW_HEIGHT)
    expect(windowed.rows.value.length).toBeGreaterThan(0)
    for (const row of windowed.rows.value) expect(row.start).toBe(row.index * ROW_HEIGHT)
    expect(firstVisible(el, windowed.rows.value)).toBe(100)
  })

  it('renders the last row at the bottom of a scroll range the browser cut short', async () => {
    const { count, el, windowed } = await mountRows(0)
    const scrollHeight = 10_000_000
    Object.defineProperty(el, 'scrollHeight', { value: scrollHeight })
    count.value = LINUX_COMMITS
    await nextTick()

    await scrollTo(el, scrollHeight - VIEWPORT)

    const last = windowed.rows.value.at(-1)!
    expect(last.index).toBe(LINUX_COMMITS - 1)
    expect(last.start - el.scrollTop + ROW_HEIGHT).toBeCloseTo(VIEWPORT)
  })

  it('keeps the rows array when a scroll leaves the window unchanged', async () => {
    const { el, windowed } = await mountRows(1000)
    await scrollTo(el, 2410)
    const before = windowed.rows.value

    await scrollTo(el, 2415)

    expect(windowed.rows.value).toBe(before)
  })

  it('renders the last row fully in view when scrolled to the bottom', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    await scrollTo(el, windowed.height.value - VIEWPORT)

    const last = windowed.rows.value.at(-1)!
    expect(last.index).toBe(LINUX_COMMITS - 1)
    expect(last.start - el.scrollTop + ROW_HEIGHT).toBeCloseTo(VIEWPORT)
  })

  it('scrolls the last row into the middle of the view', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    windowed.scrollToIndex(LINUX_COMMITS - 1, 'center')
    await nextTick()

    const last = windowed.rows.value.find((row) => row.index === LINUX_COMMITS - 1)
    expect(last).toBeDefined()
    expect(last!.start - el.scrollTop + ROW_HEIGHT).toBeCloseTo(VIEWPORT)
  })

  it('centres a row in the middle of a long list', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    windowed.scrollToIndex(1_000_000, 'center')
    await nextTick()

    const row = windowed.rows.value.find((r) => r.index === 1_000_000)!
    expect(row.start - el.scrollTop).toBeCloseTo((VIEWPORT - ROW_HEIGHT) / 2)
  })

  it('keeps a centred row in place when the browser rounds the scroll position', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    let top = 0
    Object.defineProperty(el, 'scrollTop', {
      get: () => top,
      set: (value: number) => {
        top = Math.round(value)
      },
    })
    windowed.scrollToIndex(1_000_000, 'center')
    el.dispatchEvent(new Event('scroll'))
    await nextTick()

    const row = windowed.rows.value.find((r) => r.index === 1_000_000)!
    expect(row.start - el.scrollTop).toBeCloseTo((VIEWPORT - ROW_HEIGHT) / 2)
  })

  it('leaves the scroll position alone for a row already in view', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    await scrollTo(el, 5_000_000)
    const index = firstVisible(el, windowed.rows.value)! + 5

    windowed.scrollToIndex(index)
    await nextTick()

    expect(el.scrollTop).toBe(5_000_000)
  })

  it('scrolls a row below the view just far enough to show it at the bottom', async () => {
    const { el, windowed } = await mountRows(1000)
    windowed.scrollToIndex(100)
    await nextTick()

    const row = windowed.rows.value.find((r) => r.index === 100)!
    expect(row.start - el.scrollTop + ROW_HEIGHT).toBe(VIEWPORT)
  })

  it('scrolls a row above the view just far enough to show it at the top', async () => {
    const { el, windowed } = await mountRows(1000)
    await scrollTo(el, 12_000)
    windowed.scrollToIndex(100)
    await nextTick()

    expect(el.scrollTop).toBe(100 * ROW_HEIGHT)
  })

  it('keeps the first visible row while rows stream into a long list', async () => {
    const { count, el, windowed } = await mountRows(1_000_000)
    await scrollTo(el, 5_000_000)
    const before = firstVisible(el, windowed.rows.value)

    count.value = LINUX_COMMITS
    await nextTick()
    // The browser reports the rewritten position as a scroll.
    el.dispatchEvent(new Event('scroll'))
    await nextTick()

    expect(firstVisible(el, windowed.rows.value)).toBe(before)
  })

  it('leaves the scroll position unwritten while rows stream in at the top of a long list', async () => {
    const { count, el } = await mountRows(1_000_000)
    const write = vi.fn()
    Object.defineProperty(el, 'scrollTop', { get: () => 0, set: write })

    count.value = LINUX_COMMITS
    await nextTick()

    expect(write).not.toHaveBeenCalled()
  })

  it('follows a one-pixel scroll after a scroll request the browser did not carry out', async () => {
    const { el, windowed } = await mountRows(1000)
    let top = 0
    Object.defineProperty(el, 'scrollTop', { get: () => top, set: () => {} })
    windowed.scrollToIndex(100)
    await nextTick()

    top = 1
    el.dispatchEvent(new Event('scroll'))
    await nextTick()

    expect(windowed.rows.value[0]!.index).toBe(0)
  })

  it('pages a long list by one view less a row', async () => {
    const { el, windowed } = await mountRows(LINUX_COMMITS)
    await scrollTo(el, 5_000_000)
    const before = firstVisible(el, windowed.rows.value)!

    const down = new KeyboardEvent('keydown', { key: 'PageDown', bubbles: true, cancelable: true })
    el.dispatchEvent(down)
    await nextTick()
    expect(down.defaultPrevented).toBe(true)
    expect(firstVisible(el, windowed.rows.value)).toBe(
      before + (VIEWPORT - ROW_HEIGHT) / ROW_HEIGHT,
    )

    el.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'PageUp', bubbles: true, cancelable: true }),
    )
    await nextTick()
    expect(firstVisible(el, windowed.rows.value)).toBe(before)
  })
})
