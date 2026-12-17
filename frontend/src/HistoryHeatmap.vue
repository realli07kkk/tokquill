<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import {
  note,
  number,
  tokens,
  value,
  type HeatmapCell,
  type HeatmapGrid,
  type Summary,
} from './data'

const props = defineProps<{
  grid: HeatmapGrid
  summary: Summary
}>()
const emit = defineEmits<{
  drillDay: [date: string]
}>()

const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const activeDaysText = computed(() => number(String(props.grid.activeDays)))
const totalTokensText = computed(() => tokens(value(props.summary)))
const totalExactTip = computed(() => exactTip(value(props.summary)))
const compactHeatmap = computed(() => props.grid.weeks.length < 20)

// 预计算每个热力格子的无障碍描述，避免鼠标移动时重复执行 BigInt 格式化。
const cellLabels = computed(() => {
  const map = new Map<string, string>()
  for (const week of props.grid.weeks) {
    for (const cell of week) {
      if (cell.outOfRange) continue
      if (!cell.bucket) {
        map.set(cell.date, cell.date + ' 无事件')
        continue
      }
      const parts = [
        '总 Token ' + tokens(value(cell.bucket)),
        note(cell.bucket),
        number(cell.bucket.event_count) + ' 次请求',
      ].filter(Boolean)
      map.set(cell.date, cell.date + ' ' + parts.join('，'))
    }
  }
  return map
})

type HoveredDetail =
  | { date: string; hasBucket: false }
  | {
      date: string
      hasBucket: true
      events: string
      inputTotal: string
      output: string
      total: string
      note: string
    }

const heatCard = ref<HTMLElement>()
const heatScroll = ref<HTMLElement>()
const weeksEl = ref<HTMLElement>()
const hovered = shallowRef<HeatmapCell>()
const tipLeft = ref(12)
const tipTop = ref(10)
const alignLeft = ref(false)
const tipBelow = ref(false)
const tipTracking = ref(false)

let activeEl: HTMLElement | null = null
let needScrollEnd = false
type GridMetrics = {
  cardLeft: number
  cardTop: number
  cardWidth: number
  originLeft: number
  originTop: number
  colStep: number
  rowStep: number
  cellW: number
  cellH: number
}
let metrics: GridMetrics | null = null

const detailCache = new Map<string, HoveredDetail>()
watch(
  () => props.grid,
  () => {
    detailCache.clear()
    metrics = null
    clearTip()
    needScrollEnd = true
  },
)

const hoveredDetail = computed<HoveredDetail | undefined>(() => {
  const cell = hovered.value
  if (!cell) return undefined
  const hit = detailCache.get(cell.date)
  if (hit) return hit
  const out: HoveredDetail = !cell.bucket
    ? { date: cell.date, hasBucket: false }
    : {
        date: cell.date,
        hasBucket: true,
        events: number(cell.bucket.event_count),
        inputTotal: tokens(value(cell.bucket, 'input_total')),
        output: tokens(value(cell.bucket, 'output')),
        total: tokens(value(cell.bucket)),
        note: note(cell.bucket),
      }
  detailCache.set(cell.date, out)
  return out
})

watch(
  [heatScroll, () => props.grid],
  ([el]) => {
    if (el) {
      el.scrollLeft = el.scrollWidth
      needScrollEnd = false
      metrics = null
    }
  },
  { flush: 'post' },
)

// 进入网格时一次性测量单元格步距，后续 370+ 格悬停全部纯算术定位，零强制重排。
function measureGrid(): GridMetrics | null {
  const card = heatCard.value
  const weeks = weeksEl.value
  if (!card || !weeks) return null
  const firstWeek = weeks.firstElementChild
  const c00 = firstWeek?.firstElementChild as HTMLElement | null
  if (!c00) return null
  const cardRect = card.getBoundingClientRect()
  const r00 = c00.getBoundingClientRect()
  const c10 = firstWeek?.nextElementSibling?.firstElementChild as HTMLElement | null
  const c01 = firstWeek?.children[1] as HTMLElement | null
  const colStep = c10 ? c10.getBoundingClientRect().left - r00.left : r00.width
  const rowStep = c01 ? c01.getBoundingClientRect().top - r00.top : r00.height
  metrics = {
    cardLeft: cardRect.left,
    cardTop: cardRect.top,
    cardWidth: cardRect.width,
    originLeft: r00.left - cardRect.left,
    originTop: r00.top - cardRect.top,
    colStep,
    rowStep,
    cellW: r00.width,
    cellH: r00.height,
  }
  return metrics
}

function setActiveEl(next: HTMLElement | null) {
  if (activeEl === next) return
  activeEl?.classList.remove('active')
  activeEl = next
  activeEl?.classList.add('active')
}

function inspectCoords(el: HTMLElement, w: number, d: number, cell: HeatmapCell, forceMeasure = false) {
  if (cell.outOfRange) return
  if (forceMeasure) metrics = null
  const m = metrics ?? measureGrid()
  if (!m) return
  const cellLeft = m.originLeft + w * m.colStep
  const cellTop = m.originTop + d * m.rowStep
  const anchorX = cellLeft + m.cellW / 2
  const below = cellTop < 116
  const leftSide = anchorX > m.cardWidth / 2
  const tipWidth = Math.min(256, Math.max(0, m.cardWidth - 24))
  const rawX = leftSide ? anchorX - tipWidth - 14 : anchorX + 14
  const maxX = Math.max(12, m.cardWidth - tipWidth - 12)
  const wasOpen = hovered.value != null
  tipTracking.value = wasOpen && hovered.value?.date !== cell.date
  tipLeft.value = Math.min(maxX, Math.max(12, rawX))
  tipBelow.value = below
  tipTop.value = below ? cellTop + m.cellH + 10 : Math.max(10, cellTop - 10)
  alignLeft.value = leftSide
  setActiveEl(el)
  hovered.value = cell
}

function cellFromEvent(event: Event) {
  const el = (event.target as Element | null)?.closest<HTMLElement>('button.cell')
  if (!el) return null
  const wAttr = el.dataset.w
  const dAttr = el.dataset.d
  if (wAttr == null || dAttr == null) return null
  const w = Number(wAttr)
  const d = Number(dAttr)
  const cell = props.grid.weeks[w]?.[d]
  if (!cell || cell.outOfRange) return null
  return { el, w, d, cell }
}

function onWeeksOver(event: MouseEvent) {
  const hit = cellFromEvent(event)
  if (!hit) return
  if (hovered.value?.date === hit.cell.date) return
  inspectCoords(hit.el, hit.w, hit.d, hit.cell)
}

function onWeeksFocusIn(event: FocusEvent) {
  const hit = cellFromEvent(event)
  if (!hit) return
  inspectCoords(hit.el, hit.w, hit.d, hit.cell, true)
}

function onWeeksClick(event: MouseEvent) {
  const hit = cellFromEvent(event)
  if (hit && hit.cell.bucket) emit('drillDay', hit.cell.date)
}

function clearTip() {
  setActiveEl(null)
  hovered.value = undefined
  tipTracking.value = false
}

function onScroll() {
  metrics = null
  if (hovered.value) clearTip()
}

const resize = new ResizeObserver(() => {
  metrics = null
  clearTip()
})
onMounted(() => {
  if (heatCard.value) {
    resize.observe(heatCard.value)
  }
})
onActivated(() => {
  metrics = null
  if (needScrollEnd && heatScroll.value) {
    heatScroll.value.scrollLeft = heatScroll.value.scrollWidth
    needScrollEnd = false
  }
})
onDeactivated(() => {
  clearTip()
  metrics = null
})
onUnmounted(() => resize.disconnect())
</script>

<template>
  <section ref="heatCard" class="card heatmap-card" aria-label="用量热力图">
    <div class="section-head">
      <div class="section-title">
        <h2>用量热力图</h2>
        <span class="pill">活跃 {{ activeDaysText }} 天</span>
        <span class="pill" :title="totalExactTip">
          累计 {{ totalTokensText }}
        </span>
      </div>
      <div class="heat-legend" aria-hidden="true">
        <span>少</span>
        <i class="cell level-0"></i>
        <i class="cell level-1"></i>
        <i class="cell level-2"></i>
        <i class="cell level-3"></i>
        <i class="cell level-4"></i>
        <span>多</span>
      </div>
    </div>
    <p v-if="grid.clipped" class="clip-hint">
      热力图展示最近 1 年（{{ grid.windowStart }} – {{ grid.windowEnd }}），极值与下方统计覆盖所选全部范围。
    </p>
    <div class="heatmap-wrap" :class="{ wide: compactHeatmap }">
      <div class="weekdays" aria-hidden="true">
        <span>一</span>
        <span></span>
        <span>三</span>
        <span></span>
        <span>五</span>
        <span></span>
        <span></span>
      </div>
      <div
        ref="heatScroll"
        class="heat-scroll"
        @mouseenter="measureGrid"
        @mouseleave="clearTip"
        @scroll.passive="onScroll"
      >
        <div class="heat-board" :style="{ '--weeks': grid.weeks.length }">
          <div class="months" aria-hidden="true">
            <span
              v-for="m in grid.months"
              :key="m.week"
              :style="{ gridColumnStart: m.week + 1 }"
            >{{ m.label }}</span>
          </div>
          <div
            ref="weeksEl"
            class="weeks"
            role="grid"
            aria-label="每日用量热力图"
            @mouseover="onWeeksOver"
            @focusin="onWeeksFocusIn"
            @focusout="clearTip"
            @click="onWeeksClick"
          >
            <div v-for="(week, wi) in grid.weeks" :key="wi" v-memo="[week]" class="week" role="row">
              <button
                v-for="(cell, di) in week"
                :key="cell.date"
                type="button"
                class="cell"
                :data-w="wi"
                :data-d="di"
                :class="[
                  'level-' + cell.level,
                  { out: cell.outOfRange, unknown: cell.unknown },
                ]"
                :disabled="cell.outOfRange"
                :tabindex="cell.outOfRange ? -1 : 0"
                :aria-label="cell.outOfRange ? undefined : cellLabels.get(cell.date)"
              ></button>
            </div>
          </div>
        </div>
      </div>
    </div>
    <div
      v-if="hoveredDetail"
      class="tip"
      :class="{ left: alignLeft, below: tipBelow, tracking: tipTracking }"
      aria-hidden="true"
      :style="{
        transform: `translate3d(${tipLeft}px, ${tipTop}px, 0)${tipBelow ? '' : ' translateY(-100%)'}`,
      }"
    >
      <strong>{{ hoveredDetail.date }}</strong>
      <template v-if="hoveredDetail.hasBucket">
        <div>事件数<b>{{ hoveredDetail.events }} 次</b></div>
        <div>输入合计<b>{{ hoveredDetail.inputTotal }}</b></div>
        <div>输出<b>{{ hoveredDetail.output }}</b></div>
        <div>
          总 Token<b>{{ hoveredDetail.total }}</b>
          <small v-if="hoveredDetail.note">{{ hoveredDetail.note }}</small>
        </div>
      </template>
      <div v-else>无事件</div>
    </div>
  </section>
</template>

<style scoped>
.heatmap-card {
  position: relative;
  padding: var(--space) var(--inset);
}
.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.section-title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.pill {
  font-size: var(--caption);
  color: var(--muted);
  background: var(--hover);
  border-radius: var(--pill);
  padding: 2px 9px;
}
.heat-legend {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: var(--caption);
  color: var(--muted);
}
.heat-legend .cell {
  width: 11px;
  height: 11px;
  pointer-events: none;
}
.clip-hint {
  margin-top: 6px;
  color: var(--muted);
}
.heatmap-wrap {
  --heat-gap: clamp(3px, 0.3vw, 5px);
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: stretch;
  gap: 8px;
  margin-top: 12px;
}
.weekdays {
  display: grid;
  grid-template-rows: repeat(7, 1fr);
  align-items: center;
  gap: var(--heat-gap);
  padding: 20px 0 2px;
  font-size: 0.6875rem;
  line-height: 1;
  color: var(--tertiary);
  flex: none;
}
.heat-scroll {
  min-width: 0;
  overflow-x: auto;
  overflow-y: hidden;
  padding-bottom: 2px;
}
.heat-board {
  width: 100%;
  min-width: calc(var(--weeks) * 11px);
}
.months {
  display: grid;
  grid-template-columns: repeat(var(--weeks), minmax(8px, 1fr));
  gap: var(--heat-gap);
  height: 14px;
  margin-bottom: 6px;
  font-size: 0.6875rem;
  line-height: 14px;
  color: var(--tertiary);
  white-space: nowrap;
}
.weeks {
  display: grid;
  grid-template-columns: repeat(var(--weeks), minmax(8px, 1fr));
  gap: var(--heat-gap);
  width: 100%;
}
.week {
  display: grid;
  grid-template-rows: repeat(7, 1fr);
  gap: var(--heat-gap);
  min-width: 0;
}
.cell {
  width: 100%;
  height: auto;
  aspect-ratio: 1;
  max-height: 24px;
  min-width: 8px;
  min-height: 8px;
  padding: 0;
  border: 0;
  border-radius: 3px;
  background: var(--heat-0);
  transition: none;
}
.heatmap-wrap.wide .cell {
  aspect-ratio: auto;
  height: 20px;
  border-radius: 5px;
}
.cell.level-0 { background: var(--heat-0); }
.cell.level-1 { background: var(--heat-1); }
.cell.level-2 { background: var(--heat-2); }
.cell.level-3 { background: var(--heat-3); }
.cell.level-4 { background: var(--heat-4); }
.cell.unknown {
  background: repeating-linear-gradient(135deg, var(--heat-0) 0 3px, var(--heat-2) 3px 5px);
}
.cell.out {
  visibility: hidden;
  pointer-events: none;
}
button.cell:enabled:hover,
button.cell.active {
  outline: 1.5px solid var(--accent);
  outline-offset: 1px;
}
.tip {
  --width: min(256px, 100% - 24px);
  position: absolute;
  top: 0;
  left: 0;
  width: var(--width);
  padding: 10px 12px;
  color: var(--text);
  border: 1px solid var(--edge);
  background: var(--glass);
  -webkit-backdrop-filter: blur(12px);
  backdrop-filter: blur(12px);
  box-shadow: var(--float-shadow);
  border-radius: 12px;
  font-size: var(--caption);
  pointer-events: none;
  contain: layout style paint;
  will-change: transform;
  z-index: 5;
}
.tip.tracking {
  transition: transform 85ms var(--ease-apple);
}
.tip div {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 6px;
  margin-top: 3px;
  color: var(--muted);
}
.tip b {
  color: var(--text);
  font-weight: 500;
}
.tip div:last-child b {
  font-weight: 650;
}
.tip small {
  text-align: right;
  width: 100%;
  font-size: inherit;
  color: var(--amber);
}
</style>
