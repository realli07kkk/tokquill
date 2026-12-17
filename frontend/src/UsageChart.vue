<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  avgTokensPerEvent,
  buildChartSlots,
  cacheHitPercent,
  isSparseDaily,
  type ChartStyle,
} from './chart'
import { note, number, tokens, value, type Bucket } from './data'
import ButterflyChart from './charts/ButterflyChart.vue'
import MatrixChart from './charts/MatrixChart.vue'
import PulseChart from './charts/PulseChart.vue'
import SparkboardChart from './charts/SparkboardChart.vue'
import StreamChart from './charts/StreamChart.vue'

const props = defineProps<{
  rows: Bucket[]
  start: string
  end: string
  granularity: 'hour' | 'day'
  today: boolean
  chartStyle: ChartStyle
  embedded?: boolean
}>()

const archivedOnly = computed(
  () => props.granularity === 'hour' && props.rows.length > 0 && props.rows.every((r) => r.key == null),
)
const hasArchivedGap = computed(
  () =>
    props.granularity === 'hour' &&
    props.rows.some((r) => r.key == null) &&
    props.rows.some((r) => r.key != null),
)
const hourly = computed(() => props.granularity === 'hour' && !archivedOnly.value)
const sparse = computed(() => isSparseDaily(props.granularity, props.start, props.end))
const slots = computed(() =>
  buildChartSlots(props.rows, props.start, props.end, props.granularity, archivedOnly.value),
)
const scaledRows = computed(() =>
  hourly.value ? props.rows.filter((r) => r.key != null) : props.rows,
)
const partial = computed(() => scaledRows.value.some((b) => b.metrics.total.quality === 'Partial'))
const heading = computed(() => {
  if (props.granularity === 'hour') {
    if (archivedOnly.value) return '当日用量'
    return props.today ? '今日分时用量' : '分时用量'
  }
  return sparse.value ? '有记录的日期' : '每日用量'
})

const chart = ref<HTMLElement>()
const hover = ref<number>()
const focusIndex = ref(Math.max(0, slots.value.length - 1))
const tabStop = computed(() => Math.min(focusIndex.value, Math.max(0, slots.value.length - 1)))
const tipX = ref(12)
const alignLeft = ref(false)
const tipTracking = ref(false)
let chartBounds: DOMRect | null = null

watch(
  [() => props.start, () => props.end, () => props.granularity, () => props.chartStyle],
  () => {
    hover.value = undefined
    tipTracking.value = false
    focusIndex.value = Math.max(0, slots.value.length - 1)
  },
)

const tipRows = [
  { key: 'total', label: '总 Token', color: 'var(--focus)', bold: true },
  { key: 'cache_read', label: '缓存读取', color: 'var(--read-bar)', bold: false },
  { key: 'input', label: '普通输入', color: 'var(--input-bar)', bold: false },
  { key: 'cache_write', label: '缓存写入', color: 'var(--write-bar)', bold: false },
  { key: 'output', label: '输出', color: 'var(--output-light)', bold: false },
] as const

type TipView = {
  title: string
  hasBucket: boolean
  reqText: string
  rows: { key: string; label: string; color: string; bold: boolean; text: string; note: string }[]
  hitText: string
  avgText: string
}

// 按槽位懒缓存浮层文本，左右扫过图表时不重复执行 BigInt 与字符串格式化。
const tipCache = new Map<number, TipView>()
watch(slots, () => tipCache.clear())

const detailView = computed<TipView | undefined>(() => {
  const idx = hover.value
  if (idx == null || props.chartStyle === 'sparkboard') return undefined
  const hit = tipCache.get(idx)
  if (hit) return hit
  const slot = slots.value[idx]
  if (!slot) return undefined
  let view: TipView
  if (!slot.bucket) {
    view = { title: slot.title, hasBucket: false, reqText: '', rows: [], hitText: '—', avgText: '—' }
  } else {
    const b = slot.bucket
    const hr = cacheHitPercent(b)
    const avg = avgTokensPerEvent(b)
    view = {
      title: slot.title,
      hasBucket: true,
      reqText: number(b.event_count) + ' 次请求',
      rows: tipRows.map((m) => ({
        ...m,
        text: tokens(value(b, m.key)),
        note: note(b, m.key),
      })),
      hitText: hr == null ? '—' : hr.toFixed(1) + '%',
      avgText: avg == null ? '—' : tokens(String(avg)),
    }
  }
  tipCache.set(idx, view)
  return view
})

function refreshChartBounds() {
  chartBounds = chart.value?.getBoundingClientRect() ?? null
}

function positionTip(anchorClientX: number) {
  const bounds = chartBounds ?? chart.value?.getBoundingClientRect() ?? null
  if (!bounds) return
  chartBounds = bounds
  const anchorX = anchorClientX - bounds.left
  const leftSide = anchorX > bounds.width / 2
  const tipWidth = Math.min(268, Math.max(0, bounds.width - 24))
  const rawX = leftSide ? anchorX - tipWidth - 22 : anchorX + 22
  const maxX = Math.max(12, bounds.width - tipWidth - 12)
  alignLeft.value = leftSide
  tipX.value = Math.min(maxX, Math.max(12, rawX))
}

function handleInspect(payload: { index: number; anchorX?: number; type: 'hover' | 'focus' }) {
  if (payload.type === 'focus') focusIndex.value = payload.index
  if (props.chartStyle !== 'sparkboard' && payload.anchorX != null) {
    positionTip(payload.anchorX)
  }
  tipTracking.value = hover.value != null && hover.value !== payload.index
  hover.value = payload.index
}

function handleLeave() {
  hover.value = undefined
  tipTracking.value = false
}

function handleBlur() {
  hover.value = undefined
  tipTracking.value = false
}

function handleMove(payload: { event: KeyboardEvent; index: number }) {
  const { event, index } = payload
  const last = slots.value.length - 1
  if (last < 0) return
  const keys: Record<string, number> = {
    ArrowLeft: Math.max(0, index - 1),
    ArrowRight: Math.min(last, index + 1),
    Home: 0,
    End: last,
  }
  if (event.key === 'Escape') {
    hover.value = undefined
    tipTracking.value = false
  } else if (event.key in keys) {
    const nextIdx = keys[event.key]
    const current = event.currentTarget as Element
    const list = current.parentElement?.querySelectorAll<HTMLElement | SVGElement>('[tabindex]')
    const target = list?.[nextIdx]
    if (target) {
      focusIndex.value = nextIdx
      if (target === current) {
        const rect = target.getBoundingClientRect()
        handleInspect({ index: nextIdx, anchorX: rect.left + rect.width / 2, type: 'focus' })
      } else {
        target.focus({ preventScroll: true })
      }
    }
  } else return
  event.preventDefault()
}

let lastChartWidth = 0
const resize = new ResizeObserver((entries) => {
  const width = Math.round(entries[0]?.contentRect.width ?? 0)
  chartBounds = null
  if (width !== lastChartWidth) {
    lastChartWidth = width
    hover.value = undefined
    tipTracking.value = false
  }
})
onMounted(() => {
  if (chart.value) {
    chartBounds = chart.value.getBoundingClientRect()
    lastChartWidth = Math.round(chartBounds.width)
    resize.observe(chart.value)
  }
})
onActivated(() => {
  chartBounds = null
})
onDeactivated(() => {
  hover.value = undefined
  tipTracking.value = false
  chartBounds = null
})
onUnmounted(() => resize.disconnect())
</script>

<template>
  <div
    class="chart"
    :class="embedded ? 'embedded' : 'card'"
    :data-chart-style="chartStyle"
    ref="chart"
    @mouseenter="refreshChartBounds"
  >
    <div class="chart-title">
      <h2>{{ heading }}</h2>
      <div class="legend">
        <span v-if="archivedOnly" class="note-pill">已归档 · 按日汇总</span>
        <span v-else-if="hasArchivedGap" class="note-pill">含已归档时段</span>
        <template v-if="chartStyle === 'pulse'">
          <span><i class="swatch-total"></i>Token 用量</span>
          <span><i class="line-req"></i>请求数</span>
        </template>
        <template v-else-if="chartStyle === 'butterfly'">
          <span><i class="swatch-read"></i>缓存读</span>
          <span><i class="swatch-in"></i>普通输入</span>
          <span><i class="swatch-write"></i>缓存写</span>
          <span><i class="swatch-out"></i>输出(放大)</span>
        </template>
        <template v-else-if="chartStyle === 'stream'">
          <span><i class="swatch-read"></i>缓存读</span>
          <span><i class="swatch-in"></i>普通输入</span>
          <span><i class="swatch-write"></i>输出</span>
        </template>
        <template v-else-if="chartStyle === 'matrix'">
          <span><i class="swatch-peak"></i>边框 = 维度峰值</span>
        </template>
        <template v-else>
          <span><i class="swatch-read"></i>基准 90%</span>
          <span><i class="line-req"></i>单次均耗</span>
        </template>
        <span v-if="partial"><i class="partial"></i>已知小计</span>
      </div>
    </div>

    <div v-if="!rows.length" class="blank">所选日期内没有事件</div>
    <template v-else>
      <PulseChart
        v-if="chartStyle === 'pulse'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="hover"
        :tab-stop="tabStop"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <ButterflyChart
        v-else-if="chartStyle === 'butterfly'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="hover"
        :tab-stop="tabStop"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <StreamChart
        v-else-if="chartStyle === 'stream'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="hover"
        :tab-stop="tabStop"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <MatrixChart
        v-else-if="chartStyle === 'matrix'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="hover"
        :tab-stop="tabStop"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <SparkboardChart
        v-else
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="hover"
        :tab-stop="tabStop"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
    </template>

    <div
      v-if="detailView"
      class="tip"
      :class="{ left: alignLeft, tracking: tipTracking }"
      aria-hidden="true"
      :style="{ '--tx': tipX + 'px' }"
    >
      <div class="tip-head">
        <strong>{{ detailView.title }}</strong>
        <span v-if="detailView.hasBucket" class="tip-req">{{ detailView.reqText }}</span>
      </div>
      <template v-if="detailView.hasBucket">
        <div v-for="m in detailView.rows" :key="m.key" class="tip-row" :class="{ bold: m.bold }">
          <span class="tip-lbl"><i :style="{ background: m.color }"></i>{{ m.label }}</span>
          <b>{{ m.text }}</b>
          <small v-if="m.note">{{ m.note }}</small>
        </div>
        <div class="tip-sep"></div>
        <div class="tip-row">
          <span class="tip-lbl">缓存命中率</span>
          <b>{{ detailView.hitText }}</b>
        </div>
        <div class="tip-row">
          <span class="tip-lbl">单次均耗</span>
          <b>{{ detailView.avgText }}</b>
        </div>
      </template>
      <div v-else class="tip-empty">无事件</div>
    </div>
  </div>
</template>

<style scoped>
.chart {
  position: relative;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: var(--space) var(--inset);
}
.chart.embedded {
  background: var(--surface);
  border: 1px solid var(--rule);
  border-radius: 12px;
  padding: 12px 14px;
}
.chart-title, .legend, .legend span {
  display: flex;
  align-items: center;
}
.chart-title {
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.legend {
  gap: 12px;
  color: var(--muted);
  font-size: var(--caption);
  flex-wrap: wrap;
}
.legend span {
  gap: 5px;
}
.legend i {
  width: 8px;
  height: 8px;
  border-radius: 2.5px;
  flex: none;
}
.swatch-total {
  background: linear-gradient(var(--input-light), var(--focus));
}
.swatch-read {
  background: var(--read-bar);
}
.swatch-in {
  background: var(--input-bar);
}
.swatch-write {
  background: var(--write-bar);
}
.swatch-out {
  background: var(--focus);
}
.swatch-peak {
  background: transparent;
  box-shadow: inset 0 0 0 1.5px var(--focus);
}
.legend i.line-req {
  width: 12px;
  height: 2.5px;
  border-radius: 2px;
  background: #e08b20;
}
.partial {
  background: repeating-linear-gradient(135deg, var(--highlight) 0 3px, var(--input-bar) 3px 5px);
  box-shadow: inset 0 0 0 1px var(--highlight);
}
.note-pill {
  background: var(--hover);
  border-radius: var(--pill);
  padding: 2px 8px;
}
.blank {
  flex: 1;
}
.tip {
  --width: min(268px, 100% - 24px);
  position: absolute;
  top: 52%;
  left: 0;
  z-index: 6;
  transform: translate3d(var(--tx), -50%, 0);
  width: var(--width);
  padding: 10px 12px;
  color: var(--text);
  border: 1px solid var(--edge);
  background: var(--glass);
  -webkit-backdrop-filter: blur(14px);
  backdrop-filter: blur(14px);
  box-shadow: var(--float-shadow);
  border-radius: 13px;
  font-size: var(--caption);
  pointer-events: none;
  contain: layout style paint;
  will-change: transform;
  animation: reveal 160ms var(--ease-apple);
}
.tip.tracking {
  transition: transform 90ms var(--ease-apple);
}
@keyframes reveal {
  from { transform: translate3d(var(--tx), -46%, 0) scale(0.97); opacity: 0; }
}
.tip-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-bottom: 5px;
  margin-bottom: 4px;
  border-bottom: 1px solid var(--rule);
}
.tip-req {
  font-size: 0.6875rem;
  color: var(--accent);
  background: var(--selection);
  padding: 1px 7px;
  border-radius: var(--pill);
  font-weight: 600;
  white-space: nowrap;
}
.tip-row {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 0 6px;
  margin-top: 3px;
  color: var(--muted);
}
.tip-lbl {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.tip-lbl i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: none;
}
.tip-row b {
  color: var(--text);
  font-weight: 500;
  overflow-wrap: anywhere;
}
.tip-row.bold b {
  font-weight: 650;
}
.tip-row small {
  text-align: right;
  width: 100%;
  font-size: 0.6875rem;
  color: var(--amber);
}
.tip-sep {
  height: 1px;
  background: var(--rule);
  margin: 5px 0 3px;
}
.tip-empty {
  color: var(--muted);
  margin-top: 4px;
}
@media (max-height: 740px) {
  .chart {
    padding-block: 10px;
    gap: 5px;
  }
  .tip {
    top: calc(50% + 8px);
    padding: 7px 10px;
  }
  .tip-row { margin-top: 2px; }
}
</style>
