<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, toRaw, watch } from 'vue'
import { useI18n } from '@/i18n'
import { previewSide } from '@/lib/markdownPreview'
import { drawDiagrams } from '@/lib/mermaidDiagrams'
import { previewRows, type Row, type RowSide } from '@/lib/previewRows'
import type { DiffFile } from '../../bindings/github.com/brogli/gaertli/internal/core'

// MarkdownDiffPreview shows file's markdown rendered, one row per stretch
// both versions show level, git's changed blocks marked. The sanitized
// nodes are moved into plain DOM, which a template cannot hold.
const props = defineProps<{ file: DiffFile; sideBySide: boolean }>()

const { t } = useI18n()
const root = ref<HTMLElement | null>(null)

// Side by side, a row is two equal columns, so the browser levels the
// sides; unified, an unchanged row shows its new cell only. The browser lays
// out only the rows near the view; the others count at their last height,
// or a paragraph's before they first show.
const ROW =
  'grid grid-cols-1 gap-x-6 in-[.side-by-side]:grid-cols-2 [content-visibility:auto] [contain-intrinsic-size:auto_5rem]'
const CELL = 'prose max-w-none min-w-0'
// Code blocks and quotes keep their own, wider padding.
const MARKED = ['border-l-4', '[&:not(pre,blockquote)]:pl-2']
const MARK = {
  old: [...MARKED, 'border-(--nb-diff-removed-marker)', 'bg-(--nb-diff-removed)'],
  new: [...MARKED, 'border-(--nb-diff-added-marker)', 'bg-(--nb-diff-added)'],
}

// changes are the rows holding a change and the new-side line each starts
// at, current the one last stepped to; a reload keeps it, within the new changes.
let changes: { element: HTMLElement; line: number }[] = []
let current = -1

function build(): void {
  // Plain objects: Vue would track every read of the hunks.
  const { oldContent, newContent, hunks } = toRaw(props.file)
  const rows = previewRows(
    previewSide(oldContent ?? ''),
    previewSide(newContent ?? ''),
    hunks ?? [],
  )
  changes = []
  // A row counts at the height of the row it replaces until it shows, so a
  // reload leaves the view where it was.
  const heights = [...(root.value?.children ?? [])].map((r) => r.getBoundingClientRect().height)
  const elements = rows.map(rowElement)
  current = Math.min(current, changes.length - 1)
  elements.forEach((e, i) => {
    if (heights[i]) e.style.containIntrinsicSize = `auto ${heights[i]}px`
  })
  root.value?.replaceChildren(...elements)
  if (root.value) void drawDiagrams(root.value)
}

function rowElement(row: Row): HTMLElement {
  const marked = row.old.marked.length > 0 || row.new.marked.length > 0
  const element = div(ROW)
  if (row.changeNotVisible) {
    const message = div('col-span-full text-tone-muted italic')
    message.textContent = t('diffWindow.changeNotVisible')
    element.append(message)
  }
  element.append(
    cell(row.old, MARK.old, marked ? CELL : `${CELL} in-[.unified]:hidden`),
    cell(row.new, MARK.new, CELL),
  )
  // A row of deletions only has no new line; it opens at the file's top.
  const line = (row.new.marked[0] ?? row.new.blocks[0])?.from ?? 0
  if (marked || row.changeNotVisible) changes.push({ element, line })
  return element
}

function cell(side: RowSide, mark: string[], classes: string): HTMLElement {
  const element = div(classes)
  element.append(...side.blocks.flatMap((b) => b.nodes))
  // A fence's lines sit on its <code>; the mark goes on the <pre> around it.
  for (const b of side.marked) (b.element.closest('pre') ?? b.element).classList.add(...mark)
  // A wide table scrolls in a box of its own and stays a table, which prose lays out.
  for (const table of element.querySelectorAll('table')) {
    const scroller = div('overflow-x-auto')
    table.replaceWith(scroller)
    scroller.append(table)
  }
  return element
}

function div(classes: string): HTMLElement {
  const element = document.createElement('div')
  element.className = classes
  return element
}

// stepChange scrolls the next or previous change to the middle, wrapping.
function stepChange(dir: 1 | -1): void {
  const n = changes.length
  if (n === 0) return
  current = current < 0 && dir < 0 ? n - 1 : (current + dir + n) % n
  changes[current]?.element.scrollIntoView({ block: 'center' })
}

// changeLine is the new-side line the current change, or the first, starts at.
const changeLine = (): number => (changes[current] ?? changes[0])?.line ?? 0

// A new file mounts a new preview, which opens on its first change; a
// reload rebuilds in place and keeps the scroll. The browser settles new
// rows' heights in their first frame, which moves a change scrolled to before.
onMounted(() => {
  build()
  requestAnimationFrame(() => stepChange(1))
  themeSwitch.observe(document.documentElement, { attributeFilter: ['class'] })
})
watch(() => props.file, build)

// A theme switch redraws the diagrams in the new theme, not the document.
const themeSwitch = new MutationObserver(() => {
  if (root.value) void drawDiagrams(root.value)
})
onBeforeUnmount(() => themeSwitch.disconnect())

defineExpose({ stepChange, changeLine })
</script>

<template>
  <div
    ref="root"
    data-test="markdown-preview"
    :class="sideBySide ? 'side-by-side' : 'unified'"
    class="flex flex-col gap-2 px-3"
  ></div>
</template>
