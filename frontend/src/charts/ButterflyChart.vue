<script setup lang="ts">
import { computed, useId } from 'vue'
import { bigEvents, bigVal, niceCeilingBig, normBig, shouldShowTick, type ChartSlot } from '../chart'
import { tokensCompact, type Bucket } from '../data'

const props = defineProps<{
  slots: ChartSlot[]
  rows: Bucket[]
  hourly: boolean
  activeIndex?: number
  tabStop: number
}>()

const emit = defineEmits<{
  inspect: [payload: { index: number; rect: DOMRect; type: 'hover' | 'focus' }]
  leave: []
  blur: []
  move: [payload: { event: KeyboardEvent; index: number }]
}>()

const uid = useId()
const W = 680
const H = 224
const padL = 50
const padR = 14
const padT = 14
const padB = 16
const midY = 122
const topH = midY - padT - 10
const botH = H - padB - midY - 14
const plotW = W - padL - padR

const summary = computed(() => {
  let sumIn = 0n
  let sumOut = 0n
  let maxIn = 0n
  let maxOut = 0n
  let maxEvents = 0n
  let hasIn = false
  let hasOut = false

  for (const s of props.slots) {
    const inp = bigVal(s.bucket, 'input_total')
    const out = bigVal(s.bucket, 'output')
    const ev = bigEvents(s.bucket)
    if (inp != null) {
      hasIn = true
      sumIn += inp
      if (inp > maxIn) maxIn = inp
    }
    if (out != null) {
      hasOut = true
      sumOut += out
      if (out > maxOut) maxOut = out
    }
    if (ev > maxEvents) maxEvents = ev
  }

  const ratioPct =
    hasIn && hasOut && sumIn > 0n
      ? (Number((sumOut * 10000n) / sumIn) / 100).toFixed(2) + '%'
      : '—'

  return {
    sumInText: hasIn ? tokensCompact(String(sumIn)) : '—',
    sumOutText: hasOut ? tokensCompact(String(sumOut)) : '—',
    ratioPct,
    ceilIn: niceCeilingBig(maxIn > 0n ? maxIn : 4n),
    ceilOut: niceCeilingBig(maxOut > 0n ? maxOut : 4n),
    maxEvents: maxEvents > 0n ? maxEvents : 1n,
  }
})

const layout = computed(() => {
  const count = Math.max(1, props.slots.length)
  const stepX = plotW / count
  const barW = Math.min(28, Math.max(5, stepX * 0.54))

  const items = props.slots.map((slot, i) => {
    const cx = padL + stepX * (i + 0.5)
    const x = cx - barW / 2
    const inTotal = bigVal(slot.bucket, 'input_total')
    const read = bigVal(slot.bucket, 'cache_read')
    const plain = bigVal(slot.bucket, 'input')
    const write = bigVal(slot.bucket, 'cache_write')
    const out = bigVal(slot.bucket, 'output')
    const ev = bigEvents(slot.bucket)

    const hIn = inTotal != null && inTotal > 0n ? Math.max(3, normBig(inTotal, summary.value.ceilIn) * topH) : inTotal === 0n ? 2 : 0
    const completeParts =
      inTotal != null &&
      inTotal > 0n &&
      read != null &&
      plain != null &&
      write != null &&
      read + plain + write === inTotal

    let hRead = 0
    let hPlain = 0
    let hWrite = 0
    if (completeParts && inTotal && inTotal > 0n) {
      hRead = hIn * normBig(read, inTotal)
      hPlain = hIn * normBig(plain, inTotal)
      hWrite = Math.max(0, hIn - hRead - hPlain)
    } else if (hIn > 0) {
      hPlain = hIn
    }

    const yRead = midY - 10 - hRead
    const yPlain = yRead - hPlain
    const yWrite = yPlain - hWrite

    const hOut = out != null && out > 0n ? Math.max(3, normBig(out, summary.value.ceilOut) * botH) : out === 0n ? 2 : 0
    const reqR = ev > 0n ? 1.8 + normBig(ev, summary.value.maxEvents) * 3.2 : 0

    return {
      slot,
      i,
      cx,
      x,
      barW,
      hIn,
      hRead,
      hPlain,
      hWrite,
      yRead,
      yPlain,
      yWrite,
      completeParts,
      hOut,
      reqR,
      unknownIn: Boolean(slot.bucket && inTotal == null),
      unknownOut: Boolean(slot.bucket && out == null),
      showTick: shouldShowTick(i, count, props.hourly),
    }
  })

  return { stepX, items }
})

function onInteract(event: Event, index: number, type: 'hover' | 'focus') {
  const target = event.currentTarget as Element
  emit('inspect', { index, rect: target.getBoundingClientRect(), type })
}

function onKey(event: KeyboardEvent, index: number) {
  emit('move', { event, index })
}
</script>

<template>
  <div class="bf-wrap">
    <div class="bf-banner">
      <span>▲ 输入合计 <b>{{ summary.sumInText }}</b></span>
      <span class="ratio-pill">产出比 {{ summary.ratioPct }} · 下轴独立放大</span>
      <span>▼ 输出 <b class="out-num">{{ summary.sumOutText }}</b></span>
    </div>
    <div class="stage" @mouseleave="emit('leave')">
      <svg
        class="chart-svg"
        :viewBox="`0 0 ${W} ${H}`"
        preserveAspectRatio="xMidYMid meet"
        role="group"
        :aria-label="hourly ? '分时镜像蝶形图，左右方向键切换时段' : '每日镜像蝶形图，左右方向键切换日期'"
      >
        <defs>
          <linearGradient :id="`bf-read-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#53d4c7" />
            <stop offset="100%" stop-color="var(--read-bar)" stop-opacity="0.82" />
          </linearGradient>
          <linearGradient :id="`bf-out-${uid}`" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--output-light)" stop-opacity="0.78" />
            <stop offset="100%" stop-color="var(--focus)" />
          </linearGradient>
        </defs>

        <!-- 上下对称网格 -->
        <g aria-hidden="true">
          <template v-for="g in [0.5, 1]" :key="'in-' + g">
            <line :x1="padL" :y1="midY - 10 - topH * g" :x2="W - padR" :y2="midY - 10 - topH * g" class="grid-line" />
            <text :x="padL - 7" :y="midY - 10 - topH * g + 3.5" text-anchor="end" class="axis-in">
              {{ tokensCompact(String(g === 1 ? summary.ceilIn : summary.ceilIn / 2n)) }}
            </text>
          </template>
          <template v-for="g in [0.5, 1]" :key="'out-' + g">
            <line :x1="padL" :y1="midY + 14 + botH * g" :x2="W - padR" :y2="midY + 14 + botH * g" class="grid-line" />
            <text :x="padL - 7" :y="midY + 14 + botH * g + 3.5" text-anchor="end" class="axis-out">
              {{ tokensCompact(String(g === 1 ? summary.ceilOut : summary.ceilOut / 2n)) }}
            </text>
          </template>
          <rect :x="padL" :y="midY - 8" :width="plotW" height="20" rx="5" class="mid-track" />
        </g>

        <line
          v-if="activeIndex != null && layout.items[activeIndex]"
          :x1="layout.items[activeIndex].cx"
          :y1="padT"
          :x2="layout.items[activeIndex].cx"
          :y2="H - padB"
          class="guide-line"
        />

        <g :class="{ inspecting: activeIndex != null }">
          <g
            v-for="item in layout.items"
            :key="item.slot.key"
            class="col"
            :class="{ selected: activeIndex === item.i }"
          >
            <!-- 上半：输入构成 -->
            <template v-if="item.hIn > 0">
              <rect
                v-if="item.hRead > 0.3"
                class="bar"
                :x="item.x"
                :y="item.yRead"
                :width="item.barW"
                :height="item.hRead"
                rx="2"
                :fill="`url(#bf-read-${uid})`"
              />
              <rect
                v-if="item.hPlain > 0.3"
                class="bar"
                :x="item.x"
                :y="item.yPlain"
                :width="item.barW"
                :height="Math.max(1.6, item.hPlain)"
                rx="1.5"
                fill="var(--input-bar)"
              />
              <rect
                v-if="item.hWrite > 0.3"
                class="bar"
                :x="item.x"
                :y="item.yWrite"
                :width="item.barW"
                :height="Math.max(1.4, item.hWrite)"
                rx="1.5"
                fill="var(--write-bar)"
              />
            </template>
            <text v-else-if="item.unknownIn" :x="item.cx" :y="midY - 14" text-anchor="middle" class="unknown-mark">—</text>

            <!-- 下半：输出独立镜像 -->
            <rect
              v-if="item.hOut > 0"
              class="bar down"
              :x="item.x"
              :y="midY + 14"
              :width="item.barW"
              :height="item.hOut"
              rx="2.5"
              :fill="`url(#bf-out-${uid})`"
            />
            <text v-else-if="item.unknownOut" :x="item.cx" :y="midY + 26" text-anchor="middle" class="unknown-mark">—</text>

            <!-- 请求密度点 -->
            <circle
              v-if="item.reqR > 0"
              :cx="item.cx"
              :cy="midY + 14 + item.hOut + 5.5"
              :r="item.reqR"
              class="req-dot"
            />

            <!-- 中轴时间刻度 -->
            <text
              v-if="item.showTick"
              :x="item.cx"
              :y="midY + 5"
              text-anchor="middle"
              class="mid-tick"
              :class="{ active: activeIndex === item.i }"
            >
              {{ item.slot.label }}
            </text>
          </g>
        </g>

        <g>
          <rect
            v-for="item in layout.items"
            :key="'z-' + item.slot.key"
            class="slot-zone"
            :x="padL + layout.stepX * item.i"
            :y="padT"
            :width="layout.stepX"
            :height="H - padT - padB"
            role="img"
            :aria-label="item.slot.title"
            :tabindex="item.i === tabStop ? 0 : -1"
            @mouseenter="onInteract($event, item.i, 'hover')"
            @focus="onInteract($event, item.i, 'focus')"
            @blur="emit('blur')"
            @keydown="onKey($event, item.i)"
          />
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
.bf-wrap {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  gap: 6px;
}
.bf-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  background: var(--hover);
  border-radius: var(--radius);
  padding: 4px 10px;
  font-size: var(--caption);
  color: var(--muted);
}
.bf-banner b {
  color: var(--text);
  font-weight: 600;
  margin-left: 3px;
}
.bf-banner .out-num {
  color: var(--accent);
}
.ratio-pill {
  background: var(--selection);
  color: var(--accent);
  font-weight: 600;
  font-size: 0.6875rem;
  padding: 1px 8px;
  border-radius: var(--pill);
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
.axis-in {
  fill: var(--read-bar);
  font-size: 9.5px;
}
.axis-out {
  fill: var(--accent);
  font-size: 9.5px;
}
.mid-track {
  fill: var(--hover);
}
.mid-tick {
  fill: var(--muted);
  font-size: 9.5px;
  font-weight: 500;
}
.mid-tick.active {
  fill: var(--accent);
  font-weight: 700;
}
.guide-line {
  stroke: var(--accent);
  stroke-width: 1;
  stroke-dasharray: 3 3;
  stroke-opacity: 0.55;
}
.col {
  transition: opacity 150ms ease;
}
.inspecting .col:not(.selected) {
  opacity: 0.32;
}
.bar {
  transform-box: fill-box;
  transform-origin: bottom;
  animation: grow 240ms var(--ease-apple);
}
.bar.down {
  transform-origin: top;
}
@keyframes grow {
  from { transform: scaleY(0); }
}
.unknown-mark {
  fill: var(--muted);
  font-size: 10px;
}
.req-dot {
  fill: #e08b20;
  opacity: 0.85;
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
  .bf-wrap { gap: 2px; }
  .bf-banner { display: none; }
  .stage { min-height: 0; height: 132px; max-height: 132px; }
}
</style>
