<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { day, note, number, ratio, scale, series, value, type Bucket } from './data'

const props = defineProps<{ rows: Bucket[]; start: string; end: string; today: boolean }>()
const bars = computed(() => series(props.rows, props.start, props.end))
const axis = computed(() => scale(props.rows))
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
watch(
  track,
  (el) => {
    if (el) el.scrollLeft = el.scrollWidth
  },
  { flush: 'post' },
)
const hover = ref<number>()
const offset = ref(0)
const alignLeft = ref(false)
const detail = computed(() => hover.value == null ? undefined : bars.value[hover.value])
const totals = [
  { key: 'input_total', label: '输入合计' },
  { key: 'output', label: '输出' },
  { key: 'total', label: '总 Token' },
]
function describe(date: string, b?: Bucket) {
  if (!b) return date + ' 无事件'
  const values = totals.map(({ key, label }) =>
    [label, number(value(b, key)), note(b, key)].filter(Boolean).join(' '),
  )
  return date + ' ' + values.join('，')
}
function inspect(event: Event, index: number) {
  const slot = event.currentTarget as HTMLElement
  if (event.type === 'focus') focusIndex.value = index
  positionTip(slot)
  hover.value = index
}
function positionTip(slot: HTMLElement) {
  const rect = slot.getBoundingClientRect()
  const bounds = chart.value!.getBoundingClientRect()
  offset.value = rect.left + rect.width / 2 - bounds.left
  alignLeft.value = offset.value > bounds.width / 2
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
      hover.value = focusIndex.value
      return
    }
  }
  hover.value = undefined
}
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
    target.focus({ preventScroll: true })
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
        <span v-for="tick in axis.ticks" :key="tick.exact" :title="tick.exact">{{ tick.label }}</span>
      </div>
      <div
        ref="track"
        class="track"
        :style="{ '--plot-width': bars.length * 11 + 'px' }"
        @mouseleave="clearPointer"
        @scroll.passive="clearPointer"
      >
        <div class="grid" aria-hidden="true">
          <i v-for="n in 5" :key="n"></i>
        </div>
        <div
          class="bars"
          v-memo="[bars, axis, focusIndex]"
          role="group"
          aria-label="每日用量，左右方向键切换日期"
        >
          <div
            v-for="({ date, bucket }, i) in bars"
            :key="date"
            class="slot"
            role="img"
            :aria-label="describe(date, bucket)"
            :tabindex="i === Math.min(focusIndex, bars.length - 1) ? 0 : -1"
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
              <div
                v-if="bucket?.metrics.total.quality === 'Complete'"
                class="outgoing"
                :style="{ height: ratio(value(bucket, 'output'), value(bucket)) + '%' }"
              ></div>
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
      :style="{ '--x': offset + 'px' }"
    >
      <strong>{{ detail.date }} UTC</strong>
      <template v-if="detail.bucket">
        <div v-for="m in totals" :key="m.key">
          {{ m.label }}<b>{{ number(value(detail.bucket, m.key)) }}</b>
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
  width: 10px;
  height: 10px;
  border-radius: 2px;
}
.incoming, .bar {
  background: var(--input-bar);
}
.outgoing {
  background: var(--accent);
}
.partial {
  background: var(--hover);
  border: 1px dashed var(--accent);
}
.plot {
  display: flex;
  flex: 1;
  min-height: clamp(126px, calc(36vh - 95px), 320px);
  margin-top: 8px;
  font-size: var(--caption);
  color: var(--muted);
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
  border-top: 1px dashed var(--line);
}
.grid i:last-child {
  border-top-style: solid;
}
.bars {
  display: flex;
  padding-inline: 16px;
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
.slot:hover, .slot:focus-visible {
  background: var(--hover);
}
.slot:focus-visible {
  outline-offset: -1px;
}
.bar {
  width: 56%;
  max-width: 38px;
  min-height: 2px;
  border-radius: 3px 3px 0 0;
  overflow: hidden;
}
.zero {
  background: var(--accent);
  height: 2px;
}
.date {
  position: absolute;
  bottom: -26px;
}
.tip {
  --width: min(252px, 100%);
  position: absolute;
  top: 38px;
  width: var(--width);
  left: clamp(0px, var(--x) + 20px, 100% - var(--width));
  padding: 10px 12px;
  color: var(--text);
  border: 1px solid var(--border);
  background: var(--raised);
  border-radius: var(--radius);
  font-size: var(--caption);
  pointer-events: none;
}
.tip.left {
  left: clamp(0px, var(--x) - var(--width) - 20px, 100% - var(--width));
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
}
.tip small {
  text-align: right;
  width: 100%;
  font-size: inherit;
  color: var(--amber);
}
</style>
