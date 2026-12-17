<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Calendar, ChevronRight, Cpu, Flame, FolderKanban } from '@lucide/vue'
import {
  heatmapGrid,
  historyRecords,
  note,
  number,
  project,
  ratio,
  tokens,
  value,
  type Bucket,
  type HeatmapCell,
  type Summary,
} from './data'
import Segments from './Segments.vue'

const props = defineProps<{
  summary: Summary
  days: Bucket[]
  projects: Bucket[]
  models: Bucket[]
  projectPaths: Record<string, string>
  start: string
  end: string
}>()
const pathParts = (dir: string) => dir.match(/[^/\\]*[/\\]|[^/\\]+$/g) ?? [dir]
const emit = defineEmits<{
  drillDay: [date: string]
  drillProject: [key: string | null]
  drillModel: [key: string | null]
}>()

const records = computed(() => historyRecords(props.days, props.projects, props.models))
const grid = computed(() => heatmapGrid(props.days, props.start, props.end))
const dayOrder = ref<'date' | 'total'>('date')
const dayOrderOptions = [
  { value: 'date' as const, label: '按日期' },
  { value: 'total' as const, label: '按用量' },
]

const sortedModels = computed(() =>
  [...props.models].sort((a, b) => {
    const diff = BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')
    if (diff !== 0n) return diff > 0n ? 1 : -1
    return Number(BigInt(b.event_count) - BigInt(a.event_count))
  }),
)

const sortedDays = computed(() => {
  const list = props.days.filter((b) => b.key != null)
  return [...list].sort((a, b) => {
    if (dayOrder.value === 'total') {
      const av = value(a)
      const bv = value(b)
      if (av == null && bv != null) return 1
      if (av != null && bv == null) return -1
      if (av != null && bv != null) {
        const diff = BigInt(bv) - BigInt(av)
        if (diff !== 0n) return diff > 0n ? 1 : -1
      }
    }
    return (b.key ?? '').localeCompare(a.key ?? '')
  })
})

const peakTotal = computed(() => value(records.value.maxDay ?? undefined))
const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const shareText = (b: Bucket | null) => {
  if (!b) return ''
  const v = value(b)
  const total = value(props.summary)
  if (v == null || total == null || total === '0') return ''
  return ' · 占 ' + ratio(v, total).toFixed(1) + '%'
}
const modelLabel = (key: string | null) => key ?? '未知模型'

const heatCard = ref<HTMLElement>()
const heatScroll = ref<HTMLElement>()
const hovered = ref<HeatmapCell>()
const tipX = ref(0)
const tipY = ref(0)
const alignLeft = ref(false)
const tipBelow = ref(false)
const compactHeatmap = computed(() => grid.value.weeks.length < 20)

watch(
  [heatScroll, grid],
  ([el]) => {
    if (el) el.scrollLeft = el.scrollWidth
  },
  { flush: 'post' },
)

function inspectCell(event: Event, cell: HeatmapCell) {
  if (cell.outOfRange) return
  const target = event.currentTarget as HTMLElement
  const rect = target.getBoundingClientRect()
  const bounds = heatCard.value!.getBoundingClientRect()
  tipX.value = rect.left + rect.width / 2 - bounds.left
  tipBelow.value = rect.top - bounds.top < 116
  tipY.value = tipBelow.value ? rect.bottom - bounds.top : rect.top - bounds.top
  alignLeft.value = tipX.value > bounds.width / 2
  hovered.value = cell
}
function clearTip() {
  hovered.value = undefined
}
function describeCell(cell: HeatmapCell) {
  if (!cell.bucket) return cell.date + ' 无事件'
  const parts = [
    '总 Token ' + tokens(value(cell.bucket)),
    note(cell.bucket),
    number(cell.bucket.event_count) + ' 次请求',
  ].filter(Boolean)
  return cell.date + ' ' + parts.join('，')
}

const resize = new ResizeObserver(clearTip)
onMounted(() => {
  if (heatCard.value) resize.observe(heatCard.value)
})
onUnmounted(() => resize.disconnect())
</script>

<template>
  <div class="history-stats">
    <section class="records" aria-label="最多的统计">
      <button
        type="button"
        class="card record"
        :disabled="!records.maxDay?.key"
        @click="records.maxDay?.key && emit('drillDay', records.maxDay.key)"
      >
        <div class="record-head">
          <span><Calendar />哪一天花得最多</span>
          <ChevronRight v-if="records.maxDay?.key" class="arrow" />
        </div>
        <strong class="record-value selectable">{{ records.maxDay?.key ?? '—' }}</strong>
        <div class="record-sub" :title="exactTip(value(records.maxDay ?? undefined))">
          <template v-if="records.maxDay">
            {{ tokens(value(records.maxDay)) }} · {{ number(records.maxDay.event_count) }} 次请求
          </template>
          <template v-else>所选范围内暂无记录</template>
        </div>
        <span v-if="records.maxDay && note(records.maxDay)" class="quality">
          {{ note(records.maxDay) }}
        </span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!records.maxProject"
        @click="records.maxProject && emit('drillProject', records.maxProject.key)"
      >
        <div class="record-head">
          <span><FolderKanban />哪个项目花得最多</span>
          <ChevronRight v-if="records.maxProject" class="arrow" />
        </div>
        <strong
          class="record-value selectable"
          :class="{ 'record-path': records.maxProject && projectPaths[records.maxProject.key ?? ''] }"
          :title="records.maxProject ? project(records.maxProject.key, projectPaths) : undefined"
        >
          <template v-if="records.maxProject && projectPaths[records.maxProject.key ?? '']">
            <template v-for="(part, i) in pathParts(projectPaths[records.maxProject.key!])" :key="i">{{ part }}<wbr /></template>
          </template>
          <template v-else>{{ records.maxProject ? project(records.maxProject.key, projectPaths) : '—' }}</template>
        </strong>
        <div class="record-sub" :title="exactTip(value(records.maxProject ?? undefined))">
          <template v-if="records.maxProject">
            {{ tokens(value(records.maxProject)) }}{{ shareText(records.maxProject) }}
          </template>
          <template v-else>所选范围内暂无记录</template>
        </div>
        <span v-if="records.maxProject && note(records.maxProject)" class="quality">
          {{ note(records.maxProject) }}
        </span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!records.maxDay?.key"
        @click="records.maxDay?.key && emit('drillDay', records.maxDay.key)"
      >
        <div class="record-head">
          <span><Flame />单日最多</span>
          <ChevronRight v-if="records.maxDay?.key" class="arrow" />
        </div>
        <strong
          class="record-value selectable"
          :title="exactTip(value(records.maxDay ?? undefined))"
        >
          {{ records.maxDay ? tokens(value(records.maxDay)) : '—' }}
        </strong>
        <div class="record-sub">
          <template v-if="records.maxDailyRequests">
            单日最多请求 {{ number(records.maxDailyRequests.event_count) }} 次 · {{ records.maxDailyRequests.key }}
          </template>
          <template v-else>所选范围内暂无记录</template>
        </div>
        <span v-if="records.maxDay && note(records.maxDay)" class="quality">
          {{ note(records.maxDay) }}
        </span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!records.maxModel"
        @click="records.maxModel && emit('drillModel', records.maxModel.key)"
      >
        <div class="record-head">
          <span><Cpu />单模型最多</span>
          <ChevronRight v-if="records.maxModel" class="arrow" />
        </div>
        <strong
          class="record-value selectable truncate"
          :title="records.maxModel?.key ?? undefined"
        >
          {{ records.maxModel ? modelLabel(records.maxModel.key) : '—' }}
        </strong>
        <div class="record-sub" :title="exactTip(value(records.maxModel ?? undefined))">
          <template v-if="records.maxModel">
            {{ tokens(value(records.maxModel)) }}{{ shareText(records.maxModel) }}
          </template>
          <template v-else>所选范围内暂无记录</template>
        </div>
        <span v-if="records.maxModel && note(records.maxModel)" class="quality">
          {{ note(records.maxModel) }}
        </span>
      </button>
    </section>

    <section ref="heatCard" class="card heatmap-card" aria-label="用量热力图">
      <div class="section-head">
        <div class="section-title">
          <h2>用量热力图</h2>
          <span class="pill">活跃 {{ number(String(grid.activeDays)) }} 天</span>
          <span class="pill" :title="exactTip(value(summary))">
            累计 {{ tokens(value(summary)) }}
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
        <div ref="heatScroll" class="heat-scroll" @mouseleave="clearTip" @scroll.passive="clearTip">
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
                  type="button"
                  class="cell"
                  :class="[
                    'level-' + cell.level,
                    { out: cell.outOfRange, unknown: cell.unknown, active: hovered?.date === cell.date },
                  ]"
                  :disabled="cell.outOfRange"
                  :tabindex="cell.outOfRange ? -1 : 0"
                  :aria-label="cell.outOfRange ? undefined : describeCell(cell)"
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
        v-if="hovered"
        class="tip"
        :class="{ left: alignLeft, below: tipBelow }"
        aria-hidden="true"
        :style="{ '--x': tipX + 'px', '--y': tipY + 'px' }"
      >
        <strong>{{ hovered.date }}</strong>
        <template v-if="hovered.bucket">
          <div>事件数<b>{{ number(hovered.bucket.event_count) }} 次</b></div>
          <div>输入合计<b>{{ tokens(value(hovered.bucket, 'input_total')) }}</b></div>
          <div>输出<b>{{ tokens(value(hovered.bucket, 'output')) }}</b></div>
          <div>
            总 Token<b>{{ tokens(value(hovered.bucket)) }}</b>
            <small v-if="note(hovered.bucket)">{{ note(hovered.bucket) }}</small>
          </div>
        </template>
        <div v-else>无事件</div>
      </div>
    </section>

    <section class="card section-card">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>模型统计</h2>
          <span class="pill">{{ sortedModels.length }} 个模型</span>
        </div>
      </div>
      <div v-if="!sortedModels.length" class="blank">所选范围内没有模型记录</div>
      <div v-else class="table-scroll">
        <table aria-label="按模型统计">
          <thead>
            <tr>
              <th>模型</th>
              <th>事件数</th>
              <th>输入合计</th>
              <th>输出</th>
              <th>总 Token</th>
              <th>已知总量占比</th>
              <th aria-label="按模型筛选"></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in sortedModels" :key="b.key ?? '~'" @click="emit('drillModel', b.key)">
              <td>
                <button
                  type="button"
                  class="link"
                  :title="b.key ?? undefined"
                  :aria-label="'筛选模型 · ' + modelLabel(b.key)"
                >
                  <span class="truncate">{{ modelLabel(b.key) }}</span>
                </button>
              </td>
              <td>{{ number(b.event_count) }}</td>
              <td
                v-for="m in ['input_total', 'output', 'total']"
                :key="m"
                :class="{ sum: m === 'total' }"
                :title="exactTip(value(b, m))"
              >
                {{ tokens(value(b, m)) }}
                <span v-if="note(b, m)" class="quality">{{ note(b, m) }}</span>
              </td>
              <td>
                <div class="share">
                  <span><i :style="{ width: ratio(value(b), value(summary)) + '%' }"></i></span>
                  {{
                    value(b) == null || value(summary) == null || value(summary) === '0'
                      ? '—'
                      : ratio(value(b), value(summary)).toFixed(1) + '%'
                  }}
                </div>
              </td>
              <td><ChevronRight /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="card section-card">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>每日统计</h2>
          <span class="pill">共 {{ sortedDays.length }} 天</span>
        </div>
        <Segments label="每日统计排序" :items="dayOrderOptions" v-model="dayOrder" />
      </div>
      <div v-if="!sortedDays.length" class="blank">所选范围内没有每日记录</div>
      <div v-else class="table-scroll">
        <table aria-label="每天的统计数量">
          <thead>
            <tr>
              <th>日期</th>
              <th>事件数</th>
              <th>输入合计</th>
              <th>输出</th>
              <th>总 Token</th>
              <th>相对峰值</th>
              <th aria-label="查看当日明细"></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in sortedDays" :key="b.key!" @click="emit('drillDay', b.key!)">
              <td>
                <button type="button" class="link" :aria-label="'查看明细 · ' + b.key">
                  {{ b.key }}
                </button>
              </td>
              <td>{{ number(b.event_count) }}</td>
              <td
                v-for="m in ['input_total', 'output', 'total']"
                :key="m"
                :class="{ sum: m === 'total' }"
                :title="exactTip(value(b, m))"
              >
                {{ tokens(value(b, m)) }}
                <span v-if="note(b, m)" class="quality">{{ note(b, m) }}</span>
              </td>
              <td>
                <div class="share">
                  <span><i :style="{ width: ratio(value(b), peakTotal) + '%' }"></i></span>
                  {{
                    value(b) == null || peakTotal == null || peakTotal === '0'
                      ? '—'
                      : ratio(value(b), peakTotal).toFixed(0) + '%'
                  }}
                </div>
              </td>
              <td><ChevronRight /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.history-stats {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space);
}
.records {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.record {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  justify-content: flex-start;
  text-align: left;
  height: auto;
  padding: 14px 16px;
  gap: 6px;
  border-radius: var(--card-radius);
  background: var(--surface);
  border: 1px solid var(--edge);
  box-shadow: var(--shadow);
  white-space: normal;
}
.record:enabled:hover {
  background: var(--surface);
  border-color: var(--highlight);
}
.record:enabled:hover .arrow {
  color: var(--accent);
  transform: translateX(2px);
}
.record-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--caption);
  color: var(--muted);
}
.record-head span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.record-head svg {
  width: 14px;
  height: 14px;
  color: var(--accent);
}
.record-head .arrow {
  color: var(--tertiary);
  transition: transform 150ms var(--ease-apple), color 150ms ease;
}
.record-value {
  display: block;
  font-size: 1.1875rem;
  font-weight: 650;
  line-height: 1.25;
  letter-spacing: -0.02em;
  color: var(--text);
  max-width: 100%;
}
.record-value.record-path {
  font-size: 0.9375rem;
  line-height: 1.35;
  letter-spacing: -0.01em;
  word-break: break-word;
}
.record-sub {
  font-size: var(--caption);
  color: var(--muted);
  line-height: 1.4;
}
.quality {
  display: block;
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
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
  top: max(10px, calc(var(--y) - 10px));
  transform: translateY(-100%);
  width: var(--width);
  left: clamp(12px, calc(var(--x) + 14px), calc(100% - var(--width) - 12px));
  padding: 10px 12px;
  color: var(--text);
  border: 1px solid var(--edge);
  background: var(--glass);
  -webkit-backdrop-filter: blur(16px);
  backdrop-filter: blur(16px);
  box-shadow: var(--float-shadow);
  border-radius: 12px;
  font-size: var(--caption);
  pointer-events: none;
  z-index: 5;
}
.tip.below {
  top: calc(var(--y) + 10px);
  transform: none;
}
.tip.left {
  left: clamp(12px, calc(var(--x) - var(--width) - 14px), calc(100% - var(--width) - 12px));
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
.section-card {
  padding-block: var(--space) 6px;
}
.table-head {
  padding: 0 var(--inset) 8px;
}
.table-scroll {
  overflow: auto;
}
table {
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
}
th, td {
  padding-inline: clamp(6px, 1vw, 16px);
  white-space: nowrap;
  text-align: right;
}
th {
  font-size: var(--caption);
  font-weight: 500;
  height: 30px;
}
td {
  padding-block: 6px;
  color: var(--muted);
  transition: background-color 150ms ease;
}
td:first-child, th:first-child {
  text-align: left;
  padding-left: var(--inset);
  width: 24%;
}
td:last-child, th:last-child {
  width: 24px;
  color: var(--tertiary);
  padding: 0 var(--inset) 0 0;
}
tr:hover td, tr:focus-within td {
  background: var(--hover);
}
tr:active td {
  background: var(--selection);
}
.link {
  max-width: clamp(112px, 18vw, 320px);
  color: var(--text);
  font-weight: 500;
}
tr:hover .link, tr:focus-within .link, tr:hover svg {
  color: var(--accent);
  text-decoration: none;
}
td svg {
  transition: transform 150ms var(--ease-apple), color 150ms ease;
}
@media (prefers-reduced-motion: no-preference) {
  tr:hover svg, tr:focus-within svg {
    transform: translateX(2px);
  }
}
.sum {
  font-weight: 600;
  color: var(--text);
}
.share {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  width: clamp(110px, 13vw, 200px);
  margin-left: auto;
  font-size: var(--caption);
  color: var(--text);
}
.share span {
  width: calc(100% - 54px);
  height: 6px;
  background: var(--well);
  border-radius: var(--pill);
  overflow: hidden;
}
.share i {
  display: block;
  height: 100%;
  background: linear-gradient(90deg, var(--input-bar), var(--focus));
  border-radius: inherit;
}
@media (max-width: 1020px) {
  .records {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 560px) {
  .records {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
