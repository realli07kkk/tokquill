<script setup lang="ts">
import { ref, shallowRef, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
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
  Check,
  X,
  AlertTriangle,
  HardDrive,
  CloudOff,
  FileLock,
  Command,
} from '@lucide/vue'
import type { Request as ServiceRequest } from '../bindings/github.com/realli07kkk/tokquill/internal/service/models'
import {
  day,
  localDay,
  number,
  time,
  tzOffset,
  project,
  value,
  shallowEqualRecord,
  type Backend,
  type Status,
  type Summary,
  type Page,
  type Bucket,
} from './data'
import { Queries, summaryFilter } from './queries'
import { CHART_STYLES, normalizeChartStyle, type ChartStyle } from './chart'
import { detailRetained } from './charts/chartUi'
import { issueMessage } from './issues'
import { projectLabels } from './detail'
import {
  NavHistory,
  emptyFilters,
  emptyScroll,
  hasDrill,
  mergeFilters,
  monthRange,
  sameFilters,
  sameLocation,
  type FilterKey,
  type FilterState,
  type NavSnapshot,
  type ScrollState,
} from './navigation'
import Overview from './Overview.vue'
import HistoryStats from './HistoryStats.vue'
import Segments from './Segments.vue'
import Manage from './Manage.vue'
import HistoryTable from './HistoryTable.vue'
import SelectFilter from './SelectFilter.vue'
import CommandPalette from './CommandPalette.vue'
import SetupSteps, { type SetupPhase } from './SetupSteps.vue'
import appIcon from '../../build/icon.svg'
import './style.css'

type PaletteCommand = {
  id: string
  action: string
  payload?: string
  section: string
  sectionLabel: string
  label: string
  hint?: string
  title?: string
  keywords?: string
  shortcut?: string
  safe?: boolean
  active?: boolean
  disabled?: boolean
}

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
const systemMotion = matchMedia('(prefers-reduced-motion: reduce)')
const systemReduced = ref(systemMotion.matches)
const reduceMotion = ref(localStorage.getItem('reduceMotion') === '1')
function motionChanged() {
  systemReduced.value = systemMotion.matches
}
watch(reduceMotion, (reduced) => localStorage.setItem('reduceMotion', reduced ? '1' : '0'))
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
const queries = new Queries(props.api)
const committed = ref('0')
const setup = ref<SetupPhase>()
let firstAgent = ''
type ScanResult = 'complete' | 'cancelled' | 'partial'
const scanResult = ref<ScanResult>()
let resultTimer = 0
function reportScan(result?: ScanResult) {
  clearTimeout(resultTimer)
  scanResult.value = result
  if (result) resultTimer = window.setTimeout(() => (scanResult.value = undefined), 3200)
}
const loading = ref(true),
  refreshing = ref(false),
  scanning = ref(false),
  showScan = ref(false),
  warning = ref(''),
  notice = ref('')
const group = ref('model'),
  names: Record<string, string> = { model: '模型', agent: 'Agent', project: '项目' }
const globalFilters = shallowRef<FilterState>(emptyFilters())
const drillFilters = shallowRef<FilterState>(emptyFilters())
const filters = computed<FilterState>(() => mergeFilters(globalFilters.value, drillFilters.value))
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
const pad2 = (n: number) => (n < 10 ? '0' + n : String(n))
const updatedAt = computed(() => {
  if (!last.value) return ''
  const d = new Date(last.value)
  const clock = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  return localDay(d) === today.value
    ? clock
    : `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${clock}`
})
const updatedToday = computed(() => {
  if (!last.value) return false
  return localDay(new Date(last.value)) === today.value
})
const updatedIso = computed(() => (last.value ? new Date(last.value).toISOString() : ''))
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
const partialScan = computed(() => status.value?.coverage === 'partial' || scanResult.value === 'partial')
const scanMessage = computed(() => {
  if (showScan.value) return '扫描中，已新增 ' + number(committed.value) + ' 条'
  if (scanResult.value === 'cancelled') return '已停止扫描'
  if (scanResult.value === 'complete') return '新增 ' + number(committed.value) + ' 条事件'
  return ''
})
const scanIssueTitle = '部分来源尚未完成扫描，点击查看来源状态'
const queryError = ref('')
const errorText = (err: unknown) => {
  const code =
    err && typeof err === 'object' && typeof (err as { code?: unknown }).code === 'string'
      ? (err as { code: string }).code
      : ''
  if (code) return issueMessage(code) || '操作未完成，请稍后重试。'
  return '无法连接本地服务'
}
let scanPending = false,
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
  queries.invalidate()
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
const nav = new NavHistory()
const canGoBack = ref(false)
const canGoForward = ref(false)
let applyingSnapshot = false
let navToken = 0

function syncHistoryButtons() {
  canGoBack.value = nav.canGoBack
  canGoForward.value = nav.canGoForward
}

function readScroll(): ScrollState {
  const root = content.value
  const table = root?.querySelector<HTMLElement>('.tablewrap')
  return {
    contentTop: root?.scrollTop ?? 0,
    contentLeft: root?.scrollLeft ?? 0,
    tableTop: table?.scrollTop ?? 0,
    tableLeft: table?.scrollLeft ?? 0,
  }
}

function captureSnapshot(): NavSnapshot {
  return {
    page: page.value,
    start: start.value,
    end: end.value,
    span: span.value,
    historySpan: historySpan.value,
    group: group.value,
    filters: { ...globalFilters.value },
    drill: { ...drillFilters.value },
    cursor: cursor.value,
    previous: [...previous.value],
    scroll: readScroll(),
  }
}

function refreshIdle(): Promise<void> {
  if (!loading.value && !refreshing.value) return Promise.resolve()
  return new Promise<void>((resolve) => {
    const stop = watch([loading, refreshing], () => {
      if (!loading.value && !refreshing.value) {
        stop()
        resolve()
      }
    })
  })
}

async function restoreScroll(token: number, scroll: ScrollState) {
  await nextTick()
  if (token !== navToken) return
  await refreshIdle()
  if (token !== navToken) return
  await nextTick()
  if (token !== navToken) return
  const root = content.value
  if (!root) return
  root.scrollTop = scroll.contentTop
  root.scrollLeft = scroll.contentLeft
  const table = root.querySelector<HTMLElement>('.tablewrap')
  if (!table) return
  table.scrollTop = scroll.tableTop
  table.scrollLeft = scroll.tableLeft
  if (scroll.tableTop || scroll.tableLeft) table.dispatchEvent(new Event('scroll'))
}

function applySnapshot(state: NavSnapshot) {
  const token = ++navToken
  applyingSnapshot = true
  page.value = state.page
  start.value = state.start
  end.value = state.end
  span.value = state.span
  historySpan.value = state.historySpan
  group.value = state.group
  if (!sameFilters(globalFilters.value, state.filters)) {
    globalFilters.value = { ...state.filters }
  }
  if (!sameFilters(drillFilters.value, state.drill)) {
    drillFilters.value = { ...state.drill }
  }
  cursor.value = state.cursor
  const nextPrevious = [...state.previous]
  if (
    previous.value.length !== nextPrevious.length ||
    previous.value.some((value, index) => value !== nextPrevious[index])
  ) {
    previous.value = nextPrevious
  }
  warning.value = ''
  queryError.value = ''
  loading.value = !hasCurrentData()
  syncHistoryButtons()
  void refresh()
  void restoreScroll(token, state.scroll)
  void nextTick(() => {
    if (token === navToken) applyingSnapshot = false
  })
}

function navigateToSnapshot(current: NavSnapshot, next: NavSnapshot) {
  if (sameLocation(current, next)) return false
  nav.push(current)
  applySnapshot(next)
  return true
}

function goPage(index: number) {
  if (!Number.isInteger(index) || index < 0 || index >= pages.length) return
  if (index === 1 && firstRun.value) setup.value = 'authorize'
  const current = captureSnapshot()
  const clearing = hasDrill(current.drill)
  if (index === current.page && !clearing) return
  const restored = nav.latestScrollForPage(index)
  const next: NavSnapshot = {
    ...current,
    page: index,
    drill: emptyFilters(),
    cursor: '',
    previous: [],
    scroll: restored ?? emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function goBack() {
  const current = captureSnapshot()
  const previousSnapshot = nav.back(current)
  if (!previousSnapshot) return
  applySnapshot(previousSnapshot)
}

function goForward() {
  const current = captureSnapshot()
  const nextSnapshot = nav.forward(current)
  if (!nextSnapshot) return
  applySnapshot(nextSnapshot)
}

const navEl = ref<HTMLElement>()
const navReady = ref(false)
const navSlide = ref({ x: 0, y: 0, w: 0, h: 36, visible: false })
const navSlideStyle = computed(() => ({
  transform: `translate3d(${navSlide.value.x}px, ${navSlide.value.y}px, 0)`,
  width: `${navSlide.value.w}px`,
  height: `${navSlide.value.h}px`,
  opacity: navSlide.value.visible ? 1 : 0,
}))
let navObserver: ResizeObserver | undefined
function updateNavSlide() {
  const root = navEl.value
  if (!root) return
  const button = root.querySelector<HTMLElement>(`button[data-page="${page.value}"]`)
  if (!button) return
  navSlide.value = {
    x: button.offsetLeft,
    y: button.offsetTop,
    w: button.offsetWidth,
    h: button.offsetHeight,
    visible: true,
  }
}

function archivedRange() {
  const from = start.value
  const to = end.value
  if (!/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to) || from > to) {
    return false
  }
  return !detailRetained(to)
}

function drillOverview(dimension: FilterKey, key: string | null) {
  if (invalidRange.value) return
  const current = captureSnapshot()
  const archived = archivedRange()
  const next: NavSnapshot = {
    ...current,
    drill: { ...current.drill, [dimension]: key ?? '~' },
    page: archived ? 0 : 3,
    cursor: archived ? current.cursor : '',
    previous: archived ? [...current.previous] : [],
    scroll: archived ? { ...current.scroll } : emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function drill(b: Bucket) {
  if (loadedGroup.value !== group.value || refreshing.value || queryError.value) return
  const dimension: FilterKey =
    group.value === 'agent' || group.value === 'project' ? group.value : 'model'
  drillOverview(dimension, b.key)
}

function drillOverviewModel(b: Bucket) {
  drillOverview('model', b.key)
}

function drillSamePage(dimension: FilterKey, key: string | null) {
  const current = captureSnapshot()
  const next: NavSnapshot = {
    ...current,
    drill: { ...current.drill, [dimension]: key ?? '~' },
  }
  navigateToSnapshot(current, next)
}

function drillHistoryProject(key: string | null) {
  drillSamePage('project', key)
}

function drillHistoryModel(key: string | null) {
  drillSamePage('model', key)
}

function openDay(date: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return
  const retained = detailRetained(date)
  const current = captureSnapshot()
  const next: NavSnapshot = {
    ...current,
    page: retained ? 3 : 0,
    span: 0,
    start: date,
    end: date,
    cursor: '',
    previous: [],
    scroll: emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function drillHistoryDay(date: string) {
  openDay(date)
}

function drillDay(date: string) {
  openDay(date)
}

function drillMonth(month: string) {
  const bounds = monthRange(month)
  if (!bounds) return
  const current = captureSnapshot()
  const next: NavSnapshot = {
    ...current,
    page: 0,
    span: 0,
    start: bounds.start,
    end: bounds.end,
    cursor: '',
    previous: [],
    scroll: emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function setFilter(k: FilterKey, value: string) {
  const global = globalFilters.value
  const drill = drillFilters.value
  if (global[k] === value && !drill[k]) return
  if (global[k] !== value) globalFilters.value = { ...global, [k]: value }
  if (drill[k]) drillFilters.value = { ...drill, [k]: '' }
}

function clear(k: FilterKey) {
  const global = globalFilters.value
  const drill = drillFilters.value
  if (!global[k] && !drill[k]) return
  if (global[k]) globalFilters.value = { ...global, [k]: '' }
  if (drill[k]) drillFilters.value = { ...drill, [k]: '' }
}

const paletteOpen = ref(false)
const palette = ref<{ open: () => void; close: () => void }>()
async function openPalette() {
  paletteOpen.value = true
  await nextTick()
  palette.value?.open()
}

function commandDatePreset(days: number) {
  if (![1, 7, 30].includes(days)) return
  const current = captureSnapshot()
  const targetPage = hasDateFilters.value ? current.page : 0
  const samePage = targetPage === current.page
  const resetList = targetPage === 3
  const next: NavSnapshot = {
    ...current,
    page: targetPage,
    span: days,
    start: day(1 - days, today.value),
    end: today.value,
    drill: samePage ? current.drill : emptyFilters(),
    cursor: samePage && !resetList ? current.cursor : '',
    previous: samePage && !resetList ? [...current.previous] : [],
    scroll: samePage ? { ...current.scroll } : emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function commandHistoryPreset(days: number) {
  if (![0, 30, 90, 365].includes(days)) return
  const current = captureSnapshot()
  const samePage = current.page === 2
  const next: NavSnapshot = {
    ...current,
    page: 2,
    historySpan: days,
    drill: samePage ? current.drill : emptyFilters(),
    cursor: '',
    previous: [],
    scroll: samePage ? { ...current.scroll } : emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function commandFilter(k: FilterKey, value: string) {
  const current = captureSnapshot()
  const targetPage = hasFilters.value ? current.page : 0
  const samePage = targetPage === current.page
  const nextFilters = { ...current.filters, [k]: value }
  const nextDrill = samePage ? { ...current.drill, [k]: '' } : emptyFilters()
  const changed = !sameFilters(current.filters, nextFilters) || !sameFilters(current.drill, nextDrill)
  if (!changed && samePage) return
  const resetList = targetPage === 3 && changed
  const next: NavSnapshot = {
    ...current,
    page: targetPage,
    filters: nextFilters,
    drill: nextDrill,
    cursor: resetList ? '' : samePage ? current.cursor : '',
    previous: resetList || !samePage ? [] : [...current.previous],
    scroll: samePage ? { ...current.scroll } : emptyScroll(),
  }
  navigateToSnapshot(current, next)
}

function commandClearFilters() {
  const current = captureSnapshot()
  const empty = emptyFilters()
  if (sameFilters(current.filters, empty) && sameFilters(current.drill, empty)) return
  const resetList = current.page === 3
  const next: NavSnapshot = {
    ...current,
    filters: empty,
    drill: emptyFilters(),
    cursor: resetList ? '' : current.cursor,
    previous: resetList ? [] : [...current.previous],
  }
  navigateToSnapshot(current, next)
}

// 显示路径不代表项目身份；即使两个摘要指向同一路径也要分别提供筛选入口。
const projectNames = computed(() => projectLabels([
  ...(historyProjects.value?.groups ?? []).map(b => b.key),
  ...(recent.value?.rows ?? []).map(row => row.project_key),
  ...(loadedGroup.value === 'project' ? summary.value?.groups ?? [] : []).map(b => b.key),
], projectPaths.value))

function projectDisplayName(key: string | null) {
  return key ? projectNames.value.get(key)?.text ?? key.slice(0, 10) : '未知项目'
}

function projectPathTitle(key: string | null) {
  return (key && projectPaths.value[key]) || undefined
}

const paletteProjects = () => [...projectNames.value.values()]
  .map(({ key, text, path }) => ({ key, short: text, title: path ?? undefined }))
  .sort((a, b) => a.short.localeCompare(b.short) || a.key.localeCompare(b.key))

const paletteCommands = computed<PaletteCommand[]>(() => {
  if (!paletteOpen.value) return []
  const list: PaletteCommand[] = []
  const push = (command: PaletteCommand) => list.push(command)
  pages.forEach((name, i) =>
    push({
      id: `page:${i}`,
      action: 'page',
      payload: String(i),
      section: 'nav',
      sectionLabel: '导航',
      label: name,
      hint: '前往页面',
      keywords: `前往 页面 导航 打开 ${name} 前往${name} 打开${name}`,
      shortcut: mod + (i === 4 ? ',' : i + 1),
      safe: true,
      active: page.value === i,
    }),
  )
  const yesterday = day(-1, today.value)
  push({
    id: 'date:1',
    action: 'date-preset',
    payload: '1',
    section: 'date',
    sectionLabel: '日期',
    label: '查看今日',
    hint: today.value,
    keywords: '今天 今日 日期 一天 today 查看今天 查看今日',
    safe: true,
    active: hasDateFilters.value && span.value === 1,
  })
  push({
    id: 'date:7',
    action: 'date-preset',
    payload: '7',
    section: 'date',
    sectionLabel: '日期',
    label: '查看近 7 天',
    hint: `${day(-6, today.value)} – ${today.value}`,
    keywords: '7 7天 七天 一周 最近 日期 查看7天 查看近7天',
    safe: true,
    active: hasDateFilters.value && span.value === 7,
  })
  push({
    id: 'date:30',
    action: 'date-preset',
    payload: '30',
    section: 'date',
    sectionLabel: '日期',
    label: '查看近 30 天',
    hint: `${day(-29, today.value)} – ${today.value}`,
    keywords: '30 30天 三十天 最近 日期 查看30天 查看近30天',
    safe: true,
    active: hasDateFilters.value && span.value === 30,
  })
  push({
    id: 'date:yesterday',
    action: 'open-day',
    payload: yesterday,
    section: 'date',
    sectionLabel: '日期',
    label: '查看昨天',
    hint: yesterday,
    keywords: '昨天 昨日 日期',
    safe: true,
    active: hasDateFilters.value && span.value === 0 && start.value === yesterday && end.value === yesterday,
  })
  for (const days of [30, 90, 365, 0]) {
    const name = days === 365 ? '1 年' : days ? `${days} 天` : '全部记录'
    push({
      id: `history:${days}`,
      action: 'history-preset',
      payload: String(days),
      section: 'history',
      sectionLabel: '历史',
      label: days ? `历史：近 ${name}` : '历史：全部记录',
      hint: days ? `${day(1 - days, today.value)} – ${today.value}` : '全部历史记录',
      keywords: `历史 范围 记录 趋势 ${name}`,
      safe: true,
      active: page.value === 2 && historySpan.value === days,
    })
  }
  if (enabled.value) {
    if (scanning.value)
      push({
        id: 'scan:cancel',
        action: 'cancel-scan',
        section: 'scan',
        sectionLabel: '扫描',
        label: '停止扫描',
        hint: '取消当前扫描，保留已提交记录',
        keywords: '停止 取消 扫描',
        safe: true,
      })
    else
      push({
        id: 'scan:run',
        action: 'scan',
        section: 'scan',
        sectionLabel: '扫描',
        label: '重新扫描',
        hint: '扫描已启用来源',
        keywords: '扫描 刷新 更新 重新扫描',
        shortcut: mod + 'R',
        safe: true,
      })
  }
  const filtersActive = !sameFilters(filters.value, emptyFilters())
  push({
    id: 'filter:clear',
    action: 'clear-filters',
    section: 'filter',
    sectionLabel: '筛选',
    label: '清除全部筛选',
    hint: filtersActive ? '移除 Agent、模型和项目筛选' : '当前没有筛选',
    keywords: '清除 清空 重置 全部 筛选 清除筛选 清空筛选 移除筛选 clear filters',
    safe: true,
  })
  for (const option of modelOptions.value) {
    if (!option.value) continue
    push({
      id: `filter:model:${option.value}`,
      action: 'filter-model',
      payload: option.value,
      section: 'filter',
      sectionLabel: '筛选',
      label: `筛选模型：${option.label}`,
      hint: filters.value.model === option.value ? '已选中' : '模型筛选',
      keywords: `模型 筛选 ${option.label} ${option.value === '~' ? '未知模型' : option.value}`,
      safe: false,
      active: filters.value.model === option.value,
    })
  }
  for (const agent of status.value?.agents ?? []) {
    push({
      id: `filter:agent:${agent.agent_id}`,
      action: 'filter-agent',
      payload: agent.agent_id,
      section: 'agent',
      sectionLabel: 'Agents',
      label: `筛选 Agent：${agent.name}`,
      hint: filters.value.agent === agent.agent_id ? '已选中' : agent.enabled ? '已启用' : '未启用',
      keywords: `agent 来源 筛选 ${agent.name} ${agent.agent_id}`,
      safe: false,
      active: filters.value.agent === agent.agent_id,
    })
  }
  for (const item of paletteProjects()) {
    push({
      id: `filter:project:${item.key}`,
      action: 'filter-project',
      payload: item.key,
      section: 'project',
      sectionLabel: '项目',
      label: `项目：${item.short}`,
      title: item.title,
      hint: filters.value.project === item.key ? '已选中' : '项目筛选',
      keywords: `项目 筛选 ${item.short}`,
      safe: false,
      active: filters.value.project === item.key,
    })
  }
  for (const item of [
    { value: 'auto', label: '跟随系统主题', keywords: '跟随 系统 自动 外观 主题 auto' },
    { value: 'light', label: '切换浅色', keywords: '浅色 亮色 主题 外观 light' },
    { value: 'dark', label: '切换深色', keywords: '深色 暗色 主题 外观 dark' },
  ]) {
    push({
      id: `theme:${item.value}`,
      action: 'theme',
      payload: item.value,
      section: 'theme',
      sectionLabel: '外观',
      label: item.label,
      hint: mode.value === item.value ? '当前' : undefined,
      keywords: item.keywords,
      safe: true,
      active: mode.value === item.value,
    })
  }
  for (const style of CHART_STYLES) {
    push({
      id: `chart:${style.value}`,
      action: 'chart-style',
      payload: style.value,
      section: 'chart',
      sectionLabel: '图表样式',
      label: `图表样式：${style.label}`,
      hint: style.desc,
      keywords: `图表 样式 ${style.value} ${style.label} ${style.desc}`,
      safe: true,
      active: chartStyle.value === style.value,
    })
  }
  return list
})

function executePaletteCommand(command: PaletteCommand) {
  switch (command.action) {
    case 'page':
      goPage(Number(command.payload))
      break
    case 'date-preset':
      commandDatePreset(Number(command.payload))
      break
    case 'open-day':
      if (command.payload) openDay(command.payload)
      break
    case 'history-preset':
      commandHistoryPreset(Number(command.payload))
      break
    case 'scan':
      if (enabled.value && !scanning.value) void scan()
      break
    case 'cancel-scan':
      void cancelScan()
      break
    case 'filter-model':
      commandFilter('model', command.payload ?? '')
      break
    case 'filter-agent':
      commandFilter('agent', command.payload ?? '')
      break
    case 'filter-project':
      commandFilter('project', command.payload ?? '')
      break
    case 'clear-filters':
      commandClearFilters()
      break
    case 'theme':
      mode.value = command.payload ?? 'auto'
      break
    case 'chart-style':
      chartStyle.value = normalizeChartStyle(command.payload)
      break
  }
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

let projectRequest: AbortController | undefined
async function loadProjects() {
  projectRequest?.abort()
  const controller = new AbortController()
  projectRequest = controller
  try {
    const nextPaths = await props.api.call<Record<string, string>>('projects', undefined, controller.signal)
    if (controller.signal.aborted) return
    if (!shallowEqualRecord(projectPaths.value, nextPaths)) {
      projectPaths.value = nextPaths
    }
  } catch {
    // 目录映射为纯展示增强，失败时回退到摘要前缀，不阻断统计查询。
    if (!controller.signal.aborted) projectPaths.value = {}
  }
}

type QueryFilter = ServiceRequest['filter']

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

const readSummary = (filter: QueryFilter, signal: AbortSignal) => queries.summary(filter, signal)
let foreground: AbortController | undefined
let statusDirty = true

async function refresh(force = false) {
  foreground?.abort()
  const controller = new AbortController()
  foreground = controller
  const { signal } = controller
  if (force) {
    queries.invalidate()
    statusDirty = true
  }
  if (invalidRange.value) {
    loading.value = false
    refreshing.value = false
    return
  }
  const target = page.value
  const snap = {
    start: start.value,
    end: end.value,
    granularity: chartGranularity.value,
    today: span.value === 1,
  }
  const f = {
    ...filters.value,
    from: target === 2 ? historyStart.value : snap.start,
    to: day(1, target === 2 ? historyEnd.value : snap.end),
    group_by: target === 2 ? 'history' : group.value,
    cursor: target === 3 ? cursor.value : '',
    limit: 50,
    tz_offset_minutes: tzOffset(),
  }

  refreshing.value = true
  try {
    const st = statusDirty ? props.api.call<Status>('status', undefined, signal) : status.value!
    if (target === 0 || target === 2) {
      const result = queries.dashboard(f, target === 2 ? 'day' : snap.granularity, signal)
      // 全部命中时在同一轮渲染中更新页面和快照，避免短暂展示过期内容。
      const [nextStatus, data] = st instanceof Promise || result instanceof Promise
        ? await Promise.all([st, result]) : [st, result]
      if (signal.aborted) return
      status.value = nextStatus
      if (target === 0) {
        loadedGroup.value = f.group_by
        summary.value = data[f.group_by]
        daily.value = data[snap.granularity]
        updateChartMeta(snap)
      } else {
        historyDaily.value = data.day
        historyProjects.value = data.project
        historyModels.value = data.model
      }
      modelCatalog.value = (data.catalog ?? data.model).groups
    } else if (target === 3) {
      const rows = queries.recent(f, signal)
      // 筛选目录只影响工具栏，不阻塞明细和翻页。
      const catalog = queries.summary(summaryFilter(f, 'catalog'), signal)
      if (catalog instanceof Promise) {
        modelCatalog.value = []
        void catalog.then(data => {
          if (!signal.aborted) modelCatalog.value = data.groups
        }).catch(() => {
          if (!signal.aborted) modelCatalog.value = []
        })
      } else {
        modelCatalog.value = catalog.groups
      }
      const [nextStatus, data] = st instanceof Promise || rows instanceof Promise
        ? await Promise.all([st, rows]) : [st, rows]
      if (signal.aborted) return
      status.value = nextStatus
      recent.value = data
    } else {
      const nextStatus = st instanceof Promise ? await st : st
      if (signal.aborted) return
      status.value = nextStatus
    }
    statusDirty = false
    queryError.value = ''
  } catch (err) {
    if (!signal.aborted) queryError.value = errorText(err)
  } finally {
    if (!signal.aborted) {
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
  const firstScan = !!setup.value && !!firstAgent && (!id || firstAgent === id) && setup.value !== 'ready'
  if (firstScan) setup.value = 'scanning'
  // 后台空扫通常很快，避免每隔几秒替换工具栏按钮和移走告警。
  let finished = false
  let polling = false
  function reveal() {
    reportScan()
    committed.value = '0'
    showScan.value = true
  }
  if (!auto) reveal()
  const delay = auto ? window.setTimeout(reveal, 180) : undefined
  const poll = window.setInterval(async () => {
    if (polling) return
    polling = true
    try {
      // 迟到的响应不能覆盖本轮结果或下一轮扫描的计数。
      const count = await props.api.call<string>('progress')
      if (!finished) committed.value = count
    } catch {
      clearInterval(poll)
    } finally {
      polling = false
    }
  }, 750)
  if (!auto) warning.value = ''
  let inserted = 0n
  let scanFailed = false
  let externalChange = false
  let bindings = false
  try {
    const r = await props.api.call<{ results: { inserted: string; bindings?: string }[]; external_change?: boolean }>('rescan', {
      agent_id: id,
      replay,
    })
    externalChange = !!r.external_change
    bindings = r.results.some(x => BigInt(x.bindings ?? 0) > 0n)
    inserted = r.results.reduce((n, x) => n + BigInt(x.inserted), 0n)
    if (firstScan && setup.value === 'scanning') setup.value = 'ready'
    if (!auto || inserted > 0n) {
      committed.value = String(inserted)
      reportScan('complete')
    }
  } catch (e) {
    scanFailed = true
    const code = (e as { code?: string })?.code
    if (firstScan && setup.value === 'scanning') setup.value = code === 'CANCELLED' ? 'stopped' : 'incomplete'
    if (code === 'CANCELLED') reportScan('cancelled')
    else if (code === 'PARTIAL_SCAN') {
      // 刷新后由来源行解释缺口，避免自动扫描反复弹出相同错误。
      if (!auto) reportScan('partial')
    } else warning.value = errorText(e)
  } finally {
    finished = true
    clearInterval(poll)
    clearTimeout(delay)
    showScan.value = false
    scanning.value = false
    lastPollAt = Date.now()
    if (auto && !externalChange && !bindings && inserted === 0n && !scanFailed && hasCurrentData()) {
      // 后台空扫无新增时只轻量同步状态，不重复重绘图表和遍历项目目录。
      try {
        const before = status.value
        const st = await props.api.call<Status>('status')
        if (before === status.value) {
          status.value = st
          if (before?.digest !== st.digest) await Promise.all([refresh(true), loadProjects()])
          else if (before?.coverage !== st.coverage || before?.cleanup?.at_ms !== st.cleanup?.at_ms) await refresh(true)
        }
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
    if (setup.value === 'authorize') firstAgent = id
    await scan(id)
    schedule()
    return
  }
  if (reloadProjects) await Promise.all([refresh(true), loadProjects()])
  else await refresh(true)
  if (setup.value && firstAgent && !active.value.some(a => a.agent_id === firstAgent)) {
    setup.value = undefined
    firstAgent = ''
  }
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

function overlayOpen() {
  if (document.querySelector('dialog[open], [role="dialog"][aria-modal="true"]')) return true
  const popups = document.querySelectorAll<HTMLElement>(
    '[role="listbox"], [role="menu"], [aria-haspopup="listbox"][aria-expanded="true"], [aria-haspopup="true"][aria-expanded="true"], [aria-haspopup="menu"][aria-expanded="true"]',
  )
  for (const el of popups) {
    if (el.getClientRects().length > 0) return true
  }
  return false
}

function historyShortcut(event: KeyboardEvent): 'back' | 'forward' | null {
  if (mac) {
    if (!event.metaKey || event.altKey || event.ctrlKey || event.shiftKey) return null
    if (event.key === '[') return 'back'
    if (event.key === ']') return 'forward'
    return null
  }
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return null
  if (event.key === 'ArrowLeft') return 'back'
  if (event.key === 'ArrowRight') return 'forward'
  return null
}

function shortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || overlayOpen()) return
  const target = event.target
  if (
    target instanceof Element &&
    target.closest('input:not([type=radio]), textarea, select, [contenteditable]')
  ) return
  const historyAction = historyShortcut(event)
  if (historyAction) {
    if (!event.repeat) {
      if (historyAction === 'back') goBack()
      else goForward()
    }
    event.preventDefault()
    return
  }
  if (event.key === 'Escape') {
    if (warning.value) warning.value = ''
    else if (scanResult.value) reportScan()
    else if (notice.value) notice.value = ''
    return
  }
  if (event.altKey || event.shiftKey || !(mod === '⌘' ? event.metaKey : event.ctrlKey)) return
  if (event.key.toLowerCase() === 'k') {
    if (!event.repeat) openPalette()
    event.preventDefault()
    return
  }
  if (/^[1-5]$/.test(event.key) || event.key === ',') {
    goPage(event.key === ',' ? 4 : Number(event.key) - 1)
    document.querySelector<HTMLButtonElement>(`nav button[data-page="${page.value}"]`)?.focus()
  } else if (event.key.toLowerCase() === 'r') {
    if (!event.repeat && enabled.value && !scanning.value) void scan()
  } else if (event.key.toLowerCase() === 'b') {
    if (!event.repeat) collapsed.value = !collapsed.value
  } else return
  event.preventDefault()
}

watch(group, () => {
  if (applyingSnapshot || page.value !== 0) return
  void refresh()
})
watch(page, async () => {
  if (page.value !== 1) {
    setup.value = undefined
    firstAgent = ''
  }
  await nextTick()
  updateNavSlide()
})
watch(collapsed, async () => {
  await nextTick()
  updateNavSlide()
})
watch([page, start, end, span, historySpan, filters, historyEnd], (next, prev) => {
  if (applyingSnapshot) return
  if (
    next[0] !== prev[0] ||
    next[1] !== prev[1] ||
    next[2] !== prev[2] ||
    next[3] !== prev[3] ||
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
  window.addEventListener('resize', updateNavSlide)
  system.addEventListener('change', themeChanged)
  systemMotion.addEventListener('change', motionChanged)
  document.addEventListener('visibilitychange', onVisibility)
  await nextTick()
  updateNavSlide()
  requestAnimationFrame(() => {
    navReady.value = true
  })
  if (navEl.value && typeof ResizeObserver !== 'undefined') {
    navObserver = new ResizeObserver(() => updateNavSlide())
    navObserver.observe(navEl.value)
  }
  void loadProjects()
  await refresh()
  if (enabled.value) void scan('', false, true)
  schedule()
})
onUnmounted(() => {
  foreground?.abort()
  projectRequest?.abort()
  queries.invalidate()
  clearTimeout(timer)
  clearTimeout(msgTimer)
  clearTimeout(resultTimer)
  window.removeEventListener('keydown', shortcut)
  window.removeEventListener('resize', updateNavSlide)
  system.removeEventListener('change', themeChanged)
  systemMotion.removeEventListener('change', motionChanged)
  document.removeEventListener('visibilitychange', onVisibility)
  navObserver?.disconnect()
})
</script>

<template>
  <div class="shell" :class="{ dark, mac, collapsed, 'reduce-motion': reduceMotion }">
    <aside>
      <div v-if="mac" class="window-grip" aria-hidden="true"></div>
      <nav ref="navEl" aria-label="主导航">
        <i
          class="nav-slide"
          :class="{ ready: navReady }"
          aria-hidden="true"
          :style="navSlideStyle"
        ></i>
        <button
          v-for="(p, i) in pages"
          :key="p"
          :data-page="i"
          :title="p + '  ' + mod + (i === 4 ? ',' : i + 1)"
          :aria-description="i === 1 ? scanStatus : undefined"
          :aria-current="page === i ? 'page' : undefined"
          @click="goPage(i)"
        >
          <component :is="icons[i]" />{{ p }}
          <span v-if="i === 1 && active.length" class="count" aria-hidden="true">{{ active.length }}</span>
        </button>
      </nav>
      <div class="sidebar-command">
        <button
          type="button"
          class="command-open"
          aria-label="命令面板"
          :title="'命令面板  ' + mod + 'K'"
          @click="openPalette()"
        >
          <Command aria-hidden="true" />
          <span>命令面板</span>
          <kbd aria-hidden="true">{{ mod }}K</kbd>
        </button>
      </div>
      <div class="activity" role="status" aria-atomic="true">
        <span v-if="notice">{{ notice }}</span>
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
        <div v-if="!firstRun" class="nav-history">
          <button
            type="button"
            class="icon"
            aria-label="后退"
            :title="'后退  ' + (mac ? '⌘[' : 'Alt+←')"
            :disabled="!canGoBack"
            @click="goBack()"
          >
            <ChevronLeft aria-hidden="true" />
          </button>
          <button
            type="button"
            class="icon"
            aria-label="前进"
            :title="'前进  ' + (mac ? '⌘]' : 'Alt+→')"
            :disabled="!canGoForward"
            @click="goForward()"
          >
            <ChevronRight aria-hidden="true" />
          </button>
        </div>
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
            @update:model-value="setFilter('agent', $event)"
          />
          <SelectFilter
            class="modelselect"
            label="筛选模型"
            list-label="模型"
            :options="modelOptions"
            :model-value="filters.model"
            @update:model-value="setFilter('model', $event)"
          />
        </template>
        <div
          v-if="status && (!firstRun || showScan)"
          class="scan-capsule"
          :class="{ busy: showScan, partial: partialScan, done: !partialScan && scanResult === 'complete' }"
        >
          <button
            v-if="partialScan"
            type="button"
            class="scan-issue"
            :title="scanIssueTitle"
            :aria-label="scanIssueTitle"
            @click="goPage(1)"
          >
            <AlertTriangle aria-hidden="true" /><span>扫描未完成</span>
          </button>
          <div
            class="scan-status"
            :class="{ updated: !!updatedAt, today: updatedToday }"
            :title="scanMessage ? (scanResult === 'cancelled' ? '已停止扫描，已提交的记录将保留' : scanMessage) : scanStatus"
          >
            <RefreshCw v-if="showScan" class="spin" aria-hidden="true" />
            <Check v-else-if="scanResult === 'complete' && !partialScan" aria-hidden="true" />
            <i v-else-if="!partialScan" class="dot" aria-hidden="true"></i>
            <span role="status" aria-atomic="true" class="scan-message">{{ scanMessage }}</span>
            <template v-if="!scanMessage">
              <time v-if="updatedAt" :datetime="updatedIso">
                <span class="updated-prefix">已更新 </span>{{ updatedAt }}
              </time>
              <span v-else>尚未更新</span>
            </template>
          </div>
          <button
            v-if="enabled || showScan"
            type="button"
            class="icon scan-refresh"
            :aria-label="showScan ? '停止扫描' : '重新扫描'"
            :title="showScan ? '停止扫描，已提交的记录将保留' : '重新扫描  ' + mod + 'R\n' + scanStatus"
            @click="showScan ? cancelScan() : scan()"
          >
            <Square v-if="showScan" aria-hidden="true" />
            <RefreshCw v-else aria-hidden="true" />
          </button>
        </div>
      </header>
      <div v-if="invalidRange" role="alert" class="alert">
        <AlertTriangle />请选择有效的日期范围，开始日不能晚于结束日。
      </div>
      <div v-else-if="warning || queryError" role="alert" class="alert error">
        <AlertTriangle />{{ warning || queryError }}
        <button v-if="!warning" class="link" @click="refresh(true)">重试</button>
        <button v-else class="icon" aria-label="关闭提示" @click="warning = ''"><X /></button>
      </div>
      <div v-if="hasFilters && filters.project" class="chips">
        <button
          type="button"
          :title="projectPathTitle(filters.project === '~' ? null : filters.project)"
          :aria-label="'移除项目筛选：' + projectDisplayName(filters.project === '~' ? null : filters.project)"
          @click="clear('project')"
        >
          <span class="truncate">项目 · {{ projectDisplayName(filters.project === '~' ? null : filters.project) }}</span>
          <X aria-hidden="true" />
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
          <SetupSteps phase="choose" />
          <button class="primary" @click="goPage(1)">配置第一个来源 <ChevronRight /></button>
        </div>
        <div v-else-if="page === 0 && loading" class="blank" role="status">正在读取用量…</div>
        <div v-else-if="page === 2 && loading" class="blank" role="status">正在读取历史统计…</div>
        <div v-if="page === 3 && recent?.truncated" class="alert" role="status">
          {{ recent.retained_from }} 之前仅保留汇总
          <button class="link" @click="goPage(0)">返回总览</button>
        </div>
        <SetupSteps v-if="page === 1 && setup" :phase="setup" @overview="goPage(0)" />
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
            :refreshing="refreshing || invalidRange"
            :failed="!!queryError"
            :read-summary="readSummary"
            :loaded-group="loadedGroup"
            :filters="filters"
            :coverage="[summary.coverage, daily.coverage, status?.coverage].includes('partial') ? 'partial' : status?.coverage"
            @drill="drill"
            @drill-model="drillOverviewModel"
            @drill-day="drillDay"
            @update:chart-style="chartStyle = $event"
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
            @drill-month="drillMonth"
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
            :reduce-motion="reduceMotion"
            :system-reduced="systemReduced"
            @motion="reduceMotion = $event"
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
    <CommandPalette ref="palette" :commands="paletteCommands" @closed="paletteOpen = false" @select="executePaletteCommand" />
  </div>
</template>
