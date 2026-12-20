<script setup lang="ts">
import { computed, onActivated, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import {
  avgTokensPerEvent,
  bigEvents,
  bigVal,
  cacheHitPercent,
  niceCeilingBig,
  normBig,
  smoothPath,
  type ChartSlot,
} from '../chart'
import { number, tokensCompact, type Bucket } from '../data'
import { estimateTextWidth } from './chartUi'

const props = defineProps<{
  slots: ChartSlot[]
  rows: Bucket[]
  hourly: boolean
  activeIndex?: number
  tabStop: number
  locked?: boolean
  action?: { date: string; label: string } | null
}>()

const emit = defineEmits<{
  inspect: [payload: { index: number; anchorX?: number; type: 'hover' | 'focus' }]
  leave: []
  blur: []
  move: [payload: { event: KeyboardEvent; index: number }]
  lock: [index: number]
  unlock: []
  drill: [date: string]
}>()

const uid = useId()
// 坐标系随每条迷你轨道实际尺寸自适应，压缩高度下仍保持刻度实际像素大小。
const size = ref({ w: 320, h: 74 })
const W = computed(() => size.value.w)
const H = computed(() => size.value.h)
const padL = 5
const padR = 5
const padT = 4
const padB = 16
const pW = computed(() => Math.max(30, W.value - padL - padR))
const pH = computed(() => Math.max(8, H.value - padT - padB))

const model = computed(() => {
  const count = Math.max(1, props.slots.length)
  const stepX = pW.value / count
  const xOf = (i: number) => padL + stepX * (i + 0.5)
  const bw = Math.min(16, Math.max(2.5, stepX * 0.56))

  let sumTot = 0n
  let hasTot = false
  let maxTot = 0n
  let sumOut = 0n
  let hasOut = false
  let maxOut = 0n
  let sumRead = 0n
  let sumInTot = 0n
  let sumEv = 0n
  let maxEv = 0n
  let maxAvg = 0n

  const perReq: (bigint | null)[] = []
  const hitPcts: (number | null)[] = []

  for (const s of props.slots) {
    const t = bigVal(s.bucket, 'total')
    const o = bigVal(s.bucket, 'output')
    const r = bigVal(s.bucket, 'cache_read')
    const it = bigVal(s.bucket, 'input_total')
    const ev = bigEvents(s.bucket)
    if (t != null) {
      hasTot = true
      sumTot += t
      if (t > maxTot) maxTot = t
    }
    if (o != null) {
      hasOut = true
      sumOut += o
      if (o > maxOut) maxOut = o
    }
    if (r != null && it != null) {
      sumRead += r
      sumInTot += it
    }
    sumEv += ev
    if (ev > maxEv) maxEv = ev
    const a = avgTokensPerEvent(s.bucket)
    perReq.push(a)
    if (a != null && a > maxAvg) maxAvg = a
    hitPcts.push(cacheHitPercent(s.bucket))
  }

  const ceilTot = niceCeilingBig(maxTot > 0n ? maxTot : 4n)
  const ceilOut = niceCeilingBig(maxOut > 0n ? maxOut : 4n)
  const ceilEv = niceCeilingBig(maxEv > 0n ? maxEv : 4n)
  const ceilAvg = niceCeilingBig(maxAvg > 0n ? maxAvg : 4n)

  const plotH = pH.value
  const baseY = padT + plotH
  const totBars = props.slots.map((s, i) => {
    const t = bigVal(s.bucket, 'total')
    const h = t != null && t > 0n ? Math.max(2, normBig(t, ceilTot) * plotH) : t === 0n ? 1.5 : 0
    return { x: xOf(i) - bw / 2, y: baseY - h, w: bw, h, i }
  })

  const outPts = props.slots.map((s, i): [number, number] => [
    xOf(i),
    baseY - normBig(bigVal(s.bucket, 'output'), ceilOut) * plotH,
  ])
  const outLine = count > 1 ? smoothPath(outPts, baseY, padT) : ''
  const outArea =
    count > 1 ? `${outLine} L${xOf(count - 1).toFixed(1)},${baseY} L${xOf(0).toFixed(1)},${baseY} Z` : ''

  // 缓存命中率曲线（0..100%，低于 85% 标警示点）
  const yHit = (pct: number | null) =>
    pct == null ? baseY : baseY - (Math.max(0, Math.min(100, pct)) / 100) * plotH
  const hitPts = hitPcts.map((p, i): [number, number] => [xOf(i), yHit(p)])
  const hitLine = count > 1 ? smoothPath(hitPts, baseY, padT) : ''
  const hitArea =
    count > 1 ? `${hitLine} L${xOf(count - 1).toFixed(1)},${baseY} L${xOf(0).toFixed(1)},${baseY} Z` : ''
  const y90 = yHit(90)
  const lowHits = hitPcts
    .map((p, i) => (p != null && p < 85 ? { cx: hitPts[i][0], cy: hitPts[i][1], i } : null))
    .filter((x): x is { cx: number; cy: number; i: number } => x != null)

  const evBars = props.slots.map((s, i) => {
    const ev = bigEvents(s.bucket)
    const h = ev > 0n ? Math.max(2, normBig(ev, ceilEv) * plotH) : 0
    return { x: xOf(i) - bw / 2, y: baseY - h, w: bw, h, i }
  })
  const avgPts = perReq.map((a, i): [number, number] => [xOf(i), baseY - normBig(a, ceilAvg) * plotH])
  const avgLine = count > 1 && maxAvg > 0n ? smoothPath(avgPts, baseY, padT) : ''

  const axisLabels: { i: number; x: number; label: string; anchor: string }[] = []
  if (count === 1) {
    axisLabels.push({ i: 0, x: xOf(0), label: props.slots[0].label, anchor: 'middle' })
  } else {
    const last = count - 1
    const first = { i: 0, x: xOf(0), label: props.slots[0].label, anchor: 'start' }
    const final = { i: last, x: xOf(last), label: props.slots[last].label, anchor: 'end' }
    const firstW = estimateTextWidth(first.label, 11)
    const finalW = estimateTextWidth(final.label, 11)
    if (final.x - finalW - (first.x + firstW) >= 8) {
      axisLabels.push(first, final)
      const midI = Math.floor(count / 2)
      if (midI > 0 && midI < last) {
        const mid = {
          i: midI,
          x: xOf(midI),
          label: props.slots[midI].label,
          anchor: 'middle',
        }
        const midW = estimateTextWidth(mid.label, 11)
        const firstEnd = first.x + firstW
        const finalStart = final.x - finalW
        if (mid.x - midW / 2 >= firstEnd + 8 && finalStart >= mid.x + midW / 2 + 8) {
          axisLabels.splice(1, 0, mid)
        }
      }
    } else {
      axisLabels.push(final)
    }
  }

  const avgHitText =
    sumInTot > 0n ? (Number((sumRead * 1000n) / sumInTot) / 10).toFixed(1) + '%' : '—'
  const outShareText =
    hasTot && hasOut && sumTot > 0n
      ? `占 ${(Number((sumOut * 10000n) / sumTot) / 100).toFixed(2)}%`
      : '—'
  const avgPerReqText = hasTot && sumEv > 0n ? `均 ${tokensCompact(String(sumTot / sumEv))}/次` : '—'

  return {
    stepX,
    xOf,
    totBars,
    outLine,
    outArea,
    hitLine,
    hitArea,
    y90,
    lowHits,
    evBars,
    avgLine,
    axisLabels,
    defaults: {
      totVal: hasTot ? tokensCompact(String(sumTot)) : '—',
      totSub: '窗口总计',
      outVal: hasOut ? tokensCompact(String(sumOut)) : '—',
      outSub: outShareText,
      hitVal: avgHitText,
      hitSub: '基准 90%',
      reqVal: number(String(sumEv)) + ' 次',
      reqSub: avgPerReqText,
    },
  }
})

type Readout = {
  totVal: string
  totSub: string
  outVal: string
  outSub: string
  hitVal: string
  hitSub: string
  reqVal: string
  reqSub: string
}

// 懒缓存每个时槽的四轨读数，左右扫过四条轨道时零重复 BigInt 计算。
const readoutCache = new Map<number, Readout>()
watch(() => props.slots, () => readoutCache.clear())

const readout = computed<Readout>(() => {
  const idx = props.activeIndex
  if (idx == null || !props.slots[idx]) return model.value.defaults
  const hit = readoutCache.get(idx)
  if (hit) return hit
  const s = props.slots[idx]
  const t = bigVal(s.bucket, 'total')
  const it = bigVal(s.bucket, 'input_total')
  const o = bigVal(s.bucket, 'output')
  const r = bigVal(s.bucket, 'cache_read')
  const ev = bigEvents(s.bucket)
  const hr = cacheHitPercent(s.bucket)
  const avg = avgTokensPerEvent(s.bucket)
  const out: Readout = {
    totVal: t != null ? tokensCompact(String(t)) : '—',
    totSub: it != null ? `输入 ${tokensCompact(String(it))}` : s.bucket ? '未知' : '无事件',
    outVal: o != null ? tokensCompact(String(o)) : '—',
    outSub: t != null && o != null && t > 0n ? `${(Number((o * 10000n) / t) / 100).toFixed(2)}%` : '—',
    hitVal: hr != null ? hr.toFixed(1) + '%' : '—',
    hitSub: r != null ? `读 ${tokensCompact(String(r))}` : '—',
    reqVal: number(String(ev)) + ' 次',
    reqSub: avg != null ? `均 ${tokensCompact(String(avg))}/次` : '—',
  }
  readoutCache.set(idx, out)
  return out
})

const cursorX = computed(() =>
  props.activeIndex != null && props.slots[props.activeIndex] ? model.value.xOf(props.activeIndex) : null,
)

const cursorStyle = computed(() =>
  cursorX.value != null ? { transform: `translateX(${cursorX.value}px)` } : undefined,
)

const sparkEl = ref<SVGSVGElement>()
function syncSize(width?: number, height?: number) {
  if (width == null || height == null) {
    const rect = sparkEl.value?.getBoundingClientRect()
    if (!rect || rect.width <= 0 || rect.height <= 0) return
    width = rect.width
    height = rect.height
  }
  const w = Math.round(width)
  const h = Math.round(height)
  if (w > 0 && h > 0 && (w !== size.value.w || h !== size.value.h)) size.value = { w, h }
}
let sparkResize: ResizeObserver | null = null
onMounted(() => {
  const el = sparkEl.value
  if (!el) return
  syncSize()
  sparkResize = new ResizeObserver((entries) => {
    const box = entries[0]?.contentRect
    if (box) syncSize(box.width, box.height)
  })
  sparkResize.observe(el)
})
onActivated(() => syncSize())
onUnmounted(() => {
  sparkResize?.disconnect()
  sparkResize = null
})

function toggleLock() {
  const idx = props.activeIndex
  if (idx == null || !props.slots[idx]) return
  if (props.locked) emit('unlock')
  else emit('lock', idx)
}

function onZoneOver(event: MouseEvent) {
  if (props.locked) return
  const target = event.target as Element | null
  const raw = target?.getAttribute('data-i')
  if (raw == null) return
  const index = Number(raw)
  if (index === props.activeIndex) return
  emit('inspect', { index, type: 'hover' })
}

function onFocus(index: number) {
  emit('inspect', { index, type: 'focus' })
}

function onKey(event: KeyboardEvent, index: number) {
  emit('move', { event, index })
}
</script>

<template>
  <div
    class="spark-wrap"
    :class="{ locked }"
    role="group"
    :aria-label="hourly ? '分时四轨联动仪表，左右方向键切换时段' : '每日四轨联动仪表，左右方向键切换日期'"
    @mouseleave="emit('leave')"
  >
    <div class="focus-strip">
      <span v-if="activeIndex != null && slots[activeIndex]" class="focus-badge" :class="{ locked }">
        {{ slots[activeIndex].title }}
      </span>
      <span v-else class="muted">悬停或方向键扫描 4 条联动轨道</span>
      <div v-if="activeIndex != null && slots[activeIndex]" class="strip-actions">
        <button
          type="button"
          class="strip-btn lock-btn"
          :class="{ on: locked }"
          :aria-pressed="locked"
          :data-action="locked ? 'close-lock' : undefined"
          :title="locked ? '解锁当前点（Esc）' : '锁定当前点'"
          @click="toggleLock"
        >
          {{ locked ? '解锁' : '锁定' }}
        </button>
        <button
          v-if="locked && action"
          type="button"
          class="strip-btn drill-btn"
          data-action="drill-day"
          :data-date="action.date"
          @click="emit('drill', action.date)"
        >
          {{ action.label }}
        </button>
      </div>
    </div>

    <div class="grid" @mouseover="onZoneOver">
      <!-- 轨道 1：总 Token -->
      <div class="panel">
        <div class="p-head">
          <span class="p-name"><i style="background:var(--focus)"></i>总 Token</span>
          <span class="p-val"><b>{{ readout.totVal }}</b><em>{{ readout.totSub }}</em></span>
        </div>
        <svg ref="sparkEl" class="mini-svg" :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="xMidYMid meet">
          <defs>
            <linearGradient :id="`sp-blue-${uid}`" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="var(--input-light)" />
              <stop offset="100%" stop-color="var(--focus)" />
            </linearGradient>
          </defs>
          <line :x1="padL" :y1="padT + pH" :x2="W - padR" :y2="padT + pH" class="base" />
          <g :class="{ inspecting: activeIndex != null }">
            <rect
              v-for="b in model.totBars"
              :key="b.i"
              v-memo="[b, activeIndex === b.i]"
              class="sp-bar"
              :class="{ active: activeIndex === b.i }"
              :x="b.x"
              :y="b.y"
              :width="b.w"
              :height="b.h"
              rx="2"
              :fill="`url(#sp-blue-${uid})`"
            />
          </g>
          <text
            v-for="a in model.axisLabels"
            :key="'a1-' + a.i"
            :x="a.x"
            :y="H - 3"
            :data-i="a.i"
            :text-anchor="a.anchor"
            class="ax"
          >{{ a.label }}</text>
          <line v-show="cursorX != null" x1="0" :y1="padT" x2="0" :y2="padT + pH" class="cursor" :style="cursorStyle" />
          <rect
            v-for="(s, i) in slots"
            :key="'z1-' + s.key"
            v-memo="[s.key, s.title, i === tabStop, model.stepX, H]"
            class="zone"
            :data-i="i"
            :x="padL + model.stepX * i"
            y="0"
            :width="model.stepX"
            :height="H"
            role="img"
            :aria-label="s.title"
            :tabindex="i === tabStop ? 0 : -1"
            @focus="onFocus(i)"
            @blur="emit('blur')"
            @keydown="onKey($event, i)"
          />
        </svg>
      </div>

      <!-- 轨道 2：输出 Token 独立放大 -->
      <div class="panel">
        <div class="p-head">
          <span class="p-name"><i style="background:var(--write-bar)"></i>输出 (独立放大)</span>
          <span class="p-val"><b>{{ readout.outVal }}</b><em>{{ readout.outSub }}</em></span>
        </div>
        <svg class="mini-svg" :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="xMidYMid meet">
          <defs>
            <linearGradient :id="`sp-purp-${uid}`" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="var(--write-bar)" stop-opacity="0.45" />
              <stop offset="100%" stop-color="var(--write-bar)" stop-opacity="0.03" />
            </linearGradient>
          </defs>
          <line :x1="padL" :y1="padT + pH" :x2="W - padR" :y2="padT + pH" class="base" />
          <path v-if="model.outArea" :d="model.outArea" :fill="`url(#sp-purp-${uid})`" />
          <path v-if="model.outLine" :d="model.outLine" fill="none" stroke="var(--write-bar)" stroke-width="1.9" />
          <text
            v-for="a in model.axisLabels"
            :key="'a2-' + a.i"
            :x="a.x"
            :y="H - 3"
            :data-i="a.i"
            :text-anchor="a.anchor"
            class="ax"
          >{{ a.label }}</text>
          <line v-show="cursorX != null" x1="0" :y1="padT" x2="0" :y2="padT + pH" class="cursor" :style="cursorStyle" />
          <rect
            v-for="(s, i) in slots"
            :key="'z2-' + s.key"
            v-memo="[s.key, model.stepX, H]"
            class="zone"
            :data-i="i"
            :x="padL + model.stepX * i"
            y="0"
            :width="model.stepX"
            :height="H"
          />
        </svg>
      </div>

      <!-- 轨道 3：缓存命中率 -->
      <div class="panel">
        <div class="p-head">
          <span class="p-name"><i style="background:var(--read-bar)"></i>缓存命中率</span>
          <span class="p-val"><b>{{ readout.hitVal }}</b><em>{{ readout.hitSub }}</em></span>
        </div>
        <svg class="mini-svg" :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="xMidYMid meet">
          <defs>
            <linearGradient :id="`sp-teal-${uid}`" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="var(--read-bar)" stop-opacity="0.4" />
              <stop offset="100%" stop-color="var(--read-bar)" stop-opacity="0.03" />
            </linearGradient>
          </defs>
          <line :x1="padL" :y1="padT + pH" :x2="W - padR" :y2="padT + pH" class="base" />
          <line :x1="padL" :y1="model.y90" :x2="W - padR" :y2="model.y90" class="ref-line" />
          <path v-if="model.hitArea" :d="model.hitArea" :fill="`url(#sp-teal-${uid})`" />
          <path v-if="model.hitLine" :d="model.hitLine" fill="none" stroke="var(--read-bar)" stroke-width="1.9" />
          <circle
            v-for="pt in model.lowHits"
            :key="'lh-' + pt.i"
            :cx="pt.cx"
            :cy="pt.cy"
            r="2.8"
            fill="#e08b20"
            stroke="var(--surface)"
            stroke-width="1.2"
          />
          <text
            v-for="a in model.axisLabels"
            :key="'a3-' + a.i"
            :x="a.x"
            :y="H - 3"
            :data-i="a.i"
            :text-anchor="a.anchor"
            class="ax"
          >{{ a.label }}</text>
          <line v-show="cursorX != null" x1="0" :y1="padT" x2="0" :y2="padT + pH" class="cursor" :style="cursorStyle" />
          <rect
            v-for="(s, i) in slots"
            :key="'z3-' + s.key"
            v-memo="[s.key, model.stepX, H]"
            class="zone"
            :data-i="i"
            :x="padL + model.stepX * i"
            y="0"
            :width="model.stepX"
            :height="H"
          />
        </svg>
      </div>

      <!-- 轨道 4：请求数 & 单次均耗 -->
      <div class="panel">
        <div class="p-head">
          <span class="p-name"><i style="background:#e08b20"></i>请求 &amp; 单次均耗</span>
          <span class="p-val"><b>{{ readout.reqVal }}</b><em>{{ readout.reqSub }}</em></span>
        </div>
        <svg class="mini-svg" :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="xMidYMid meet">
          <line :x1="padL" :y1="padT + pH" :x2="W - padR" :y2="padT + pH" class="base" />
          <g :class="{ inspecting: activeIndex != null }">
            <rect
              v-for="b in model.evBars"
              :key="b.i"
              v-memo="[b, activeIndex === b.i]"
              :x="b.x"
              :y="b.y"
              :width="b.w"
              :height="b.h"
              rx="1.8"
              class="ev-bar sp-bar"
              :class="{ active: activeIndex === b.i }"
            />
          </g>
          <path v-if="model.avgLine" :d="model.avgLine" fill="none" stroke="#e08b20" stroke-width="1.8" />
          <text
            v-for="a in model.axisLabels"
            :key="'a4-' + a.i"
            :x="a.x"
            :y="H - 3"
            :data-i="a.i"
            :text-anchor="a.anchor"
            class="ax"
          >{{ a.label }}</text>
          <line v-show="cursorX != null" x1="0" :y1="padT" x2="0" :y2="padT + pH" class="cursor" :style="cursorStyle" />
          <rect
            v-for="(s, i) in slots"
            :key="'z4-' + s.key"
            v-memo="[s.key, model.stepX, H]"
            class="zone"
            :data-i="i"
            :x="padL + model.stepX * i"
            y="0"
            :width="model.stepX"
            :height="H"
          />
        </svg>
      </div>
    </div>
  </div>
</template>

<style scoped>
.spark-wrap {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  gap: 6px;
}
.focus-strip {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  font-size: 0.6875rem;
  contain: layout style;
}
.focus-strip .muted {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.focus-badge {
  background: var(--selection);
  color: var(--accent);
  font-weight: 600;
  padding: 1px 8px;
  border-radius: var(--pill);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.focus-badge.locked {
  box-shadow: inset 0 0 0 1px var(--highlight);
}
.strip-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-left: auto;
  flex: none;
}
.strip-btn {
  height: 20px;
  padding: 0 8px;
  border: 1px solid var(--border);
  border-radius: var(--pill);
  background: var(--surface);
  color: var(--muted);
  font-size: 0.6875rem;
  line-height: 1;
  flex: none;
  transition: background-color 120ms ease, color 120ms ease, border-color 120ms ease;
}
.strip-btn:where(:enabled:hover) {
  background: var(--hover);
  color: var(--text);
}
.lock-btn.on,
.drill-btn {
  border-color: transparent;
  background: var(--selection);
  color: var(--accent);
  font-weight: 600;
}
.lock-btn.on:where(:enabled:hover),
.drill-btn:where(:enabled:hover) {
  background: var(--highlight);
  color: var(--accent);
}
.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  flex: 1;
  min-height: 0;
}
.panel {
  display: flex;
  flex-direction: column;
  background: var(--hover);
  border: 1px solid var(--rule);
  border-radius: 10px;
  padding: 6px 8px 4px;
  min-width: 0;
  contain: layout style;
}
.p-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px;
  margin-bottom: 2px;
}
.p-name {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 0.6875rem;
  color: var(--muted);
  white-space: nowrap;
}
.p-name i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: none;
}
.p-val {
  display: inline-flex;
  align-items: baseline;
  gap: 4px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.p-val b {
  font-size: var(--caption);
  font-weight: 650;
  color: var(--text);
}
.p-val em {
  font-style: normal;
  font-size: 0.625rem;
  color: var(--tertiary);
}
.mini-svg {
  width: 100%;
  height: 64px;
  flex: none;
  stroke-width: initial;
  overflow: visible;
}
.base {
  stroke: var(--rule);
  stroke-width: 1;
}
.ref-line {
  stroke: var(--read-bar);
  stroke-width: 1;
  stroke-dasharray: 3 3;
  stroke-opacity: 0.55;
}
.sp-bar {
  opacity: 0.95;
}
.ev-bar {
  fill: var(--quiet);
  opacity: 0.9;
}
.inspecting .sp-bar:not(.active) {
  opacity: 0.35;
}
.ax {
  fill: var(--tertiary);
  font-size: 11px;
}
.cursor {
  stroke: var(--accent);
  stroke-width: 1.2;
  stroke-opacity: 0.78;
}
.zone {
  fill: transparent;
  cursor: crosshair;
}
.zone:focus-visible {
  outline: none;
  stroke: var(--focus);
  stroke-width: 1;
  stroke-dasharray: 2 2;
}
@media (max-height: 740px) {
  .spark-wrap { gap: 2px; }
  .focus-strip { height: 18px; gap: 4px; font-size: 0.6875rem; }
  .focus-badge { padding: 0 6px; }
  .strip-actions { gap: 4px; }
  .strip-btn { height: 17px; padding: 0 6px; }
  .grid { gap: 3px; }
  .panel { padding: 2px 6px 1px; }
  .p-head { margin-bottom: 0; }
  .mini-svg { height: 36px; }
}
</style>
