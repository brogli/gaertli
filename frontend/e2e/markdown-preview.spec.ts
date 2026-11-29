// Requirements: FR-DIFF-26, FR-DIFF-27, FR-DIFF-29, FR-DIFF-32, FR-DIFF-33, FR-DIFF-34, QA-SEC-01, QA-SEC-04
import { expect, test, type Locator, type Page } from '@playwright/test'
import { mockDiffUrl, offCentre } from './helpers'

// happy-dom has no layout, no CSP and no navigation, so only a real browser
// shows the preview's rows level and in view, and that the page loads and
// runs nothing the markdown holds.

const MARKDOWN_URL = mockDiffUrl.replace('src/components/staged-one.ts', 'docs/guide.md')
const REMOTE_HOST = 'remote.example'

const preview = (page: Page) => page.locator('[data-test="markdown-preview"]')
const firstChange = (page: Page) => preview(page).locator('p', { hasText: 'The new first' })
const farChange = (page: Page) => preview(page).locator('p', { hasText: 'The new far' })

// openPreview shows the markdown fixture as a preview, with every CSP
// violation the page reports collected in window.__violations.
async function openPreview(page: Page, query = ''): Promise<void> {
  await page.addInitScript(() => {
    window.__violations = []
    document.addEventListener('securitypolicyviolation', (e) =>
      window.__violations.push(`${e.violatedDirective} ${e.blockedURI}`),
    )
    // An inline handler that reaches the live document is a sanitizer failure,
    // whatever the CSP then does with it.
    new MutationObserver(() => {
      if (document.querySelector('[onerror]')) window.__violations.push('live onerror')
    }).observe(document, { childList: true, subtree: true, attributes: true })
  })
  await page.goto(MARKDOWN_URL + query)
  await page.locator('[data-test="preview-toggle"]').click()
  await preview(page).waitFor()
}

// Chrome reports the markdown's <img onerror> handler once per version when
// DOMPurify parses it into a DOMParser document (inert: no handler is
// compiled; the page's own bundle is the reported source). openPreview's
// observer reports it again should it reach the live document; nothing else
// is tolerated.
test.afterEach(async ({ page }) => {
  const violations = await page.evaluate(() => window.__violations)
  expect(violations.filter((v) => v !== 'script-src-attr inline')).toEqual([])
})

// A row both versions show level has a copy of it in each cell; unified,
// the old one is hidden.
const shown = (target: Locator) => target.filter({ visible: true })

// scroller is the nearest ancestor of target that scrolls.
function scroller(target: Locator): Locator {
  return target.locator('xpath=ancestor::*[contains(@class, "overflow-auto")][1]')
}

// tokenBackground is the colour the CSS token paints, as the browser computes it.
function tokenBackground(page: Page, token: string): Promise<string> {
  return page.evaluate((name) => {
    const probe = document.body.appendChild(document.createElement('div'))
    probe.style.background = `var(${name})`
    const colour = getComputedStyle(probe).backgroundColor
    probe.remove()
    return colour
  }, token)
}

const background = (block: Locator) => block.evaluate((el) => getComputedStyle(el).backgroundColor)

for (const [mode, query] of [
  ['unified', ''],
  ['side by side', '&diffMode=side-by-side'],
] as const) {
  test(`${mode}, a changed paragraph has the removed and the added background`, async ({
    page,
  }) => {
    await openPreview(page, query)

    const removed = preview(page).locator('p', { hasText: 'The old first' })
    expect(await background(removed)).toBe(await tokenBackground(page, '--nb-diff-removed'))
    expect(await background(firstChange(page))).toBe(await tokenBackground(page, '--nb-diff-added'))
  })
}

test('side by side, the two cells of a changed row start at the same height', async ({ page }) => {
  await openPreview(page, '&diffMode=side-by-side')

  const old = (await preview(page).locator('p', { hasText: 'The old first' }).boundingBox())!
  const added = (await firstChange(page).boundingBox())!
  expect(old.x).toBeLessThan(added.x)
  expect(old.y).toBe(added.y)
})

test('the preview opens with its first change in view and the next change brings the next into view', async ({
  page,
}) => {
  await openPreview(page)
  const pane = scroller(preview(page))

  // The pane can already sit near a change from the code view, so only the
  // centring of a stepped-to change proves the preview scrolled to it.
  await expect(firstChange(page)).toBeInViewport()
  await expect.poll(() => offCentre(firstChange(page), pane)).toBeLessThan(1)
  await expect(farChange(page)).not.toBeInViewport()

  await page.locator('[data-test="next-change"]').click()

  await expect(farChange(page)).toBeInViewport()
  await expect.poll(() => offCentre(farChange(page), pane)).toBeLessThan(1)
  await expect(firstChange(page)).not.toBeInViewport()
})

test('a details section renders open', async ({ page }) => {
  await openPreview(page)

  const details = shown(preview(page).locator('details'))
  await expect(details).toHaveJSProperty('open', true)
  await expect(details.getByText('Inside the details.')).toBeVisible()
})

test('markup that could act on the app is dropped', async ({ page }) => {
  await openPreview(page)
  const markup = preview(page)

  await expect.soft(markup.locator('script, style')).toHaveCount(0)
  await expect.soft(markup).not.toContainText('__pwned')
  await expect.soft(shown(markup.getByText('Overlay'))).not.toHaveAttribute('class', /./)
  await expect.soft(markup.locator('[onerror]')).toHaveCount(0)
  await expect.soft(page.locator('body')).toBeVisible()
  expect.soft(await page.evaluate(() => window.__pwned)).toBeUndefined()
})

test('a style block is dropped, and no rule of it applies', async ({ page }) => {
  await openPreview(page)

  await expect(page.locator('style', { hasText: 'rgb(255, 0, 0)' })).toHaveCount(0)
  await expect(preview(page)).not.toContainText('rgb(255, 0, 0)')
  await expect(page.locator('body')).not.toHaveCSS('display', 'none')
  await expect(shown(preview(page).locator('h2', { hasText: 'Markup' }))).not.toHaveCSS(
    'color',
    'rgb(255, 0, 0)',
  )
})

// Every element or attribute in the markdown fixture that makes a browser fetch.
const LOADING = [
  'img, audio, video, source, track, picture, embed, object, iframe, frame, frameset, portal',
  'link, meta, base',
  '[src], [srcset], [poster], [background], [data], [ping], [action], [formaction], [href]',
  '[lowsrc], [dynsrc], [longdesc], [xlink\\:href]',
].join(', ')

for (const [mode, query] of [
  ['unified', ''],
  ['side by side', '&diffMode=side-by-side'],
] as const) {
  test(`${mode}, nothing in the markdown loads, and an image shows its alternative text`, async ({
    page,
  }) => {
    // A request the CSP blocks is still reported to page.on('request'), but
    // never reaches a route, which stands for the network.
    const reachedNetwork: string[] = []
    await page.route(
      (url) => url.host === REMOTE_HOST || /\/(load-|wails\/runtime)/.test(url.pathname),
      (route) => {
        reachedNetwork.push(route.request().url())
        return route.abort()
      },
    )
    await openPreview(page, query)

    for (const alt of ['remote picture', 'relative picture', 'markdown picture', 'runtime call'])
      await expect.soft(shown(preview(page).getByText(alt)).first()).toBeVisible()
    await expect.soft(preview(page).locator(LOADING)).toHaveCount(0)
    expect(reachedNetwork).toEqual([])
  })
}

test('clicking a link or an area leaves the page where it is, and a link shows its target', async ({
  page,
}) => {
  await openPreview(page)
  const link = shown(preview(page).getByText('a link'))
  const area = preview(page).locator('area').last()

  await expect(link).toHaveAttribute('title', 'https://example.com/target')
  await link.click()
  await area.evaluate((el: HTMLElement) => el.click())

  expect(page.url()).toBe(new URL(MARKDOWN_URL, page.url()).href)
  await expect(area).not.toHaveAttribute('href', /./)
  await expect(area).toHaveAttribute('title', 'https://example.com/area')
})

test('a reload of the shown file keeps the scroll position', async ({ page }) => {
  await openPreview(page)
  const pane = scroller(preview(page))
  // Away from the first change, which a rebuilt preview would reveal again.
  await page.locator('[data-test="next-change"]').click()
  await expect(farChange(page)).toBeInViewport()
  const before = await pane.evaluate((el) => el.scrollTop)
  expect(before).toBeGreaterThan(0)
  const farTop = async () => (await farChange(page).boundingBox())!.y
  const farBefore = await farTop()

  await page.evaluate(() => {
    window.__e2eMarkdownEdited = true
    window._wails?.dispatchWailsEvent?.({
      name: 'core:reconnected',
      data: null,
      sender: 'window-1',
    })
  })

  await expect(preview(page).getByText('The edited first paragraph.')).toBeVisible()
  expect(await pane.evaluate((el) => el.scrollTop)).toBe(before)
  expect(await farTop()).toBeCloseTo(farBefore, 0)
})
