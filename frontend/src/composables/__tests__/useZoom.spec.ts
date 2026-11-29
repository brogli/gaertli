// Requirements: FR-UX-29, FR-UX-30
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'

vi.mock('@wailsio/runtime', () => import('@/testing/runtime'))

import { pressKey } from '@/testing/pressKey'
import { Window } from '@/testing/runtime'
import { useZoom } from '../useZoom'

const STORAGE_KEY = 'gaertli.zoom'

let wrapper: VueWrapper | undefined

// mountZoom mounts a window's root with useZoom and waits for the stored
// zoom to be applied.
async function mountZoom(): Promise<void> {
  wrapper = mount(defineComponent({ setup: () => useZoom(), render: () => null }))
  await flushPromises()
}

async function press(key: string): Promise<void> {
  pressKey(key, { ctrlKey: true })
  await flushPromises()
}

// turnWheel dispatches a wheel event and reports whether its default, the
// scrolling, was prevented. happy-dom's WheelEvent takes no ctrlKey.
async function turnWheel(deltaY: number, ctrlKey = true): Promise<boolean> {
  const event = new WheelEvent('wheel', { deltaY, cancelable: true })
  Object.defineProperty(event, 'ctrlKey', { value: ctrlKey })
  window.dispatchEvent(event)
  await flushPromises()
  return event.defaultPrevented
}

// zoomInOtherWindow delivers the storage event another window's zoom change
// sends to this one.
async function zoomInOtherWindow(percent: number): Promise<void> {
  window.dispatchEvent(
    new StorageEvent('storage', {
      key: STORAGE_KEY,
      newValue: String(percent),
      storageArea: localStorage,
    }),
  )
  await flushPromises()
}

beforeEach(() => {
  localStorage.clear()
  Window.SetZoom.mockClear()
})

afterEach(() => {
  wrapper?.unmount()
  vi.useRealTimers()
})

describe('useZoom', () => {
  it('zooms in on Ctrl+wheel up and out on Ctrl+wheel down, without scrolling', async () => {
    vi.useFakeTimers()
    await mountZoom()

    expect(await turnWheel(-100)).toBe(true)
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.1)

    vi.advanceTimersByTime(1000)
    expect(await turnWheel(100)).toBe(true)
    vi.advanceTimersByTime(1000)
    expect(await turnWheel(100)).toBe(true)
    expect(Window.SetZoom).toHaveBeenLastCalledWith(0.9)
  })

  it('leaves a wheel turn without Ctrl to scrolling', async () => {
    await mountZoom()
    Window.SetZoom.mockClear()

    expect(await turnWheel(-100, false)).toBe(false)
    expect(Window.SetZoom).not.toHaveBeenCalled()
  })

  it('leaves a horizontal Ctrl+wheel turn to scrolling', async () => {
    await mountZoom()
    Window.SetZoom.mockClear()

    expect(await turnWheel(0)).toBe(false)
    expect(Window.SetZoom).not.toHaveBeenCalled()
  })

  it('steps at most once per 50 ms of wheel events', async () => {
    vi.useFakeTimers()
    await mountZoom()

    await turnWheel(-4)
    vi.advanceTimersByTime(16)
    await turnWheel(-4)
    vi.advanceTimersByTime(16)
    await turnWheel(-4)
    vi.advanceTimersByTime(1000)
    await flushPromises()
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.1)

    await turnWheel(-4)
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.2)
  })

  it('zooms in on Ctrl+Plus and Ctrl+=, out on Ctrl+Minus, and back to 100 % on Ctrl+0', async () => {
    await mountZoom()

    await press('+')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.1)
    await press('=')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.2)
    await press('-')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.1)
    await press('0')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(1)
  })

  it('stops at 50 % and at 200 %', async () => {
    await mountZoom()

    for (let i = 0; i < 12; i++) await press('+')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(2)

    for (let i = 0; i < 20; i++) await press('-')
    expect(Window.SetZoom).toHaveBeenLastCalledWith(0.5)
  })

  it('does not zoom while a dialog is open', async () => {
    await mountZoom()
    Window.SetZoom.mockClear()
    const dialog = document.body.appendChild(document.createElement('div'))
    dialog.setAttribute('role', 'dialog')

    await press('+')
    await turnWheel(-100)
    dialog.remove()

    expect(Window.SetZoom).not.toHaveBeenCalled()
  })

  it('opens a window at the remembered zoom', async () => {
    localStorage.setItem(STORAGE_KEY, '150')

    await mountZoom()

    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.5)
  })

  it("follows another window's zoom change", async () => {
    await mountZoom()

    await zoomInOtherWindow(130)

    expect(Window.SetZoom).toHaveBeenLastCalledWith(1.3)
  })

  it('stays quiet when its window is gone and rejects the zoom', async () => {
    const unhandled = vi.fn()
    process.on('unhandledRejection', unhandled)
    await mountZoom()
    // A plain function: a vi.fn handles the promises it returns itself.
    const setZoom = Window.SetZoom
    Object.defineProperty(Window, 'SetZoom', {
      value: () => Promise.reject(new Error("window '2' not found")),
      writable: true,
    })

    await zoomInOtherWindow(130)
    // Node reports an unhandled rejection after the microtasks have run.
    await new Promise((resolve) => setTimeout(resolve))

    Window.SetZoom = setZoom
    process.off('unhandledRejection', unhandled)
    expect(unhandled).not.toHaveBeenCalled()
  })
})
