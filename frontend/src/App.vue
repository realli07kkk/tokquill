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
  Square,
  X,
  AlertTriangle,
  Feather,
  ArrowUpRight,
  ArrowDownLeft,
  Database,
  Layers3,
  ChartColumn,
  ChevronDown,
} from '@lucide/vue'
import {
  day,
  number,
  note,
  value,
  time,
  ratio,
  project,
  series,
  type Backend,
  type Status,
  type Summary,
  type Page,
  type Bucket,
} from './data'
import Segments from './Segments.vue'
import Manage from './Manage.vue'
import HistoryTable from './HistoryTable.vue'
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
const mod = /Mac/.test(navigator.platform) ? '⌘' : 'Ctrl+'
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
const groups = computed(() =>
  [...(summary.value?.groups ?? [])].sort((a, b) =>
    Number(BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')),
  ),
)
const metrics = [
  { id: 'input_total', title: '输入合计', icon: ArrowDownLeft },
  { id: 'output', title: '输出', icon: ArrowUpRight },
  { id: 'cache_read', title: '缓存读取', icon: Layers3 },
  { id: 'cache_write', title: '缓存写入', icon: Database },
]
const trendStart = computed(() => (span.value === 1 ? day(-6, end.value) : start.value))
const bars = computed(() => series(daily.value?.groups ?? [], trendStart.value, end.value))
const peak = computed(() =>
  bars.value
    .reduce((m, b) => {
      const x = BigInt(value(b.bucket) ?? '0')
      return m > x ? m : x
    }, 0n)
    .toString(),
)
const enabled = computed(() => active.value.some((a) => a.authorized))
const empty = computed(() => summary.value?.event_count === '0')
const firstRun = computed(
  () =>
    page.value === 0 &&
    span.value === 1 &&
    empty.value &&
    !active.value.length &&
    !daily.value?.groups.length &&
    !status.value?.scans.length &&
    !filters.value.agent && !filters.value.project && !filters.value.model,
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
    if ((e as { code?: string })?.code === 'CANCELLED') flash('已停止扫描，已提交的记录将保留')
    else warning.value = errorText(e)
  } finally {
    clearInterval(poll)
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
function shortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || document.querySelector('dialog[open]')) return
  const target = event.target
  if (
    target instanceof HTMLElement &&
    target.matches('input:not([type=radio]), select, textarea, [contenteditable]')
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
watch([page, start, end, span, filters, group, cursor], () => {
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
  <div class="shell" :class="{ dark }">
    <aside>
      <div class="brand" title="TokQuill"><Feather aria-hidden="true" />TokQuill</div>
      <nav aria-label="主导航">
        <button
          v-for="(p, i) in pages"
          :key="p"
          :data-page="i"
          :title="p + '  ' + mod + (i === 3 ? ',' : i + 1)"
          :aria-current="page === i ? 'page' : undefined"
          @click="page = i"
        >
          <component :is="icons[i]" />{{ p }}
        </button>
      </nav>
      <button
        class="icon theme"
        :aria-label="dark ? '切换浅色' : '切换深色'"
        :title="dark ? '切换浅色' : '切换深色'"
        @click="mode = dark ? 'light' : 'dark'"
      >
        <Sun v-if="dark" /><Moon v-else />
      </button>
      <div class="local" :title="status && 'TokQuill v' + status.version">
        <ShieldCheck />仅限本机
      </div>
    </aside>
    <main>
      <header>
        <h1>{{ pages[page] }}</h1>
        <template v-if="hasFilters && !firstRun">
          <Segments label="统计日期" :items="ranges" :model-value="span" @update:model-value="range" />
          <div class="dates" :class="{ custom: !span }">
            <template v-if="!span">
              <input type="date" aria-label="开始日" v-model="start" :aria-invalid="invalidRange" />
              至
              <input type="date" aria-label="结束日" v-model="end" :aria-invalid="invalidRange" />
            </template>
            <template v-else>{{ start }}{{ end !== start ? ' – ' + end : '' }}</template>
            UTC
          </div>
          <label class="agentselect">
            <select aria-label="筛选 Agent" v-model="filters.agent" @change="filters = { ...filters }">
              <option value="">全部 Agent</option>
              <option v-for="a in status?.agents" :key="a.agent_id" :value="a.agent_id">
                {{ a.name }}
              </option>
            </select>
            <ChevronDown />
          </label>
        </template>
        <button v-if="scanning" class="action" @click="cancelScan">
          <Square />停止扫描
        </button>
        <button
          v-else-if="enabled"
          class="action"
          :title="'重新扫描  ' + mod + 'R'"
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
      <div v-else-if="status?.coverage === 'partial' && !scanning" class="alert" role="status">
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
      <section ref="content" class="content" :aria-label="pages[page]" :aria-busy="loading">
        <template v-if="page === 0">
          <div v-if="firstRun" class="welcome card">
            <div class="art">
              <div class="gridpaper"></div>
              <Feather />
              <div class="artbars">
                <b v-for="h in [20, 35, 26, 48, 65, 46, 88]" :key="h" :style="{ height: h + 'px' }"></b>
              </div>
            </div>
            <h2>从一个本地目录开始</h2>
            <p>
              选择 Codex、Claude Code 的会话目录，或导入可信插件。<br />只保存用量和必要元数据，原始日志留在原处。
            </p>
            <button class="primary" @click="page = 1">添加 Agent <ChevronRight /></button>
          </div>
          <div v-else-if="loading" class="card blank" role="status">正在读取用量…</div>
          <template v-else-if="summary">
            <div class="card hero">
              <div class="total">
                <div class="eyebrow">
                  <span class="tile"><ChartColumn /></span> 总 Token
                </div>
                <div class="figure" :title="number(value(summary))">{{ number(value(summary)) }}</div>
                <span v-if="note(summary)" class="quality">{{ note(summary) }}</span>
                <p>{{ number(summary.event_count) }} 条用量事件</p>
              </div>
              <div class="chart">
                <div class="charthead">
                  <strong>{{ span === 1 ? '近 7 天' : '每日用量' }}</strong><span class="legend"
                    ><i></i>输入合计<i></i>输出</span
                  >
                </div>
                <div class="bars">
                  <div v-for="({ date, bucket }, i) in bars" :key="date" class="slot" tabindex="0">
                    <div
                      class="bar"
                      :class="{
                        missing: value(bucket) == null,
                        partial: bucket?.metrics.total.quality === 'Partial',
                      }"
                      :style="{ height: ratio(value(bucket), peak) + '%' }"
                    >
                      <b
                        :style="{
                          height:
                            bucket?.metrics.total.quality === 'Complete'
                              ? ratio(value(bucket, 'output'), value(bucket)) + '%'
                              : '0',
                        }"
                      ></b>
                    </div>
                    <small v-if="i % Math.max(1, Math.ceil(bars.length / 7)) === 0">{{
                      date.slice(5).replace('-', '/')
                    }}</small>
                    <div class="tip" :class="{ end: i >= bars.length / 2 }">
                      {{ date }}<br />总量　{{ number(value(bucket)) }}<br />输入　{{
                        number(value(bucket, 'input_total'))
                      }}<br />输出　{{ number(value(bucket, 'output')) }}<br />{{ note(bucket) }}
                    </div>
                  </div>
                </div>
              </div>
            </div>
            <div class="metrics">
              <div v-for="m in metrics" :key="m.id" class="card metric">
                <span><component :is="m.icon" />{{ m.title }}</span>
                <strong :title="number(value(summary, m.id))">{{ number(value(summary, m.id)) }}</strong>
                <small v-if="note(summary, m.id)" class="quality">{{ note(summary, m.id) }}</small>
              </div>
            </div>
            <div class="card">
              <div class="sectionhead">
                <h2>用量分布</h2>
                <div class="seg">
                  <button
                    v-for="(v, k) in names"
                    :key="k"
                    :class="{ selected: group === k }"
                    @click="group = String(k)"
                  >
                    {{ v }}
                  </button>
                </div>
              </div>
              <div class="blank" v-if="empty">
                {{ enabled ? '所选日期和筛选条件下没有事件' : '没有匹配的历史用量' }}
              </div>
              <table v-else class="breakdown">
                <thead>
                  <tr>
                    <th>{{ names[group] }}</th>
                    <th>事件数</th>
                    <th>输入合计</th>
                    <th>输出</th>
                    <th>总 Token</th>
                    <th>已知总量占比</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="b in groups" :key="b.key ?? 'unknown'" @click="drill(b)">
                    <td>
                      <button class="link truncate" :title="b.key ?? ''">
                        {{ label(b.key, group) }}<ChevronRight />
                      </button>
                    </td>
                    <td>{{ number(b.event_count) }}</td>
                    <td v-for="m in ['input_total', 'output', 'total']" :key="m">
                      {{ number(value(b, m)) }}<small class="quality">{{ note(b, m) }}</small>
                    </td>
                    <td>
                      <div class="share">
                        <div><b :style="{ width: ratio(value(b), value(summary)) + '%' }"></b></div>
                        {{
                          value(b) == null || !Number(value(summary))
                            ? '—'
                            : ratio(value(b), value(summary)).toFixed(1) + '%'
                        }}
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p class="footnote">输入合计包含缓存读取与写入。— 表示未知，已知小计只包含可确认的事件。</p>
          </template>
        </template>
        <template v-else-if="page === 2">
          <div class="card">
            <div class="sectionhead">
              <h2>用量明细</h2>
              <span class="muted small">保留最近 30 个 UTC 日期</span>
            </div>
            <div v-if="recent?.truncated" class="alert">
              {{ recent.retained_from }} 之前仅保留汇总<button class="link" @click="page = 0">
                返回总览
              </button>
            </div>
            <HistoryTable
              v-if="recent?.rows.length"
              :key="cursor"
              :rows="recent.rows"
              :agents="status?.agents ?? []"
            />
            <div v-else class="blank">{{ loading ? '读取中…' : '所选范围没有留存明细' }}</div>
            <div class="pagination">
              <button @click="back" :disabled="!previous.length || loading">上一页</button>第
              {{ previous.length + 1 }} 页<button
                @click="next"
                :disabled="!recent?.next_cursor || loading"
              >
                下一页
              </button>
            </div>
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
      <div class="statusbar">
        <span role="status">
          <template v-if="scanning">
            <RefreshCw class="spin" />扫描中，已新增 {{ number(committed) }} 条
          </template>
          <template v-else-if="notice">{{ notice }}</template>
          <template v-else-if="last">上次成功扫描　{{ time(String(last)) }} UTC</template>
          <template v-else-if="status">{{ enabled ? '等待扫描' : '尚未启用来源' }}</template>
        </span>
        <span v-if="active.length">{{ active.length }} 个来源已启用</span>
      </div>
    </main>
  </div>
</template>
