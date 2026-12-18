<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, useId } from 'vue'
import { bigEvents, bigVal, normBig, smoothPath, type ChartSlot } from '../chart'
import { number, tokensCompact, type Bucket } from '../data'
import { estimateTextWidth, pickTickIndices } from './chartUi'

const props = defineProps<{
  slots: ChartSlot[]
  rows: Bucket[]
  hourly: boolean
  activeIndex?: number
  tabStop: number
  locked?: boolean
}>()

const emit = defineEmits<{
  inspect: [payload: { index: number; anchorX?: number; type: 'hover' | 'focus' }]
  leave: []
  blur: []
  move: [payload: { event: KeyboardEvent; index: number }]
}>()

const uid = useId()
const ridgeW = 540
const ridgeH = 34

interface LaneSpec {
  key: 'total' | 'input' | 'cache_read' | 'output' | 'events'
  label: string
  rgb: string
}

const laneSpecs: readonly LaneSpec[] = [
  { key: 'total', label: '总 Token', rgb: '0, 113, 227' },
  { key: 'input', label: '普通输入', rgb: '56, 189, 248' },
  { key: 'cache_read', label: '缓存读取', rgb: '43, 174, 163' },
  { key: 'output', label: '输出', rgb: '139, 124, 232' },
  { key: 'events', label: '请求数', rgb: '224, 139, 32' },
]

const matrix = computed(() => {
  const count = Math.max(1, props.slots.length)
  let maxTot = 0n
  for (const s of props.slots) {
    const t = bigVal(s.bucket, 'total') ?? 0n
    if (t > maxTot) maxTot = t
  }
  const ridgePts = props.slots.map((s, i): [number, number] => [
    ((i + 0.5) / count) * ridgeW,
    ridgeH - 3 - normBig(bigVal(s.bucket, 'total'), maxTot > 0n ? maxTot : 1n) * (ridgeH - 8),
  ])
  const ridgeLine = props.slots.length > 1 ? smoothPath(ridgePts, ridgeH - 2, 3) : ''
  const ridgeArea =
    props.slots.length > 1
      ? `${ridgeLine} L${ridgePts[ridgePts.length - 1][0].toFixed(1)},${ridgeH} L${ridgePts[0][0].toFixed(1)},${ridgeH} Z`
      : ''

  const lanes = laneSpecs.map((spec) => {
    let maxV = 0n
    let peakI = -1
    let sumV = 0n
    let hasKnown = false
    const vals = props.slots.map((s, i) => {
      const v = spec.key === 'events' ? bigEvents(s.bucket) : bigVal(s.bucket, spec.key)
      if (v != null) {
        hasKnown = true
        sumV += v
        if (v > maxV) {
          maxV = v
          peakI = i
        }
      }
      return v
    })

    const cells = vals.map((v, i) => {
      const unknown = spec.key !== 'events' && Boolean(props.slots[i].bucket && v == null)
      const positive = v != null && v > 0n
      const intensity = positive && maxV > 0n ? Math.pow(normBig(v, maxV), 0.68) : 0
      return {
        i,
        key: props.slots[i].key,
        title: props.slots[i].title,
        unknown,
        isPeak: positive && i === peakI,
        bg: positive ? `rgba(${spec.rgb}, ${(0.16 + intensity * 0.82).toFixed(2)})` : undefined,
      }
    })

    const sumText = !hasKnown
      ? '—'
      : spec.key === 'events'
        ? number(String(sumV))
        : tokensCompact(String(sumV))

    return { ...spec, cells, sumText }
  })

  const cellsW = Math.max(60, (wrapWidth.value || 680) - 146)
  const tickW = Math.max(1, ...props.slots.map((s) => estimateTextWidth(s.label, 12)))
  const tickSet = new Set(pickTickIndices(count, cellsW, tickW, props.hourly, 10))
  const ticks = props.slots.map((s, i) => ({
    i,
    label: tickSet.has(i) ? s.label : '',
  }))

  return { count, ridgePts, ridgeLine, ridgeArea, lanes, ticks }
})

const wrapEl = ref<HTMLElement>()
const wrapWidth = ref(0)
let cellsRect: DOMRect | null = null
function syncWrapWidth() {
  const width = Math.round(wrapEl.value?.getBoundingClientRect().width ?? 0)
  if (width > 0 && width !== wrapWidth.value) wrapWidth.value = width
}
const wrapResize = new ResizeObserver((entries) => {
  cellsRect = null
  const width = Math.round(entries[0]?.contentRect.width ?? 0)
  if (width > 0 && width !== wrapWidth.value) wrapWidth.value = width
})
onMounted(() => {
  if (wrapEl.value) {
    syncWrapWidth()
    wrapResize.observe(wrapEl.value)
  }
})
onActivated(() => {
  cellsRect = null
  syncWrapWidth()
})
onDeactivated(() => {
  cellsRect = null
})
onUnmounted(() => wrapResize.disconnect())

function refreshCellsRect() {
  const firstTrack = wrapEl.value?.querySelector<HTMLElement>('.cells')
  cellsRect = firstTrack?.getBoundingClientRect() ?? null
}

function anchorXFor(index: number): number | undefined {
  const rect = cellsRect ?? wrapEl.value?.querySelector<HTMLElement>('.cells')?.getBoundingClientRect() ?? null
  if (!rect) return undefined
  cellsRect = rect
  return rect.left + ((index + 0.5) / matrix.value.count) * rect.width
}

function onCellOver(event: MouseEvent) {
  if (props.locked) return
  const target = event.target as Element | null
  const raw = target?.getAttribute('data-i')
  if (raw == null) return
  const index = Number(raw)
  if (index === props.activeIndex) return
  emit('inspect', { index, anchorX: anchorXFor(index), type: 'hover' })
}

function onFocus(index: number) {
  cellsRect = null
  emit('inspect', { index, anchorX: anchorXFor(index), type: 'focus' })
}

function onKey(event: KeyboardEvent, index: number) {
  emit('move', { event, index })
}
</script>

<template>
  <div
    ref="wrapEl"
    class="matrix-wrap"
    :class="{ inspecting: activeIndex != null, locked }"
    role="group"
    :aria-label="hourly ? '分时五维热力矩阵，左右方向键切换时段' : '每日五维热力矩阵，左右方向键切换日期'"
    @mouseenter="refreshCellsRect"
    @mouseover="onCellOver"
    @mouseleave="emit('leave')"
  >
    <!-- 顶部总量轮廓 -->
    <div class="lane ridge-lane" aria-hidden="true">
      <div class="lane-label ridge-title">总量轮廓</div>
      <svg class="ridge-svg" :viewBox="`0 0 ${ridgeW} ${ridgeH}`" preserveAspectRatio="none">
        <defs>
          <linearGradient :id="`mx-ridge-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--focus)" stop-opacity="0.32" />
            <stop offset="100%" stop-color="var(--focus)" stop-opacity="0" />
          </linearGradient>
        </defs>
        <path v-if="matrix.ridgeArea" :d="matrix.ridgeArea" :fill="`url(#mx-ridge-${uid})`" />
        <path v-if="matrix.ridgeLine" :d="matrix.ridgeLine" fill="none" stroke="var(--focus)" stroke-width="1.8" />
        <circle
          v-show="activeIndex != null && matrix.ridgePts[activeIndex]"
          cx="0"
          cy="0"
          r="3.5"
          fill="var(--focus)"
          stroke="var(--surface)"
          stroke-width="1.6"
          :style="
            activeIndex != null && matrix.ridgePts[activeIndex]
              ? { transform: `translate(${matrix.ridgePts[activeIndex][0]}px, ${matrix.ridgePts[activeIndex][1]}px)` }
              : undefined
          "
        />
      </svg>
      <div class="lane-sum muted">合计</div>
    </div>

    <!-- 五条独立色阶泳道 -->
    <div v-for="(lane, li) in matrix.lanes" :key="lane.key" class="lane">
      <div class="lane-label">
        <i :style="{ background: `rgb(${lane.rgb})` }"></i>{{ lane.label }}
      </div>
      <div class="cells" :style="{ gridTemplateColumns: `repeat(${matrix.count}, minmax(0, 1fr))` }">
        <div
          v-for="cell in lane.cells"
          :key="cell.key"
          v-memo="[cell, activeIndex === cell.i, li === 0 && cell.i === tabStop, locked]"
          class="cell"
          :data-i="cell.i"
          :class="{
            peak: cell.isPeak,
            unknown: cell.unknown,
            active: activeIndex === cell.i,
            locked: locked && activeIndex === cell.i,
          }"
          :style="cell.bg ? { background: cell.bg, color: `rgb(${lane.rgb})` } : undefined"
          :role="li === 0 ? 'img' : undefined"
          :aria-label="li === 0 ? cell.title : undefined"
          :tabindex="li === 0 ? (cell.i === tabStop ? 0 : -1) : undefined"
          @focus="li === 0 && onFocus(cell.i)"
          @blur="li === 0 && emit('blur')"
          @keydown="li === 0 && onKey($event, cell.i)"
        ></div>
      </div>
      <div class="lane-sum">{{ lane.sumText }}</div>
    </div>

    <!-- 底部时间刻度 -->
    <div class="lane axis-lane" aria-hidden="true">
      <div></div>
      <div class="ticks" :style="{ gridTemplateColumns: `repeat(${matrix.count}, minmax(0, 1fr))` }">
        <span
          v-for="t in matrix.ticks"
          :key="t.i"
          :data-i="t.i"
          :class="{ active: activeIndex === t.i, locked: locked && activeIndex === t.i }"
        >
          {{ t.label }}
        </span>
      </div>
      <div></div>
    </div>
  </div>
</template>

<style scoped>
.matrix-wrap {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  flex: 1;
  min-height: clamp(134px, calc(34vh - 96px), 280px);
  gap: 5px;
  padding-top: 2px;
  contain: layout style;
}
.lane {
  display: grid;
  grid-template-columns: 68px minmax(0, 1fr) 62px;
  align-items: center;
  gap: 8px;
}
.lane-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 0.6875rem;
  color: var(--muted);
  white-space: nowrap;
}
.lane-label i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: none;
}
.ridge-title {
  color: var(--accent);
  font-weight: 500;
}
.ridge-svg {
  width: 100%;
  height: 30px;
  stroke-width: initial;
  overflow: visible;
}
.cells {
  display: grid;
  gap: 2.5px;
  align-items: center;
}
.cell {
  height: 20px;
  border-radius: 4px;
  background: var(--well);
  cursor: crosshair;
  transition: transform 90ms var(--ease-apple);
}
.cell.unknown {
  background: repeating-linear-gradient(135deg, var(--well) 0 3px, transparent 3px 6px);
  border: 1px dashed var(--quiet);
}
.cell.peak {
  box-shadow: 0 0 0 1.4px currentColor;
}
.cell.active {
  transform: scaleY(1.16);
  z-index: 1;
}
.cell.locked {
  box-shadow: 0 0 0 1.5px var(--focus);
}
.inspecting .cell:not(.active) {
  opacity: 0.38;
}
.cell:focus-visible {
  outline: 1.5px solid var(--focus);
  outline-offset: 1px;
}
.lane-sum {
  text-align: right;
  font-size: 0.6875rem;
  font-weight: 600;
  color: var(--text);
  white-space: nowrap;
}
.lane-sum.muted {
  color: var(--muted);
  font-weight: 500;
}
.ticks {
  display: grid;
  gap: 2.5px;
  font-size: 0.75rem;
  line-height: 1.25;
  color: var(--tertiary);
}
.ticks span {
  text-align: center;
  white-space: nowrap;
  overflow: visible;
}
.ticks span.active {
  color: var(--accent);
}
.ticks span.locked {
  font-weight: 650;
}
@media (max-height: 740px) {
  .matrix-wrap { gap: 2px; min-height: 0; max-height: 132px; padding-top: 0; }
  .ridge-lane { display: none; }
  .cell { height: 15px; }
}
</style>
