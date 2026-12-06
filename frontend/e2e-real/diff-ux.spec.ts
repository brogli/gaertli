// Requirements: FR-DIFF-02, FR-DIFF-06, FR-DIFF-07, FR-DIFF-13, FR-ED-06, FR-ED-09, FR-UX-01
import fs from 'node:fs'
import path from 'node:path'
import type { Page } from '@playwright/test'
import { test, expect } from './fixtures'
import { commitFiles, commitSha, diffText, notice } from './helpers'
import { hunksText, type Git, type Repos } from './repos'

// The diff window and every way of opening a file in the external editor.
// Editor launches go to the sandbox's stand-in editor.

const rows = Array.from({ length: 200 }, (_, i) => `row ${i + 1}`)

// commitFarChanges adds long.txt, then commits "two far changes": rows 5
// and 180 of long.txt changed, and src/main.go given a function.
function commitFarChanges(git: Git, repos: Repos): void {
  commitFiles(git, repos.work, 'add long.txt', { 'long.txt': rows.join('\n') + '\n' })
  const changed = rows.map((r, i) => (i === 4 || i === 179 ? `${r} CHANGED` : r))
  commitFiles(git, repos.work, 'two far changes', {
    'long.txt': changed.join('\n') + '\n',
    'src/main.go': 'package main\n\nfunc main() {}\n',
  })
}

const diffPane = (page: Page) => page.locator('.diff-view')
const diffLine = (page: Page, text: string) =>
  diffPane(page).locator('.cm-line', { hasText: text }).first()
const selectedFile = (page: Page) => page.locator('.file-list li.selected')

test("the diff window lists a commit's files beside the diff", async ({ openDiff, git, repos }) => {
  const diff = await openDiff(repos.work, {
    kind: 'commit',
    sha: commitSha(git, repos.work, 'docs and func b'),
    file: 'docs/readme.md',
  })

  await expect(diff.locator('.file-list .path')).toHaveText(['docs/readme.md', 'src/main.go'])
  await expect(selectedFile(diff)).toContainText('docs/readme.md')
  await expect(diffText(diff)).toContainText('more docs')
})

test('next/previous change jump between far changes; "Open in editor" opens the file at the clicked line', async ({
  openDiff,
  git,
  repos,
  editorCalls,
}) => {
  commitFarChanges(git, repos)
  const diff = await openDiff(repos.work, {
    kind: 'commit',
    sha: commitSha(git, repos.work, 'two far changes'),
    file: 'long.txt',
  })
  const nextChange = diff.locator('[data-test=next-change]')
  await expect(diffLine(diff, 'row 5 CHANGED')).toBeInViewport()

  await nextChange.click()
  await expect(diffLine(diff, 'row 180 CHANGED')).toBeInViewport()
  await expect(diffLine(diff, 'row 5 CHANGED')).not.toBeInViewport()
  await diff.locator('[data-test=prev-change]').click()
  await expect(diffLine(diff, 'row 5 CHANGED')).toBeInViewport()
  await nextChange.click()
  await expect(diffLine(diff, 'row 180 CHANGED')).toBeInViewport()

  await diffLine(diff, 'row 180 CHANGED').click()
  await diff.locator('.diff-toolbar [data-test=open-editor]').click()
  await expect
    .poll(editorCalls)
    .toEqual([`stand-in-editor ${path.join(repos.work, 'long.txt')}:180`])
})

test('"ignore whitespace" hides a whitespace-only change', async ({ openDiff, repos }) => {
  fs.writeFileSync(path.join(repos.work, 'hunks.txt'), hunksText({ 7: 'line 7   ' }))
  const diff = await openDiff(repos.work, { kind: 'working', file: 'hunks.txt' })
  const changed = diffPane(diff).locator('.cm-changedLine, .cm-deletedChunk')
  const ignoreWhitespace = diff.locator('[data-test=ignore-whitespace-toggle]')
  await expect(changed.first()).toBeVisible()

  await ignoreWhitespace.click()
  await expect(changed).toHaveCount(0)
  await ignoreWhitespace.click()
  await expect(changed.first()).toBeVisible()
})

test.describe('with an editor command that is not on PATH', () => {
  const missing = 'gaertli-missing-editor'
  test.use({
    settings: {
      editorProfile: {
        name: 'Missing',
        folderCmd: `${missing} {path}`,
        fileCmd: `${missing} {path}`,
        fileAtLineCmd: `${missing} {path}:{line}`,
      },
    },
  })

  for (const [place, button] of [
    ['file row', '.file-list li [data-test=open-editor]'],
    ['toolbar', '.diff-toolbar [data-test=open-editor]'],
  ] as const) {
    test(`"Open in editor" in the ${place} shows a notice naming the command; the diff stays`, async ({
      openDiff,
      git,
      repos,
    }) => {
      const diff = await openDiff(repos.work, {
        kind: 'commit',
        sha: commitSha(git, repos.work, 'docs and func b'),
        file: 'docs/readme.md',
      })
      await expect(diffText(diff)).toContainText('more docs')

      await diff.locator(button).first().click()

      await expect(notice(diff)).toContainText(`"${missing}" is not on PATH`)
      await expect(diffText(diff)).toContainText('more docs')
      await expect(diff.locator('.error-banner')).toHaveCount(0)
    })
  }
})
