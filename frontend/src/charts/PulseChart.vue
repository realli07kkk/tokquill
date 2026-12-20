<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, useId } from 'vue'
import {
  bigEvents,
  bigVal,
  niceCeilingBig,
  normBig,
  scaleMetric,
  smoothPath,
  svgMeetClientX,
  type ChartSlot,
} from '../chart'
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

type MetricKey = 'total' | 'input' | 'cache_read' | 'output'
const metricTabs: { key: MetricKey; label: string }[] = [
  { key: 'total', label: '总 Token' },
  { key: 'input', label: '普通输入' },
  { key: 'cache_read', label: '缓存读取' },
  { key: 'output', label: '输出' },
]
const metric = ref<MetricKey>('total')
const uid = useId()

const palette = computed(() => {
  switch (metric.value) {
    case 'input':
      return { top: 'var(--input-light)', bottom: 'var(--input-bar)', accent: 'var(--focus)' }
    case 'cache_read':
      return { top: '#5ad4c8', bottom: 'var(--read-bar)', accent: 'var(--read-bar)' }
    case 'output':
      return { top: '#a799f2', bottom: 'var(--write-bar)', accent: 'var(--write-bar)' }
    default:
      return { top: 'var(--input-light)', bottom: 'var(--focus)', accent: 'var(--focus)' }
  }
})

const axis = computed(() => scaleMetric(props.rows, metric.value))
const ceiling = computed(() => BigInt(axis.value.ceiling))
const yTicks = computed(() => {
  const raw = axis.value.ticks.filter((_, i) => i % 2 === 0)
  const last = Math.max(1, raw.length - 1)
  const ceilStr = number(String(stats.value.eventCeil))
  const halfStr = number(String(stats.value.eventCeil / 2n))
  return raw.map((tick, idx) => ({
    exact: tick.exact,
    label: tick.label,
    y: padT.value + (plotH.value * idx) / last,
    isBase: idx === last,
    reqLabel: idx === last ? '0' : idx === 0 ? ceilStr : halfStr,
  }))
})

const stats = computed(() => {
  let maxVal = -1n
  let peakIndex = -1
  let sumKnown = 0n
  let activeKnown = 0n
  let sumEvents = 0n
  let maxEvents = 0n
  let sumRead = 0n
  let sumInTotal = 0n
  let readComplete = true

  props.slots.forEach((slot, i) => {
    const v = bigVal(slot.bucket, metric.value)
    if (v != null) {
      if (v > maxVal) {
        maxVal = v
        peakIndex = i
      }
      if (v > 0n) {
        sumKnown += v
        activeKnown += 1n
      }
    }
    const ev = bigEvents(slot.bucket)
    sumEvents += ev
    if (ev > maxEvents) maxEvents = ev
    if (slot.bucket && ev > 0n) {
      const r = bigVal(slot.bucket, 'cache_read')
      const it = bigVal(slot.bucket, 'input_total')
      if (r != null && it != null) {
        sumRead += r
        sumInTotal += it
      } else {
        readComplete = false
      }
    }
  })

  const avg = activeKnown > 0n ? sumKnown / activeKnown : null
  const hitRate =
    readComplete && sumInTotal > 0n
      ? (Number((sumRead * 1000n) / sumInTotal) / 10).toFixed(1) + '%'
      : sumInTotal > 0n
        ? (Number((sumRead * 1000n) / sumInTotal) / 10).toFixed(1) + '%'
        : '—'
  const eventCeil = niceCeilingBig(maxEvents > 0n ? maxEvents : 4n)
  return {
    peakIndex: maxVal > 0n ? peakIndex : -1,
    peakText: maxVal >= 0n ? tokensCompact(String(maxVal)) : '—',
    peakLabel: peakIndex >= 0 ? props.slots[peakIndex].label : '—',
    avg,
    avgText: avg != null ? tokensCompact(String(avg)) : '—',
    hitRate,
    sumEvents: number(String(sumEvents)),
    maxEvents,
    eventCeil,
  }
})

// SVG 坐标系随容器尺寸自适应（1:1 视口单位），避免高度压缩时刻度文字被整体缩小。
const size = ref({ w: 680, h: 204 })
const W = computed(() => size.value.w)
const H = computed(() => size.value.h)
const compact = computed(() => H.value < 150)
const padT = computed(() => (compact.value ? 14 : 20))
const padB = computed(() => (compact.value ? 21 : 26))
const plotH = computed(() => Math.max(36, H.value - padT.value - padB.value))
const padL = computed(() => {
  const widest = yTicks.value.reduce((m, tick) => Math.max(m, estimateTextWidth(tick.label, 12)), 0)
  return Math.max(30, Math.ceil(widest) + 12)
})
const padR = computed(() => {
  if (stats.value.maxEvents <= 0n) return 12
  const widest = yTicks.value.reduce((m, tick) => Math.max(m, estimateTextWidth(tick.reqLabel, 11)), 0)
  return Math.max(16, Math.ceil(widest) + 12)
})
const plotW = computed(() => Math.max(40, W.value - padL.value - padR.value))
const tickLabelW = computed(() =>
  Math.max(1, ...props.slots.map((slot) => estimateTextWidth(slot.label, 12))),
)

const layout = computed(() => {
  const count = Math.max(1, props.slots.length)
  const stepX = plotW.value / count
  const barW = Math.min(34, Math.max(5, stepX * 0.56))
  const tickSet = new Set(pickTickIndices(count, plotW.value, tickLabelW.value, props.hourly))
  const items = props.slots.map((slot, i) => {
    const cx = padL.value + stepX * (i + 0.5)
    const v = bigVal(slot.bucket, metric.value)
    const isUnknown = Boolean(slot.bucket && v == null)
    const isZero = v === 0n
    const isPartial = slot.bucket?.metrics[metric.value]?.quality === 'Partial'
    const h = v != null && v > 0n ? Math.max(3, normBig(v, ceiling.value) * plotH.value) : isZero ? 2.5 : 0
    const y = padT.value + plotH.value - h
    const ev = bigEvents(slot.bucket)
    const evY = padT.value + plotH.value - normBig(ev, stats.value.eventCeil) * plotH.value
    return {
      slot,
      i,
      cx,
      x: cx - barW / 2,
      barW,
      h,
      y,
      evY,
      hasValue: v != null,
      isUnknown,
      isZero,
      isPartial,
      isPeak: i === stats.value.peakIndex,
      showTick: tickSet.has(i),
    }
  })
  const linePts = items.map((it): [number, number] => [it.cx, it.evY])
  const reqPath = stats.value.maxEvents > 0n ? smoothPath(linePts, padT.value + plotH.value, padT.value) : ''
  const avgY =
    stats.value.avg != null
      ? padT.value + plotH.value - normBig(stats.value.avg, ceiling.value) * plotH.value
      : null
  let avgLabel: { x: number; y: number; w: number; h: number; text: string } | null = null
  if (stats.value.avg != null) {
    const text = `均值 ${stats.value.avgText}`
    const w = Math.ceil(estimateTextWidth(text, 11)) + 10
    const h = 17
    const y = padT.value + 3
    const leftX = padL.value + 3
    const rightX = W.value - padR.value - w - 3
    const peak = stats.value.peakIndex >= 0 ? items[stats.value.peakIndex] : null
    const preferLeft = peak ? peak.cx >= padL.value + plotW.value / 2 : true
    const scoreAt = (x: number) => {
      let score = 0
      for (const it of items) {
        if (
          it.h > 0 &&
          x < it.x + it.barW + 3 &&
          x + w > it.x - 3 &&
          y < it.y + it.h &&
          y + h > it.y
        ) {
          score += 2
        }
        if (it.cx >= x - 2 && it.cx <= x + w + 2 && it.evY >= y - 3 && it.evY <= y + h + 3) {
          score += 3
        }
      }
      if (stats.value.maxEvents > 0n) {
        for (let k = 0; k < items.length - 1; k++) {
          const a = items[k]
          const b = items[k + 1]
          if (b.cx < x || a.cx > x + w) continue
          const lo = Math.max(x, a.cx)
          const hi = Math.min(x + w, b.cx)
          if (lo > hi) continue
          const span = b.cx - a.cx || 1
          const yA = a.evY + ((b.evY - a.evY) * (lo - a.cx)) / span
          const yB = a.evY + ((b.evY - a.evY) * (hi - a.cx)) / span
          if (Math.max(yA, yB) >= y - 3 && Math.min(yA, yB) <= y + h + 3) score += 3
        }
      }
      if (peak) {
        const badgeY = Math.max(10, peak.y - 9)
        if (peak.cx + 20 > x && peak.cx - 20 < x + w && badgeY + 8 > y && badgeY - 8 < y + h) {
          score += 6
        }
      }
      if (avgY != null && avgY > y - 1 && avgY < y + h + 1) score += 1
      return score
    }
    const first = preferLeft ? leftX : rightX
    const second = preferLeft ? rightX : leftX
    const x = scoreAt(first) <= scoreAt(second) ? first : second
    avgLabel = { x: Math.max(padL.value + 2, x), y, w, h, text }
  }
  return { stepX, items, reqPath, avgY, avgLabel }
})

const dotRadius = computed(() => (props.slots.length > 20 ? 2.2 : 3))
const activeItem = computed(() =>
  props.activeIndex != null ? layout.value.items[props.activeIndex] : undefined,
)
const peakItem = computed(() =>
  stats.value.peakIndex >= 0 ? layout.value.items[stats.value.peakIndex] : undefined,
)

const svgEl = ref<SVGSVGElement>()
let svgRect: DOMRect | null = null
function syncSize(width?: number, height?: number) {
  if (width == null || height == null) {
    const rect = svgEl.value?.getBoundingClientRect()
    if (!rect || rect.width <= 0 || rect.height <= 0) return
    width = rect.width
    height = rect.height
  }
  const w = Math.round(width)
  const h = Math.round(height)
  if (w > 0 && h > 0 && (w !== size.value.w || h !== size.value.h)) size.value = { w, h }
}
const svgResize = new ResizeObserver((entries) => {
  svgRect = null
  const box = entries[0]?.contentRect
  if (box) syncSize(box.width, box.height)
})
onMounted(() => {
  if (svgEl.value) {
    syncSize()
    svgResize.observe(svgEl.value)
  }
})
onActivated(() => {
  svgRect = null
  syncSize()
})
onDeactivated(() => {
  svgRect = null
})
onUnmounted(() => svgResize.disconnect())

function refreshSvgRect() {
  svgRect = svgEl.value?.getBoundingClientRect() ?? null
}

function anchorXFor(index: number): number | undefined {
  const item = layout.value.items[index]
  if (!item) return undefined
  const rect = svgRect ?? svgEl.value?.getBoundingClientRect() ?? null
  if (!rect) return undefined
  svgRect = rect
  return svgMeetClientX(rect, W.value, H.value, item.cx)
}

function onZoneOver(event: MouseEvent) {
  if (props.locked) return
  const target = event.target as Element | null
  const raw = target?.getAttribute('data-i')
  if (raw == null) return
  const index = Number(raw)
  if (index === props.activeIndex) return
  emit('inspect', { index, anchorX: anchorXFor(index), type: 'hover' })
}

function onFocus(index: number) {
  svgRect = null
  emit('inspect', { index, anchorX: anchorXFor(index), type: 'focus' })
}

function onKey(event: KeyboardEvent, index: number) {
  emit('move', { event, index })
}
</script>

<template>
  <div class="pulse-wrap">
    <div class="pulse-bar-top">
      <div class="kpi-row">
        <div class="kpi">
          <span>峰值</span>
          <b>{{ stats.peakText }}</b>
          <em>{{ stats.peakLabel }}</em>
        </div>
        <div class="kpi">
          <span>活跃均值</span>
          <b>{{ stats.avgText }}</b>
        </div>
        <div class="kpi">
          <span>缓存命中</span>
          <b>{{ stats.hitRate }}</b>
        </div>
        <div class="kpi">
          <span>请求</span>
          <b>{{ stats.sumEvents }}</b>
        </div>
      </div>
      <div class="metric-tabs" role="tablist" aria-label="指标切换">
        <button
          v-for="tab in metricTabs"
          :key="tab.key"
          type="button"
          role="tab"
          :aria-selected="metric === tab.key"
          :class="{ active: metric === tab.key }"
          @click="metric = tab.key"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>

    <div class="stage" @mouseenter="refreshSvgRect" @mouseleave="emit('leave')">
      <svg
        ref="svgEl"
        class="chart-svg"
        :viewBox="`0 0 ${W} ${H}`"
        preserveAspectRatio="xMidYMid meet"
        role="group"
        :aria-label="hourly ? '分时脉冲双轴图，左右方向键切换时段' : '每日脉冲双轴图，左右方向键切换日期'"
      >
        <defs>
          <linearGradient :id="`pulse-grad-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" :stop-color="palette.top" />
            <stop offset="100%" :stop-color="palette.bottom" stop-opacity="0.86" />
          </linearGradient>
          <pattern :id="`pulse-partial-${uid}`" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="6" height="6" :fill="palette.bottom" fill-opacity="0.32" />
            <rect width="2.5" height="6" :fill="palette.top" fill-opacity="0.9" />
          </pattern>
        </defs>

        <!-- 水平网格与双轴刻度 -->
        <g aria-hidden="true">
          <template v-for="tick in yTicks" :key="tick.exact">
            <line
              :x1="padL"
              :y1="tick.y"
              :x2="W - padR"
              :y2="tick.y"
              class="grid-line"
              :class="{ base: tick.isBase }"
            />
            <text
              :x="padL - 7"
              :y="tick.y + 4"
              text-anchor="end"
              class="axis-text"
            >
              {{ tick.label }}
            </text>
            <text
              v-if="stats.maxEvents > 0n"
              :x="W - padR + 7"
              :y="tick.y + 4"
              text-anchor="start"
              class="axis-req"
            >
              {{ tick.reqLabel }}
            </text>
          </template>
        </g>

        <!-- 均值参考线 -->
        <g v-if="layout.avgY != null" aria-hidden="true">
          <line
            :x1="padL"
            :y1="layout.avgY"
            :x2="W - padR"
            :y2="layout.avgY"
            class="avg-line"
            :stroke="palette.accent"
          />
        </g>

        <!-- 垂直准星（纯 transform 位移，零 SVG 几何重排） -->
        <line
          v-show="activeItem"
          x1="0"
          :y1="padT"
          x2="0"
          :y2="padT + plotH"
          class="guide-line"
          :class="{ locked }"
          :style="activeItem ? { transform: `translateX(${activeItem.cx}px)` } : undefined"
        />

        <!-- 柱体层：切换指标时重建柱组，以短促生长动画提示数值变化 -->
        <g :key="metric" :class="{ inspecting: activeIndex != null }">
          <g
            v-for="item in layout.items"
            :key="item.slot.key"
            v-memo="[item, activeIndex === item.i, palette.bottom, locked]"
            class="col"
            :class="{ selected: activeIndex === item.i }"
          >
            <rect
              v-if="item.isPeak && item.h > 0"
              :x="item.x - 2.5"
              :y="item.y - 2"
              :width="item.barW + 5"
              :height="item.h + 2"
              :rx="Math.min(7, (item.barW + 5) / 2)"
              :fill="palette.accent"
              opacity="0.16"
            />
            <rect
              v-if="item.h > 0"
              class="bar"
              :class="{ partial: item.isPartial, zero: item.isZero }"
              :x="item.x"
              :y="item.y"
              :width="item.barW"
              :height="item.h"
              :rx="Math.min(5, item.barW / 2)"
              :fill="item.isPartial ? `url(#pulse-partial-${uid})` : item.isZero ? palette.bottom : `url(#pulse-grad-${uid})`"
            />
            <rect
              v-if="item.h > 5 && !item.isPartial"
              :x="item.x + 1"
              :y="item.y"
              :width="Math.max(0, item.barW - 2)"
              height="1.6"
              rx="0.8"
              fill="#fff"
              opacity="0.5"
            />
            <text
              v-else-if="item.isUnknown"
              :x="item.cx"
              :y="padT + plotH - 6"
              text-anchor="middle"
              class="unknown-mark"
            >—</text>
            <text
              v-if="item.showTick"
              :x="item.cx"
              :y="H - 5"
              :data-i="item.i"
              text-anchor="middle"
              class="x-tick"
              :class="{ active: activeIndex === item.i, locked: locked && activeIndex === item.i }"
            >
              {{ item.slot.label }}
            </text>
          </g>
        </g>

        <!-- 请求次数折线 -->
        <g v-if="layout.reqPath" aria-hidden="true">
          <path :d="layout.reqPath" class="req-line" />
          <circle
            v-for="item in layout.items"
            :key="'d-' + item.slot.key"
            v-memo="[item.cx, item.evY, dotRadius]"
            :cx="item.cx"
            :cy="item.evY"
            :r="dotRadius"
            class="req-dot"
          />
          <circle
            v-show="activeItem"
            cx="0"
            cy="0"
            r="4.4"
            class="req-dot active"
            :style="activeItem ? { transform: `translate(${activeItem.cx}px, ${activeItem.evY}px)` } : undefined"
          />
        </g>

        <!-- 均值标签：置于图表顶部空白区，避开峰值且带不透明底色 -->
        <g v-if="layout.avgLabel" class="avg-tag" aria-hidden="true">
          <rect
            :x="layout.avgLabel.x"
            :y="layout.avgLabel.y"
            :width="layout.avgLabel.w"
            :height="layout.avgLabel.h"
            rx="4"
            class="avg-backing"
          />
          <text
            :x="layout.avgLabel.x + 5"
            :y="layout.avgLabel.y + 12.5"
            class="avg-label"
            :fill="palette.accent"
          >
            {{ layout.avgLabel.text }}
          </text>
        </g>

        <!-- 峰值角标（置顶渲染于柱体与折线之上，避免被请求数折线遮挡） -->
        <g
          v-if="peakItem"
          class="peak-layer"
          :class="{ dimmed: activeIndex != null && activeIndex !== peakItem.i }"
          :transform="`translate(${peakItem.cx}, ${Math.max(10, peakItem.y - 9)})`"
          aria-hidden="true"
        >
          <rect x="-18" y="-7.5" width="36" height="14" rx="7" :fill="palette.accent" />
          <text x="0" y="2.5" text-anchor="middle" class="peak-badge">MAX</text>
        </g>

        <!-- 交互与键盘焦点热区（事件委托） -->
        <g @mouseover="onZoneOver">
          <rect
            v-for="item in layout.items"
            :key="'z-' + item.slot.key"
            v-memo="[item.slot.key, item.slot.title, item.i === tabStop, layout.stepX, H]"
            class="slot-zone"
            :data-i="item.i"
            :x="padL + layout.stepX * item.i"
            :y="padT"
            :width="layout.stepX"
            :height="plotH + padB"
            role="img"
            :aria-label="item.slot.title"
            :tabindex="item.i === tabStop ? 0 : -1"
            @focus="onFocus(item.i)"
            @blur="emit('blur')"
            @keydown="onKey($event, item.i)"
          />
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
.pulse-wrap {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  gap: 8px;
}
.pulse-bar-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.kpi-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.kpi {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  background: var(--hover);
  border-radius: var(--radius);
  padding: 3px 8px;
  font-size: var(--caption);
}
.kpi span, .kpi em {
  color: var(--muted);
  font-style: normal;
  font-size: 0.6875rem;
}
.kpi b {
  color: var(--text);
  font-weight: 600;
}
.metric-tabs {
  display: inline-flex;
  background: var(--well);
  border-radius: var(--radius);
  padding: 2px;
  gap: 2px;
}
.metric-tabs button {
  height: 22px;
  padding: 0 7px;
  font-size: 0.6875rem;
  border: 0;
  background: transparent;
  color: var(--muted);
  border-radius: calc(var(--radius) - 2px);
}
.metric-tabs button.active {
  background: var(--raised);
  color: var(--text);
  font-weight: 600;
  box-shadow: var(--switch-shadow);
}
.stage {
  flex: 1;
  min-height: clamp(118px, calc(32vh - 94px), 270px);
  display: flex;
  align-items: stretch;
}
.chart-svg {
  width: 100%;
  height: 100%;
  stroke-width: initial;
  overflow: visible;
}
.grid-line {
  stroke: var(--rule);
  stroke-width: 1;
  stroke-dasharray: 3 4;
}
.grid-line.base {
  stroke-dasharray: none;
}
.axis-text, .x-tick {
  fill: var(--tertiary);
  font-size: 12px;
}
.axis-req {
  fill: #e08b20;
  font-size: 11px;
  opacity: 0.85;
}
.x-tick.active {
  fill: var(--accent);
}
.x-tick.locked {
  font-weight: 650;
}
.avg-line {
  stroke-width: 1.1;
  stroke-dasharray: 5 4;
  stroke-opacity: 0.48;
}
.avg-tag {
  pointer-events: none;
}
.avg-backing {
  fill: var(--surface);
  stroke: var(--edge);
  stroke-width: 1;
}
.avg-label {
  font-size: 11px;
  font-weight: 600;
}
.guide-line {
  stroke: var(--accent);
  stroke-width: 1;
  stroke-dasharray: 3 3;
  stroke-opacity: 0.55;
}
.guide-line.locked {
  stroke-width: 1.5;
  stroke-dasharray: none;
  stroke-opacity: 0.9;
}
.col {
  transition: opacity 90ms ease;
}
.inspecting .col:not(.selected) {
  opacity: 0.34;
}
.bar {
  transform-box: fill-box;
  transform-origin: bottom;
  animation: grow 260ms var(--ease-apple);
  transition: y 180ms var(--ease-apple), height 180ms var(--ease-apple), fill 140ms ease,
    opacity 140ms ease;
}
@keyframes grow {
  from { transform: scaleY(0); }
}
.unknown-mark {
  fill: var(--muted);
  font-size: 12px;
}
.peak-layer {
  pointer-events: none;
  transition: opacity 90ms ease;
}
.peak-layer.dimmed {
  opacity: 0.34;
}
.peak-badge {
  fill: #fff;
  font-size: 9px;
  font-weight: 700;
  letter-spacing: 0.03em;
}
.req-line {
  fill: none;
  stroke: #e08b20;
  stroke-width: 2;
  stroke-linecap: round;
}
.req-dot {
  fill: var(--surface);
  stroke: #e08b20;
  stroke-width: 1.8;
  transition: cx 180ms var(--ease-apple), cy 180ms var(--ease-apple), r 180ms var(--ease-apple);
}
.req-dot.active {
  fill: #e08b20;
}
.slot-zone {
  fill: transparent;
  cursor: crosshair;
}
.slot-zone:focus-visible {
  outline: none;
  stroke: var(--focus);
  stroke-width: 1;
  stroke-dasharray: 2 2;
}
@media (max-height: 740px) {
  .pulse-wrap { gap: 2px; }
  .kpi-row { display: none; }
  .pulse-bar-top { justify-content: flex-end; }
  .metric-tabs button { height: 20px; padding: 0 6px; }
  .stage { min-height: 0; height: 108px; max-height: 108px; }
}
</style>
