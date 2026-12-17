<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { day, flexWeight, note, tokens, ratio, scale, series, value, type Bucket } from './data'

const props = defineProps<{ rows: Bucket[]; start: string; end: string; today: boolean }>()
const bars = computed(() => series(props.rows, props.start, props.end))
const axis = computed(() => scale(props.rows))
const ticks = computed(() => axis.value.ticks.filter((_, i) => i % 2 === 0))
const sparse = computed(() => day(89, props.start) < props.end)
const partial = computed(() => props.rows.some((b) => b.metrics.total.quality === 'Partial'))
const labelStep = computed(() => {
  const count = bars.value.length
  return count <= 7 ? 1 : Math.min(6, Math.ceil((count - 1) / 6))
})
const chart = ref<HTMLElement>()
const track = ref<HTMLElement>()
// 超宽日期范围从最近一天开始，仅在创建滚动区域时定位，不干扰后续查看。
const focusIndex = ref(Math.max(0, bars.value.length - 1))
const tabStop = computed(() => Math.min(focusIndex.value, bars.value.length - 1))
watch(
  track,
  (el) => {
    if (el) el.scrollLeft = el.scrollWidth
  },
  { flush: 'post' },
)
const hover = ref<number>()
const tipX = ref(12)
const alignLeft = ref(false)
let chartBounds: DOMRect | null = null
const detail = computed(() => hover.value == null ? undefined : bars.value[hover.value])
const totals = [
  { key: 'input_total', label: '输入合计' },
  { key: 'output', label: '输出' },
  { key: 'total', label: '总 Token' },
]
function describe(date: string, b?: Bucket) {
  if (!b) return date + ' 无事件'
  const values = totals.map(({ key, label }) =>
    [label, tokens(value(b, key)), note(b, key)].filter(Boolean).join(' '),
  )
  return date + ' ' + values.join('，')
}
function refreshBounds() {
  chartBounds = chart.value?.getBoundingClientRect() ?? null
}
function inspect(event: Event, index: number) {
  const slot = event.currentTarget as HTMLElement
  if (event.type === 'focus') focusIndex.value = index
  positionTip(slot)
  hover.value = index
}
function positionTip(slot: HTMLElement) {
  const rect = slot.getBoundingClientRect()
  const bounds = chartBounds ?? chart.value!.getBoundingClientRect()
  chartBounds = bounds
  const anchorX = rect.left + rect.width / 2 - bounds.left
  const leftSide = anchorX > bounds.width / 2
  const tipWidth = Math.min(282, Math.max(0, bounds.width - 24))
  const rawX = leftSide ? anchorX - tipWidth - 34 : anchorX + 34
  const maxX = Math.max(12, bounds.width - tipWidth - 12)
  alignLeft.value = leftSide
  tipX.value = Math.min(maxX, Math.max(12, rawX))
}
function clearPointer() {
  // 键盘切到边缘柱时也会触发滚动，详情跟随焦点保留。
  const viewport = track.value
  const focused = viewport?.querySelector<HTMLElement>('.slot:focus-visible')
  if (viewport && focused && hover.value !== undefined) {
    const rect = focused.getBoundingClientRect()
    const bounds = viewport.getBoundingClientRect()
    if (rect.right > bounds.left && rect.left < bounds.right) {
      positionTip(focused)
      hover.value = tabStop.value
      return
    }
  }
  hover.value = undefined
}
const resize = new ResizeObserver(() => {
  chartBounds = null
  clearPointer()
})
onMounted(() => {
  resize.observe(chart.value!)
  refreshBounds()
})
onUnmounted(() => resize.disconnect())
function move(event: KeyboardEvent, index: number) {
  const last = bars.value.length - 1
  const keys: Record<string, number> = {
    ArrowLeft: Math.max(0, index - 1),
    ArrowRight: Math.min(last, index + 1),
    Home: 0,
    End: last,
  }
  if (event.key === 'Escape') hover.value = undefined
  else if (event.key in keys) {
    const slot = event.currentTarget as HTMLElement
    const target = slot.parentElement!.children[keys[event.key]] as HTMLElement
    target.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    if (target === slot) inspect(event, index)
    else target.focus({ preventScroll: true })
  } else return
  event.preventDefault()
}
</script>

<template>
  <div class="card chart" ref="chart">
    <div class="chart-title">
      <h2>{{ today ? '近 7 天用量' : sparse ? '有记录的日期' : '每日用量' }}</h2>
      <div class="legend">
        <span><i class="incoming"></i>输入合计</span>
        <span><i class="outgoing"></i>输出</span>
        <span v-if="partial"><i class="partial"></i>已知小计</span>
      </div>
    </div>
    <div v-if="!rows.length" class="blank">所选日期内没有事件</div>
    <div v-else class="plot">
      <div class="axis" aria-hidden="true">
        <span v-for="tick in ticks" :key="tick.exact" :title="tick.exact">{{ tick.label }}</span>
      </div>
      <div
        ref="track"
        class="track"
        :style="{ '--plot-width': bars.length * 11 + 'px' }"
        @mouseenter="refreshBounds"
        @mouseleave="clearPointer"
        @scroll.passive="clearPointer"
      >
        <div class="grid" aria-hidden="true">
          <i v-for="tick in ticks" :key="tick.exact"></i>
        </div>
        <div
          class="bars"
          :class="{ inspecting: detail }"
          role="group"
          aria-label="每日用量，左右方向键切换日期"
        >
          <div
            v-for="({ date, bucket }, i) in bars"
            :key="date"
            v-memo="[bucket, axis, bars.length, i === tabStop, i === hover]"
            class="slot"
            :class="{ selected: i === hover }"
            role="img"
            :aria-label="describe(date, bucket)"
            :tabindex="i === tabStop ? 0 : -1"
            @mouseenter="inspect($event, i)"
            @focus="inspect($event, i)"
            @blur="hover = undefined"
            @keydown="move($event, i)"
          >
            <div
              v-if="value(bucket) != null"
              class="bar"
              :class="{ partial: bucket?.metrics.total.quality === 'Partial', zero: value(bucket) === '0' }"
              :style="{ height: ratio(value(bucket), axis.ceiling) + '%' }"
            >
              <template v-if="bucket?.metrics.total.quality === 'Complete'">
                <i
                  v-if="value(bucket, 'output') !== '0'"
                  class="outgoing"
                  :style="{ flexGrow: flexWeight(value(bucket, 'output'), value(bucket)) }"
                ></i>
                <i
                  v-if="value(bucket, 'input_total') !== '0'"
                  class="incoming"
                  :style="{ flexGrow: flexWeight(value(bucket, 'input_total'), value(bucket)) }"
                ></i>
              </template>
            </div>
            <span v-else-if="bucket" class="unknown">—</span>
            <span v-if="(bars.length - 1 - i) % labelStep === 0" class="date">
              {{ date.slice(5).replace('-', '/') }}
            </span>
          </div>
        </div>
      </div>
    </div>
    <div
      v-if="detail"
      class="tip"
      :class="{ left: alignLeft }"
      aria-hidden="true"
      :style="{ '--tx': tipX + 'px' }"
    >
      <strong>{{ detail.date }}</strong>
      <template v-if="detail.bucket">
        <div v-for="m in totals" :key="m.key">
          {{ m.label }}<b>{{ tokens(value(detail.bucket, m.key)) }}</b>
          <small v-if="note(detail.bucket, m.key)">{{ note(detail.bucket, m.key) }}</small>
        </div>
      </template>
      <div v-else>无事件</div>
    </div>
  </div>
</template>

<style scoped>
.chart {
  position: relative;
  min-width: 0;
  display: flex;
  flex-direction: column;
  padding: var(--space) var(--inset);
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
  gap: 16px;
  color: var(--muted);
  font-size: var(--caption);
}
.legend span {
  gap: 6px;
}
.legend i {
  width: 9px;
  height: 9px;
  border-radius: 3px;
}
.incoming {
  background: linear-gradient(var(--input-light), var(--input-bar));
}
.outgoing {
  background: linear-gradient(var(--output-light), var(--focus));
}
.partial {
  background: repeating-linear-gradient(135deg, var(--highlight) 0 3px, var(--input-bar) 3px 5px);
  box-shadow: inset 0 0 0 1px var(--highlight);
}
.plot {
  display: flex;
  flex: 1;
  min-height: clamp(120px, calc(36vh - 102px), 320px);
  margin-top: 8px;
  font-size: var(--caption);
  color: var(--tertiary);
}
.blank {
  flex: 1;
}
.axis, .grid {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  pointer-events: none;
}
.axis {
  align-items: flex-end;
  padding: 10px 12px 28px 0;
  line-height: 0;
}
.track {
  flex: 1;
  min-width: 0;
  position: relative;
  overflow-x: auto;
  overflow-y: hidden;
}
.grid, .bars {
  position: absolute;
  inset: 10px 0 28px;
  min-width: var(--plot-width);
}
.grid i {
  border-top: 1px solid var(--rule);
}
.bars {
  display: flex;
  padding-inline: 20px;
}
.slot {
  scroll-margin-inline: 20px;
  flex: 1;
  display: flex;
  justify-content: center;
  align-items: flex-end;
  position: relative;
  min-width: 0;
}
.slot.selected::before {
  content: '';
  position: absolute;
  inset: 0 auto 0 50%;
  width: 1px;
  background: var(--quiet);
}
.inspecting .slot:not(.selected) .bar {
  opacity: 0.35;
}
.selected .date, .selected .unknown {
  color: var(--accent);
  font-weight: 600;
}
.slot:focus-visible {
  outline-offset: -2px;
  outline-width: 1px;
  border-radius: var(--radius);
}
.bar {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: min(1.5px, 8%);
  width: 56%;
  max-width: 46px;
  min-height: 2px;
  border-radius: 5px 5px 1px 1px;
  overflow: hidden;
  transform-origin: bottom;
  animation: grow 260ms var(--ease-apple);
  transition: height 240ms var(--ease-apple), opacity 150ms ease, transform 200ms var(--ease-apple);
}
.bar i {
  flex-basis: 0;
  border-radius: 1px;
  transition: flex-grow 240ms var(--ease-apple);
}
@keyframes grow {
  from { transform: scaleY(0); }
}
@media (prefers-reduced-motion: no-preference) {
  .selected .bar {
    transform: scaleX(1.08);
  }
}
.zero:not(.partial) {
  background: var(--focus);
}
.unknown {
  color: var(--muted);
}
.date {
  position: absolute;
  bottom: -26px;
}
.tip {
  --width: min(282px, 100% - 24px);
  position: absolute;
  top: 50%;
  left: 0;
  transform: translate3d(var(--tx), -50%, 0);
  width: var(--width);
  padding: 12px 14px;
  color: var(--text);
  border: 1px solid var(--edge);
  background: var(--glass);
  -webkit-backdrop-filter: blur(12px);
  backdrop-filter: blur(12px);
  box-shadow: var(--float-shadow);
  border-radius: 14px;
  font-size: var(--caption);
  pointer-events: none;
  will-change: transform;
  animation: reveal 200ms var(--ease-apple);
}
@keyframes reveal {
  from { transform: translate3d(var(--tx), -46%, 0) scale(0.97); opacity: 0; }
}
.tip div {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 6px;
  margin-top: 4px;
  color: var(--muted);
}
.tip b {
  color: var(--text);
  font-weight: 500;
  overflow-wrap: anywhere;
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
@media (max-height: 740px) {
  .tip {
    top: calc(50% + 10px);
    padding-block: 7px;
  }
  .tip div { margin-top: 2px; }
  .tip small { line-height: 1.15; }
}
</style>
