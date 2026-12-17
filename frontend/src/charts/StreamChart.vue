<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, useId } from 'vue'
import {
  bigEvents,
  bigVal,
  log10Big,
  niceCeilingBig,
  normBig,
  shouldShowTick,
  smoothPath,
  svgMeetClientX,
  type ChartSlot,
} from '../chart'
import { tokensCompact, type Bucket } from '../data'

const props = defineProps<{
  slots: ChartSlot[]
  rows: Bucket[]
  hourly: boolean
  activeIndex?: number
  tabStop: number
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

const W = 680
const H = 216
const padL = 48
const padR = 46
const padT = 14
const padB = 38
const plotW = W - padL - padR
const plotH = H - padT - padB
const rugY = padT + plotH + 6
const rugH = 11

const computedData = computed(() => {
  const count = props.slots.length
  const xOf = (i: number) => (count <= 1 ? padL + plotW / 2 : padL + (i / (count - 1)) * plotW)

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
  const stepX = plotW / Math.max(1, count)
  const rugW = Math.max(3, Math.min(14, stepX * 0.52))

  let yTicks: { y: number; label: string }[] = []
  let layers: { area: string; line: string; stroke: string; fill: string; pts: [number, number][] }[] = []

  const closeArea = (line: string) =>
    count <= 1
      ? ''
      : `${line} L${xOf(count - 1).toFixed(1)},${padT + plotH} L${xOf(0).toFixed(1)},${padT + plotH} Z`

  if (mode.value === 'linear') {
    const yOf = (v: bigint | null) => padT + plotH - normBig(v, ceilTotal) * plotH
    yTicks = [1, 0.5, 0].map((g) => ({
      y: padT + plotH * (1 - g),
      label: g === 0 ? '0' : tokensCompact(String(g === 1 ? ceilTotal : ceilTotal / 2n)),
    }))
    const totalPts = props.slots.map((s, i): [number, number] => [xOf(i), yOf(bigVal(s.bucket, 'total'))])
    const nonCachePts = props.slots.map((s, i): [number, number] => {
      const inp = bigVal(s.bucket, 'input') ?? 0n
      const wr = bigVal(s.bucket, 'cache_write') ?? 0n
      const out = bigVal(s.bucket, 'output') ?? 0n
      return [xOf(i), yOf(inp + wr + out)]
    })
    const outPts = props.slots.map((s, i): [number, number] => [xOf(i), yOf(bigVal(s.bucket, 'output'))])

    const lTotal = smoothPath(totalPts, padT + plotH, padT)
    const lNonCache = smoothPath(nonCachePts, padT + plotH, padT)
    const lOut = smoothPath(outPts, padT + plotH, padT)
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
      if (lv == null) return padT + plotH
      const clamped = Math.max(logMin, Math.min(logMax, lv))
      return padT + plotH - ((clamped - logMin) / span) * plotH
    }
    for (let p = logMin; p <= logMax; p += Math.max(1, Math.floor(span / 2))) {
      yTicks.push({
        y: padT + plotH - ((p - logMin) / span) * plotH,
        label: tokensCompact(String(10n ** BigInt(p))),
      })
    }
    const defs: { key: string; stroke: string; fill: string }[] = [
      { key: 'cache_read', stroke: 'var(--read-bar)', fill: `url(#st-teal-${uid})` },
      { key: 'input', stroke: 'var(--input-bar)', fill: `url(#st-blue-${uid})` },
      { key: 'output', stroke: 'var(--write-bar)', fill: `url(#st-purp-${uid})` },
    ]
    layers = defs.map((d) => {
      const pts = props.slots.map((s, i): [number, number] => [xOf(i), yLog(bigVal(s.bucket, d.key))])
      const line = smoothPath(pts, padT + plotH, padT)
      return { area: closeArea(line), line, stroke: d.stroke, fill: d.fill, pts }
    })
  } else {
    // 100% 构成占比
    const yP = (p: number) => padT + plotH - p * plotH
    yTicks = [1, 0.5, 0].map((g) => ({ y: yP(g), label: `${g * 100}%` }))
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
    const lTop = smoothPath(topPts, padT + plotH, padT)
    const lIn = smoothPath(inPts, padT + plotH, padT)
    const lRead = smoothPath(readPts, padT + plotH, padT)
    layers = [
      { area: closeArea(lTop), line: '', stroke: 'var(--write-bar)', fill: `url(#st-purp-${uid})`, pts: topPts },
      { area: closeArea(lIn), line: lIn, stroke: 'var(--input-bar)', fill: `url(#st-blue-${uid})`, pts: inPts },
      { area: closeArea(lRead), line: lRead, stroke: 'var(--read-bar)', fill: `url(#st-teal-${uid})`, pts: readPts },
    ]
  }

  const cumPts = cumVals.map((v, i): [number, number] => [xOf(i), padT + plotH - normBig(v, ceilCum) * plotH])
  const cumPath = count > 1 && cum > 0n ? smoothPath(cumPts, padT + plotH, padT) : ''

  const zones = props.slots.map((slot, i) => {
    const cx = xOf(i)
    const left = i === 0 ? padL : (xOf(i - 1) + cx) / 2
    const right = i === count - 1 ? W - padR : (cx + xOf(i + 1)) / 2
    const ev = bigEvents(slot.bucket)
    const rugOp = ev > 0n ? 0.18 + normBig(ev, maxEvents > 0n ? maxEvents : 1n) * 0.82 : 0.06
    return {
      slot,
      i,
      cx,
      x: left,
      w: Math.max(4, right - left),
      rugOp,
      showTick: shouldShowTick(i, count, props.hourly),
    }
  })

  return { yTicks, layers, cumPts, cumPath, cumTotalText: cum > 0n ? tokensCompact(String(cum)) : '0', zones, rugW }
})

const activeZone = computed(() =>
  props.activeIndex != null ? computedData.value.zones[props.activeIndex] : undefined,
)

const svgEl = ref<SVGSVGElement>()
let svgRect: DOMRect | null = null
const svgResize = new ResizeObserver(() => {
  svgRect = null
})
onMounted(() => {
  if (svgEl.value) svgResize.observe(svgEl.value)
})
onActivated(() => {
  svgRect = null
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
  return svgMeetClientX(rect, W, H, z.cx)
}

function onZoneOver(event: MouseEvent) {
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
            <line :x1="padL" :y1="t.y" :x2="W - padR" :y2="t.y" class="grid-line" />
            <text :x="padL - 7" :y="t.y + 3.5" text-anchor="end" class="axis-text">{{ t.label }}</text>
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
            :x="W - padR + 6"
            :y="computedData.cumPts[computedData.cumPts.length - 1][1] + 3.5"
            class="cum-label"
          >
            {{ computedData.cumTotalText }}
          </text>
        </g>

        <!-- 请求密度地毯 -->
        <g aria-hidden="true">
          <text :x="padL - 7" :y="rugY + 8.5" text-anchor="end" class="rug-label">请求</text>
          <rect
            v-for="z in computedData.zones"
            :key="'r-' + z.slot.key"
            v-memo="[z.cx, z.rugOp, computedData.rugW]"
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
            v-memo="[z.cx, z.showTick, z.slot.label, activeIndex === z.i]"
            :x="z.cx"
            :y="H - 4"
            text-anchor="middle"
            class="x-tick"
            :class="{ active: activeIndex === z.i }"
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
            v-memo="[z.slot.key, z.slot.title, z.x, z.w, z.i === tabStop]"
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
  font-size: 9.5px;
}
.x-tick.active {
  fill: var(--accent);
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
  font-size: 9.5px;
  font-weight: 600;
}
.rug-label {
  fill: #e08b20;
  font-size: 9px;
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
