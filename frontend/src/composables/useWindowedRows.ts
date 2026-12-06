import { useEventListener, useResizeObserver } from '@vueuse/core'
import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'

// Browsers cap an element's layout height at 2^25 units; at the app's 200%
// zoom that is 16,777,216 CSS px. A taller list is scrolled scaled down.
const MAX_HEIGHT = 15_000_000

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

  const total = computed(() => count() * rowHeight)
  const height = computed(() => Math.min(total.value, MAX_HEIGHT))
  // Maps the bottom scrollTop exactly to the last row's bottom.
  const scale = computed(() =>
    total.value <= MAX_HEIGHT ? 1 : (total.value - viewport.value) / (MAX_HEIGHT - viewport.value),
  )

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
  watch(scrollElement, measureViewport)
  useResizeObserver(scrollElement, measureViewport)
  useEventListener(scrollElement, 'scroll', onScroll, { passive: true })
  // Rows streaming in change the scale: keep the view where it is.
  watch(scale, () => scrollToVirtual(virtualTop.value), { flush: 'post' })

  function measureViewport(): void {
    viewport.value = scrollElement.value?.clientHeight ?? 0
  }

  function onScroll(): void {
    const el = scrollElement.value
    if (!el) return
    const top = el.scrollTop
    if (writtenScrollTop === undefined || Math.abs(top - writtenScrollTop) > 1)
      virtualTop.value = top * scale.value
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
    el.scrollTop = virtualTop.value / scale.value
    writtenScrollTop = scrollTop.value = el.scrollTop
  }

  return { rows, height, scrollToIndex }
}
