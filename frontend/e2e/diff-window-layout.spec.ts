// Requirements: FR-DIFF-09
import { test, expect, type Locator, type Page } from '@playwright/test'
import { mockDiffUrl } from './helpers'

// happy-dom computes no layout, so a splitter drag computes no size. The
// side-by-side splitter is built anew on every switch to side by side, the
// whole window on a reload; each must come back at the width it was dragged
// to.

const fileList = (page: Page) => page.locator('.file-list')
const oldSide = (page: Page) => page.locator('.diff-view .p-splitterpanel').first()

// dragGutter drags gutter's middle to x.
async function dragGutter(page: Page, gutter: Locator, x: number): Promise<void> {
  const box = (await gutter.boundingBox())!
  const y = box.y + box.height / 2
  await page.mouse.move(box.x + box.width / 2, y)
  await page.mouse.down()
  await page.mouse.move(x, y, { steps: 8 })
  await page.mouse.up()
}

async function width(locator: Locator): Promise<number> {
  return (await locator.boundingBox())!.width
}

async function expectWidths(page: Page, list: number, side: number): Promise<void> {
  await expect(page.locator('.cm-merge-a .cm-line').first()).toBeVisible()
  expect(Math.abs((await width(fileList(page))) - list)).toBeLessThanOrEqual(2)
  expect(Math.abs((await width(oldSide(page))) - side)).toBeLessThanOrEqual(2)
}

test('the file list and the side-by-side sides keep their dragged widths across a switch to unified and back, and a reload', async ({
  page,
}) => {
  await page.goto(`${mockDiffUrl}&diffMode=side-by-side`)
  await expect(page.locator('.cm-merge-a .cm-line').first()).toBeVisible()
  const startList = await width(fileList(page))
  const startSide = await width(oldSide(page))

  await dragGutter(
    page,
    page.locator('.p-splitterpanel:has(> .file-list) + .p-splitter-gutter'),
    450,
  )
  await dragGutter(page, page.locator('.diff-view .p-splitter-gutter'), 1000)
  const list = await width(fileList(page))
  const side = await width(oldSide(page))
  expect(Math.abs(list - startList)).toBeGreaterThan(50)
  expect(Math.abs(side - startSide)).toBeGreaterThan(50)

  const modeToggle = page.locator('[data-test=mode-toggle]')
  await modeToggle.click()
  await expect(page.locator('.cm-merge-a')).toHaveCount(0)
  await modeToggle.click()
  await expectWidths(page, list, side)

  await page.reload()
  await expectWidths(page, list, side)
})
