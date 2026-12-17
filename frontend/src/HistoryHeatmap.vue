<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  note,
  number,
  tokens,
  value,
  type HeatmapCell,
  type HeatmapGrid,
  type Summary,
} from './data'

const props = defineProps<{
  grid: HeatmapGrid
  summary: Summary
}>()
const emit = defineEmits<{
  drillDay: [date: string]
}>()

const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const activeDaysText = computed(() => number(String(props.grid.activeDays)))
const totalTokensText = computed(() => tokens(value(props.summary)))
const totalExactTip = computed(() => exactTip(value(props.summary)))
const compactHeatmap = computed(() => props.grid.weeks.length < 20)

// 预计算每个热力格子的无障碍描述，避免鼠标移动时重复执行 BigInt 格式化。
const cellLabels = computed(() => {
  const map = new Map<string, string>()
  for (const week of props.grid.weeks) {
    for (const cell of week) {
      if (cell.outOfRange) continue
      if (!cell.bucket) {
        map.set(cell.date, cell.date + ' 无事件')
        continue
      }
      const parts = [
        '总 Token ' + tokens(value(cell.bucket)),
        note(cell.bucket),
        number(cell.bucket.event_count) + ' 次请求',
      ].filter(Boolean)
      map.set(cell.date, cell.date + ' ' + parts.join('，'))
    }
  }
  return map
})

const heatCard = ref<HTMLElement>()
const heatScroll = ref<HTMLElement>()
const hovered = ref<HeatmapCell>()
const tipLeft = ref(12)
const tipTop = ref(10)
const alignLeft = ref(false)
const tipBelow = ref(false)
let cardRect: DOMRect | null = null

const hoveredDetail = computed(() => {
  const cell = hovered.value
  if (!cell) return undefined
  if (!cell.bucket) return { date: cell.date, hasBucket: false as const }
  return {
    date: cell.date,
    hasBucket: true as const,
    events: number(cell.bucket.event_count),
    inputTotal: tokens(value(cell.bucket, 'input_total')),
    output: tokens(value(cell.bucket, 'output')),
    total: tokens(value(cell.bucket)),
    note: note(cell.bucket),
  }
})

watch(
  [heatScroll, () => props.grid],
  ([el]) => {
    if (el) el.scrollLeft = el.scrollWidth
  },
  { flush: 'post' },
)

function updateCardRect() {
  cardRect = heatCard.value?.getBoundingClientRect() ?? null
}

function inspectCell(event: Event, cell: HeatmapCell) {
  if (cell.outOfRange) return
  const target = event.currentTarget as HTMLElement
  const bounds = cardRect ?? heatCard.value!.getBoundingClientRect()
  cardRect = bounds
  const rect = target.getBoundingClientRect()
  const anchorX = rect.left + rect.width / 2 - bounds.left
  const below = rect.top - bounds.top < 116
  const leftSide = anchorX > bounds.width / 2
  const tipWidth = Math.min(256, Math.max(0, bounds.width - 24))
  const rawX = leftSide ? anchorX - tipWidth - 14 : anchorX + 14
  const maxX = Math.max(12, bounds.width - tipWidth - 12)
  tipLeft.value = Math.min(maxX, Math.max(12, rawX))
  tipBelow.value = below
  tipTop.value = below ? rect.bottom - bounds.top + 10 : Math.max(10, rect.top - bounds.top - 10)
  alignLeft.value = leftSide
  hovered.value = cell
}

function clearTip() {
  hovered.value = undefined
}

const resize = new ResizeObserver(() => {
  cardRect = null
  clearTip()
})
onMounted(() => {
  if (heatCard.value) {
    resize.observe(heatCard.value)
    updateCardRect()
  }
})
onUnmounted(() => resize.disconnect())
</script>

<template>
  <section ref="heatCard" class="card heatmap-card" aria-label="用量热力图">
    <div class="section-head">
      <div class="section-title">
        <h2>用量热力图</h2>
        <span class="pill">活跃 {{ activeDaysText }} 天</span>
        <span class="pill" :title="totalExactTip">
          累计 {{ totalTokensText }}
        </span>
      </div>
      <div class="heat-legend" aria-hidden="true">
        <span>少</span>
        <i class="cell level-0"></i>
        <i class="cell level-1"></i>
        <i class="cell level-2"></i>
        <i class="cell level-3"></i>
        <i class="cell level-4"></i>
        <span>多</span>
      </div>
    </div>
    <p v-if="grid.clipped" class="clip-hint">
      热力图展示最近 1 年（{{ grid.windowStart }} – {{ grid.windowEnd }}），极值与下方统计覆盖所选全部范围。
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
        @mouseenter="updateCardRect"
        @mouseleave="clearTip"
        @scroll.passive="clearTip"
      >
        <div class="heat-board" :style="{ '--weeks': grid.weeks.length }">
          <div class="months" aria-hidden="true">
            <span
              v-for="m in grid.months"
              :key="m.week"
              :style="{ gridColumnStart: m.week + 1 }"
            >{{ m.label }}</span>
          </div>
          <div class="weeks" role="grid" aria-label="每日用量热力图">
            <div v-for="(week, wi) in grid.weeks" :key="wi" class="week" role="row">
              <button
                v-for="cell in week"
                :key="cell.date"
                v-memo="[cell, hovered?.date === cell.date]"
                type="button"
                class="cell"
                :class="[
                  'level-' + cell.level,
                  { out: cell.outOfRange, unknown: cell.unknown, active: hovered?.date === cell.date },
                ]"
                :disabled="cell.outOfRange"
                :tabindex="cell.outOfRange ? -1 : 0"
                :aria-label="cell.outOfRange ? undefined : cellLabels.get(cell.date)"
                @mouseenter="inspectCell($event, cell)"
                @focus="inspectCell($event, cell)"
                @blur="clearTip"
                @click="!cell.outOfRange && cell.bucket && emit('drillDay', cell.date)"
              ></button>
            </div>
          </div>
        </div>
      </div>
    </div>
    <div
      v-if="hoveredDetail"
      class="tip"
      :class="{ left: alignLeft, below: tipBelow }"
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
        <div>
          总 Token<b>{{ hoveredDetail.total }}</b>
          <small v-if="hoveredDetail.note">{{ hoveredDetail.note }}</small>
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
}
.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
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
  font-size: var(--caption);
  color: var(--muted);
}
.heat-legend .cell {
  width: 11px;
  height: 11px;
  pointer-events: none;
}
.clip-hint {
  margin-top: 6px;
  color: var(--muted);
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
  transition: transform 120ms var(--ease-apple), outline-color 120ms ease;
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
.cell.out {
  visibility: hidden;
  pointer-events: none;
}
button.cell:enabled:hover,
button.cell.active {
  outline: 1.5px solid var(--accent);
  outline-offset: 1px;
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
  will-change: transform;
  z-index: 5;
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
.tip div:last-child b {
  font-weight: 650;
}
.tip small {
  text-align: right;
  width: 100%;
  font-size: inherit;
  color: var(--amber);
}
</style>
