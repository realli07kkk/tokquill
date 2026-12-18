<script setup lang="ts">
import { ref, shallowRef, computed, watch, onMounted, onUnmounted } from 'vue'
import {
  ChartNoAxesColumn,
  Blocks,
  CalendarDays,
  List,
  Settings2,
  Moon,
  Sun,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  ShieldCheck,
  ChevronRight,
  ChevronLeft,
  Square,
  X,
  AlertTriangle,
  HardDrive,
  CloudOff,
  FileLock,
} from '@lucide/vue'
import type { Request as ServiceRequest } from '../bindings/github.com/realli07kkk/tokquill/internal/service/models'
import {
  day,
  number,
  time,
  tzOffset,
  project,
  value,
  QueryCache,
  shallowEqualRecord,
  type Backend,
  type Status,
  type Summary,
  type Page,
  type Bucket,
} from './data'
import { normalizeChartStyle, type ChartStyle } from './chart'
import Overview from './Overview.vue'
import HistoryStats from './HistoryStats.vue'
import Segments from './Segments.vue'
import Manage from './Manage.vue'
import HistoryTable from './HistoryTable.vue'
import SelectFilter from './SelectFilter.vue'
import appIcon from '../../build/icon.svg'
import './style.css'

const props = defineProps<{ api: Backend }>()
const pages = ['总览', 'Agent', '历史', '明细', '设置']
const icons = [ChartNoAxesColumn, Blocks, CalendarDays, List, Settings2]
const ranges = [
  { value: 1, label: '今日' },
  { value: 7, label: '近 7 天' },
  { value: 30, label: '近 30 天' },
  { value: 0, label: '自定义' },
]
const historyRanges = [
  { value: 30, label: '近 30 天' },
  { value: 90, label: '近 90 天' },
  { value: 365, label: '近 1 年' },
  { value: 0, label: '全部' },
]
const mac = /Mac/.test(navigator.platform)
const mod = mac ? '⌘' : 'Ctrl+'
const content = ref<HTMLElement>()
const page = ref(0),
  mode = ref(localStorage.getItem('theme') ?? 'auto'),
  chartStyle = ref<ChartStyle>(normalizeChartStyle(localStorage.getItem('chartStyle'))),
  collapsed = ref(localStorage.getItem('sidebar') === 'collapsed')
const system = matchMedia('(prefers-color-scheme: dark)')
const prefersDark = ref(system.matches)
function themeChanged() {
  prefersDark.value = system.matches
}
const dark = computed(() => mode.value === 'dark' || (mode.value === 'auto' && prefersDark.value))
watch(mode, (x) => localStorage.setItem('theme', x))
watch(chartStyle, (x) => localStorage.setItem('chartStyle', x))
watch(collapsed, (x) => localStorage.setItem('sidebar', x ? 'collapsed' : 'expanded'))
const status = shallowRef<Status>(),
  summary = shallowRef<Summary>(),
  daily = shallowRef<Summary>(),
  historyDaily = shallowRef<Summary>(),
  historyProjects = shallowRef<Summary>(),
  historyModels = shallowRef<Summary>(),
  modelCatalog = shallowRef<Bucket[]>([]),
  projectPaths = shallowRef<Record<string, string>>({}),
  recent = shallowRef<Page>()
const queryCache = new QueryCache(64)
const committed = ref('0')
const loading = ref(true),
  refreshing = ref(false),
  scanning = ref(false),
  showScan = ref(false),
  warning = ref(''),
  notice = ref('')
const group = ref('model'),
  names: Record<string, string> = { model: '模型', agent: 'Agent', project: '项目' }
const filters = shallowRef({ agent: '', project: '', model: '' })
const today = ref(day())
const start = ref(today.value),
  end = ref(today.value),
  span = ref(1),
  historySpan = ref(365)
const hasDateFilters = computed(() => page.value === 0 || page.value === 3)
const isHistory = computed(() => page.value === 2)
const hasFilters = computed(() => hasDateFilters.value || isHistory.value)
const historyStart = computed(() =>
  historySpan.value ? day(1 - historySpan.value, today.value) : '1970-01-01',
)
const historyEnd = computed(() => today.value)
const invalidRange = computed(
  () => hasDateFilters.value && (!start.value || !end.value || start.value > end.value),
)
const cursor = ref(''),
  previous = ref<string[]>([])
const active = computed(() => status.value?.agents.filter((a) => a.enabled) ?? [])
const agentNameMap = computed(
  () => new Map(status.value?.agents.map((a) => [a.agent_id, a.name]) ?? []),
)
const agentOptions = computed(() => [
  { value: '', label: '全部 Agent' },
  ...(status.value?.agents.map((a) => ({ value: a.agent_id, label: a.name })) ?? []),
])
const modelOptions = computed(() => {
  const list = [...modelCatalog.value]
    .sort((a, b) => {
      const diff = BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')
      if (diff !== 0n) return diff > 0n ? 1 : -1
      return (a.key ?? '~').localeCompare(b.key ?? '~')
    })
    .map((b) => ({ value: b.key ?? '~', label: b.key ?? '未知模型' }))
  if (filters.value.model && !list.some((item) => item.value === filters.value.model)) {
    list.push({
      value: filters.value.model,
      label: filters.value.model === '~' ? '未知模型' : filters.value.model,
    })
  }
  return [{ value: '', label: '全部模型' }, ...list]
})
const overviewModels = computed(() =>
  filters.value.model
    ? modelCatalog.value.filter((b) => (b.key ?? '~') === filters.value.model)
    : modelCatalog.value,
)
const last = computed(() =>
  Math.max(0, ...(status.value?.scans.map((r) => Number(r.last_success_ms)) ?? [])),
)
const label = (k: string | null, by: string) =>
  by === 'agent'
    ? (k ? (agentNameMap.value.get(k) ?? k) : k)
    : by === 'project'
      ? project(k, projectPaths.value)
      : k || '未知模型'
const loadedGroup = ref(group.value)
const chartGranularity = computed<'hour' | 'day'>(() => (start.value === end.value ? 'hour' : 'day'))
const chartMeta = shallowRef<{ start: string; end: string; granularity: 'hour' | 'day'; today: boolean }>({
  start: start.value,
  end: end.value,
  granularity: start.value === end.value ? 'hour' : 'day',
  today: span.value === 1,
})
const enabled = computed(() => active.value.some((a) => a.authorized))
const scanStatus = computed(() => {
  if (!status.value) return ''
  const state = last.value ? '上次成功扫描 ' + time(String(last.value)) : '等待扫描'
  return active.value.length ? active.value.length + ' 个来源已启用 · ' + state : '尚未启用来源'
})
const empty = computed(() => summary.value?.event_count === '0')
const firstRun = computed(
  () =>
    page.value === 0 &&
    span.value === 1 &&
    empty.value &&
    !active.value.length &&
    !daily.value?.groups.length &&
    !status.value?.scans.length &&
    !filters.value.agent &&
    !filters.value.project &&
    !filters.value.model,
)
const queryError = ref('')
const errorText = (err: unknown) => {
  const e = err as { message?: string; code?: string }
  return e?.code ? e.message + ' · ' + e.code : '无法连接本地服务'
}
let generation = 0,
  groupGeneration = 0,
  scanPending = false,
  timer = 0,
  msgTimer = 0,
  lastPollAt = Date.now()
function flash(msg: string) {
  notice.value = msg
  clearTimeout(msgTimer)
  msgTimer = window.setTimeout(() => (notice.value = ''), 3200)
}
function range(n: number) {
  span.value = n
  if (n) {
    start.value = day(1 - n, today.value)
    end.value = today.value
  }
}
function syncToday() {
  const nowDay = day()
  if (nowDay === today.value) return false
  queryCache.invalidate()
  today.value = nowDay
  if (span.value > 0 && end.value !== nowDay) {
    start.value = day(1 - span.value, nowDay)
    end.value = nowDay
  }
  return true
}
function resetPage() {
  previous.value = []
  cursor.value = ''
}
function drill(b: Bucket) {
  filters.value = { ...filters.value, [group.value]: b.key ?? '~' }
  page.value = 3
}
function drillOverviewModel(b: Bucket) {
  filters.value = { ...filters.value, model: b.key ?? '~' }
  page.value = 3
}
function drillHistoryDay(date: string) {
  span.value = 0
  start.value = date
  end.value = date
  page.value = 3
}
function drillHistoryProject(key: string | null) {
  if (span.value === 1) range(30)
  filters.value = { ...filters.value, project: key ?? '~' }
  page.value = 3
}
function drillHistoryModel(key: string | null) {
  filters.value = { ...filters.value, model: key ?? '~' }
}
function clear(k: string) {
  filters.value = { ...filters.value, [k]: '' }
}
function next() {
  if (!recent.value?.next_cursor) return
  previous.value.push(cursor.value)
  cursor.value = recent.value.next_cursor
  warning.value = ''
  queryError.value = ''
  void refresh()
}
function back() {
  cursor.value = previous.value.pop() ?? ''
  warning.value = ''
  queryError.value = ''
  void refresh()
}

async function loadProjects() {
  try {
    const nextPaths = await props.api.call<Record<string, string>>('projects')
    if (!shallowEqualRecord(projectPaths.value, nextPaths)) {
      projectPaths.value = nextPaths
    }
  } catch {
    // 目录映射为纯展示增强，失败时回退到摘要前缀，不阻断统计查询。
  }
}

type QueryFilter = ServiceRequest['filter']

function queryKey(op: string, f: QueryFilter) {
  return `${op}:${f.from}|${f.to}|${f.agent}|${f.model}|${f.project}|${f.group_by}|${f.cursor}|${f.limit}|${f.tz_offset_minutes}`
}

function updateChartMeta(next: { start: string; end: string; granularity: 'hour' | 'day'; today: boolean }) {
  const cur = chartMeta.value
  if (
    cur.start !== next.start ||
    cur.end !== next.end ||
    cur.granularity !== next.granularity ||
    cur.today !== next.today
  ) {
    chartMeta.value = next
  }
}

function hasCurrentData() {
  if (page.value === 0) return Boolean(summary.value && daily.value)
  if (page.value === 2) return Boolean(historyDaily.value && historyProjects.value && historyModels.value)
  if (page.value === 3) return Boolean(recent.value)
  return Boolean(status.value)
}

async function refreshGroup() {
  if (page.value !== 0 || invalidRange.value) return
  const gGen = ++groupGeneration
  const gen = generation
  const f = {
    ...filters.value,
    from: start.value,
    to: day(1, end.value),
    group_by: group.value,
    cursor: '',
    limit: 50,
    tz_offset_minutes: tzOffset(),
  }
  const key = queryKey('overview', f)
  const cached = queryCache.get<Summary>(key)
  if (cached) {
    loadedGroup.value = f.group_by
    summary.value = cached
    if (f.group_by === 'model' && !f.model) {
      modelCatalog.value = cached.groups
    }
    queryError.value = ''
    return
  }
  const epoch = queryCache.epoch
  try {
    const a = await props.api.call<Summary>('overview', { filter: f })
    queryCache.set(key, a, epoch)
    if (gGen !== groupGeneration || gen !== generation) return
    loadedGroup.value = f.group_by
    summary.value = a
    if (f.group_by === 'model' && !f.model) {
      modelCatalog.value = a.groups
    }
    queryError.value = ''
  } catch (err) {
    if (gGen === groupGeneration && gen === generation) queryError.value = errorText(err)
  }
}

async function refresh(force = false) {
  if (force) queryCache.invalidate()
  const gen = ++generation
  groupGeneration++
  if (invalidRange.value) {
    loading.value = false
    refreshing.value = false
    return
  }
  const epoch = queryCache.epoch
  const needStatus = force || !status.value
  const offset = tzOffset()
  const f = {
    ...filters.value,
    from: start.value,
    to: hasDateFilters.value ? day(1, end.value) : '',
    group_by: group.value,
    cursor: cursor.value,
    limit: 50,
    tz_offset_minutes: offset,
  }

  // 同代际缓存全部命中时同步落盘，切页与切回筛选项零 IPC、零闪烁。
  if (!needStatus) {
    if (page.value === 0) {
      const reuseModel = f.group_by === 'model' && !f.model
      const granularity = chartGranularity.value
      const fDaily = { ...f, group_by: granularity }
      const fModel = { ...f, model: '', group_by: 'model' }
      const cA = queryCache.get<Summary>(queryKey('overview', f))
      const cB = queryCache.get<Summary>(queryKey('overview', fDaily))
      const cM = reuseModel ? cA : queryCache.get<Summary>(queryKey('overview', fModel))
      if (cA && cB && cM) {
        loadedGroup.value = f.group_by
        summary.value = cA
        daily.value = cB
        updateChartMeta({ start: start.value, end: end.value, granularity, today: span.value === 1 })
        modelCatalog.value = cM.groups
        queryError.value = ''
        loading.value = false
        refreshing.value = false
        return
      }
    } else if (page.value === 2) {
      const hf = {
        ...filters.value,
        from: historyStart.value,
        to: day(1, historyEnd.value),
        cursor: '',
        limit: 50,
        tz_offset_minutes: offset,
      }
      const cD = queryCache.get<Summary>(queryKey('overview', { ...hf, group_by: 'day' }))
      const cP = queryCache.get<Summary>(queryKey('overview', { ...hf, group_by: 'project' }))
      const cM = queryCache.get<Summary>(queryKey('overview', { ...hf, group_by: 'model' }))
      const cAllM = hf.model
        ? queryCache.get<Summary>(queryKey('overview', { ...hf, model: '', group_by: 'model' }))
        : cM
      if (cD && cP && cM && cAllM) {
        historyDaily.value = cD
        historyProjects.value = cP
        historyModels.value = cM
        modelCatalog.value = cAllM.groups
        queryError.value = ''
        loading.value = false
        refreshing.value = false
        return
      }
    } else if (page.value === 3) {
      const cP = queryCache.get<Page>(queryKey('recent', { ...f, group_by: '' }))
      const cM = queryCache.get<Summary>(queryKey('overview', { ...f, model: '', group_by: 'model' }))
      if (cP && cM) {
        recent.value = cP
        modelCatalog.value = cM.groups
        queryError.value = ''
        loading.value = false
        refreshing.value = false
        return
      }
    } else {
      queryError.value = ''
      loading.value = false
      refreshing.value = false
      return
    }
  }

  refreshing.value = true
  const cachedFetch = <T>(key: string, op: string, filter: QueryFilter) => {
    const hit = queryCache.get<T>(key)
    if (hit !== undefined) return Promise.resolve(hit)
    return props.api.call<T>(op, { filter }).then((data) => {
      queryCache.set(key, data, epoch)
      return data
    })
  }
  const statusPromise = needStatus
    ? props.api.call<Status>('status')
    : Promise.resolve(status.value!)

  try {
    if (page.value === 0) {
      const reuseModel = f.group_by === 'model' && !f.model
      const granularity = chartGranularity.value
      const snapStart = start.value
      const snapEnd = end.value
      const snapToday = span.value === 1
      const fDaily = { ...f, group_by: granularity }
      const fModel = { ...f, model: '', group_by: 'model' }
      const [st, a, b, m] = await Promise.all([
        statusPromise,
        cachedFetch<Summary>(queryKey('overview', f), 'overview', f),
        cachedFetch<Summary>(queryKey('overview', fDaily), 'overview', fDaily),
        reuseModel
          ? Promise.resolve(undefined)
          : cachedFetch<Summary>(queryKey('overview', fModel), 'overview', fModel),
      ])
      if (gen !== generation) return
      status.value = st
      loadedGroup.value = f.group_by
      summary.value = a
      daily.value = b
      updateChartMeta({ start: snapStart, end: snapEnd, granularity, today: snapToday })
      modelCatalog.value = (reuseModel ? a : m!).groups
    } else if (page.value === 2) {
      const hf = {
        ...filters.value,
        from: historyStart.value,
        to: day(1, historyEnd.value),
        cursor: '',
        limit: 50,
        tz_offset_minutes: offset,
      }
      const fDay = { ...hf, group_by: 'day' }
      const fProj = { ...hf, group_by: 'project' }
      const fMod = { ...hf, group_by: 'model' }
      const fAllMod = { ...hf, model: '', group_by: 'model' }
      const [st, hd, hp, hm, allModels] = await Promise.all([
        statusPromise,
        cachedFetch<Summary>(queryKey('overview', fDay), 'overview', fDay),
        cachedFetch<Summary>(queryKey('overview', fProj), 'overview', fProj),
        cachedFetch<Summary>(queryKey('overview', fMod), 'overview', fMod),
        hf.model
          ? cachedFetch<Summary>(queryKey('overview', fAllMod), 'overview', fAllMod)
          : Promise.resolve(undefined),
      ])
      if (gen !== generation) return
      status.value = st
      historyDaily.value = hd
      historyProjects.value = hp
      historyModels.value = hm
      modelCatalog.value = (hf.model ? allModels! : hm).groups
    } else if (page.value === 3) {
      const fRecent = { ...f, group_by: '' }
      const fModel = { ...f, model: '', group_by: 'model' }
      const [st, p, m] = await Promise.all([
        statusPromise,
        cachedFetch<Page>(queryKey('recent', fRecent), 'recent', fRecent),
        cachedFetch<Summary>(queryKey('overview', fModel), 'overview', fModel),
      ])
      if (gen !== generation) return
      status.value = st
      recent.value = p
      modelCatalog.value = m.groups
    } else {
      const st = await statusPromise
      if (gen !== generation) return
      status.value = st
    }
    queryError.value = ''
  } catch (err) {
    if (gen === generation) queryError.value = errorText(err)
  } finally {
    if (gen === generation) {
      loading.value = false
      refreshing.value = false
    }
  }
}
async function cancelScan() {
  scanPending = false
  try {
    await props.api.call('cancel')
  } catch (e) {
    warning.value = errorText(e)
  }
}
async function scan(id = '', replay = false, auto = false) {
  if (scanning.value) {
    if (!auto) scanPending = true
    return
  }
  scanning.value = true
  // 后台空扫通常很快，避免每隔几秒替换工具栏按钮和移走告警。
  showScan.value = !auto
  const delay = auto ? window.setTimeout(() => (showScan.value = true), 180) : undefined
  committed.value = '0'
  const poll = window.setInterval(async () => {
    try {
      committed.value = await props.api.call<string>('progress')
    } catch {
      clearInterval(poll)
    }
  }, 750)
  if (!auto) warning.value = ''
  let inserted = 0n
  let scanFailed = false
  const prevCoverage = status.value?.coverage
  try {
    const r = await props.api.call<{ results: { inserted: string }[] }>('rescan', {
      agent_id: id,
      replay,
    })
    inserted = r.results.reduce((n, x) => n + BigInt(x.inserted), 0n)
    if (!auto) flash('扫描完成，新增 ' + inserted + ' 条事件')
  } catch (e) {
    scanFailed = true
    const code = (e as { code?: string })?.code
    if (code === 'CANCELLED') flash('已停止扫描，已提交的记录将保留')
    else if (code === 'PARTIAL_SCAN') {
      // 刷新后由来源行解释缺口，避免自动扫描反复弹出相同错误。
      if (!auto) flash('扫描未全部完成，请查看来源状态')
    } else warning.value = errorText(e)
  } finally {
    clearInterval(poll)
    clearTimeout(delay)
    showScan.value = false
    scanning.value = false
    lastPollAt = Date.now()
    if (auto && inserted === 0n && !scanFailed && hasCurrentData()) {
      // 后台空扫无新增时只轻量同步状态，不重复重绘图表和遍历项目目录。
      try {
        const st = await props.api.call<Status>('status')
        const changedCoverage = prevCoverage !== st.coverage
        status.value = st
        if (changedCoverage) await refresh(true)
      } catch {
        // 下次周期再同步，不打断当前查看。
      }
    } else {
      await Promise.all([refresh(true), loadProjects()])
    }
    if (scanPending) {
      scanPending = false
      void scan()
    }
  }
}
function schedule() {
  clearTimeout(timer)
  if (document.hidden) return
  timer = window.setTimeout(
    async () => {
      if (document.hidden) return
      const rolled = syncToday()
      if (enabled.value) await scan('', false, true)
      else if (!rolled) await refresh(true)
      schedule()
    },
    Number(status.value?.scan_interval_seconds ?? 30) * 1000,
  )
}
function onVisibility() {
  if (document.hidden) {
    clearTimeout(timer)
    return
  }
  const rolled = syncToday()
  const intervalMs = Number(status.value?.scan_interval_seconds ?? 30) * 1000
  if (Date.now() - lastPollAt >= intervalMs || rolled) {
    lastPollAt = Date.now()
    if (enabled.value) void scan('', false, true).then(schedule)
    else void refresh(true).then(schedule)
  } else {
    schedule()
  }
}
async function changed(id?: string, reloadProjects = true) {
  if (id) {
    await scan(id)
    schedule()
    return
  }
  if (reloadProjects) await Promise.all([refresh(true), loadProjects()])
  else await refresh(true)
  schedule()
}
// 在 Wails 处理系统右键菜单之前选中单元格，保留用户已有的局部选区。
function selectCell(event: MouseEvent) {
  const cell = event.target instanceof Element ? event.target.closest('td') : null
  const selection = window.getSelection()
  if (!cell || cell.querySelector('button, svg') || !selection) return
  if (!selection.isCollapsed && selection.containsNode(cell, true)) return
  selection.selectAllChildren(cell)
}

function shortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || document.querySelector('dialog[open]')) return
  const target = event.target
  if (
    target instanceof HTMLElement &&
    target.matches('input:not([type=radio]), textarea, [contenteditable]')
  ) return
  if (event.key === 'Escape') {
    if (warning.value) warning.value = ''
    else if (notice.value) notice.value = ''
    return
  }
  if (event.altKey || event.shiftKey || !(mod === '⌘' ? event.metaKey : event.ctrlKey)) return
  if (/^[1-5]$/.test(event.key) || event.key === ',') {
    page.value = event.key === ',' ? 4 : Number(event.key) - 1
    document.querySelector<HTMLButtonElement>(`nav button[data-page="${page.value}"]`)?.focus()
  } else if (event.key.toLowerCase() === 'r') {
    if (!event.repeat && enabled.value && !scanning.value) void scan()
  } else if (event.key.toLowerCase() === 'b') {
    if (!event.repeat) collapsed.value = !collapsed.value
  } else return
  event.preventDefault()
}

watch(page, () => content.value?.scrollTo(0, 0))
watch(group, refreshGroup)
watch([page, start, end, span, historySpan, filters], (next, prev) => {
  if (
    next[0] !== prev[0] ||
    next[1] !== prev[1] ||
    next[2] !== prev[2] ||
    next[5] !== prev[5]
  ) {
    resetPage()
  }
  warning.value = ''
  queryError.value = ''
  loading.value = !hasCurrentData()
  void refresh()
})
onMounted(async () => {
  window.addEventListener('keydown', shortcut)
  system.addEventListener('change', themeChanged)
  document.addEventListener('visibilitychange', onVisibility)
  await Promise.all([refresh(), loadProjects()])
  if (enabled.value) void scan('', false, true)
  schedule()
})
onUnmounted(() => {
  clearTimeout(timer)
  clearTimeout(msgTimer)
  window.removeEventListener('keydown', shortcut)
  system.removeEventListener('change', themeChanged)
  document.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <div class="shell" :class="{ dark, mac, collapsed }">
    <aside>
      <div v-if="mac" class="window-grip" aria-hidden="true"></div>
      <nav aria-label="主导航">
        <button
          v-for="(p, i) in pages"
          :key="p"
          :data-page="i"
          :title="p + '  ' + mod + (i === 4 ? ',' : i + 1)"
          :aria-description="i === 1 ? scanStatus : undefined"
          :aria-current="page === i ? 'page' : undefined"
          @click="page = i"
        >
          <component :is="icons[i]" />{{ p }}
          <span v-if="i === 1 && active.length" class="count" aria-hidden="true">{{ active.length }}</span>
        </button>
      </nav>
      <div class="activity" role="status" aria-atomic="true">
        <span v-if="showScan || notice">
          <template v-if="showScan">
            <RefreshCw class="spin" />扫描中，已新增 {{ number(committed) }} 条
          </template>
          <template v-else>{{ notice }}</template>
        </span>
      </div>
      <div class="sidebar-footer">
        <div class="local" :title="status && 'TokQuill v' + status.version + '\n' + scanStatus">
          <ShieldCheck />仅限本机
        </div>
        <div class="sidebar-actions">
          <button
            class="icon sidebar-toggle"
            :aria-label="collapsed ? '展开侧边栏' : '折叠侧边栏'"
            :title="(collapsed ? '展开侧边栏' : '折叠侧边栏') + '  ' + mod + 'B'"
            :aria-expanded="!collapsed"
            @click="collapsed = !collapsed"
          >
            <PanelLeftOpen v-if="collapsed" /><PanelLeftClose v-else />
          </button>
          <button
            class="icon theme"
            :aria-label="dark ? '切换浅色' : '切换深色'"
            :title="dark ? '切换浅色' : '切换深色'"
            @click="mode = dark ? 'light' : 'dark'"
          >
            <Sun v-if="dark" /><Moon v-else />
          </button>
        </div>
      </div>
    </aside>
    <main>
      <header :class="{ intro: firstRun }">
        <div v-if="!firstRun" class="page-title">
          <h1>{{ pages[page] }}</h1>
          <div v-if="hasDateFilters && span" class="dates">
            {{ start }}{{ end !== start ? ' – ' + end : '' }}
          </div>
          <div v-else-if="isHistory" class="dates">
            {{ historySpan ? historyStart + ' – ' + historyEnd : '全部历史记录' }}
          </div>
        </div>
        <template v-if="hasDateFilters && !firstRun">
          <Segments label="统计日期" :items="ranges" :model-value="span" @update:model-value="range" />
          <div v-if="!span" class="dates custom">
            <input type="date" aria-label="开始日" v-model="start" :aria-invalid="invalidRange" />
            至
            <input type="date" aria-label="结束日" v-model="end" :aria-invalid="invalidRange" />
          </div>
        </template>
        <template v-else-if="isHistory">
          <Segments label="历史范围" :items="historyRanges" v-model="historySpan" />
        </template>
        <template v-if="hasFilters && !firstRun">
          <SelectFilter
            class="agentselect"
            label="筛选 Agent"
            list-label="Agent"
            :options="agentOptions"
            :model-value="filters.agent"
            @update:model-value="filters = { ...filters, agent: $event }"
          />
          <SelectFilter
            class="modelselect"
            label="筛选模型"
            list-label="模型"
            :options="modelOptions"
            :model-value="filters.model"
            @update:model-value="filters = { ...filters, model: $event }"
          />
        </template>
        <button v-if="showScan" class="action" @click="cancelScan">
          <Square />停止扫描
        </button>
        <button
          v-else-if="enabled"
          class="action"
          :title="'重新扫描  ' + mod + 'R\n' + scanStatus"
          @click="scan()"
        >
          <RefreshCw />重新扫描
        </button>
        <button v-else-if="status && page !== 1 && !firstRun" class="action" @click="page = 1">
          <Blocks />配置来源
        </button>
      </header>
      <div v-if="invalidRange" role="alert" class="alert">
        <AlertTriangle />请选择有效的日期范围，开始日不能晚于结束日。
      </div>
      <div v-else-if="warning || queryError" role="alert" class="alert error">
        <AlertTriangle />{{ warning || queryError }}
        <button v-if="!warning" class="link" @click="refresh(true)">重试</button>
        <button v-else class="icon" aria-label="关闭提示" @click="warning = ''"><X /></button>
      </div>
      <div v-else-if="page === 1 && status?.coverage === 'partial'" class="alert" role="status">
        <AlertTriangle />部分来源尚未完成扫描，统计可能不完整
      </div>
      <div v-if="hasFilters && filters.project" class="chips">
        <button :title="'移除项目筛选'" @click="clear('project')">
          <span class="truncate">项目 · {{ label(filters.project === '~' ? null : filters.project, 'project') }}</span>
          <X />
        </button>
      </div>
      <section
        ref="content"
        class="content"
        :class="{ history: page === 3 }"
        :aria-label="pages[page]"
        :aria-busy="loading || refreshing"
        @contextmenu="selectCell"
      >
        <div v-if="page === 0 && firstRun" class="welcome">
          <img :src="appIcon" width="96" height="96" alt="" draggable="false" />
          <h1>欢迎使用 TokQuill</h1>
          <p>尚未启用来源。选择内置 Agent 或导入本地插件，查看 Token 用量。</p>
          <ul>
            <li><HardDrive /><strong>仅限本机</strong>用量和必要的元数据保存在本机。</li>
            <li><CloudOff /><strong>零联网</strong>内置采集和统计离线运行，无需登录。</li>
            <li><FileLock /><strong>原文件只读</strong>只读取授权目录，不修改会话日志。</li>
          </ul>
          <button class="primary" @click="page = 1">配置第一个来源 <ChevronRight /></button>
        </div>
        <div v-else-if="page === 0 && loading" class="blank" role="status">正在读取用量…</div>
        <div v-else-if="page === 2 && loading" class="blank" role="status">正在读取历史统计…</div>
        <div v-if="page === 3 && recent?.truncated" class="alert" role="status">
          {{ recent.retained_from }} 之前仅保留汇总
          <button class="link" @click="page = 0">返回总览</button>
        </div>
        <KeepAlive :max="6">
          <Overview
            v-if="page === 0 && !firstRun && !loading && summary && daily"
            key="overview"
            v-model:group="group"
            :summary="summary"
            :daily="daily.groups"
            :models="overviewModels"
            :start="chartMeta.start"
            :end="chartMeta.end"
            :granularity="chartMeta.granularity"
            :today="chartMeta.today"
            :chart-style="chartStyle"
            :names="names"
            :label="label"
            :pending="loadedGroup !== group"
            :failed="!!queryError"
            @drill="drill"
            @drill-model="drillOverviewModel"
          />
          <HistoryStats
            v-else-if="page === 2 && !loading && historyDaily && historyProjects && historyModels"
            key="history"
            :summary="historyDaily"
            :days="historyDaily.groups"
            :projects="historyProjects.groups"
            :models="historyModels.groups"
            :project-paths="projectPaths"
            :start="historyStart"
            :end="historyEnd"
            @drill-day="drillHistoryDay"
            @drill-project="drillHistoryProject"
            @drill-model="drillHistoryModel"
          />
          <HistoryTable
            v-else-if="page === 3 && recent?.rows.length"
            key="detail"
            :rows="recent.rows"
            :agents="status?.agents ?? []"
            :project-paths="projectPaths"
          />
          <Manage
            v-else-if="(page === 1 || page === 4) && status"
            :key="'manage-' + page"
            :api="api"
            :status="status"
            :settings="page === 4"
            :mode="mode"
            :chart-style="chartStyle"
            :busy="scanning"
            @theme="mode = $event"
            @chart-style="chartStyle = $event"
            @changed="changed"
            @scan="scan"
            @error="warning = errorText($event)"
            @flash="flash"
          />
        </KeepAlive>
        <template v-if="page === 3">
          <div v-if="!recent?.rows.length && loading" class="blank" role="status">正在读取明细…</div>
          <div v-else-if="!recent?.rows.length && !invalidRange && !queryError" class="blank">所选范围没有留存明细</div>
          <div class="pagination">
            <span class="grow">仅保留最近 30 天的明细</span>
            <span v-if="recent">本页 {{ recent.rows.length }} 条</span>
            <button @click="back" :disabled="!previous.length || loading || refreshing">
              <ChevronLeft />上一页
            </button>
            <span>第 {{ previous.length + 1 }} 页</span>
            <button @click="next" :disabled="!recent?.next_cursor || loading || refreshing">
              下一页<ChevronRight />
            </button>
          </div>
        </template>
      </section>
    </main>
  </div>
</template>
