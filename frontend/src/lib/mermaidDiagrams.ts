import type { Mermaid } from 'mermaid'
import { removeLinks } from './markdownPreview'

// Render ids are unique in the page, so the old and the new side never share one.
let renders = 0

// drawDiagrams draws every mermaid code block under root as its diagram, in
// the app's light or dark theme, again on every call. Mermaid loads with the
// first diagram.
export async function drawDiagrams(root: ParentNode): Promise<void> {
  const blocks = [...root.querySelectorAll<HTMLElement>('code[data-lang="mermaid"]')]
  if (!blocks.length) return
  const mermaid = (await import('mermaid')).default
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
  for (const code of blocks) await draw(mermaid, code)
}

// draw puts code's diagram after it, inside the fence's <pre> that carries
// the block's mark, and hides the source; a source that is no diagram stays,
// the error below it. The svg goes in as mermaid returns it, links and html
// removed: some diagram types put html in a foreignObject whatever htmlLabels says.
async function draw(mermaid: Mermaid, code: HTMLElement): Promise<void> {
  code.parentElement?.replaceChildren(code)
  try {
    const { svg } = await mermaid.render(`mermaid-${renders++}`, code.textContent ?? '')
    const diagram = document.createElement('template')
    diagram.innerHTML = svg
    removeLinks(diagram.content)
    for (const html of diagram.content.querySelectorAll('foreignObject')) html.remove()
    code.hidden = true
    code.after(diagram.content)
  } catch (error) {
    const message = document.createElement('span')
    message.className = 'block text-tone-muted italic'
    message.textContent = error instanceof Error ? error.message : String(error)
    code.hidden = false
    code.after(message)
  }
}
