// Requirements: FR-DIFF-10, FR-LOG-16
import { test, expect } from '@playwright/test'
import { mockDiffUrl, openMockRepo } from './helpers'

// The diff window and the main window are separate pages sharing one
// storage; only a real browser carries a choice from one page to the other.

test('list or tree chosen in the diff window shows at once in the open main window', async ({
  context,
}) => {
  const main = await context.newPage()
  await openMockRepo(main)
  await main.locator('.row').first().dblclick()
  const details = main.locator('.commit-details')
  await expect(details.locator('.files li')).toHaveCount(1)
  const diff = await context.newPage()
  await diff.goto(mockDiffUrl)

  await diff.locator('.file-list [data-test=file-tree-toggle]').click()
  await expect(diff.locator('.file-list [role=tree]')).toBeVisible()

  await expect(details.locator('[role=tree]')).toBeVisible()
  await expect(details.locator('[data-test=file-tree-toggle]')).toHaveAttribute(
    'aria-pressed',
    'true',
  )
})
