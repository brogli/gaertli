import { useEventListener, useLocalStorage, useThrottleFn } from '@vueuse/core'
import { watch } from 'vue'
import { Window } from '@wailsio/runtime'
import { isOverlayOpen, useShortcut } from './useShortcut'

const DEFAULT_PERCENT = 100
const STEP_PERCENT = 10
const MIN_PERCENT = 50
const MAX_PERCENT = 200
// At most one step per interval: a trackpad sends a stream of wheel events
// for one gesture.
const WHEEL_STEP_INTERVAL_MS = 50

// useZoom zooms the window's content on Ctrl+wheel and Ctrl+Plus, Minus and
// 0. The zoom lives in local storage, which every window shares: a change in
// one window reaches the others as a storage event, and a new window starts
// at the stored zoom.
export function useZoom(): void {
  const percent = useLocalStorage('gaertli.zoom', DEFAULT_PERCENT)
  // A closed window's page can still get the storage event, and Wails
  // rejects a call from a window that is gone.
  watch(percent, (value) => void Window.SetZoom(value / 100).catch(() => {}), { immediate: true })

  function step(direction: number): void {
    const next = percent.value + direction * STEP_PERCENT
    percent.value = Math.min(MAX_PERCENT, Math.max(MIN_PERCENT, next))
  }

  useShortcut(
    (event) => event.ctrlKey && (event.key === '+' || event.key === '='),
    () => step(1),
  )
  useShortcut(
    (event) => event.ctrlKey && event.key === '-',
    () => step(-1),
  )
  useShortcut(
    (event) => event.ctrlKey && event.key === '0',
    () => (percent.value = DEFAULT_PERCENT),
  )

  const stepByWheel = useThrottleFn(
    (deltaY: number) => step(-Math.sign(deltaY)),
    WHEEL_STEP_INTERVAL_MS,
    false,
  )
  useEventListener(
    window,
    'wheel',
    (event) => {
      if (!event.ctrlKey || event.deltaY === 0) return
      event.preventDefault()
      if (!isOverlayOpen()) void stepByWheel(event.deltaY)
    },
    { passive: false },
  )
}
