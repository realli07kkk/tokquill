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

const modelRows = computed(() => {
  const summaryTotal = value(props.summary)
  return [...props.models]
    .sort((a, b) => {
      const diff = BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')
      if (diff !== 0n) return diff > 0n ? 1 : -1
      return Number(BigInt(b.event_count) - BigInt(a.event_count))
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
        shareWidth: pct + '%',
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
        shareWidth: pct + '%',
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
                  <span><i :style="{ width: row.shareWidth }"></i></span>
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
                  <span><i :style="{ width: row.shareWidth }"></i></span>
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
