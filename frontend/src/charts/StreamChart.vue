<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, useId } from 'vue'
import {
  bigEvents,
  bigVal,
  log10Big,
  niceCeilingBig,
  normBig,
  smoothPath,
  svgMeetClientX,
  type ChartSlot,
} from '../chart'
import { tokensCompact, type Bucket } from '../data'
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

type StreamMode = 'linear' | 'log' | 'pct'
const mode = ref<StreamMode>('linear')
const showCum = ref(true)
const uid = useId()

// 坐标系随容器自适应，压缩高度下仍保持刻度实际像素大小。
const size = ref({ w: 680, h: 216 })
const W = computed(() => size.value.w)
const H = computed(() => size.value.h)
const compact = computed(() => H.value < 150)
const padT = computed(() => (compact.value ? 8 : 14))
const padB = computed(() => (compact.value ? 32 : 38))
const plotH = computed(() => Math.max(36, H.value - padT.value - padB.value))
const rugY = computed(() => padT.value + plotH.value + (compact.value ? 4 : 6))
const rugH = computed(() => (compact.value ? 9 : 11))

const computedData = computed(() => {
  const count = props.slots.length

  let maxTotal = 0n
  let maxEvents = 0n
  let cum = 0n
  const cumVals: bigint[] = []

  for (const s of props.slots) {
    const t = bigVal(s.bucket, 'total') ?? 0n
    if (t > maxTotal) maxTotal = t
    cum += t
    cumVals.push(cum)
    const ev = bigEvents(s.bucket)
    if (ev > maxEvents) maxEvents = ev
  }

  const ceilTotal = niceCeilingBig(maxTotal > 0n ? maxTotal : 4n)
  const ceilCum = niceCeilingBig(cum > 0n ? cum : 4n)
  const cumTotalText = cum > 0n ? tokensCompact(String(cum)) : '0'
  const baseY = padT.value + plotH.value

  let yTicks: { y: number; label: string }[] = []
  if (mode.value === 'linear') {
    yTicks = [1, 0.5, 0].map((g) => ({
      y: padT.value + plotH.value * (1 - g),
      label: g === 0 ? '0' : tokensCompact(String(g === 1 ? ceilTotal : ceilTotal / 2n)),
    }))
  } else if (mode.value === 'log') {
    const maxLogRaw = log10Big(maxTotal) ?? 4
    const logMax = Math.max(4, Math.ceil(maxLogRaw))
    const logMin = Math.max(0, logMax - 5)
    const span = Math.max(1, logMax - logMin)
    for (let p = logMin; p <= logMax; p += Math.max(1, Math.floor(span / 2))) {
      yTicks.push({
        y: baseY - ((p - logMin) / span) * plotH.value,
        label: tokensCompact(String(10n ** BigInt(p))),
      })
    }
  } else {
    yTicks = [1, 0.5, 0].map((g) => ({
      y: baseY - g * plotH.value,
      label: `${g * 100}%`,
    }))
  }

  const widestY = yTicks.reduce((m, tick) => Math.max(m, estimateTextWidth(tick.label, 11.5)), 0)
  const padL = Math.max(34, Math.ceil(widestY) + 12)
  const padR = Math.max(24, Math.ceil(estimateTextWidth(cumTotalText, 11)) + 14)
  const plotW = Math.max(40, W.value - padL - padR)
  const xOf = (i: number) => (count <= 1 ? padL + plotW / 2 : padL + (i / (count - 1)) * plotW)
  const stepX = plotW / Math.max(1, count)
  const rugW = Math.max(3, Math.min(14, stepX * 0.52))

  let layers: { area: string; line: string; stroke: string; fill: string; pts: [number, number][] }[] = []
  const closeArea = (line: string) =>
    count <= 1 ? '' : `${line} L${xOf(count - 1).toFixed(1)},${baseY} L${xOf(0).toFixed(1)},${baseY} Z`

  if (mode.value === 'linear') {
    const yOf = (v: bigint | null) => baseY - normBig(v, ceilTotal) * plotH.value
    const totalPts = props.slots.map((s, i): [number, number] => [xOf(i), yOf(bigVal(s.bucket, 'total'))])
    const nonCachePts = props.slots.map((s, i): [number, number] => {
      const inp = bigVal(s.bucket, 'input') ?? 0n
      const wr = bigVal(s.bucket, 'cache_write') ?? 0n
      const out = bigVal(s.bucket, 'output') ?? 0n
      return [xOf(i), yOf(inp + wr + out)]
    })
    const outPts = props.slots.map((s, i): [number, number] => [xOf(i), yOf(bigVal(s.bucket, 'output'))])

    const lTotal = smoothPath(totalPts, baseY, padT.value)
    const lNonCache = smoothPath(nonCachePts, baseY, padT.value)
    const lOut = smoothPath(outPts, baseY, padT.value)
    layers = [
      { area: closeArea(lTotal), line: lTotal, stroke: 'var(--read-bar)', fill: `url(#st-teal-${uid})`, pts: totalPts },
      { area: closeArea(lNonCache), line: lNonCache, stroke: 'var(--input-bar)', fill: `url(#st-blue-${uid})`, pts: nonCachePts },
      { area: '', line: lOut, stroke: 'var(--write-bar)', fill: 'none', pts: outPts },
    ]
  } else if (mode.value === 'log') {
    const maxLogRaw = log10Big(maxTotal) ?? 4
    const logMax = Math.max(4, Math.ceil(maxLogRaw))
    const logMin = Math.max(0, logMax - 5)
    const span = Math.max(1, logMax - logMin)
    const yLog = (v: bigint | null) => {
      const lv = log10Big(v)
      if (lv == null) return baseY
      const clamped = Math.max(logMin, Math.min(logMax, lv))
      return baseY - ((clamped - logMin) / span) * plotH.value
    }
    const defs: { key: string; stroke: string; fill: string }[] = [
      { key: 'cache_read', stroke: 'var(--read-bar)', fill: `url(#st-teal-${uid})` },
      { key: 'input', stroke: 'var(--input-bar)', fill: `url(#st-blue-${uid})` },
      { key: 'output', stroke: 'var(--write-bar)', fill: `url(#st-purp-${uid})` },
    ]
    layers = defs.map((d) => {
      const pts = props.slots.map((s, i): [number, number] => [xOf(i), yLog(bigVal(s.bucket, d.key))])
      const line = smoothPath(pts, baseY, padT.value)
      return { area: closeArea(line), line, stroke: d.stroke, fill: d.fill, pts }
    })
  } else {
    // 100% 构成占比
    const yP = (p: number) => baseY - p * plotH.value
    const topPts: [number, number][] = []
    const inPts: [number, number][] = []
    const readPts: [number, number][] = []
    for (let i = 0; i < count; i++) {
      const s = props.slots[i]
      const t = bigVal(s.bucket, 'total')
      const r = bigVal(s.bucket, 'cache_read') ?? 0n
      const inp = bigVal(s.bucket, 'input') ?? 0n
      const wr = bigVal(s.bucket, 'cache_write') ?? 0n
      if (t == null || t <= 0n) {
        topPts.push([xOf(i), yP(0)])
        inPts.push([xOf(i), yP(0)])
        readPts.push([xOf(i), yP(0)])
      } else {
        topPts.push([xOf(i), yP(1)])
        inPts.push([xOf(i), yP(normBig(r + inp + wr, t))])
        readPts.push([xOf(i), yP(normBig(r, t))])
      }
    }
    const lTop = smoothPath(topPts, baseY, padT.value)
    const lIn = smoothPath(inPts, baseY, padT.value)
    const lRead = smoothPath(readPts, baseY, padT.value)
    layers = [
      { area: closeArea(lTop), line: '', stroke: 'var(--write-bar)', fill: `url(#st-purp-${uid})`, pts: topPts },
      { area: closeArea(lIn), line: lIn, stroke: 'var(--input-bar)', fill: `url(#st-blue-${uid})`, pts: inPts },
      { area: closeArea(lRead), line: lRead, stroke: 'var(--read-bar)', fill: `url(#st-teal-${uid})`, pts: readPts },
    ]
  }

  const cumPts = cumVals.map((v, i): [number, number] => [xOf(i), baseY - normBig(v, ceilCum) * plotH.value])
  const cumPath = count > 1 && cum > 0n ? smoothPath(cumPts, baseY, padT.value) : ''
  const tickW = Math.max(1, ...props.slots.map((slot) => estimateTextWidth(slot.label, 11.5)))
  const tickSet = new Set(pickTickIndices(count, plotW, tickW, props.hourly))

  const zones = props.slots.map((slot, i) => {
    const cx = xOf(i)
    const left = i === 0 ? padL : (xOf(i - 1) + cx) / 2
    const right = i === count - 1 ? W.value - padR : (cx + xOf(i + 1)) / 2
    const ev = bigEvents(slot.bucket)
    const rugOp = ev > 0n ? 0.18 + normBig(ev, maxEvents > 0n ? maxEvents : 1n) * 0.82 : 0.06
    return {
      slot,
      i,
      cx,
      x: left,
      w: Math.max(4, right - left),
      rugOp,
      showTick: tickSet.has(i),
    }
  })

  return {
    yTicks,
    layers,
    cumPts,
    cumPath,
    cumTotalText,
    zones,
    rugW,
    padL,
    padR,
    plotW,
  }
})

const activeZone = computed(() =>
  props.activeIndex != null ? computedData.value.zones[props.activeIndex] : undefined,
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
  const z = computedData.value.zones[index]
  if (!z) return undefined
  const rect = svgRect ?? svgEl.value?.getBoundingClientRect() ?? null
  if (!rect) return undefined
  svgRect = rect
  return svgMeetClientX(rect, W.value, H.value, z.cx)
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
  <div class="stream-wrap">
    <div class="stream-bar">
      <button
        type="button"
        class="cum-btn"
        :class="{ on: showCum }"
        :aria-pressed="showCum"
        @click="showCum = !showCum"
      >
        ↗ 累计爬坡线
      </button>
      <div class="mode-tabs" role="tablist" aria-label="面积图视图">
        <button type="button" role="tab" :aria-selected="mode === 'linear'" :class="{ active: mode === 'linear' }" @click="mode = 'linear'">线性总量</button>
        <button type="button" role="tab" :aria-selected="mode === 'log'" :class="{ active: mode === 'log' }" @click="mode = 'log'">对数分层</button>
        <button type="button" role="tab" :aria-selected="mode === 'pct'" :class="{ active: mode === 'pct' }" @click="mode = 'pct'">100% 构成</button>
      </div>
    </div>

    <div class="stage" @mouseenter="refreshSvgRect" @mouseleave="emit('leave')">
      <svg
        ref="svgEl"
        class="chart-svg"
        :viewBox="`0 0 ${W} ${H}`"
        preserveAspectRatio="xMidYMid meet"
        role="group"
        :aria-label="hourly ? '分时流光面积图，左右方向键切换时段' : '每日流光面积图，左右方向键切换日期'"
      >
        <defs>
          <linearGradient :id="`st-teal-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--read-bar)" stop-opacity="0.45" />
            <stop offset="100%" stop-color="var(--read-bar)" stop-opacity="0.03" />
          </linearGradient>
          <linearGradient :id="`st-blue-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--input-bar)" stop-opacity="0.45" />
            <stop offset="100%" stop-color="var(--input-bar)" stop-opacity="0.04" />
          </linearGradient>
          <linearGradient :id="`st-purp-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--write-bar)" stop-opacity="0.52" />
            <stop offset="100%" stop-color="var(--write-bar)" stop-opacity="0.05" />
          </linearGradient>
        </defs>

        <!-- 水平网格 -->
        <g aria-hidden="true">
          <template v-for="(t, i) in computedData.yTicks" :key="i">
            <line :x1="computedData.padL" :y1="t.y" :x2="W - computedData.padR" :y2="t.y" class="grid-line" />
            <text :x="computedData.padL - 7" :y="t.y + 4" text-anchor="end" class="axis-text">{{ t.label }}</text>
          </template>
        </g>

        <!-- 面积与曲线层 -->
        <g aria-hidden="true">
          <template v-for="(layer, li) in computedData.layers" :key="li">
            <path v-if="layer.area" :d="layer.area" :fill="layer.fill" />
            <path
              v-if="layer.line && li === 0"
              :d="layer.line"
              fill="none"
              :stroke="layer.stroke"
              stroke-width="6.5"
              stroke-opacity="0.14"
              stroke-linecap="round"
            />
            <path
              v-if="layer.line"
              :d="layer.line"
              fill="none"
              :stroke="layer.stroke"
              :stroke-width="li === 0 ? 2.2 : 1.7"
            />
          </template>
        </g>

        <!-- 累计爬坡线 -->
        <g v-if="showCum && computedData.cumPath" aria-hidden="true">
          <path :d="computedData.cumPath" class="cum-line" />
          <circle
            :cx="computedData.cumPts[computedData.cumPts.length - 1][0]"
            :cy="computedData.cumPts[computedData.cumPts.length - 1][1]"
            r="3.6"
            class="cum-end"
          />
          <text
            :x="W - computedData.padR + 6"
            :y="computedData.cumPts[computedData.cumPts.length - 1][1] + 4"
            class="cum-label"
          >
            {{ computedData.cumTotalText }}
          </text>
        </g>

        <!-- 请求密度地毯 -->
        <g aria-hidden="true">
          <text :x="computedData.padL - 7" :y="rugY + 9" text-anchor="end" class="rug-label">请求</text>
          <rect
            v-for="z in computedData.zones"
            :key="'r-' + z.slot.key"
            v-memo="[z.cx, z.rugOp, computedData.rugW, H]"
            :x="z.cx - computedData.rugW / 2"
            :y="rugY"
            :width="computedData.rugW"
            :height="rugH"
            rx="2.5"
            class="rug-cell"
            :opacity="z.rugOp"
          />
        </g>

        <!-- X 轴刻度 -->
        <g aria-hidden="true">
          <text
            v-for="z in computedData.zones"
            v-show="z.showTick"
            :key="'x-' + z.slot.key"
            v-memo="[z.cx, z.showTick, z.slot.label, activeIndex === z.i, locked, H]"
            :x="z.cx"
            :y="H - 5"
            :data-i="z.i"
            text-anchor="middle"
            class="x-tick"
            :class="{ active: activeIndex === z.i, locked: locked && activeIndex === z.i }"
          >
            {{ z.slot.label }}
          </text>
        </g>

        <!-- 垂直光束与交点（纯 transform 位移，零 SVG 几何重排） -->
        <g v-show="activeZone" aria-hidden="true">
          <line
            x1="0"
            :y1="padT"
            x2="0"
            :y2="rugY + rugH"
            class="beam"
            :class="{ locked }"
            :style="activeZone ? { transform: `translateX(${activeZone.cx}px)` } : undefined"
          />
          <circle
            v-for="(layer, li) in computedData.layers"
            v-show="activeIndex != null && layer.pts[activeIndex]"
            :key="'pt-' + li"
            cx="0"
            cy="0"
            r="4"
            :fill="layer.stroke"
            class="focus-dot"
            :style="
              activeIndex != null && layer.pts[activeIndex]
                ? { transform: `translate(${layer.pts[activeIndex][0]}px, ${layer.pts[activeIndex][1]}px)` }
                : undefined
            "
          />
        </g>

        <!-- 交互与键盘热区（事件委托） -->
        <g @mouseover="onZoneOver">
          <rect
            v-for="z in computedData.zones"
            :key="'z-' + z.slot.key"
            v-memo="[z.slot.key, z.slot.title, z.x, z.w, z.i === tabStop, H]"
            class="slot-zone"
            :data-i="z.i"
            :x="z.x"
            :y="padT"
            :width="z.w"
            :height="rugY + rugH - padT"
            role="img"
            :aria-label="z.slot.title"
            :tabindex="z.i === tabStop ? 0 : -1"
            @focus="onFocus(z.i)"
            @blur="emit('blur')"
            @keydown="onKey($event, z.i)"
          />
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
.stream-wrap {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  gap: 6px;
}
.stream-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.cum-btn {
  height: 24px;
  padding: 0 9px;
  font-size: 0.6875rem;
  border-radius: var(--radius);
  color: var(--muted);
  background: var(--hover);
  border: 1px solid transparent;
}
.cum-btn.on {
  color: var(--accent);
  background: var(--selection);
  font-weight: 600;
}
.mode-tabs {
  display: inline-flex;
  background: var(--well);
  border-radius: var(--radius);
  padding: 2px;
  gap: 2px;
}
.mode-tabs button {
  height: 22px;
  padding: 0 8px;
  font-size: 0.6875rem;
  border: 0;
  background: transparent;
  color: var(--muted);
  border-radius: calc(var(--radius) - 2px);
}
.mode-tabs button.active {
  background: var(--raised);
  color: var(--text);
  font-weight: 600;
  box-shadow: var(--switch-shadow);
}
.stage {
  flex: 1;
  min-height: clamp(120px, calc(32vh - 94px), 270px);
  display: flex;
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
.axis-text, .x-tick {
  fill: var(--tertiary);
  font-size: 11.5px;
}
.x-tick.active {
  fill: var(--accent);
}
.x-tick.locked {
  font-weight: 650;
}
.cum-line {
  fill: none;
  stroke: var(--text);
  stroke-opacity: 0.45;
  stroke-width: 1.5;
  stroke-dasharray: 5 4;
}
.cum-end {
  fill: var(--focus);
  stroke: var(--surface);
  stroke-width: 1.8;
}
.cum-label {
  fill: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.rug-label {
  fill: #e08b20;
  font-size: 11px;
  font-weight: 600;
}
.rug-cell {
  fill: #e08b20;
}
.beam {
  stroke: var(--accent);
  stroke-width: 1.2;
  stroke-opacity: 0.7;
}
.beam.locked {
  stroke-width: 1.6;
  stroke-opacity: 0.95;
}
.focus-dot {
  stroke: var(--surface);
  stroke-width: 1.8;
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
  .stream-wrap { gap: 2px; }
  .cum-btn { height: 20px; padding: 0 7px; }
  .mode-tabs button { height: 18px; padding: 0 6px; }
  .stage { min-height: 0; height: 108px; max-height: 108px; }
}
</style>
