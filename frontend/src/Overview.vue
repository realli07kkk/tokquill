<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { Check, Copy } from '@lucide/vue'
import {
  composition,
  flexWeight,
  localDay,
  note,
  number,
  ratio,
  tokenParts,
  tzOffset,
  unitSlotWidth,
  value,
  type Bucket,
  type Summary,
} from './data'
import type { Filter } from '../bindings/github.com/realli07kkk/tokquill/internal/storage/models'
import type { ChartStyle } from './chart'
import { copyText } from './detail'
import {
  buildComparison,
  figureParts,
  formatCompactTokens,
  planComparison,
  type OverviewComparison,
} from './comparison'
import { useWindowedRows } from './windowed'
import Segments from './Segments.vue'
import UsageChart from './UsageChart.vue'
import ModelDistribution from './ModelDistribution.vue'
import Comparison from './Comparison.vue'

const props = defineProps<{
  summary: Summary
  daily: Bucket[]
  models: Bucket[]
  start: string
  end: string
  granularity: 'hour' | 'day'
  today: boolean
  chartStyle: ChartStyle
  group: string
  names: Record<string, string>
  label: (key: string | null, by: string) => string | null
  pending: boolean
  failed: boolean
  readSummary: (filter: Filter, signal: AbortSignal) => Summary | Promise<Summary>
  loadedGroup: string
  filters?: { agent: string; project: string; model: string }
  coverage?: string
  refreshing?: boolean
}>()
const emit = defineEmits<{
  'update:group': [group: string]
  drill: [bucket: Bucket]
  drillModel: [bucket: Bucket]
  'update:chartStyle': [style: ChartStyle]
  drillDay: [date: string]
}>()

const dimensions = computed(() =>
  Object.entries(props.names).map(([value, label]) => ({ value, label })),
)
const metrics = [
  { key: 'input', title: '普通输入' },
  { key: 'cache_read', title: '缓存读取' },
  { key: 'cache_write', title: '缓存写入' },
  { key: 'output', title: '输出' },
] as const
const barSegments = [
  { key: 'input', title: '普通输入' },
  { key: 'cache_read', title: '缓存读取' },
  { key: 'cache_write', title: '缓存写入' },
  { key: 'unsplit_input', title: '未拆分输入' },
  { key: 'output', title: '输出' },
] as const
const parts = computed(() => composition(props.summary))
const hasUnsplit = computed(() => Boolean(parts.value && parts.value.unsplit_input !== '0'))
const partWeights = computed(() => {
  if (!parts.value) return null
  const total = value(props.summary)
  return {
    input: flexWeight(parts.value.input, total),
    cache_read: flexWeight(parts.value.cache_read, total),
    cache_write: flexWeight(parts.value.cache_write, total),
    unsplit_input: flexWeight(parts.value.unsplit_input, total),
    output: flexWeight(parts.value.output, total),
  }
})
const visibleSegments = computed(() => {
  if (!parts.value || !partWeights.value) return []
  return barSegments.filter((seg) => seg.key !== 'unsplit_input' || parts.value!.unsplit_input !== '0')
})
const compositionLabel = computed(() => {
  if (!parts.value) {
    if (props.summary.event_count === '0') return '无事件'
    return value(props.summary) === '0' && !note(props.summary)
      ? '总量为零，无占比'
      : '数据不完整，暂不显示构成占比'
  }
  const total = value(props.summary)
  return visibleSegments.value
    .filter(({ key }) => partWeights.value![key] > 0)
    .map(({ key, title }) => title + ' ' + ratio(parts.value![key], total).toFixed(1) + '%')
    .join('，')
})
const metricKeys = ['input_total', 'output', 'total'] as const
const exactTip = (v?: string | null) => (v == null ? undefined : number(v) + ' Token')
const summaryView = computed(() => {
  const s = props.summary
  const rawTotal = value(s)
  const totalDisplay = figureParts(rawTotal)
  const rawInput = value(s, 'input_total')
  const hasParts = Boolean(parts.value)
  return {
    eventsText: number(s.event_count),
    totalDisplay,
    coreKey: rawTotal ?? 'missing',
    totalLong: totalDisplay.value.length > 13,
    totalMissing: rawTotal == null,
    totalTip: exactTip(rawTotal),
    totalNote: note(s),
    inputDisplay: tokenParts(rawInput),
    inputTip: exactTip(rawInput),
    inputNote: note(s, 'input_total'),
    unsplitText: parts.value ? formatCompactTokens(parts.value.unsplit_input) : '',
    unsplitTip: parts.value
      ? '部分来源仅上报输入合计，未拆分明细共 ' + number(parts.value.unsplit_input) + ' Token'
      : undefined,
    metrics: metrics.map((m) => {
      const raw = value(s, m.key)
      return {
        key: m.key,
        title: m.title,
        dotClass: hasParts && raw != null ? m.key : undefined,
        tip: exactTip(raw),
        display: tokenParts(raw),
        note: note(s, m.key),
      }
    }),
  }
})

const rawTotalExact = computed(() => value(props.summary))
const copyState = ref<'idle' | 'ok' | 'fail'>('idle')
let copyTimer: ReturnType<typeof setTimeout> | undefined
const copyStatus = computed(() =>
  copyState.value === 'ok'
    ? '已复制精确值'
    : copyState.value === 'fail'
      ? '复制失败，请手动选择文本'
      : '',
)
async function copyTotal() {
  const raw = rawTotalExact.value
  if (raw == null) return
  const ok = await copyText(raw)
  copyState.value = ok ? 'ok' : 'fail'
  clearTimeout(copyTimer)
  copyTimer = setTimeout(() => (copyState.value = 'idle'), ok ? 1600 : 2600)
}

const rowPalette = ['var(--m-0)', 'var(--m-1)', 'var(--m-2)', 'var(--m-3)', 'var(--m-4)', 'var(--m-5)']
const sortedGroups = computed(() =>
  [...props.summary.groups]
    .sort((a, b) => {
      const diff = BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')
      return diff === 0n ? 0 : diff > 0n ? 1 : -1
    }),
)
const { target: groupBody, view: groups, keydown: groupKey } = useWindowedRows(sortedGroups, 38)
// 统一保留整列单位宽度，滚动时数字不左右跳动。
const slots = computed(() => metricKeys.map(m =>
  unitSlotWidth(sortedGroups.value.map(row => tokenParts(value(row, m)).unit)),
))
const groupRows = computed(() => {
  const summaryTotal = value(props.summary)
  return groups.value.rows.map((b, index) => {
    const lbl = props.label(b.key, props.loadedGroup)
    const total = value(b)
    const pct = ratio(total, summaryTotal)
    return {
      bucket: b,
      key: b.key ?? -1,
      label: lbl,
      title: lbl || b.key || undefined,
      color: rowPalette[Math.min(groups.value.first + index, rowPalette.length - 1)],
      events: number(b.event_count),
      cells: metricKeys.map((m, i) => {
        const raw = value(b, m)
        return {
          key: m,
          ...tokenParts(raw),
          tip: exactTip(raw),
          note: note(b, m),
          unitSlot: slots.value[i],
        }
      }),
      shareScale: pct / 100,
      shareLabel:
        total == null || summaryTotal == null || summaryTotal === '0' ? '—' : pct.toFixed(1) + '%',
    }
  })
})
function drill(event: MouseEvent, bucket: Bucket) {
  if (props.pending || props.refreshing || props.failed) return
  // 允许拖选数字后用系统菜单复制，松开鼠标时留在当前页。
  if (event.detail && window.getSelection()?.type === 'Range') return
  emit('drill', bucket)
}

// 1440px 以下图表独占整行；更宽且分组不是模型时并排展示模型分布，避免重复模型行。
const wide = ref(false)
let media: MediaQueryList | undefined
function syncWide(event?: MediaQueryListEvent) {
  wide.value = event ? event.matches : Boolean(media?.matches)
}
if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
  media = window.matchMedia('(min-width: 1440px)')
  wide.value = media.matches
}
const showModelDist = computed(
  () => wide.value && props.group !== 'model' && props.models.length > 0,
)

const comparison = shallowRef<OverviewComparison | null>(null)
let comparisonGen = 0
let comparisonDirty = true
let lastContextKey: string | null | undefined
let lastClock = ''
let clockTimer: ReturnType<typeof setTimeout> | undefined
let clockRunning = false
const clockHour = ref('')
let comparisonRequest: AbortController | undefined
let visible = true
const identityIds = new WeakMap<object, number>()
let nextIdentityId = 1

function identityId(value: object) {
  let id = identityIds.get(value)
  if (id == null) identityIds.set(value, (id = nextIdentityId++))
  return id
}
function hourKey(now = new Date()) {
  return `${localDay(now)} ${now.getHours()}`
}
function stopClock() {
  clockRunning = false
  clearTimeout(clockTimer)
}
function scheduleClock() {
  if (!clockRunning) return
  clearTimeout(clockTimer)
  const now = new Date()
  const next = new Date(now)
  next.setMinutes(0, 0, 0)
  next.setHours(now.getHours() + 1)
  clockTimer = setTimeout(() => {
    const key = hourKey()
    if (key !== clockHour.value) clockHour.value = key
    scheduleClock()
  }, Math.max(1000, next.getTime() - now.getTime() + 50))
}
function startClock() {
  if (clockRunning) return
  clockRunning = true
  const key = hourKey()
  if (key !== clockHour.value) clockHour.value = key
  scheduleClock()
}
clockHour.value = hourKey()

type ComparisonContext = {
  filters: { agent: string; project: string; model: string }
  daily: Bucket[]
  coverage: string
  queryKey: string
  rowsId: number
  key: string
}
function currentContext(): ComparisonContext | null {
  const filters = props.filters
  if (!filters) return null
  const daily = props.daily
  const coverage = props.coverage ?? props.summary.coverage ?? ''
  const queryKey = [
    filters.agent,
    filters.project,
    filters.model,
    props.start,
    props.end,
    props.granularity,
  ].join('|')
  const rowsId = identityId(daily)
  return {
    filters: { agent: filters.agent, project: filters.project, model: filters.model },
    daily,
    coverage,
    queryKey,
    rowsId,
    key: `${queryKey}|${rowsId}|${coverage}|${props.summary.event_count}`,
  }
}
function currentQueryKey() {
  return currentContext()?.queryKey ?? null
}
function currentRowsId() {
  return currentContext()?.rowsId ?? 0
}

async function baselineSummary(
  ctx: ComparisonContext,
  window: { from: string; to: string },
  groupBy: 'day' | 'hour',
): Promise<Summary | null> {
  const controller = comparisonRequest
  if (!controller) return null
  try {
    return await props.readSummary({
      ...ctx.filters,
      from: window.from,
      to: window.to,
      group_by: groupBy,
      tz_offset_minutes: tzOffset(),
      cursor: '',
      limit: 0,
    }, controller.signal)
  } catch {
    // 基线失败时隐藏对应的对比，不缓存失败结果。
    return null
  }
}

async function refreshComparison() {
  const gen = ++comparisonGen
  const ctx = currentContext()
  if (!ctx) {
    comparison.value = null
    comparisonDirty = false
    return
  }
  if (props.pending || props.refreshing || props.failed) return
  comparisonDirty = false
  const blocked = ctx.coverage && ctx.coverage.toLowerCase() !== 'complete'
  if (props.summary.event_count === '0' || !ctx.daily.length || blocked) {
    comparison.value = null
    return
  }
  const now = new Date()
  const plan = planComparison({
    start: props.start,
    end: props.end,
    granularity: props.granularity,
    today: props.today,
    now,
    todayDate: localDay(now),
    currentHour: now.getHours(),
  })
  if (!plan) {
    comparison.value = null
    return
  }
  const granularity = props.granularity
  comparisonRequest = new AbortController()
  try {
    const requests =
      plan.kind === 'today'
        ? [baselineSummary(ctx, plan.periodWindow, 'hour')]
        : [
            baselineSummary(ctx, plan.periodWindow, 'day'),
            plan.yoyWindow ? baselineSummary(ctx, plan.yoyWindow, 'day') : Promise.resolve(null),
          ]
    const [baselinePeriod, baselineYoy] = await Promise.all(requests)
    if (gen !== comparisonGen || currentContext()?.key !== ctx.key) return
    comparison.value = buildComparison({
      plan,
      currentRows: ctx.daily,
      currentGranularity: granularity,
      baselinePeriod,
      baselineYoy,
      coverage: ctx.coverage,
    })
  } catch {
    if (gen === comparisonGen) comparison.value = null
  } finally {
    if (gen === comparisonGen) comparisonRequest = undefined
  }
}

function syncComparison() {
  const ctx = currentContext()
  const key = ctx?.key ?? null
  const contextChanged = key !== lastContextKey
  const hourChanged = clockHour.value !== lastClock
  lastContextKey = key
  lastClock = clockHour.value
  if (contextChanged || hourChanged) {
    comparisonGen++
    comparison.value = null
    comparisonDirty = true
  }
  if (comparisonRequest && (contextChanged || hourChanged || props.refreshing || props.pending || !visible)) {
    comparisonRequest.abort()
    comparisonRequest = undefined
    comparisonDirty = true
    comparisonGen++
  }
  if (!visible || props.pending || props.refreshing || props.failed || !comparisonDirty) return
  // 在途主查询由 refreshing 挡住；命中缓存时允许复用同一批时间桶。
  void refreshComparison()
}

watch(
  [
    () => currentQueryKey(),
    () => currentRowsId(),
    () => props.coverage ?? props.summary.coverage ?? '',
    () => props.summary.event_count,
    () => clockHour.value,
    () => props.pending,
    () => props.refreshing,
    () => props.failed,
  ],
  syncComparison,
  { immediate: true },
)

onMounted(() => {
  if (media) {
    media.addEventListener('change', syncWide)
    wide.value = media.matches
  }
  startClock()
})
onActivated(() => {
  visible = true
  startClock()
  syncComparison()
})
onDeactivated(() => {
  visible = false
  stopClock()
  syncComparison()
})
onUnmounted(() => {
  stopClock()
  media?.removeEventListener('change', syncWide)
  comparisonGen++
  comparisonRequest?.abort()
  clearTimeout(copyTimer)
})
</script>

<template>
  <div class="overview-page">
    <div class="overview">
      <section class="card summary">
        <div class="summary-head">
          <h2>总 Token</h2>
          <span class="count-pill">{{ summaryView.eventsText }} 次请求</span>
          <span
            v-if="hasUnsplit && parts"
            class="unsplit-pill"
            :title="summaryView.unsplitTip"
          >
            <i class="unsplit_input"></i>未拆分输入 {{ summaryView.unsplitText }}
          </span>
          <div class="input-total">
            <span class="input-label">输入合计</span>{{ ' ' }}<strong
              class="selectable"
              :title="summaryView.inputTip"
            >
              <b>{{ summaryView.inputDisplay.value }}</b
              ><span v-if="summaryView.inputDisplay.unit" class="num-unit">{{
                ' ' + summaryView.inputDisplay.unit
              }}</span>
            </strong>
            <span v-if="summaryView.inputNote" class="quality">{{
              ' ' + summaryView.inputNote
            }}</span>
          </div>
        </div>
        <div class="summary-main">
          <div class="figure-line">
            <strong
              class="figure selectable"
              :class="{ long: summaryView.totalLong, muted: summaryView.totalMissing }"
              :title="summaryView.totalTip"
            >
              <span :key="summaryView.coreKey" class="figure-core">{{
                summaryView.totalDisplay.value
              }}</span>
              <span v-if="summaryView.totalDisplay.unit" class="figure-unit">{{
                ' ' + summaryView.totalDisplay.unit
              }}</span>
            </strong>
            <button
              v-if="rawTotalExact != null"
              type="button"
              class="icon copy-figure"
              aria-label="复制总 Token 精确值"
              :title="'复制精确值 · ' + summaryView.totalTip"
              @click="copyTotal"
            >
              <Check v-if="copyState === 'ok'" />
              <Copy v-else />
            </button>
            <span
              v-if="copyStatus"
              class="copy-status"
              :class="{ error: copyState === 'fail' }"
              role="status"
              >{{ copyStatus }}</span
            >
            <span v-if="summaryView.totalNote" class="quality">{{ summaryView.totalNote }}</span>
          </div>
          <Comparison
            v-if="comparison && !pending && !refreshing && !failed"
            :comparison="comparison"
          />
        </div>
        <div
          class="composition"
          :class="{ empty: !partWeights }"
          role="img"
          :aria-label="'Token 构成，' + compositionLabel"
          :title="compositionLabel"
        >
          <template v-if="partWeights">
            <i
              v-for="m in visibleSegments"
              :key="m.key"
              :class="[m.key, { zero: !partWeights[m.key] }]"
              :style="{ flexGrow: partWeights[m.key] }"
            ></i>
          </template>
        </div>
        <dl>
          <div v-for="m in summaryView.metrics" :key="m.key">
            <dt><i :class="m.dotClass"></i>{{ m.title }}</dt>
            <dd class="selectable" :title="m.tip">
              <b>{{ m.display.value }}</b
              ><span v-if="m.display.unit" class="num-unit">{{
                ' ' + m.display.unit
              }}</span>
              <span v-if="m.note" class="quality">{{ ' ' + m.note }}</span>
            </dd>
          </div>
        </dl>
      </section>
      <div class="overview-charts" :class="{ split: showModelDist }">
        <UsageChart
          :rows="daily"
          :start="start"
          :end="end"
          :granularity="granularity"
          :today="today"
          :chart-style="chartStyle"
          @update:chart-style="emit('update:chartStyle', $event)"
          @drill-day="emit('drillDay', $event)"
        />
        <ModelDistribution
          v-if="showModelDist"
          :models="models"
          @drill-model="emit('drillModel', $event)"
        />
      </div>
      <section class="card distribution-card">
        <div class="distribution">
          <h2>用量分布</h2>
          <Segments
            label="用量分组"
            :items="dimensions"
            :model-value="group"
            @update:model-value="emit('update:group', $event)"
          />
        </div>
        <div v-if="pending && failed" class="blank" role="status">无法读取分组</div>
        <div v-else-if="pending && !groupRows.length" class="blank" role="status">正在读取分组…</div>
        <div v-else-if="!groupRows.length" class="blank">所选日期和筛选条件下没有事件</div>
        <div v-else class="breakdown" :class="{ stale: pending }">
          <table aria-label="用量分布" :aria-rowcount="groups.count + 1">
            <colgroup>
              <col />
              <col class="col-requests" />
              <col class="col-input" />
              <col class="col-output" />
              <col class="col-total" />
              <col class="col-share" />
              <col class="col-chevron" />
            </colgroup>
            <thead>
              <tr>
                <th>{{ names[loadedGroup] }}</th>
                <th>请求数</th>
                <th>输入合计</th>
                <th>输出</th>
                <th>总 Token</th>
                <th class="col-share-head">已知总量占比</th>
                <th aria-label="查看明细"></th>
              </tr>
            </thead>
            <tbody ref="groupBody" @keydown="groupKey">
              <tr v-if="groups.before" aria-hidden="true" :style="{ height: groups.before + 'px' }"></tr>
              <tr
                v-for="(row, i) in groupRows"
                :data-row="groups.first + i"
                :aria-rowindex="groups.first + i + 2"
                :key="row.key"
                v-memo="[row, pending || refreshing || failed]"
                @click="drill($event, row.bucket)"
              >
                <td>
                  <button
                    class="link truncate"
                    :disabled="pending || refreshing || failed"
                    :title="row.title"
                    :aria-label="'查看明细 · ' + row.label"
                  ><i class="row-dot" :style="{ background: row.color }"></i>{{ row.label }}</button>
                </td>
                <td class="cell-requests">
                  <b class="num-line num-main">{{ row.events }}<span class="num-unit">次</span></b>
                </td>
                <td
                  v-for="cell in row.cells"
                  :key="cell.key"
                  class="cell-metric"
                  :class="{ sum: cell.key === 'total' }"
                  :title="cell.tip"
                >
                  <b class="num-main">{{ cell.value }}</b
                  ><span
                    v-if="cell.unitSlot"
                    class="num-unit unit-slot"
                    :style="{ width: cell.unitSlot }"
                  >{{ cell.unit }}</span>
                  <span v-if="cell.note" class="quality">{{ cell.note }}</span>
                </td>
                <td class="cell-share">
                  <div class="share">
                    <span class="track"><i :style="{ transform: `scaleX(${row.shareScale})` }"></i></span>
                    <b class="pct">{{ row.shareLabel }}</b>
                  </div>
                </td>
                <td class="chev" aria-hidden="true">
                  <!-- 静态箭头可由编译器复用，长表无需为每行保留图标组件。 -->
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
                    <path d="m9 6 6 6-6 6" />
                  </svg>
                </td>
              </tr>
              <tr v-if="groups.after" aria-hidden="true" :style="{ height: groups.after + 'px' }"></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
    <p class="footnote">— 表示未知。已知小计只统计该项有记录的事件。</p>
  </div>
</template>

<style scoped>
.overview-page {
  min-width: 0;
}
.overview {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space);
  min-width: 0;
}
.overview-charts {
  position: relative;
  z-index: 1;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space);
  align-items: stretch;
  min-width: 0;
}
.overview-charts.split {
  grid-template-columns: minmax(720px, 1fr) minmax(260px, 380px);
}
.overview-charts :deep(.chart) {
  height: clamp(258px, calc(32vh + 24px), 360px);
}
.summary {
  padding: 14px var(--inset) 13px;
}
.summary-head,
.summary-main,
.figure-line,
.distribution,
.share {
  display: flex;
  align-items: center;
  min-width: 0;
}
.summary-head {
  flex-wrap: wrap;
  gap: 6px 10px;
  min-height: 20px;
}
.summary-head,
.input-total,
dt,
.footnote {
  font-size: var(--caption);
  color: var(--muted);
}
.summary-head h2 {
  font-size: inherit;
  font-weight: 600;
  color: var(--muted);
  letter-spacing: 0.01em;
}
.count-pill,
.unsplit-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 20px;
  padding: 0 8px;
  background: var(--well);
  border-radius: var(--pill);
  color: var(--muted);
  font-weight: 500;
  white-space: nowrap;
}
.unsplit-pill i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
}
.input-total {
  display: inline-block;
  margin-left: auto;
  white-space: nowrap;
}
.input-total strong {
  color: var(--text);
  font-size: var(--body);
  font-weight: 650;
  letter-spacing: -0.01em;
}
.num-unit {
  font-size: 0.75em;
  font-weight: 500;
  color: var(--tertiary);
  letter-spacing: 0;
}
.input-total .num-unit {
  font-size: var(--caption);
}
.summary-main {
  margin-top: 2px;
  min-height: 48px;
  gap: 8px 12px;
  flex-wrap: wrap;
}
.figure-line {
  flex: 0 1 auto;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 2px 6px;
}
.figure {
  display: inline-block;
  font-family: 'SF Pro Display', -apple-system, BlinkMacSystemFont, 'Segoe UI Variable', sans-serif;
  font-weight: 680;
  font-size: 46px;
  line-height: 50px;
  letter-spacing: -0.03em;
  color: var(--text);
  overflow-wrap: anywhere;
}
.figure.long {
  font-size: 30px;
  line-height: 38px;
  letter-spacing: -0.02em;
}
.figure.muted {
  color: var(--muted);
}
.figure-core {
  display: inline-block;
  animation: figure-swap 180ms var(--ease-apple);
}
.figure-unit {
  display: inline;
  font-size: 18px;
  line-height: 1;
  font-weight: 500;
  color: var(--tertiary);
  letter-spacing: 0.01em;
}
@keyframes figure-swap {
  from {
    opacity: 0;
    transform: translateY(4px);
  }
}
.copy-figure {
  align-self: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--tertiary);
}
.copy-figure svg {
  width: 13px;
  height: 13px;
}
.copy-figure:enabled:hover {
  background: var(--hover);
  color: var(--accent);
}
.copy-status {
  align-self: center;
  font-size: 0.6875rem;
  color: var(--success);
  white-space: nowrap;
}
.copy-status.error {
  color: var(--danger);
}
.quality {
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
.figure-line .quality,
.input-total .quality,
dd .quality {
  display: inline;
  margin-left: 2px;
}
.composition {
  display: flex;
  gap: 3px;
  margin: 8px 0 10px;
  height: 8px;
  background: transparent;
  border-radius: var(--pill);
  overflow: hidden;
}
.composition.empty {
  background: var(--well);
}
.composition i {
  flex-basis: 0;
  min-width: 0;
  border-radius: var(--pill);
  transition: flex-grow 240ms var(--ease-apple);
}
.composition i.zero {
  display: none;
}
dl {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 6px 14px;
  margin: 0;
}
dt {
  display: flex;
  align-items: center;
  gap: 6px;
  line-height: 1.35;
}
dt i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--quiet);
  flex: none;
}
.input {
  background: var(--input-bar);
}
.cache_read {
  background: var(--read-bar);
}
.cache_write {
  background: var(--write-bar);
}
.unsplit_input {
  background: repeating-linear-gradient(135deg, var(--quiet) 0 3px, var(--well) 3px 6px);
}
.output {
  background: var(--focus);
}
dd {
  margin: 1px 0 0;
  font-size: 0.96875rem;
  font-weight: 650;
  line-height: 1.4;
  letter-spacing: -0.01em;
  color: var(--text);
  overflow-wrap: anywhere;
}
dd b {
  font-weight: 650;
}
dd .num-unit {
  font-size: var(--caption);
  font-weight: 500;
  color: var(--tertiary);
}
.distribution-card {
  padding: 14px var(--inset) 8px;
}
.distribution {
  justify-content: space-between;
  gap: 10px;
  padding: 0 0 8px;
}
.distribution h2 {
  font-size: 0.9375rem;
  font-weight: 650;
  color: var(--text);
  letter-spacing: 0.01em;
}
.breakdown {
  overflow: auto;
  transition: opacity 140ms ease;
}
.breakdown.stale {
  opacity: 0.65;
}
table {
  width: 100%;
  table-layout: fixed;
  border-collapse: separate;
  border-spacing: 0;
}
col.col-requests {
  width: 84px;
}
col.col-input,
col.col-output,
col.col-total {
  width: 104px;
}
col.col-share {
  width: 144px;
}
col.col-chevron {
  width: 24px;
}
th,
td {
  padding-inline: 8px;
  text-align: right;
  vertical-align: middle;
}
th.col-share-head,
td.cell-share {
  padding-left: 16px;
}
th:first-child,
td:first-child {
  text-align: left;
  padding-left: 0;
}
th:last-child,
td:last-child {
  padding-left: 2px;
  padding-right: 0;
}
@media (min-width: 1120px) {
  th,
  td {
    padding-inline: 12px;
  }
  col.col-requests {
    width: 96px;
  }
  col.col-input,
  col.col-output,
  col.col-total {
    width: 120px;
  }
  col.col-share {
    width: 168px;
  }
  th.col-share-head,
  td.cell-share {
    padding-left: 22px;
  }
}
th {
  font-size: var(--caption);
  font-weight: 500;
  color: var(--tertiary);
  height: 28px;
  white-space: nowrap;
  border-bottom: 1px solid var(--rule);
}
td {
  padding-block: 8px;
  color: var(--muted);
  font-size: var(--body);
  line-height: 1.35;
  white-space: normal;
  overflow-wrap: anywhere;
  border-bottom: 1px solid var(--rule);
}
tbody tr:last-child td {
  border-bottom: 0;
}
tr:hover td,
tr:focus-within td {
  background: var(--hover);
}
tr:active td {
  background: var(--selection);
}
.link {
  display: block;
  width: 100%;
  height: auto;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: var(--body);
  font-weight: 550;
  text-align: left;
  white-space: nowrap;
  min-width: 0;
}
.row-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 8px;
  vertical-align: 1px;
  border-radius: 50%;
}
tr:hover .link,
tr:focus-within .link,
tr:hover svg {
  color: var(--accent);
  text-decoration: none;
}
.num-line {
  display: inline-flex;
  align-items: baseline;
  justify-content: flex-end;
  gap: 3px;
}
.num-line,
td.cell-metric {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.unit-slot {
  display: inline-block;
  margin-left: 3px;
  text-align: left;
  white-space: nowrap;
}
td .num-main {
  font-weight: 550;
  color: var(--text);
}
td.sum .num-main {
  font-weight: 650;
}
td .num-unit {
  font-size: var(--caption);
  color: var(--tertiary);
  font-weight: 500;
}
td .quality {
  display: block;
  margin-top: 1px;
  font-size: 0.625rem;
  line-height: 1.2;
  letter-spacing: -0.01em;
  white-space: normal;
  overflow-wrap: anywhere;
}
.share {
  justify-content: flex-end;
  gap: 8px;
  width: 100%;
  margin-left: auto;
  font-size: var(--caption);
  color: var(--text);
}
.share .track {
  flex: 1 1 auto;
  min-width: 24px;
  height: 6px;
  background: var(--track);
  border-radius: var(--pill);
  overflow: hidden;
}
.share .track i {
  display: block;
  width: 100%;
  height: 100%;
  transform-origin: left center;
  background: linear-gradient(90deg, var(--input-bar), var(--focus));
  border-radius: inherit;
  transition: transform 240ms var(--ease-apple);
}
.share .pct {
  flex: none;
  min-width: 46px;
  white-space: nowrap;
  text-align: right;
  font-weight: 600;
  color: var(--text);
}
.chev svg {
  margin-left: auto;
  width: 15px;
  height: 15px;
  color: var(--tertiary);
  transition: transform 150ms var(--ease-apple), color 150ms ease;
}
@media (prefers-reduced-motion: no-preference) {
  tr:hover .chev svg,
  tr:focus-within .chev svg {
    transform: translateX(2px);
  }
}
.footnote {
  margin: 8px 4px 0;
  line-height: 1.4;
}
@media (max-height: 740px) {
  .overview {
    gap: 8px;
  }
  .overview-charts {
    gap: 8px;
  }
  .overview-charts :deep(.chart) {
    height: auto;
  }
  .summary {
    padding-block: 8px;
  }
  .summary-main {
    margin-top: 0;
    min-height: 46px;
  }
  .figure {
    line-height: 46px;
  }
  .figure.long {
    font-size: 28px;
    line-height: 34px;
  }
  .composition {
    margin-block: 6px;
  }
  dl {
    gap: 2px 12px;
  }
  dt {
    line-height: 1.25;
  }
  dd {
    font-size: 0.875rem;
    line-height: 1.25;
  }
  .distribution-card {
    padding-block: 7px 2px;
  }
  .distribution {
    padding-bottom: 4px;
  }
  .distribution h2 {
    font-size: var(--label);
  }
  th {
    height: 24px;
  }
  td {
    padding-block: 3px;
    line-height: 1.3;
  }
  .footnote {
    margin-top: 3px;
    line-height: 1.35;
  }
}
@media (max-width: 760px) {
  dl {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
