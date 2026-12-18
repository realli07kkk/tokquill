<script setup lang="ts">
import {
  computed,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  onUnmounted,
  ref,
  shallowRef,
  watch,
} from 'vue'
import {
  note,
  number,
  tokens,
  tokensCompact,
  value,
  type HeatmapCell,
  type HeatmapGrid,
  type Summary,
} from './data'
import {
  heatCellState,
  isActiveDay,
  isRetainedDay,
  monthForWeek,
  monthTitle,
  retentionStart,
  utcDay,
  type HeatCellState,
} from './historyInsights'

const props = defineProps<{
  grid: HeatmapGrid
  summary: Summary
  selectedDate?: string | null
}>()
const emit = defineEmits<{
  drillDay: [date: string]
  drillMonth: [month: string]
  selectDay: [date: string | null]
}>()

const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const activeDaysText = computed(() => number(String(props.grid.activeDays)))
const totalTokensText = computed(() => tokens(value(props.summary)))
const totalExactTip = computed(() => exactTip(value(props.summary)))
const compactHeatmap = computed(() => props.grid.weeks.length < 20)

const todayUtc = ref(utcDay())
const retainedFrom = computed(() => retentionStart(todayUtc.value))

type MonthButton = { week: number; label: string; month: string; title: string }
const monthButtons = computed<MonthButton[]>(() => {
  const out: MonthButton[] = []
  for (const m of props.grid.months) {
    const month = monthForWeek(props.grid, m.week)
    if (month) out.push({ week: m.week, label: m.label, month, title: monthTitle(month) })
  }
  return out
})

type CellMeta = {
  state: HeatCellState
  archived: boolean
  retained: boolean
  label: string
}
// 预计算每个热力格子的状态与无障碍描述，避免鼠标移动时重复执行 BigInt 格式化。
const cellMeta = computed(() => {
  const map = new Map<string, CellMeta>()
  const today = todayUtc.value
  for (const week of props.grid.weeks) {
    for (const cell of week) {
      if (cell.outOfRange) continue
      const state = heatCellState(cell)
      const retained = isRetainedDay(cell.date, today)
      const archived = state !== 'empty' && !retained
      const parts: string[] = []
      if (state === 'empty') {
        parts.push('无事件')
      } else {
        const bucket = cell.bucket!
        const events = number(bucket.event_count)
        if (state === 'unknown') {
          parts.push('用量未知', events + ' 次请求')
        } else if (state === 'zero') {
          parts.push('零用量', events + ' 次请求')
        } else {
          parts.push('总 Token ' + tokens(value(bucket)))
          const quality = note(bucket)
          if (quality) parts.push(quality)
          parts.push(events + ' 次请求')
        }
        parts.push(archived ? '超过 UTC 30 天，仅保留日汇总' : '保留明细')
      }
      map.set(cell.date, {
        state,
        archived,
        retained,
        label: cell.date + ' ' + parts.join('，'),
      })
    }
  }
  return map
})

const cellIndex = computed(() => {
  const map = new Map<string, HeatmapCell>()
  for (const week of props.grid.weeks) {
    for (const cell of week) {
      if (!cell.outOfRange) map.set(cell.date, cell)
    }
  }
  return map
})

function cellClass(cell: HeatmapCell) {
  const meta = cellMeta.value.get(cell.date)
  return [
    'level-' + cell.level,
    {
      out: cell.outOfRange,
      unknown: cell.unknown,
      zero: meta?.state === 'zero',
      archived: meta?.archived === true,
    },
  ]
}

function cellHasData(cell: HeatmapCell) {
  return Boolean(cell.bucket && isActiveDay(cell.bucket))
}

type HoveredDetail = {
  date: string
  hasBucket: boolean
  state: HeatCellState
  archived: boolean
  retained: boolean
  events: string
  inputTotal: string
  output: string
  total: string
  totalExact: string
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
let selectedEl: HTMLElement | null = null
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
    const nextToday = utcDay()
    if (nextToday !== todayUtc.value) todayUtc.value = nextToday
    metrics = null
    clearTip()
    needScrollEnd = true
  },
)
watch(todayUtc, () => {
  detailCache.clear()
  metrics = null
  clearTip()
})

function buildDetail(cell: HeatmapCell): HoveredDetail {
  const state = heatCellState(cell)
  const retained = isRetainedDay(cell.date, todayUtc.value)
  const archived = state !== 'empty' && !retained
  if (!cell.bucket || state === 'empty') {
    return {
      date: cell.date,
      hasBucket: false,
      state,
      archived: false,
      retained,
      events: '',
      inputTotal: '',
      output: '',
      total: '',
      totalExact: '',
      note: '',
    }
  }
  return {
    date: cell.date,
    hasBucket: true,
    state,
    archived,
    retained,
    events: number(cell.bucket.event_count),
    inputTotal: tokensCompact(value(cell.bucket, 'input_total')),
    output: tokensCompact(value(cell.bucket, 'output')),
    total: tokens(value(cell.bucket)),
    totalExact: exactTip(value(cell.bucket)) ?? '',
    note: note(cell.bucket),
  }
}

function detailFor(cell: HeatmapCell) {
  const hit = detailCache.get(cell.date)
  if (hit) return hit
  const out = buildDetail(cell)
  detailCache.set(cell.date, out)
  return out
}

const hoveredDetail = computed<HoveredDetail | undefined>(() => {
  const cell = hovered.value
  if (!cell) return undefined
  return detailFor(cell)
})

const selectedCell = computed(() => {
  const date = props.selectedDate
  return date ? cellIndex.value.get(date) : undefined
})
const selectedDetail = computed<HoveredDetail | undefined>(() => {
  // 读取当日日期以在跨日或 KeepAlive 激活后刷新归档状态。
  void todayUtc.value
  const cell = selectedCell.value
  if (!cell || !cellHasData(cell)) return undefined
  return detailFor(cell)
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

function applySelection() {
  selectedEl?.classList.remove('selected')
  selectedEl?.removeAttribute('aria-current')
  selectedEl = null
  const date = props.selectedDate
  if (!date || !weeksEl.value) return
  const meta = cellMeta.value.get(date)
  if (!meta || meta.state === 'empty') return
  const el = weeksEl.value.querySelector<HTMLElement>(
    `button.cell:not(.out)[data-date="${date}"]`,
  )
  if (!el) return
  el.classList.add('selected')
  el.setAttribute('aria-current', 'date')
  selectedEl = el
}

function select(date: string | null) {
  const next = date ?? null
  if ((props.selectedDate ?? null) === next) return
  emit('selectDay', next)
}

function validateSelection() {
  const date = props.selectedDate
  if (!date) return
  const cell = cellIndex.value.get(date)
  if (!cell || !cellHasData(cell)) select(null)
}
watch([() => props.grid, () => props.selectedDate], validateSelection, { flush: 'post' })
watch([() => props.selectedDate, () => props.grid, retainedFrom], applySelection, {
  flush: 'post',
})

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
  if (cellHasData(hit.cell)) select(hit.cell.date)
  else if (props.selectedDate) select(null)
}

function onWeeksClick(event: MouseEvent) {
  const hit = cellFromEvent(event)
  if (!hit) return
  if (cellHasData(hit.cell)) select(hit.cell.date)
  else if (props.selectedDate) select(null)
}

function onWeeksDblClick(event: MouseEvent) {
  const hit = cellFromEvent(event)
  if (!hit || !cellHasData(hit.cell)) return
  select(hit.cell.date)
  emit('drillDay', hit.cell.date)
}

function onWeeksKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    if (props.selectedDate) {
      event.preventDefault()
      select(null)
    }
    clearTip()
    return
  }
  if (event.key !== 'Enter') return
  const hit = cellFromEvent(event)
  if (!hit || !cellHasData(hit.cell)) return
  event.preventDefault()
  select(hit.cell.date)
  emit('drillDay', hit.cell.date)
}

function clearSelection() {
  select(null)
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

let lastWidth = 0
const resize = new ResizeObserver((entries) => {
  const width = entries[0]?.contentRect.width ?? 0
  if (lastWidth && width === lastWidth) return
  lastWidth = width
  metrics = null
  clearTip()
})
onMounted(() => {
  lastWidth = 0
  if (heatCard.value) resize.observe(heatCard.value)
  applySelection()
})
onActivated(() => {
  metrics = null
  if (heatCard.value) {
    resize.disconnect()
    resize.observe(heatCard.value)
  }
  const nextToday = utcDay()
  if (nextToday !== todayUtc.value) todayUtc.value = nextToday
  validateSelection()
  if (needScrollEnd && heatScroll.value) {
    heatScroll.value.scrollLeft = heatScroll.value.scrollWidth
    needScrollEnd = false
  }
  applySelection()
  void nextTick(applySelection)
})
onDeactivated(() => {
  clearTip()
  metrics = null
  resize.disconnect()
})
onUnmounted(() => {
  resize.disconnect()
  activeEl = null
  selectedEl = null
})
</script>

<template>
  <section ref="heatCard" class="card heatmap-card" aria-label="用量热力图">
    <div class="section-head">
      <div class="section-title">
        <h2>用量热力图</h2>
        <span class="pill">活跃 {{ activeDaysText }} 天</span>
        <span class="pill" :title="totalExactTip">累计 {{ totalTokensText }}</span>
      </div>
      <div class="heat-legend" aria-hidden="true">
        <span>少</span>
        <i class="cell level-0"></i>
        <i class="cell level-1"></i>
        <i class="cell level-2"></i>
        <i class="cell level-3"></i>
        <i class="cell level-4"></i>
        <span>多</span>
        <span class="legend-gap"></span>
        <i class="cell unknown"></i>
        <span>未知</span>
        <i class="cell zero"></i>
        <span>零用量</span>
        <i class="cell level-2 archived"></i>
        <span>已归档</span>
      </div>
    </div>
    <p v-if="grid.clipped" class="clip-hint">
      热力图展示最近 1 年（{{ grid.windowStart }} – {{ grid.windowEnd }}），极值与下方统计覆盖所选全部范围。
    </p>
    <p class="retention-hint">
      UTC 30 天内保留明细，更早仅保留日汇总；底色为无事件，斜纹为用量未知，空心为零用量，角标为已归档。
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
          <div class="months">
            <button
              v-for="m in monthButtons"
              :key="m.week"
              type="button"
              class="month"
              :style="{ gridColumnStart: m.week + 1 }"
              :title="m.title + ' · 查看月总览'"
              :aria-label="m.label + ' · 查看 ' + m.title + ' 总览'"
              :data-month="m.month"
              @click="emit('drillMonth', m.month)"
            >{{ m.label }}</button>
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
            @dblclick="onWeeksDblClick"
            @keydown="onWeeksKeydown"
          >
            <div
              v-for="(week, wi) in grid.weeks"
              :key="wi"
              v-memo="[week, retainedFrom]"
              class="week"
              role="row"
            >
              <button
                v-for="(cell, di) in week"
                :key="cell.date"
                type="button"
                class="cell"
                :data-w="wi"
                :data-d="di"
                :data-date="cell.date"
                :data-state="cellMeta.get(cell.date)?.state"
                :class="cellClass(cell)"
                :disabled="cell.outOfRange"
                :tabindex="cell.outOfRange ? -1 : 0"
                :aria-label="cell.outOfRange ? undefined : cellMeta.get(cell.date)?.label"
              ></button>
            </div>
          </div>
        </div>
      </div>
    </div>
    <div v-if="selectedDetail" class="selection-bar" role="status">
      <span class="sel-dot" aria-hidden="true"></span>
      <strong>{{ selectedDetail.date }}</strong>
      <span class="sel-meta">
        {{
          selectedDetail.state === 'unknown'
            ? '用量未知'
            : selectedDetail.state === 'zero'
              ? '零用量'
              : '总量 ' + selectedDetail.total
        }}
      </span>
      <span class="sel-retention" :class="{ archived: selectedDetail.archived }">
        {{ selectedDetail.archived ? '超过 UTC 30 天 · 仅保留日汇总' : 'UTC 30 天内 · 保留明细' }}
      </span>
      <span class="sel-spacer"></span>
      <button
        type="button"
        class="link sel-open"
        :data-date="selectedDetail.date"
        @click="emit('drillDay', selectedDetail.date)"
      >
        查看 {{ selectedDetail.date }} {{ selectedDetail.archived ? '汇总' : '明细' }}
      </button>
      <button type="button" class="link sel-clear" @click="clearSelection">清除选择</button>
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
        <div>总量<b>{{ hoveredDetail.total }}</b></div>
        <small v-if="hoveredDetail.state === 'usage' && hoveredDetail.note" class="state-note">
          {{ hoveredDetail.note }}
        </small>
        <small v-else-if="hoveredDetail.state === 'zero'" class="state-note">
          零用量 · 无 Token 消耗
        </small>
        <small v-else-if="hoveredDetail.state === 'unknown'" class="state-note">用量未知</small>
        <small class="retention-note" :class="{ archived: hoveredDetail.archived }">
          {{
            hoveredDetail.archived
              ? '超过 UTC 30 天 · 仅保留日汇总'
              : 'UTC 30 天内 · 保留明细'
          }}
        </small>
        <div class="tip-hint">
          单击选中 · 双击或回车查看{{ hoveredDetail.archived ? '汇总' : '明细' }}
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
  min-width: 0;
}
.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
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
  flex-wrap: wrap;
  font-size: var(--caption);
  color: var(--muted);
}
.heat-legend .cell {
  display: inline-block;
  width: 11px;
  height: 11px;
  min-width: 0;
  min-height: 0;
  max-height: none;
  aspect-ratio: auto;
  border-radius: 3px;
  pointer-events: none;
}
.legend-gap {
  width: 6px;
}
.clip-hint {
  margin-top: 6px;
  color: var(--muted);
}
.retention-hint {
  margin-top: 4px;
  font-size: var(--caption);
  color: var(--tertiary);
  line-height: 1.4;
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
.months .month {
  display: block;
  justify-self: start;
  width: max-content;
  height: 14px;
  min-width: 0;
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  line-height: 14px;
  text-align: left;
  white-space: nowrap;
  overflow: visible;
  flex: initial;
}
.months .month:enabled:hover {
  background: transparent;
  color: var(--accent);
  text-decoration: underline;
}
.months .month:enabled:active {
  background: transparent;
  color: var(--accent);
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
  position: relative;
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
.cell.zero {
  background: var(--heat-0);
  box-shadow: inset 0 0 0 1px var(--tertiary);
}
.cell.archived::after {
  content: '';
  position: absolute;
  top: 1px;
  right: 1px;
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: var(--surface);
  box-shadow: 0 0 0 1px var(--surface);
  opacity: 0.9;
  pointer-events: none;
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
button.cell.selected {
  outline: 2px solid var(--text);
  outline-offset: 1px;
  z-index: 1;
}
button.cell.selected:hover,
button.cell.selected.active {
  outline-color: var(--text);
}
.selection-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 10px;
  padding: 7px 10px;
  border: 1px solid var(--edge);
  border-radius: 10px;
  background: var(--well);
  font-size: var(--caption);
  color: var(--muted);
}
.selection-bar strong {
  color: var(--text);
  font-weight: 600;
}
.sel-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent);
  flex: none;
}
.sel-meta {
  color: var(--text);
}
.sel-retention {
  color: var(--tertiary);
}
.sel-retention.archived {
  color: var(--amber);
}
.sel-spacer {
  flex: 1;
  min-width: 0;
}
.selection-bar button {
  height: auto;
  min-height: 22px;
  line-height: 1.3;
}
.sel-open {
  color: var(--accent);
  font-weight: 500;
}
.sel-clear {
  color: var(--muted);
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
@media (prefers-reduced-motion: no-preference) {
  .tip.tracking {
    transition: transform 85ms var(--ease-apple);
  }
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
.tip small {
  display: block;
  text-align: right;
  width: 100%;
  font-size: inherit;
  color: var(--amber);
}
.tip small.retention-note {
  text-align: left;
  color: var(--tertiary);
}
.tip small.retention-note.archived {
  color: var(--amber);
}
.tip .tip-hint {
  display: block;
  margin-top: 6px;
  padding-top: 4px;
  border-top: 1px solid var(--rule);
  color: var(--tertiary);
  font-size: 0.6875rem;
  line-height: 1.35;
}
@media (prefers-reduced-motion: no-preference) {
  .months .month {
    transition: color 120ms ease;
  }
  .selection-bar button {
    transition: color 120ms ease;
  }
}
@media (prefers-reduced-motion: reduce) {
  .tip.tracking,
  .months .month,
  .selection-bar button {
    transition: none;
  }
}
</style>
