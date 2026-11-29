import type { Mermaid } from 'mermaid'
import { removeLinks } from './markdownPreview'

// Render ids are unique in the page, so the old and the new side never share one.
let renders = 0
// runs counts each root's drawDiagrams calls; only the latest one draws.
const runs = new WeakMap<ParentNode, number>()

// drawDiagrams draws every mermaid code block under root as its diagram, in
// the app's light or dark theme, again on every call. Mermaid loads with the
// first diagram. A newer call for the same root stops an older one, so
// neither its diagrams nor its theme reach the page.
export async function drawDiagrams(root: ParentNode): Promise<void> {
  const run = (runs.get(root) ?? 0) + 1
  runs.set(root, run)
  const stale = () => runs.get(root) !== run
  const blocks = [...root.querySelectorAll<HTMLElement>('pre > code[data-lang="mermaid"]')]
  if (!blocks.length) return
  const mermaid = (await import('mermaid')).default
  if (stale()) return
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: 'strict',
    // A failed render throws instead of drawing an error diagram into the page.
    suppressErrorRendering: true,
    theme: document.documentElement.classList.contains('gaertli-dark') ? 'dark' : 'default',
    // Labels are svg text: mermaid cleans html labels with DOMPurify's
    // defaults, which keep forms, buttons and style attributes.
    htmlLabels: false,
    // A diagram's own config cannot bring css, which could load fonts or
    // restyle the app, nor html labels or its own cleaning.
    secure: [
      ...(mermaid.mermaidAPI.defaultConfig.secure ?? []),
      'themeCSS',
      'fontFamily',
      'themeVariables',
      'htmlLabels',
      'dompurifyConfig',
    ],
  })
  for (const code of blocks) {
    const shown = await diagram(mermaid, code.textContent ?? '').catch(errorMessage)
    if (stale()) return
    // The diagram, or the error, goes after the source, inside the fence's
    // <pre> that carries the block's mark; a source that is no diagram stays.
    code.hidden = shown instanceof DocumentFragment
    code.parentElement?.replaceChildren(code, shown)
  }
}

// diagram is source's svg as mermaid draws it, links and html removed: some
// diagram types put html in a foreignObject whatever htmlLabels says.
async function diagram(mermaid: Mermaid, source: string): Promise<DocumentFragment> {
  const { svg } = await mermaid.render(`mermaid-${renders++}`, source)
  const template = document.createElement('template')
  template.innerHTML = svg
  removeLinks(template.content)
  for (const html of template.content.querySelectorAll('foreignObject')) html.remove()
  return template.content
}

function errorMessage(error: unknown): HTMLElement {
  const message = document.createElement('span')
  message.className = 'block text-tone-muted italic'
  message.textContent = error instanceof Error ? error.message : String(error)
  return message
}
