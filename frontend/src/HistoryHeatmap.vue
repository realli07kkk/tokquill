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
        } else if (state === 'zero' && !note(bucket)) {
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

const heatScroll = ref<HTMLElement>()
const weeksEl = ref<HTMLElement>()
const hovered = shallowRef<HeatmapCell>()
const cursor = ref<HTMLElement>()
let selectedEl: HTMLElement | null = null
let tabEl: HTMLElement | null = null
let needScrollEnd = false

const detailCache = new Map<string, HoveredDetail>()
watch(
  () => props.grid,
  () => {
    detailCache.clear()
    const nextToday = utcDay()
    if (nextToday !== todayUtc.value) todayUtc.value = nextToday
    clearTip()
    needScrollEnd = true
  },
)
watch(todayUtc, () => {
  detailCache.clear()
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

const detail = computed(() => hovered.value ? detailFor(hovered.value) : selectedDetail.value)

watch(
  [heatScroll, () => props.grid],
  ([el]) => {
    const date = props.selectedDate ?? props.grid.windowEnd
    if (tabEl) tabEl.tabIndex = -1
    tabEl = weeksEl.value?.querySelector<HTMLElement>('button:not(:disabled)[data-date="' + date + '"]')
      ?? weeksEl.value?.querySelector<HTMLElement>('button[data-date="' + props.grid.windowEnd + '"]') ?? null
    if (tabEl) tabEl.tabIndex = 0
    if (el) {
      el.scrollLeft = el.scrollWidth
      needScrollEnd = false
    }
  },
  { flush: 'post' },
)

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

// 游标和日期格共享网格的行列间距，滑动或缩放不必逐格读取布局。
function inspectCoords(w: number, d: number, cell: HeatmapCell) {
  if (hovered.value === cell) return
  cursor.value?.style.setProperty('--week', String(w))
  cursor.value?.style.setProperty('--day', String(d))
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
  inspectCoords(hit.w, hit.d, hit.cell)
}

function onWeeksFocusIn(event: FocusEvent) {
  const hit = cellFromEvent(event)
  if (!hit) return
  // 每次只移动一个 Tab 入口，不因焦点更新重新渲染整年格子。
  if (tabEl && tabEl !== hit.el) tabEl.tabIndex = -1
  tabEl = hit.el
  hit.el.tabIndex = 0
  inspectCoords(hit.w, hit.d, hit.cell)
  if (cellHasData(hit.cell)) select(hit.cell.date)
  else if (props.selectedDate) select(null)
}

function onWeeksClick(event: MouseEvent) {
  const hit = cellFromEvent(event)
  if (!hit) return
  if (document.activeElement !== hit.el) hit.el.focus({ preventScroll: true })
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
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing) return
  const hit = cellFromEvent(event)
  if (!hit) return
  const moves: Record<string, number> = { ArrowLeft: -7, ArrowRight: 7, ArrowUp: -1, ArrowDown: 1 }
  const offset = moves[event.key]
  if (offset || event.key === 'Home' || event.key === 'End') {
    event.preventDefault()
    const pos = hit.w * 7 + hit.d + (offset ?? 0)
    const date = event.key === 'Home' ? props.grid.windowStart
      : event.key === 'End' ? props.grid.windowEnd
      : props.grid.weeks[Math.floor(pos / 7)]?.[pos % 7]?.date
    if (date && cellIndex.value.has(date)) {
      weeksEl.value?.querySelector<HTMLElement>(`[data-date="${date}"]`)?.focus()
    }
    return
  }
  if (event.key !== 'Enter' || !cellHasData(hit.cell)) return
  event.preventDefault()
  select(hit.cell.date)
  emit('drillDay', hit.cell.date)
}

function clearSelection() {
  select(null)
}

function clearTip() {
  hovered.value = undefined
}

onMounted(applySelection)
onActivated(() => {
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
onDeactivated(clearTip)
onUnmounted(() => {
  selectedEl = null
  tabEl = null
})
</script>

<template>
  <section class="card heatmap-card" aria-label="用量热力图">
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
      <div ref="heatScroll" class="heat-scroll">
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
            @mouseleave="clearTip"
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
                tabindex="-1"
                :aria-label="cell.outOfRange ? undefined : cellMeta.get(cell.date)?.label"
              ></button>
            </div>
            <i ref="cursor" v-show="hovered" class="heat-cursor" aria-hidden="true"></i>
          </div>
        </div>
      </div>
    </div>
    <div class="selection-bar">
      <div v-if="detail" class="tip" aria-hidden="true">
        <strong>{{ detail.date }}</strong>
        <template v-if="detail.hasBucket">
          <b v-if="detail.state === 'unknown'">用量未知</b>
          <b v-else-if="detail.state === 'zero' && !detail.note">零用量</b>
          <b v-else :title="detail.totalExact">{{ detail.total }}</b>
          <span v-if="detail.state !== 'unknown' && detail.note" class="quality">{{ detail.note }}</span>
          <span>{{ detail.events }} 次请求</span>
          <span>输入合计 {{ detail.inputTotal }}</span>
          <span>输出 {{ detail.output }}</span>
          <span :class="{ quality: detail.archived }">{{ detail.archived ? '已归档 · 仅日汇总' : '保留明细' }}</span>
        </template>
        <span v-else>无事件</span>
      </div>
      <span v-else>悬停查看用量，单击选中日期，双击或回车查看明细或汇总</span>
      <div v-if="selectedDetail" class="sel-actions">
        <button
          type="button"
          class="link sel-open"
          :data-date="selectedDetail.date"
          @click="emit('drillDay', selectedDetail.date)"
        >查看 {{ selectedDetail.date }} {{ selectedDetail.archived ? '汇总' : '明细' }}</button>
        <button type="button" class="link sel-clear" @click="clearSelection">清除选择</button>
      </div>
      <span v-else class="key-hint">↑ ↓ 按天 · ← → 按周</span>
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
  padding: 2px;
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
  position: relative;
  display: grid;
  grid-template-columns: repeat(var(--weeks), minmax(8px, 1fr));
  gap: var(--heat-gap);
  width: 100%;
}
.week {
  /* 按日期格的实际高度排布，避免 WebKit 在缩放到高度上限时沿用旧行高。 */
  display: flex;
  flex-direction: column;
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
.heat-cursor {
  position: absolute;
  /* 从整张网格计算偏移，避免 WebKit 将游标自身宽高取整后再逐格累加。 */
  left: calc((100% + var(--heat-gap)) * var(--week) / var(--weeks));
  top: calc((100% + var(--heat-gap)) * var(--day) / 7);
  width: calc((100% + var(--heat-gap)) / var(--weeks) - var(--heat-gap));
  height: calc((100% + var(--heat-gap)) / 7 - var(--heat-gap));
  border-radius: 4px;
  outline: 1.5px solid var(--accent);
  outline-offset: 1px;
  pointer-events: none;
  transition: left 90ms var(--ease-apple), top 90ms var(--ease-apple);
}
button.cell.selected {
  box-shadow: inset 0 0 0 1px var(--surface);
  outline: 2px solid var(--text);
}
.selection-bar, .tip, .sel-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 3px 12px;
}
.selection-bar {
  margin-top: 10px;
  padding: 8px 12px;
  min-height: 44px;
  border-radius: 10px;
  background: var(--surface-tint);
  color: var(--muted);
  font-size: var(--caption);
  font-variant-numeric: tabular-nums;
}
.tip strong, .tip b { color: var(--text); font-weight: 600; }
.tip .quality { color: var(--amber); }
.sel-actions, .key-hint { margin-left: auto; }
.sel-actions button { min-height: 22px; height: auto; }
.sel-clear { color: var(--muted); }
@media (max-width: 1150px) {
  .selection-bar { min-height: 62px; }
}
</style>
