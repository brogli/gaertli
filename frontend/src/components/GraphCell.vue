<script setup lang="ts">
import { computed } from 'vue'
import {
  EdgeKind,
  type GraphEdge,
  type GraphRow,
} from '../../bindings/github.com/brogli/gaertli/internal/core'
import { useI18n } from '@/i18n'
import { laneColourClass } from '@/lib/laneColours'
import { highestLane } from '@/lib/graphLanes'

// GraphCell draws one row's GraphRow as an SVG strip `lanes` wide and
// `height` tall: a line per edge, the dot at the row's own lane on top of
// them, and a "+k" marker counting the lines hidden past Layout's cap.
// Lines end at the strip's top and bottom edges, where they meet the rows
// around it, except a line cut short: it ends in an arrow inside the strip.
// An arrow is a button carrying its line's other end in data-jump, for
// LogList's click and keys.
const props = defineProps<{ graph: GraphRow; lanes: number; height: number }>()
const { t } = useI18n()

const LANE_WIDTH = 14
const DOT_RADIUS = 4

type Point = [x: number, y: number]

const edges = computed(() => props.graph.edges ?? [])
const dot = computed<Point>(() => [x(props.graph.lane), props.height / 2])

function x(lane: number): number {
  return lane * LANE_WIDTH + LANE_WIDTH / 2
}

const arrows = computed(() => edges.value.filter((e) => e.target))

// arrowTip is where an arrow points: a quarter of the row from its top
// (`up`) or bottom (`down`).
function arrowTip(edge: GraphEdge): Point {
  const quarter = props.height / 4
  return [x(edge.lane), edge.kind === EdgeKind.UpEdge ? quarter : props.height - quarter]
}

// ends: `in` runs from its lane's top into the dot, `out` from the dot to
// its lane's bottom, `through` from its lane's top to its bottom, `down`
// from its lane's top to its arrow, `up` from its arrow into the dot.
function ends(edge: GraphEdge): [Point, Point] {
  const top: Point = [x(edge.lane), 0]
  const bottom: Point = [x(edge.lane), props.height]
  if (edge.kind === EdgeKind.InEdge) return [top, dot.value]
  if (edge.kind === EdgeKind.OutEdge) return [dot.value, bottom]
  if (edge.kind === EdgeKind.DownEdge) return [top, arrowTip(edge)]
  if (edge.kind === EdgeKind.UpEdge) return [arrowTip(edge), dot.value]
  return [top, bottom]
}

// arrowTitle says where clicking the arrow goes; an up arrow also says how
// many cut lines enter through it.
function arrowTitle(edge: GraphEdge): string {
  if (edge.kind !== EdgeKind.UpEdge) return t('logView.jumpToOtherEnd')
  const n = edge.lines ?? 1
  return t('logView.cutLinesComeIn', { n }, n)
}

// hitArea is the arrow's clickable part: the half of its lane its head is
// in, short of the dot.
function hitArea(edge: GraphEdge): { y: number; height: number } {
  const half = props.height / 2 - DOT_RADIUS
  return { y: edge.kind === EdgeKind.UpEdge ? 0 : props.height - half, height: half }
}

// arrowHead is a chevron at edge's arrow tip, pointing along its line.
function arrowHead(edge: GraphEdge): string {
  const [tx, ty] = arrowTip(edge)
  const back = edge.kind === EdgeKind.UpEdge ? 4 : -4
  return `M${tx - 4} ${ty + back} L${tx} ${ty} L${tx + 4} ${ty + back}`
}

// path is a cubic curve that leaves and arrives vertically; with both ends
// in one lane it is a straight line.
function path(edge: GraphEdge): string {
  const [[x1, y1], [x2, y2]] = ends(edge)
  const midY = (y1 + y2) / 2
  return `M${x1} ${y1} C${x1} ${midY} ${x2} ${midY} ${x2} ${y2}`
}
</script>

<template>
  <svg class="graph-cell flex-none" :width="lanes * LANE_WIDTH" :height="height">
    <path
      v-for="edge in edges"
      :key="`${edge.lane}-${edge.kind}`"
      :d="path(edge)"
      class="fill-none stroke-current stroke-2"
      :class="[edge.kind, laneColourClass(edge.colour)]"
    />
    <g
      v-for="edge in arrows"
      :key="`arrow-${edge.lane}-${edge.kind}`"
      :data-jump="edge.target"
      tabindex="0"
      role="button"
      :aria-label="arrowTitle(edge)"
      class="arrow group cursor-pointer outline-none"
      :class="laneColourClass(edge.colour)"
    >
      <title>{{ arrowTitle(edge) }}</title>
      <rect
        :x="edge.lane * LANE_WIDTH"
        :width="LANE_WIDTH"
        v-bind="hitArea(edge)"
        class="fill-transparent group-focus-visible:stroke-current"
      />
      <path :d="arrowHead(edge)" class="fill-none stroke-current stroke-2" />
    </g>
    <circle
      :cx="dot[0]"
      :cy="dot[1]"
      :r="DOT_RADIUS"
      class="fill-current"
      :class="laneColourClass(graph.colour)"
    />
    <text
      v-if="graph.overflow"
      :x="(highestLane(graph) + 1) * LANE_WIDTH"
      :y="height / 2 + 4"
      class="text-xs"
    >
      +{{ graph.overflow }}
    </text>
  </svg>
</template>
