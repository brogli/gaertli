import { useEventListener, useResizeObserver } from '@vueuse/core'
import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'

// Blink/WebKit cap an element's layout height at 2^25 px (LayoutUnit, 100% zoom).
// The scale comes from the measured scroll range: a browser saturates a taller
// element at its cap and reports that as scrollHeight, so zoom and display
// scaling need no margin. A spacer near the cap keeps the scale near 1.
const MAX_HEIGHT = 2 ** 25

interface WindowedRow {
  index: number
  // start is the row's offset inside the spacer, in px.
  start: number
}

interface WindowedRowsOptions {
  count: () => number
  rowHeight: number
  overscan: number
  scrollElement: Ref<HTMLElement | null>
}

// useWindowedRows windows a list of fixed-height rows in a scroll element:
// it renders only the rows in view and keeps nothing per row. Past
// MAX_HEIGHT, the spacer stays at MAX_HEIGHT and its scrollTop maps
// linearly to the list's virtual offset, so every row stays reachable.
// There, PageUp and PageDown page the list instead of the spacer.
export function useWindowedRows({
  count,
  rowHeight,
  overscan,
  scrollElement,
}: WindowedRowsOptions): {
  rows: ComputedRef<WindowedRow[]>
  height: ComputedRef<number>
  scrollToIndex: (index: number, align?: 'auto' | 'center') => void
} {
  const viewport = ref(0)
  const scrollTop = ref(0)
  // virtualTop is the list offset at the viewport's top. It is the source of
  // truth: deriving it back from a rounded scrollTop would drift.
  const virtualTop = ref(0)
  // Our last scrollTop write: its scroll event must not re-derive virtualTop.
  let writtenScrollTop: number | undefined
  // scale maps scrollTop to virtualTop; measure sets it.
  let scale = 1

  const total = computed(() => count() * rowHeight)
  const height = computed(() => Math.min(total.value, MAX_HEIGHT))

  const first = computed(() => Math.max(0, Math.floor(virtualTop.value / rowHeight) - overscan))
  const last = computed(() =>
    Math.min(count() - 1, Math.ceil((virtualTop.value + viewport.value) / rowHeight) + overscan),
  )
  // Zero at scale 1, so scrolling within a window leaves rows untouched.
  const offset = computed(() => scrollTop.value - virtualTop.value)

  const rows = computed(() =>
    Array.from({ length: Math.max(0, last.value - first.value + 1) }, (_, i) => ({
      index: first.value + i,
      start: (first.value + i) * rowHeight + offset.value,
    })),
  )

  // happy-dom's ResizeObserver never reports the initial size.
  watch(scrollElement, measure)
  useResizeObserver(scrollElement, measure)
  // After the spacer took its new height.
  watch(total, measure, { flush: 'post' })
  useEventListener(scrollElement, 'scroll', onScroll, { passive: true })
  useEventListener(scrollElement, 'keydown', onKeydown)

  function measure(): void {
    const el = scrollElement.value
    viewport.value = el?.clientHeight ?? 0
    // A browser reports a too-tall element's scrollHeight as its cap, and 0
    // before layout.
    const reachable = Math.min(height.value, el?.scrollHeight || height.value)
    // Maps the bottom scrollTop exactly to the last row's bottom.
    const next =
      total.value > reachable ? (total.value - viewport.value) / (reachable - viewport.value) : 1
    if (next === scale) return
    scale = next
    // Rows streaming in change the scale: keep the view where it is.
    scrollToVirtual(virtualTop.value)
  }

  // Native paging would move scale pages.
  function onKeydown(event: KeyboardEvent): void {
    const step = { PageUp: -1, PageDown: 1 }[event.key]
    if (scale === 1 || !step) return
    event.preventDefault()
    scrollToVirtual(virtualTop.value + step * (viewport.value - rowHeight))
  }

  function onScroll(): void {
    const el = scrollElement.value
    if (!el) return
    const top = el.scrollTop
    if (writtenScrollTop === undefined || Math.abs(top - writtenScrollTop) > 1)
      virtualTop.value = top * scale
    writtenScrollTop = undefined
    scrollTop.value = top
  }

  function scrollToIndex(index: number, align: 'auto' | 'center' = 'auto'): void {
    const rowTop = index * rowHeight
    if (align === 'center') return scrollToVirtual(rowTop - (viewport.value - rowHeight) / 2)
    if (rowTop < virtualTop.value) return scrollToVirtual(rowTop)
    const rowBottomAbove = rowTop + rowHeight - viewport.value
    if (rowBottomAbove > virtualTop.value) scrollToVirtual(rowBottomAbove)
  }

  function scrollToVirtual(target: number): void {
    const el = scrollElement.value
    if (!el) return
    virtualTop.value = Math.max(0, Math.min(target, total.value - viewport.value))
    const before = el.scrollTop
    // A write cancels a smooth scroll in progress.
    if (Math.abs(virtualTop.value / scale - before) > 1) el.scrollTop = virtualTop.value / scale
    // Only a write that moved scrollTop fires a scroll event.
    if (el.scrollTop !== before) writtenScrollTop = el.scrollTop
    scrollTop.value = el.scrollTop
  }

  return { rows, height, scrollToIndex }
}
