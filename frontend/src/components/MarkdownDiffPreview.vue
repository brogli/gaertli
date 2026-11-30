<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, toRaw, watch } from 'vue'
import ContextMenu from 'openvue/contextmenu'
import { useI18n } from '@/i18n'
import { toCoreError } from '@/composables/useCoreCall'
import { errorNotice, useNotices } from '@/lib/notice'
import { previewSide } from '@/lib/markdownPreview'
import { drawDiagrams } from '@/lib/mermaidDiagrams'
import { isDark } from '@/theme/themes'
import { previewRows, type Row, type RowSide } from '@/lib/previewRows'
import { AppService } from '../../bindings/github.com/brogli/gaertli/internal/app'
import type { DiffFile } from '../../bindings/github.com/brogli/gaertli/internal/core'

// MarkdownDiffPreview shows file's markdown rendered, one row per stretch
// both versions show level, git's changed blocks marked. Built as plain DOM,
// which a template cannot hold.
const props = defineProps<{ file: DiffFile; sideBySide: boolean }>()

const { t } = useI18n()
const root = ref<HTMLElement | null>(null)

// Side by side, a row is two equal columns; unified, an unchanged row shows
// its new cell only. content-visibility lays out only rows near the view;
// the others count at their last height.
const ROW =
  'grid grid-cols-1 gap-x-6 in-[.side-by-side]:grid-cols-2 [content-visibility:auto] [contain-intrinsic-size:auto_5rem]'
const CELL = 'prose max-w-none min-w-0'
// Code blocks and quotes keep their own, wider padding.
const MARKED = ['border-l-4', '[&:not(pre,blockquote)]:pl-2']
const MARK = {
  old: [...MARKED, 'border-(--nb-diff-removed-marker)', 'bg-(--nb-diff-removed)'],
  new: [...MARKED, 'border-(--nb-diff-added-marker)', 'bg-(--nb-diff-added)'],
}

// changes are the rows holding a change and the new-side line each starts at;
// current is the one last stepped to, kept across reloads.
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
  // A row counts at the height of the row it replaces until it shows, which
  // keeps the view in place on a reload.
  const heights = [...(root.value?.children ?? [])].map((r) => r.getBoundingClientRect().height)
  const elements = rows.map((row, i) => rowElement(row, heights[i]))
  current = Math.min(current, changes.length - 1)
  root.value?.replaceChildren(...elements)
  if (root.value) void drawDiagrams(root.value)
}

function rowElement(row: Row, height?: number): HTMLElement {
  const marked = row.old.marked.length > 0 || row.new.marked.length > 0
  const element = div(ROW)
  if (height) element.style.containIntrinsicSize = `auto ${height}px`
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

// A new file mounts a new preview, which opens on its first change; a reload
// rebuilds in place. New rows settle their heights in their first frame,
// which moves an earlier scroll target.
let themeObserver: MutationObserver | undefined
onMounted(() => {
  build()
  requestAnimationFrame(() => stepChange(1))
  let dark = isDark()
  themeObserver = new MutationObserver(() => {
    const nowDark = isDark()
    if (nowDark === dark || !root.value) return
    dark = nowDark
    void drawDiagrams(root.value)
  })
  themeObserver.observe(document.documentElement, { attributeFilter: ['class'] })
})
onBeforeUnmount(() => themeObserver?.disconnect())
watch(() => props.file, build)

// A link's target sits in its title, the preview holding no href.
const linkTargetOf = ({ target }: MouseEvent) =>
  (target instanceof Element && target.closest('a')?.getAttribute('title')) || ''

// openLink opens a clicked web or mail link in the browser; the Go side
// refuses any other target too.
const notices = useNotices()
function openLink(event: MouseEvent): void {
  const target = linkTargetOf(event)
  if (/^(https?|mailto):/i.test(target))
    AppService.OpenURL(target).catch((e) => notices.show('openLink', errorNotice(toCoreError(e))))
}

const linkMenu = ref<InstanceType<typeof ContextMenu>>()
const menuTarget = ref('')
const linkMenuItems = [
  {
    label: t('diffWindow.copyLinkAddress'),
    command: () => void navigator.clipboard.writeText(menuTarget.value),
  },
]

function showLinkMenu(event: MouseEvent): void {
  menuTarget.value = linkTargetOf(event)
  if (menuTarget.value) linkMenu.value?.show(event)
}

defineExpose({ stepChange, changeLine })
</script>

<template>
  <div
    ref="root"
    data-test="markdown-preview"
    :class="sideBySide ? 'side-by-side' : 'unified'"
    class="flex flex-col gap-2 px-3 [&_a[title]]:cursor-pointer"
    @click="openLink"
    @contextmenu="showLinkMenu"
  ></div>
  <ContextMenu ref="linkMenu" :model="linkMenuItems" />
</template>
