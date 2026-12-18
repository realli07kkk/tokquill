<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Activity, ChevronRight, Cpu, Flame, TrendingUp } from '@lucide/vue'
import {
  heatmapGrid,
  historyRecords,
  note,
  number,
  ratio,
  tokens,
  tokensCompact,
  value,
  type Bucket,
  type Summary,
} from './data'
import {
  activeStreaks,
  compareBucketTotal,
  dailyAverage,
  isActiveDay,
  rankProjects,
} from './historyInsights'
import { useWindowedRows } from './windowed'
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
const emit = defineEmits<{
  drillDay: [date: string]
  drillProject: [key: string | null]
  drillModel: [key: string | null]
  drillMonth: [month: string]
}>()

const records = computed(() => historyRecords(props.days, props.projects, props.models))
const grid = computed(() => heatmapGrid(props.days, props.start, props.end))

const dayOrder = ref<'date' | 'total'>('date')
const dayOrderOptions = [
  { value: 'date' as const, label: '按日期' },
  { value: 'total' as const, label: '按用量' },
]
const selectedDate = ref<string | null>(null)

const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' token')
const cardTokens = (v?: string | null) => {
  if (v == null) return '—'
  const text = tokens(v)
  return text === '—' || text.endsWith(' token') ? text : text + ' token'
}
const shareText = (b: Bucket | null) => {
  if (!b) return ''
  const v = value(b)
  const total = value(props.summary)
  if (v == null || total == null || total === '0') return ''
  return ' · 占 ' + ratio(v, total).toFixed(1) + '%'
}
const modelLabel = (key: string | null) => key ?? '未知模型'

const metricKeys = ['input_total', 'output', 'total'] as const

const streakView = computed(() => {
  const s = activeStreaks(props.days, props.end)
  const range =
    s.longestStart && s.longestEnd
      ? s.longestStart === s.longestEnd
        ? s.longestStart
        : `${s.longestStart} – ${s.longestEnd}`
      : undefined
  const currentRange =
    s.currentStart && s.currentEnd
      ? s.currentStart === s.currentEnd
        ? s.currentStart
        : `${s.currentStart} – ${s.currentEnd}`
      : undefined
  return {
    value: `最长连续 ${s.longest} 天`,
    sub: `当前连续 ${s.current} 天 · 共 ${s.activeDays} 个活跃日`,
    range,
    currentRange,
  }
})

const averageView = computed(() => {
  const a = dailyAverage(props.days)
  const valueText =
    a.average == null ? '—' : (a.lowerBound ? '≥ ' : '') + cardTokens(a.average.toString())
  const exact =
    a.average == null
      ? undefined
      : `${a.lowerBound ? '已知小计下限：' : '已知合计：'}${number(a.knownSum.toString())} token ÷ ${a.activeDays} 个活跃日`
  let sub = a.activeDays ? `按 ${a.activeDays} 个活跃日计算` : '所选范围内暂无活跃日'
  let noteText = ''
  if (a.quality === 'Partial') {
    sub = `已知小计覆盖 ${a.knownDays}/${a.activeDays} 个活跃日`
    const parts: string[] = []
    if (a.partialDays) parts.push(`${a.partialDays} 日仅已知小计`)
    if (a.unknownDays) parts.push(`${a.unknownDays} 日未知`)
    noteText = parts.join(' · ')
  } else if (a.quality === 'Unknown') {
    sub = `${a.unknownDays} 个活跃日用量未知`
    noteText = '暂无已知总量，不估算日均'
  }
  return { value: valueText, exact, sub, note: noteText }
})

const peakView = computed(() => {
  const r = records.value
  const maxDayVal = value(r.maxDay ?? undefined)
  const maxReq = r.maxDailyRequests
  const maxDayKey = r.maxDay?.key ?? null
  const reqKey = maxReq?.key ?? null
  const actionKey = maxDayKey ?? reqKey
  return {
    hasPeak: Boolean(actionKey),
    actionKey,
    tokens: r.maxDay ? cardTokens(maxDayVal) : '—',
    tip: exactTip(maxDayVal),
    sub: r.maxDay
      ? `峰值日 ${r.maxDay.key} · ${number(r.maxDay.event_count)} 次请求`
      : maxReq
        ? '峰值日总量未知'
        : '所选范围内暂无记录',
    reqSub: maxReq ? `单日最多请求 ${number(maxReq.event_count)} 次 · ${maxReq.key ?? '—'}` : '',
    note: r.maxDay ? note(r.maxDay) : '',
  }
})

const modelView = computed(() => {
  const r = records.value
  const maxModelVal = value(r.maxModel ?? undefined)
  return {
    has: Boolean(r.maxModel),
    key: r.maxModel?.key ?? null,
    label: r.maxModel ? modelLabel(r.maxModel.key) : '—',
    title: r.maxModel?.key ?? undefined,
    sub: r.maxModel ? `${cardTokens(maxModelVal)}${shareText(r.maxModel)}` : '所选范围内暂无记录',
    tip: exactTip(maxModelVal),
    note: r.maxModel ? note(r.maxModel) : '',
  }
})

const dayLimit = 90
const projectLimit = 8
const showAllDays = ref(false)
const showAllProjects = ref(false)
const projectRows = computed(() => rankProjects(props.projects, props.projectPaths))
const projectList = computed(() => showAllProjects.value ? projectRows.value : projectRows.value.slice(0, projectLimit))
const { target: projectBody, view: projectsView, keydown: projectKey } = useWindowedRows(projectList, 64)
const visibleProjects = computed(() => {
  const summaryTotal = value(props.summary)
  return projectsView.value.rows.map((row) => {
    const total = row.total == null ? null : row.total.toString()
    const pct = ratio(total, summaryTotal)
    return {
      id: row.id,
      key: row.key,
      label: row.label,
      title: row.title,
      parts: row.parts,
      events: number(row.bucket.event_count),
      valueText: tokensCompact(total),
      tip: exactTip(total),
      note: note(row.bucket),
      shareScale: Math.max(0, Math.min(1, pct / 100)),
      shareLabel:
        total == null || summaryTotal == null || summaryTotal === '0'
          ? '—'
          : pct.toFixed(1) + '%',
    }
  })
})

const modelList = computed(() => [...props.models].sort(compareBucketTotal))
const { target: modelBody, view: modelsView, keydown: modelKey } = useWindowedRows(modelList, 36)
const modelRows = computed(() => {
  const summaryTotal = value(props.summary)
  return modelsView.value.rows.map((b) => {
    const total = value(b)
    const pct = ratio(total, summaryTotal)
    return {
      bucket: b,
      id: b.key ?? '~',
      label: modelLabel(b.key),
      events: number(b.event_count),
      cells: metricKeys.map((m) => ({
        key: m,
        text: tokensCompact(value(b, m)),
        tip: exactTip(value(b, m)),
        note: note(b, m),
      })),
      shareScale: Math.max(0, Math.min(1, pct / 100)),
      shareLabel:
        total == null || summaryTotal == null || summaryTotal === '0'
          ? '—'
          : pct.toFixed(1) + '%',
    }
  })
})

const peakTotal = computed(() => value(records.value.maxDay ?? undefined))

const dayRows = computed(() => {
  return props.days.filter((b) => b.key != null)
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
})
const dayList = computed(() => showAllDays.value ? dayRows.value : dayRows.value.slice(0, dayLimit))
const { target: dayBody, view: daysView, keydown: dayKey, focus: focusDay } = useWindowedRows(dayList, 36)
const visibleDays = computed(() => {
  const peak = peakTotal.value
  return daysView.value.rows.map((b) => {
    const total = value(b)
    const pct = ratio(total, peak)
    return {
      key: b.key!,
      events: number(b.event_count),
      cells: metricKeys.map((m) => ({
        key: m,
        text: tokensCompact(value(b, m)),
        tip: exactTip(value(b, m)),
        note: note(b, m),
      })),
      shareScale: Math.max(0, Math.min(1, pct / 100)),
      shareLabel: total == null || peak == null || peak === '0' ? '—' : pct.toFixed(0) + '%',
    }
  })
})

watch(
  () => [props.start, props.end, dayOrder.value],
  () => {
    showAllDays.value = false
    showAllProjects.value = false
  },
)
watch(
  () => props.days,
  (days) => {
    const date = selectedDate.value
    if (date && !days.some((b) => b.key === date && isActiveDay(b))) selectedDate.value = null
  },
)
const dateIndex = computed(() => new Map(dayRows.value.map((row, i) => [row.key, i])))
const selectedIndex = computed(() => selectedDate.value ? dateIndex.value.get(selectedDate.value) ?? -1 : -1)
watch([selectedIndex, dayOrder, () => props.days], () => {
  if (selectedIndex.value >= dayLimit) showAllDays.value = true
})

function selectDate(date: string | null) {
  selectedDate.value = date
}
function openDay(date: string) {
  selectedDate.value = date
  emit('drillDay', date)
}
</script>

<template>
  <div class="history-stats">
    <section class="records" aria-label="历史统计摘要">
      <div class="card record record-static" data-card="active-days">
        <div class="record-head">
          <span><Activity />活跃天数</span>
          <span class="record-right"><span class="record-tag">连续活跃</span></span>
        </div>
        <strong class="record-value" :title="streakView.range">{{ streakView.value }}</strong>
        <div class="record-sub" :title="streakView.currentRange">{{ streakView.sub }}</div>
      </div>

      <div class="card record record-static" data-card="daily-average">
        <div class="record-head">
          <span><TrendingUp />日均用量</span>
          <span class="record-right"><span class="record-tag">仅活跃日</span></span>
        </div>
        <strong class="record-value selectable" :title="averageView.exact">
          {{ averageView.value }}
        </strong>
        <div class="record-sub">{{ averageView.sub }}</div>
        <span v-if="averageView.note" class="quality">{{ averageView.note }}</span>
      </div>

      <button
        type="button"
        class="card record"
        data-card="peak-day"
        :disabled="!peakView.hasPeak"
        @click="peakView.actionKey && openDay(peakView.actionKey)"
      >
        <div class="record-head">
          <span><Flame />单日峰值</span>
          <span class="record-right">
            <ChevronRight v-if="peakView.hasPeak" class="arrow" />
          </span>
        </div>
        <strong class="record-value selectable" :title="peakView.tip">{{ peakView.tokens }}</strong>
        <div class="record-sub">{{ peakView.sub }}</div>
        <div v-if="peakView.reqSub" class="record-sub">{{ peakView.reqSub }}</div>
        <span v-if="peakView.note" class="quality">{{ peakView.note }}</span>
      </button>

      <button
        type="button"
        class="card record"
        data-card="top-model"
        :disabled="!modelView.has"
        @click="modelView.has && emit('drillModel', modelView.key)"
      >
        <div class="record-head">
          <span><Cpu />最常用模型</span>
          <span class="record-right">
            <span class="record-tag">按最高 Token</span>
            <ChevronRight v-if="modelView.has" class="arrow" />
          </span>
        </div>
        <strong class="record-value selectable truncate" :title="modelView.title">
          {{ modelView.label }}
        </strong>
        <div class="record-sub" :title="modelView.tip">{{ modelView.sub }}</div>
        <span v-if="modelView.note" class="quality">{{ modelView.note }}</span>
      </button>
    </section>

    <HistoryHeatmap
      :grid="grid"
      :summary="summary"
      :selected-date="selectedDate"
      @drill-day="emit('drillDay', $event)"
      @drill-month="emit('drillMonth', $event)"
      @select-day="selectDate"
    />

    <section class="card section-card project-ranking" aria-label="项目排行">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>项目排行</h2>
          <span class="pill">按总 Token · {{ projectRows.length }} 个项目</span>
        </div>
      </div>
      <div v-if="!projectRows.length" class="blank">所选范围内没有项目记录</div>
      <ol
        v-else ref="projectBody" class="rank-list" @keydown="projectKey"
        :style="{ paddingTop: projectsView.before + 'px', paddingBottom: projectsView.after + 'px' }"
      >
        <li
          v-for="(row, index) in visibleProjects" :key="row.id" v-memo="[row]"
          :data-row="projectsView.first + index"
          :aria-posinset="projectsView.first + index + 1" :aria-setsize="projectsView.count"
        >
          <button
            type="button"
            class="rank-row"
            :title="row.title"
            :data-project-key="row.id"
            @click="emit('drillProject', row.key)"
          >
            <span class="rank-no">{{ projectsView.first + index + 1 }}</span>
            <span class="rank-main">
              <span class="rank-label" :title="row.title">
                <template v-for="(part, pi) in row.parts" :key="pi">{{ part }}<wbr /></template>
              </span>
              <span class="rank-meta">
                {{ row.events }} 次请求
                <template v-if="row.shareLabel !== '—'"> · 占 {{ row.shareLabel }}</template>
                <template v-if="row.note"> · {{ row.note }}</template>
              </span>
              <span class="rank-bar" aria-hidden="true">
                <i :style="{ transform: `scaleX(${row.shareScale})` }"></i>
              </span>
            </span>
            <span class="rank-value selectable" :title="row.tip">{{ row.valueText }}</span>
            <ChevronRight class="rank-arrow" />
          </button>
        </li>
      </ol>
      <div v-if="!showAllProjects && projectRows.length > projectLimit" class="expand-bar">
        <button type="button" class="link" @click="showAllProjects = true">
          展开全部 {{ projectRows.length }} 个项目（还有 {{ projectRows.length - projectLimit }} 个）
        </button>
      </div>
    </section>

    <section class="card section-card">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>模型统计</h2>
          <span class="pill">按总 Token 降序</span>
          <span class="pill">{{ modelsView.count }} 个模型</span>
        </div>
      </div>
      <div v-if="!modelRows.length" class="blank">所选范围内没有模型记录</div>
      <div v-else class="table-scroll">
        <table aria-label="按模型统计" :aria-rowcount="modelsView.count + 1">
          <thead>
            <tr>
              <th>模型</th>
              <th>事件数</th>
              <th>输入合计</th>
              <th>输出</th>
              <th aria-sort="descending">总 Token</th>
              <th>已知总量占比</th>
              <th aria-label="按模型筛选"></th>
            </tr>
          </thead>
          <tbody ref="modelBody" @keydown="modelKey">
            <tr v-if="modelsView.before" aria-hidden="true" :style="{ height: modelsView.before + 'px' }"></tr>
            <tr
              v-for="(row, i) in modelRows"
              :data-row="modelsView.first + i"
              :aria-rowindex="modelsView.first + i + 2"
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
                  @click.stop="emit('drillModel', row.bucket.key)"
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
            <tr v-if="modelsView.after" aria-hidden="true" :style="{ height: modelsView.after + 'px' }"></tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="card section-card">
      <div class="section-head table-head">
        <div class="section-title">
          <h2>每日统计</h2>
          <span class="pill">共 {{ dayRows.length }} 天</span>
          <button v-if="selectedIndex >= 0" type="button" class="link" @click="focusDay(selectedIndex)">
            定位 {{ selectedDate }}
          </button>
        </div>
        <Segments label="每日统计排序" :items="dayOrderOptions" v-model="dayOrder" />
      </div>
      <div v-if="!dayRows.length" class="blank">所选范围内没有每日记录</div>
      <div v-else class="table-scroll">
        <table aria-label="每天的统计数量" :aria-rowcount="daysView.count + 1">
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
          <tbody ref="dayBody" @keydown="dayKey">
            <tr v-if="daysView.before" aria-hidden="true" :style="{ height: daysView.before + 'px' }"></tr>
            <tr
              v-for="(row, i) in visibleDays"
              :data-row="daysView.first + i"
              :aria-rowindex="daysView.first + i + 2"
              :key="row.key"
              v-memo="[row, row.key === selectedDate]"
              :class="{ selected: row.key === selectedDate }"
              :aria-current="row.key === selectedDate ? 'date' : undefined"
              :data-date="row.key"
              @click="openDay(row.key)"
            >
              <td>
                <button
                  type="button"
                  class="link"
                  :aria-label="'查看明细 · ' + row.key"
                  @click.stop="openDay(row.key)"
                >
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
            <tr v-if="daysView.after" aria-hidden="true" :style="{ height: daysView.after + 'px' }"></tr>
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
.history-stats > * {
  min-width: 0;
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
  gap: 5px;
  border-radius: var(--card-radius);
  background: var(--surface);
  border: 1px solid var(--edge);
  box-shadow: var(--shadow);
  white-space: normal;
}
.record-static {
  cursor: default;
}
.record:enabled:hover {
  background: var(--surface);
  border-color: var(--highlight);
}
.record:enabled:hover .arrow {
  color: var(--accent);
}
.record-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px 8px;
  flex-wrap: wrap;
  font-size: var(--caption);
  color: var(--muted);
}
.record-head > span:first-child {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.record-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: none;
}
.record-tag {
  color: var(--tertiary);
  font-size: var(--caption);
  white-space: nowrap;
}
.record-head svg {
  width: 14px;
  height: 14px;
  color: var(--accent);
}
.record-head .arrow {
  color: var(--tertiary);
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
.record-sub {
  font-size: var(--caption);
  color: var(--muted);
  line-height: 1.4;
}
.quality {
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
.record .quality {
  display: block;
}
td .quality {
  display: inline;
  margin-left: 4px;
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
  min-width: 0;
}
.table-head {
  padding: 0 var(--inset) 8px;
}
.table-scroll {
  overflow: auto;
  max-width: 100%;
}
.expand-bar {
  display: flex;
  justify-content: center;
  padding: 8px var(--inset) 6px;
  border-top: 1px solid var(--rule);
}
.rank-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.rank-list li + li {
  box-shadow: inset 0 1px var(--rule);
}
.rank-row {
  display: grid;
  grid-template-columns: 22px minmax(0, 1fr) auto 16px;
  align-items: center;
  gap: 10px;
  width: 100%;
  height: auto;
  padding: 9px var(--inset);
  border: 0;
  border-radius: 0;
  background: transparent;
  text-align: left;
  white-space: normal;
}
.rank-row:enabled:hover {
  background: var(--hover);
}
.rank-row:enabled:active {
  background: var(--selection);
}
.rank-row:focus-visible {
  outline-offset: -2px;
}
.rank-no {
  font-size: var(--caption);
  color: var(--tertiary);
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.rank-main {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}
.rank-label {
  color: var(--text);
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rank-meta {
  font-size: var(--caption);
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rank-bar {
  display: block;
  height: 4px;
  background: var(--well);
  border-radius: var(--pill);
  overflow: hidden;
}
.rank-bar i {
  display: block;
  width: 100%;
  height: 100%;
  transform-origin: left center;
  background: linear-gradient(90deg, var(--input-bar), var(--focus));
  border-radius: inherit;
}
.rank-value {
  color: var(--text);
  font-weight: 600;
  font-size: 0.9375rem;
  white-space: nowrap;
}
.rank-arrow {
  color: var(--tertiary);
}
.rank-row:hover .rank-arrow {
  color: var(--accent);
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
tbody tr.selected td,
tbody tr.selected:hover td,
tbody tr.selected:focus-within td {
  background: var(--selection);
  color: var(--text);
}
tbody tr.selected td:first-child {
  box-shadow: inset 3px 0 0 var(--accent);
}
.link {
  max-width: clamp(112px, 18vw, 320px);
  color: var(--text);
  font-weight: 500;
}
tr:hover .link, tr:focus-within .link, tr:hover svg, tbody tr.selected .link {
  color: var(--accent);
  text-decoration: none;
}
td svg {
  transition: color 150ms ease;
}
@media (prefers-reduced-motion: no-preference) {
  .record-head .arrow {
    transition: transform 150ms var(--ease-apple), color 150ms ease;
  }
  .rank-arrow {
    transition: transform 150ms var(--ease-apple), color 150ms ease;
  }
  td svg {
    transition: transform 150ms var(--ease-apple), color 150ms ease;
  }
  .record:enabled:hover .arrow,
  tr:hover svg, tr:focus-within svg,
  .rank-row:hover .rank-arrow, .rank-row:focus-within .rank-arrow {
    transform: translateX(2px);
  }
}
@media (prefers-reduced-motion: reduce) {
  .record-head .arrow, .rank-arrow, td svg {
    transition: none;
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
