import DOMPurify from 'dompurify'
import MarkdownIt, { type StateCore, type Token } from 'markdown-it'
import type { PreviewBlock, PreviewSide } from './previewRows'

const PRESENTATIONAL_TAGS = ['font', 'marquee', 'center']

const markdown = new MarkdownIt({ html: true }).use((md) =>
  md.core.ruler.push('source_lines', sourceLines),
)

DOMPurify.addHook('uponSanitizeElement', keepLinesOfDroppedElement)

// previewSide renders text, one version of a markdown file, into sanitized
// blocks that know their source lines. The sanitizer's fragment belongs to a
// document of its own: adopting it whole spares the page adopting its nodes
// one by one.
export function previewSide(text: string): PreviewSide {
  const lines = gitLines(text)
  const fragment = document.adoptNode(sanitize(markdown.render(lines.join('\n'))))
  placeHtmlLines(fragment)
  makeInert(fragment)
  return { lines, blocks: readBlocks(fragment) }
}

// gitLines splits text into lines as git counts them, so markdown-it's line
// numbers are git's: a lone \r ends a line for markdown-it, not for git. A
// leading front matter block becomes a yaml code block.
function gitLines(text: string): string[] {
  const lines = text.replace(/\r(?!\n)/g, ' ').split('\n')
  if (lines.at(-1) === '') lines.pop()
  const close = lines.findIndex((line, i) => i > 0 && line.trimEnd() === '---')
  if (lines[0]?.trimEnd() === '---' && close > 0) {
    lines[0] = '```yaml'
    lines[close] = '```'
  }
  return lines
}

// sourceLines writes each block's source lines into its HTML as data-lines
// and keeps what sanitizing would drop: a fence's language from its class,
// a table cell's alignment from its style.
function sourceLines(state: StateCore): void {
  const src = state.src.split('\n')
  for (const token of state.tokens) {
    if (token.map && token.nesting !== -1) writeLines(token, lineSpan(token.map, src))
    const lang = token.type === 'fence' && token.info.trim().split(/\s/)[0]
    if (lang) token.attrSet('data-lang', lang)
    // markdown-it gives block tokens a style only for a table cell's alignment.
    const style = token.attrGet('style')
    if (typeof style === 'string') token.attrSet('align', style.replace('text-align:', ''))
  }
}

// lineSpan is a token map's 1-based first and last line, trailing blank
// lines left out: a list item's map takes them in.
function lineSpan([start, end]: [number, number], src: string[]): string {
  while (end > start + 1 && !src[end - 1]?.trim()) end--
  return `${start + 1} ${end}`
}

// writeLines gives an html_block its lines in every opening tag, as
// data-html-lines: the first tag can sit in a comment or belong to an element
// the sanitizer drops. A tag is matched through its quoted attribute values,
// so a '<b' inside one is left alone. (A fragment cannot be parsed: HTML may
// span blocks.)
function writeLines(token: Token, lines: string): void {
  if (token.type === 'html_block')
    token.content = token.content.replace(
      /<([a-z][a-z0-9-]*)(?=[\s/>])((?:"[^"]*"|'[^']*'|[^>"'])*)/gi,
      `<$1 data-html-lines="${lines}"$2`,
    )
  else token.attrSet('data-lines', lines)
}

// sanitize keeps HTML only, without anything that runs, styles, paints,
// hides, submits, overlays, aims at another element by id or loads; the
// content of a presentational element stays. Of the HTML profile's
// attributes, only href is left that makes the browser fetch. One call for
// the whole document keeps HTML that spans markdown (<details> around
// paragraphs) one element.
function sanitize(html: string): DocumentFragment {
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    FORBID_TAGS: [
      'style',
      ...PRESENTATIONAL_TAGS,
      'form',
      'input',
      'dialog',
      'audio',
      'video',
      'source',
      'track',
      'picture',
    ],
    FORBID_ATTR: [
      'style',
      'class',
      'id',
      'name',
      'src',
      'srcset',
      'poster',
      'background',
      'bgcolor',
      'color',
      'face',
      'border',
      'size',
      'noshade',
      'hidden',
      'popover',
      'action',
      'for',
      'popovertarget',
      'popovertargetaction',
      'commandfor',
      'command',
    ],
    RETURN_DOM_FRAGMENT: true,
  })
}

// keepLinesOfDroppedElement moves the lines of a dropped presentational
// element onto a span around its content, which sanitizing keeps.
function keepLinesOfDroppedElement(node: Node, data: { tagName: string }): void {
  if (!PRESENTATIONAL_TAGS.includes(data.tagName) || !(node instanceof Element)) return
  const lines = node.getAttribute('data-html-lines')
  if (!lines) return
  const span = document.createElement('span')
  span.setAttribute('data-html-lines', lines)
  span.append(...node.childNodes)
  node.append(span)
}

// placeHtmlLines gives each HTML block's lines to its first element that
// survived sanitizing.
function placeHtmlLines(fragment: DocumentFragment): void {
  const placed = new Set<string>()
  for (const element of fragment.querySelectorAll('[data-html-lines]')) {
    const lines = element.getAttribute('data-html-lines') ?? ''
    element.removeAttribute('data-html-lines')
    if (!placed.has(lines)) element.setAttribute('data-lines', lines)
    placed.add(lines)
  }
}

// makeInert removes every link; turns every image into its alternative
// text, which a browser would clip to the image's size; and opens every
// collapsed section, so no mark is hidden.
function makeInert(fragment: DocumentFragment): void {
  removeLinks(fragment)
  for (const image of fragment.querySelectorAll('img')) {
    const alt = document.createElement('span')
    Object.assign(alt.dataset, image.dataset)
    alt.append(image.alt)
    image.replaceWith(alt)
  }
  for (const details of fragment.querySelectorAll('details')) details.open = true
}

// removeLinks moves every link target under root into its element's title,
// SVG's xlink:href too, so nothing can navigate the window.
export function removeLinks(root: ParentNode): void {
  // Not '[*|href]': happy-dom, which the component tests run on, cannot parse it.
  for (const element of root.querySelectorAll('*'))
    for (const href of [...element.attributes].filter((a) => a.localName === 'href')) {
      element.setAttribute('title', href.value)
      element.removeAttributeNode(href)
    }
}

// readBlocks makes each top-level child with lines in its tree a block. A
// child without any joins the block before it, or the first block.
function readBlocks(fragment: DocumentFragment): PreviewBlock[] {
  const blocks: PreviewBlock[] = []
  const leading: Node[] = []
  for (const node of fragment.childNodes) {
    const block = node instanceof Element ? blockOf(node) : undefined
    if (block) blocks.push(block)
    else (blocks.at(-1)?.nodes ?? leading).push(node)
  }
  blocks[0]?.nodes.unshift(...leading)
  return blocks
}

// blockOf is element's block tree, its lines running from the smallest to
// the largest line in it, or undefined if it holds none.
function blockOf(element: Element): PreviewBlock | undefined {
  const children = [...element.children].flatMap((child) => blockOf(child) ?? [])
  const own = ownLines(element)
  const spans = own ? [own, ...children] : children
  if (!spans.length) return undefined
  return {
    from: spans.reduce((min, s) => Math.min(min, s.from), Infinity),
    to: spans.reduce((max, s) => Math.max(max, s.to), 0),
    children,
    element,
    nodes: [element],
  }
}

function ownLines(element: Element): { from: number; to: number } | undefined {
  const match = /^(\d+) (\d+)$/.exec(element.getAttribute('data-lines') ?? '')
  return match ? { from: Number(match[1]), to: Number(match[2]) } : undefined
}
