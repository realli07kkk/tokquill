<script setup lang="ts">
import { computed, ref, watch } from 'vue'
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
  type Summary,
} from './data'
import Segments from './Segments.vue'
import HistoryHeatmap from './HistoryHeatmap.vue'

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

const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const shareText = (b: Bucket | null) => {
  if (!b) return ''
  const v = value(b)
  const total = value(props.summary)
  if (v == null || total == null || total === '0') return ''
  return ' · 占 ' + ratio(v, total).toFixed(1) + '%'
}
const modelLabel = (key: string | null) => key ?? '未知模型'

const metricKeys = ['input_total', 'output', 'total'] as const

const recordView = computed(() => {
  const r = records.value
  const maxDayVal = value(r.maxDay ?? undefined)
  const maxProjVal = value(r.maxProject ?? undefined)
  const maxModelVal = value(r.maxModel ?? undefined)
  const projPath = r.maxProject ? props.projectPaths[r.maxProject.key ?? ''] : ''
  return {
    maxDayKey: r.maxDay?.key ?? undefined,
    maxDayTokens: r.maxDay ? tokens(maxDayVal) : '—',
    maxDayTip: exactTip(maxDayVal),
    maxDaySub: r.maxDay
      ? `${tokens(maxDayVal)} · ${number(r.maxDay.event_count)} 次请求`
      : '所选范围内暂无记录',
    maxDayNote: r.maxDay ? note(r.maxDay) : '',
    maxReqSub: r.maxDailyRequests
      ? `单日最多请求 ${number(r.maxDailyRequests.event_count)} 次 · ${r.maxDailyRequests.key}`
      : '所选范围内暂无记录',
    hasMaxProject: Boolean(r.maxProject),
    maxProjectKey: r.maxProject?.key ?? null,
    maxProjectPath: projPath,
    maxProjectParts: projPath ? pathParts(projPath) : [],
    maxProjectTitle: r.maxProject ? project(r.maxProject.key, props.projectPaths) : undefined,
    maxProjectLabel: r.maxProject ? project(r.maxProject.key, props.projectPaths) : '—',
    maxProjectTip: exactTip(maxProjVal),
    maxProjectSub: r.maxProject ? tokens(maxProjVal) + shareText(r.maxProject) : '所选范围内暂无记录',
    maxProjectNote: r.maxProject ? note(r.maxProject) : '',
    hasMaxModel: Boolean(r.maxModel),
    maxModelKey: r.maxModel?.key ?? null,
    maxModelTitle: r.maxModel?.key ?? undefined,
    maxModelLabel: r.maxModel ? modelLabel(r.maxModel.key) : '—',
    maxModelTip: exactTip(maxModelVal),
    maxModelSub: r.maxModel ? tokens(maxModelVal) + shareText(r.maxModel) : '所选范围内暂无记录',
    maxModelNote: r.maxModel ? note(r.maxModel) : '',
  }
})

const modelRows = computed(() => {
  const summaryTotal = value(props.summary)
  return [...props.models]
    .sort((a, b) => {
      const diff = BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')
      if (diff !== 0n) return diff > 0n ? 1 : -1
      const evDiff = BigInt(b.event_count) - BigInt(a.event_count)
      return evDiff === 0n ? 0 : evDiff > 0n ? 1 : -1
    })
    .map((b) => {
      const total = value(b)
      const pct = ratio(total, summaryTotal)
      return {
        bucket: b,
        id: b.key ?? '~',
        label: modelLabel(b.key),
        events: number(b.event_count),
        cells: metricKeys.map((m) => ({
          key: m,
          text: tokens(value(b, m)),
          tip: exactTip(value(b, m)),
          note: note(b, m),
        })),
        shareScale: pct / 100,
        shareLabel:
          total == null || summaryTotal == null || summaryTotal === '0' ? '—' : pct.toFixed(1) + '%',
      }
    })
})

const peakTotal = computed(() => value(records.value.maxDay ?? undefined))

const dayRows = computed(() => {
  const peak = peakTotal.value
  const list = props.days.filter((b) => b.key != null)
  return [...list]
    .sort((a, b) => {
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
    .map((b) => {
      const total = value(b)
      const pct = ratio(total, peak)
      return {
        key: b.key!,
        events: number(b.event_count),
        cells: metricKeys.map((m) => ({
          key: m,
          text: tokens(value(b, m)),
          tip: exactTip(value(b, m)),
          note: note(b, m),
        })),
        shareScale: pct / 100,
        shareLabel: total == null || peak == null || peak === '0' ? '—' : pct.toFixed(0) + '%',
      }
    })
})

const dayLimit = 90
const showAllDays = ref(false)
watch(
  () => [props.start, props.end, dayOrder.value],
  () => {
    showAllDays.value = false
  },
)
const visibleDays = computed(() =>
  showAllDays.value || dayRows.value.length <= dayLimit
    ? dayRows.value
    : dayRows.value.slice(0, dayLimit),
)
</script>

<template>
  <div class="history-stats">
    <section class="records" aria-label="最多的统计">
      <button
        type="button"
        class="card record"
        :disabled="!recordView.maxDayKey"
        @click="recordView.maxDayKey && emit('drillDay', recordView.maxDayKey)"
      >
        <div class="record-head">
          <span><Calendar />哪一天花得最多</span>
          <ChevronRight v-if="recordView.maxDayKey" class="arrow" />
        </div>
        <strong class="record-value selectable">{{ recordView.maxDayKey ?? '—' }}</strong>
        <div class="record-sub" :title="recordView.maxDayTip">{{ recordView.maxDaySub }}</div>
        <span v-if="recordView.maxDayNote" class="quality">{{ recordView.maxDayNote }}</span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!recordView.hasMaxProject"
        @click="recordView.hasMaxProject && emit('drillProject', recordView.maxProjectKey)"
      >
        <div class="record-head">
          <span><FolderKanban />哪个项目花得最多</span>
          <ChevronRight v-if="recordView.hasMaxProject" class="arrow" />
        </div>
        <strong
          class="record-value selectable"
          :class="{ 'record-path': Boolean(recordView.maxProjectPath) }"
          :title="recordView.maxProjectTitle"
        >
          <template v-if="recordView.maxProjectPath">
            <template v-for="(part, i) in recordView.maxProjectParts" :key="i">{{ part }}<wbr /></template>
          </template>
          <template v-else>{{ recordView.maxProjectLabel }}</template>
        </strong>
        <div class="record-sub" :title="recordView.maxProjectTip">{{ recordView.maxProjectSub }}</div>
        <span v-if="recordView.maxProjectNote" class="quality">{{ recordView.maxProjectNote }}</span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!recordView.maxDayKey"
        @click="recordView.maxDayKey && emit('drillDay', recordView.maxDayKey)"
      >
        <div class="record-head">
          <span><Flame />单日最多</span>
          <ChevronRight v-if="recordView.maxDayKey" class="arrow" />
        </div>
        <strong class="record-value selectable" :title="recordView.maxDayTip">
          {{ recordView.maxDayTokens }}
        </strong>
        <div class="record-sub">{{ recordView.maxReqSub }}</div>
        <span v-if="recordView.maxDayNote" class="quality">{{ recordView.maxDayNote }}</span>
      </button>

      <button
        type="button"
        class="card record"
        :disabled="!recordView.hasMaxModel"
        @click="recordView.hasMaxModel && emit('drillModel', recordView.maxModelKey)"
      >
        <div class="record-head">
          <span><Cpu />单模型最多</span>
          <ChevronRight v-if="recordView.hasMaxModel" class="arrow" />
        </div>
        <strong
          class="record-value selectable truncate"
          :title="recordView.maxModelTitle"
        >
          {{ recordView.maxModelLabel }}
        </strong>
        <div class="record-sub" :title="recordView.maxModelTip">{{ recordView.maxModelSub }}</div>
        <span v-if="recordView.maxModelNote" class="quality">{{ recordView.maxModelNote }}</span>
      </button>
    </section>

    <HistoryHeatmap :grid="grid" :summary="summary" @drill-day="emit('drillDay', $event)" />

    <section class="card section-card">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>模型统计</h2>
          <span class="pill">{{ modelRows.length }} 个模型</span>
        </div>
      </div>
      <div v-if="!modelRows.length" class="blank">所选范围内没有模型记录</div>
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
            <tr
              v-for="row in modelRows"
              :key="row.id"
              v-memo="[row]"
              @click="emit('drillModel', row.bucket.key)"
            >
              <td>
                <button
                  type="button"
                  class="link"
                  :title="row.bucket.key ?? undefined"
                  :aria-label="'筛选模型 · ' + row.label"
                >
                  <span class="truncate">{{ row.label }}</span>
                </button>
              </td>
              <td>{{ row.events }}</td>
              <td
                v-for="cell in row.cells"
                :key="cell.key"
                :class="{ sum: cell.key === 'total' }"
                :title="cell.tip"
              >
                {{ cell.text }}
                <span v-if="cell.note" class="quality">{{ cell.note }}</span>
              </td>
              <td>
                <div class="share">
                  <span><i :style="{ transform: `scaleX(${row.shareScale})` }"></i></span>
                  {{ row.shareLabel }}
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
          <span class="pill">共 {{ dayRows.length }} 天</span>
        </div>
        <Segments label="每日统计排序" :items="dayOrderOptions" v-model="dayOrder" />
      </div>
      <div v-if="!dayRows.length" class="blank">所选范围内没有每日记录</div>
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
            <tr
              v-for="row in visibleDays"
              :key="row.key"
              v-memo="[row]"
              @click="emit('drillDay', row.key)"
            >
              <td>
                <button type="button" class="link" :aria-label="'查看明细 · ' + row.key">
                  {{ row.key }}
                </button>
              </td>
              <td>{{ row.events }}</td>
              <td
                v-for="cell in row.cells"
                :key="cell.key"
                :class="{ sum: cell.key === 'total' }"
                :title="cell.tip"
              >
                {{ cell.text }}
                <span v-if="cell.note" class="quality">{{ cell.note }}</span>
              </td>
              <td>
                <div class="share">
                  <span><i :style="{ transform: `scaleX(${row.shareScale})` }"></i></span>
                  {{ row.shareLabel }}
                </div>
              </td>
              <td><ChevronRight /></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="!showAllDays && dayRows.length > dayLimit" class="expand-bar">
        <button type="button" class="link" @click="showAllDays = true">
          展开全部 {{ dayRows.length }} 天（还有 {{ dayRows.length - dayLimit }} 天）
        </button>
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
.section-card {
  padding-block: var(--space) 6px;
}
.table-head {
  padding: 0 var(--inset) 8px;
}
.table-scroll {
  overflow: auto;
}
.expand-bar {
  display: flex;
  justify-content: center;
  padding: 8px var(--inset) 6px;
  border-top: 1px solid var(--rule);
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
  width: 100%;
  height: 100%;
  transform-origin: left center;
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
