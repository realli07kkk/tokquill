<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import {
  ChartNoAxesColumn,
  Blocks,
  History,
  Settings2,
  Moon,
  Sun,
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
import {
  day,
  number,
  time,
  project,
  type Backend,
  type Status,
  type Summary,
  type Page,
  type Bucket,
} from './data'
import Overview from './Overview.vue'
import Segments from './Segments.vue'
import Manage from './Manage.vue'
import HistoryTable from './HistoryTable.vue'
import AgentFilter from './AgentFilter.vue'
import appIcon from '../../build/icon.svg'
import './style.css'

const props = defineProps<{ api: Backend }>()
const pages = ['总览', 'Agent', '历史', '设置']
const icons = [ChartNoAxesColumn, Blocks, History, Settings2]
const ranges = [
  { value: 1, label: '今日' },
  { value: 7, label: '近 7 天' },
  { value: 30, label: '近 30 天' },
  { value: 0, label: '自定义' },
]
const mac = /Mac/.test(navigator.platform)
const mod = mac ? '⌘' : 'Ctrl+'
const content = ref<HTMLElement>()
const page = ref(0),
  mode = ref(localStorage.getItem('theme') ?? 'auto')
const system = matchMedia('(prefers-color-scheme: dark)')
const prefersDark = ref(system.matches)
function themeChanged() {
  prefersDark.value = system.matches
}
const dark = computed(() => mode.value === 'dark' || (mode.value === 'auto' && prefersDark.value))
watch(mode, (x) => localStorage.setItem('theme', x))
const status = ref<Status>(),
  summary = ref<Summary>(),
  daily = ref<Summary>(),
  recent = ref<Page>()
const committed = ref('0')
const loading = ref(true),
  scanning = ref(false),
  showScan = ref(false),
  warning = ref(''),
  notice = ref('')
const group = ref('agent'),
  names: Record<string, string> = { agent: 'Agent', model: '模型', project: '项目' }
const filters = ref({ agent: '', project: '', model: '' })
const start = ref(day()),
  end = ref(day()),
  span = ref(1)
const hasFilters = computed(() => page.value === 0 || page.value === 2)
const invalidRange = computed(
  () => hasFilters.value && (!start.value || !end.value || start.value > end.value),
)
const cursor = ref(''),
  previous = ref<string[]>([])
const active = computed(() => status.value?.agents.filter((a) => a.enabled) ?? [])
const last = computed(() =>
  Math.max(0, ...(status.value?.scans.map((r) => Number(r.last_success_ms)) ?? [])),
)
const label = (k: string | null, by: string) =>
  by === 'agent'
    ? (status.value?.agents.find((a) => a.agent_id === k)?.name ?? k)
    : by === 'project'
      ? project(k)
      : k || '未知模型'
const loadedGroup = ref(group.value)
const trendStart = computed(() => (span.value === 1 ? day(-6, end.value) : start.value))
const enabled = computed(() => active.value.some((a) => a.authorized))
const scanStatus = computed(() => {
  if (!status.value) return ''
  const state = last.value ? '上次成功扫描 ' + time(String(last.value)) + ' UTC' : '等待扫描'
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
  scanPending = false,
  timer = 0,
  msgTimer = 0
function flash(msg: string) {
  notice.value = msg
  clearTimeout(msgTimer)
  msgTimer = window.setTimeout(() => (notice.value = ''), 3200)
}
function range(n: number) {
  span.value = n
  if (n) {
    start.value = day(1 - n)
    end.value = day()
  }
}
function resetPage() {
  previous.value = []
  cursor.value = ''
}
function drill(b: Bucket) {
  filters.value = { ...filters.value, [group.value]: b.key ?? '~' }
  page.value = 2
}
function clear(k: string) {
  filters.value = { ...filters.value, [k]: '' }
}
function next() {
  if (!recent.value?.next_cursor) return
  previous.value.push(cursor.value)
  cursor.value = recent.value.next_cursor
}
function back() {
  cursor.value = previous.value.pop() ?? ''
}

async function refresh() {
  const gen = ++generation
  if (invalidRange.value) {
    loading.value = false
    return
  }
  const f = {
    ...filters.value,
    from: start.value,
    to: hasFilters.value ? day(1, end.value) : '',
    group_by: group.value,
    cursor: cursor.value,
    limit: 50,
  }
  try {
    const st = await props.api.call<Status>('status')
    if (gen !== generation) return
    status.value = st
    if (page.value === 0) {
      const [a, b] = await Promise.all([
        props.api.call<Summary>('overview', { filter: f }),
        props.api.call<Summary>('overview', {
          filter: { ...f, from: trendStart.value, group_by: 'day' },
        }),
      ])
      if (gen !== generation) return
      loadedGroup.value = f.group_by
      summary.value = a
      daily.value = b
    } else if (page.value === 2) {
      const p = await props.api.call<Page>('recent', { filter: { ...f, group_by: '' } })
      if (gen !== generation) return
      recent.value = p
    }
    queryError.value = ''
  } catch (err) {
    if (gen === generation) queryError.value = errorText(err)
  } finally {
    if (gen === generation) loading.value = false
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
  try {
    const r = await props.api.call<{ results: { inserted: string }[] }>('rescan', {
      agent_id: id,
      replay,
    })
    if (!auto)
      flash('扫描完成，新增 ' + r.results.reduce((n, x) => n + BigInt(x.inserted), 0n) + ' 条事件')
  } catch (e) {
    const code = (e as { code?: string })?.code
    if (code === 'CANCELLED') flash('已停止扫描，已提交的记录将保留')
    else if (code === 'PARTIAL_SCAN') {
      // 刷新后由覆盖提示和来源行解释缺口，避免自动扫描反复弹出相同错误。
      if (!auto) flash('扫描未全部完成，请查看来源状态')
    } else warning.value = errorText(e)
  } finally {
    clearInterval(poll)
    clearTimeout(delay)
    showScan.value = false
    scanning.value = false
    await refresh()
    if (scanPending) {
      scanPending = false
      void scan()
    }
  }
}
function schedule() {
  clearTimeout(timer)
  timer = window.setTimeout(
    async () => {
      if (span.value > 0 && end.value !== day()) range(span.value)
      if (enabled.value) await scan('', false, true)
      else await refresh()
      schedule()
    },
    Number(status.value?.scan_interval_seconds ?? 30) * 1000,
  )
}
async function changed(id?: string) {
  await refresh()
  schedule()
  if (id) await scan(id)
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
  if (/^[1-4]$/.test(event.key) || event.key === ',') {
    page.value = event.key === ',' ? 3 : Number(event.key) - 1
    document.querySelector<HTMLButtonElement>(`nav button[data-page="${page.value}"]`)?.focus()
  } else if (event.key.toLowerCase() === 'r') {
    if (!event.repeat && enabled.value && !scanning.value) void scan()
  } else return
  event.preventDefault()
}

watch([start, end, filters, page], resetPage)
watch(page, () => content.value?.scrollTo(0, 0))
watch(group, refresh)
watch([page, start, end, span, filters, cursor], () => {
  warning.value = ''
  queryError.value = ''
  loading.value = true
  recent.value = undefined
  summary.value = undefined
  daily.value = undefined
  void refresh()
})
onMounted(async () => {
  window.addEventListener('keydown', shortcut)
  system.addEventListener('change', themeChanged)
  await refresh()
  if (enabled.value) void scan('', false, true)
  schedule()
})
onUnmounted(() => {
  clearTimeout(timer)
  clearTimeout(msgTimer)
  window.removeEventListener('keydown', shortcut)
  system.removeEventListener('change', themeChanged)
})
</script>

<template>
  <div class="shell" :class="{ dark, mac }">
    <aside>
      <div v-if="mac" class="window-grip" aria-hidden="true"></div>
      <nav aria-label="主导航">
        <button
          v-for="(p, i) in pages"
          :key="p"
          :data-page="i"
          :title="p + '  ' + mod + (i === 3 ? ',' : i + 1)"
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
        <button
          class="icon theme"
          :aria-label="dark ? '切换浅色' : '切换深色'"
          :title="dark ? '切换浅色' : '切换深色'"
          @click="mode = dark ? 'light' : 'dark'"
        >
          <Sun v-if="dark" /><Moon v-else />
        </button>
      </div>
    </aside>
    <main>
      <header :class="{ intro: firstRun }">
        <div v-if="!firstRun" class="page-title">
          <h1>{{ pages[page] }}</h1>
          <div v-if="hasFilters && span" class="dates">
            {{ start }}{{ end !== start ? ' – ' + end : '' }} UTC
          </div>
        </div>
        <template v-if="hasFilters && !firstRun">
          <Segments label="统计日期" :items="ranges" :model-value="span" @update:model-value="range" />
          <div v-if="!span" class="dates custom">
            <input type="date" aria-label="开始日" v-model="start" :aria-invalid="invalidRange" />
            至
            <input type="date" aria-label="结束日" v-model="end" :aria-invalid="invalidRange" />
            UTC
          </div>
          <AgentFilter
            :agents="status?.agents ?? []"
            :model-value="filters.agent"
            @update:model-value="filters = { ...filters, agent: $event }"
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
        <button v-if="!warning" class="link" @click="refresh">重试</button>
        <button v-else class="icon" aria-label="关闭提示" @click="warning = ''"><X /></button>
      </div>
      <div v-else-if="status?.coverage === 'partial'" class="alert" role="status">
        <AlertTriangle />部分来源尚未完成扫描，统计可能不完整
        <button v-if="page !== 1" class="link" @click="page = 1">查看来源</button>
      </div>
      <div v-if="hasFilters && (filters.model || filters.project)" class="chips">
        <template v-for="k in ['model', 'project'] as const" :key="k">
          <button v-if="filters[k]" :title="'移除' + names[k] + '筛选'" @click="clear(k)">
            <span class="truncate">{{ names[k] }} · {{ label(filters[k] === '~' ? null : filters[k], k) }}</span>
            <X />
          </button>
        </template>
      </div>
      <section
        ref="content"
        class="content"
        :class="{ history: page === 2 }"
        :aria-label="pages[page]"
        :aria-busy="loading"
        @contextmenu="selectCell"
      >
        <template v-if="page === 0">
          <div v-if="firstRun" class="welcome">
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
          <div v-else-if="loading" class="blank" role="status">正在读取用量…</div>
          <Overview
            v-else-if="summary && daily"
            v-model:group="group"
            :summary="summary"
            :daily="daily.groups"
            :start="trendStart"
            :end="end"
            :today="span === 1"
            :names="names"
            :label="label"
            :pending="loadedGroup !== group"
            :failed="!!queryError"
            @drill="drill"
          />
        </template>
        <template v-else-if="page === 2">
          <div v-if="recent?.truncated" class="alert" role="status">
            {{ recent.retained_from }} 之前仅保留汇总
            <button class="link" @click="page = 0">返回总览</button>
          </div>
          <HistoryTable
            v-if="recent?.rows.length"
            :key="cursor"
            :rows="recent.rows"
            :agents="status?.agents ?? []"
          />
          <div v-else-if="loading" class="blank" role="status">正在读取明细…</div>
          <div v-else-if="!invalidRange && !queryError" class="blank">所选范围没有留存明细</div>
          <div class="pagination">
            <span class="grow">仅保留最近 30 个 UTC 日期的明细</span>
            <span v-if="recent">本页 {{ recent.rows.length }} 条</span>
            <button @click="back" :disabled="!previous.length || loading">
              <ChevronLeft />上一页
            </button>
            <span>第 {{ previous.length + 1 }} 页</span>
            <button @click="next" :disabled="!recent?.next_cursor || loading">
              下一页<ChevronRight />
            </button>
          </div>
        </template>
        <Manage
          v-else-if="status"
          :key="page"
          :api="api"
          :status="status"
          :settings="page === 3"
          :mode="mode"
          :busy="scanning"
          @theme="mode = $event"
          @changed="changed"
          @scan="scan"
          @error="warning = errorText($event)"
          @flash="flash"
        />
      </section>
    </main>
  </div>
</template>
