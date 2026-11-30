// Requirements: FR-DIFF-26, FR-DIFF-32, FR-DIFF-33, FR-DIFF-34
// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { previewSide } from '../markdownPreview'

function render(text: string): DocumentFragment {
  const fragment = document.createDocumentFragment()
  for (const block of previewSide(text).blocks) fragment.append(...block.nodes)
  return fragment
}

function lines(fragment: DocumentFragment, selector: string): (string | null)[] {
  return [...fragment.querySelectorAll(selector)].map((e) => e.getAttribute('data-lines'))
}

describe('previewSide', () => {
  it('gives list items and table rows the lines they come from', () => {
    const shown = render('- a\n- b\n\n| x |\n|---|\n| 1 |\n')
    expect(lines(shown, 'li')).toEqual(['1 1', '2 2'])
    expect(lines(shown, 'tr')).toEqual(['4 4', '6 6'])
  })

  it('gives an HTML block its lines in its first opening tag', () => {
    expect(lines(render('a\n\n<div>\n<b>x</b>\n</div>\n'), 'div')).toEqual(['3 5'])
  })

  it('marks an HTML block whose tag the sanitizer drops, its text staying', () => {
    const shown = render('a\n\n<center>x</center>\n')
    expect(shown.querySelector('center')).toBeNull()
    expect(lines(shown, '*')).toContain('3 3')
    expect(shown.textContent).toContain('x')
  })

  it('leaves a tag inside a quoted attribute value alone', () => {
    const shown = render('<div title="a <b> c">x</div>\n')
    expect(shown.querySelector('div')?.getAttribute('title')).toBe('a <b> c')
    expect(shown.textContent).toBe('x')
  })

  it('keeps a code block language and a table cell alignment without class or style', () => {
    const shown = render('```js\nx\n```\n\n| x |\n|:-:|\n| 1 |\n')
    expect(shown.querySelector('code')?.getAttribute('data-lang')).toBe('js')
    expect([...shown.querySelectorAll('th, td')].map((c) => c.getAttribute('align'))).toEqual([
      'center',
      'center',
    ])
  })

  it('drops every element and attribute that runs, styles, hides, submits, overlays, aims at other elements or loads', () => {
    const shown = render(
      [
        '<p style="color: red" class="c" id="i" name="n" src="s" srcset="s" poster="p" background="b" action="a" onclick="alert(1)" onmouseover="alert(1)">text</p>',
        '<p bgcolor="red" color="red" face="serif" border="9" size="9" noshade hidden popover>text</p>',
        '<p for="i" popovertarget="i" popovertargetaction="show" commandfor="i" command="show-modal">text</p>',
        '<font color="red">font</font> <marquee>marquee</marquee> <center>center</center>',
        '<script>alert(1)</script>',
        '<style>p { color: red }</style>',
        '<form action="/x"><input name="i"></form>',
        '<input type="checkbox">',
        '<dialog open>d</dialog>',
        '<audio src="a.mp3"></audio>',
        '<track src="t.vtt">',
        '<video poster="p.png"><source src="v.mp4"></video>',
        '<picture><source srcset="p.png"></picture>',
        '<iframe src="https://a.example"></iframe>',
        '<object data="o.swf"></object>',
        '<embed src="e.swf">',
      ].join('\n\n'),
    )
    expect(
      shown.querySelectorAll(
        'script, style, form, dialog, audio, video, source, track, picture, input, iframe, object, embed, font, marquee, center',
      ),
    ).toHaveLength(0)
    const attributes = [...shown.querySelectorAll('*')].flatMap((e) => e.getAttributeNames())
    expect(attributes.filter((a) => a !== 'data-lines')).toEqual([])
    expect(shown.textContent).toContain('text')
    expect(shown.textContent).toContain('font marquee center')
  })

  it('moves every link target into the title', () => {
    const shown = render('[x](https://a.example)\n\n<map><area href="https://b.example"></map>\n')
    expect(shown.querySelectorAll('[href]')).toHaveLength(0)
    expect([...shown.querySelectorAll('[title]')].map((e) => e.getAttribute('title'))).toEqual([
      'https://a.example',
      'https://b.example',
    ])
  })

  it('shows an image as its alternative text, and an HTML image block keeps its lines', () => {
    const shown = render('![a picture](p.png)\n\n<img alt="logo" width="1">\n')
    expect(shown.querySelectorAll('img')).toHaveLength(0)
    expect([...shown.querySelectorAll('span')].map((s) => s.textContent)).toEqual([
      'a picture',
      'logo',
    ])
    expect(lines(shown, 'span')).toEqual([null, '3 3'])
  })

  it('opens every collapsed section', () => {
    expect(
      render('<details>\n<summary>s</summary>\n\nbody\n\n</details>\n').querySelector('details')
        ?.open,
    ).toBe(true)
  })

  it('keeps an element without lines with the block before it', () => {
    const blocks = previewSide('<div>a</div><span>b</span>\n\nc\n').blocks
    expect(blocks.map((b) => b.nodes.some((n) => n.nodeName === 'SPAN'))).toEqual([true, false])
  })
})
