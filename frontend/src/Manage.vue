<script setup lang="ts">
import { ref, shallowRef, onActivated, onDeactivated, onUnmounted, computed, watch, nextTick } from 'vue'
import {
  Activity, Blocks, Check, ChevronDown, Ellipsis, FolderOpen, HardDrive, PackageOpen, Plus, Puzzle,
  RefreshCw, ShieldCheck, SlidersHorizontal, Trash2, X,
} from '@lucide/vue'
import Segments from './Segments.vue'
import UsageChart from './UsageChart.vue'
import { CHART_STYLES, previewChartSample, type ChartStyle } from './chart'
import { agentIssueMessage, issueMessage } from './issues'
import { BUILTIN_AGENT_ICONS, type AgentIconMeta } from './agentIcons'
import {
  time,
  size,
  number,
  type Backend,
  type Agent,
  type Plugin,
  type Status,
  type Settings,
} from './data'
const themes = [
  { value: 'auto', label: '跟随系统' },
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
]
const chartStyleItems = CHART_STYLES.map(({ value, label }) => ({ value, label }))
const resultLabels: Record<string, string> = {
  success: '成功',
  running: '扫描中',
  failed: '失败',
  partial: '部分成功',
  interrupted: '已中断',
  cancelled: '已取消',
}
const props = defineProps<{
  api: Backend
  status: Status
  settings: boolean
  busy: boolean
  mode: string
  reduceMotion: boolean
  systemReduced: boolean
  chartStyle: ChartStyle
}>()
const emit = defineEmits<{
  theme: [v: string]
  motion: [v: boolean]
  'chart-style': [v: ChartStyle]
  changed: [id?: string, reloadProjects?: boolean]
  scan: [id: string, replay: boolean]
  error: [e: unknown]
  flash: [msg: string]
}>()
const activeChartDesc = computed(
  () => CHART_STYLES.find((item) => item.value === props.chartStyle)?.desc ?? '',
)
const previewGranularity = ref<'hour' | 'day'>('hour')
const previewData = computed(() => previewChartSample(previewGranularity.value))
const settings = shallowRef<Settings>(),
  dialog = ref<HTMLDialogElement>(),
  plugin = shallowRef<Plugin>(),
  selected = shallowRef<Agent>(),
  paths = ref<string[]>([])
const shared = ref(false)
const directoryError = ref('')
const selectedDefault = computed(() =>
  selected.value && settings.value?.default_dirs[selected.value.agent_id],
)
function directories(a: Agent) {
  const saved = settings.value?.config.agents[a.agent_id]?.roots ?? []
  if (saved.length) return saved.map((root) => root.path)
  const fallback = settings.value?.default_dirs[a.agent_id]
  return fallback ? [fallback] : []
}
// 在目录分隔符后提供换行机会，不向展示或复制的路径插入额外字符。
const pathParts = (dir: string) => dir.match(/[^/\\]*[/\\]|[^/\\]+$/g) ?? [dir]
const pad2 = (n: number) => (n < 10 ? '0' + n : String(n))
type CustomBadge = { letter: string; shape: string; style: Record<string, string> }
// 自定义插件使用按标识生成独立色相的本地字母徽章。
function customBadge(a: Agent): CustomBadge {
  const first = Array.from((a.name || a.agent_id).trim())[0] ?? '?'
  const letter = /[a-z]/i.test(first) ? first.toUpperCase() : first
  let hash = 0
  for (const ch of a.agent_id) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0
  const hue = hash % 360
  return {
    letter,
    shape: String(hash % 6),
    style: {
      '--avatar-a': `hsl(${hue} 62% 30%)`,
      '--avatar-b': `hsl(${(hue + 26) % 360} 70% 48%)`,
    },
  }
}
const customBadgesByAgent = computed(() => {
  const map = new Map<string, CustomBadge>()
  for (const a of props.status.agents) {
    if (!BUILTIN_AGENT_ICONS[a.agent_id]) map.set(a.agent_id, customBadge(a))
  }
  return map
})
const iconOf = (a: Agent): AgentIconMeta | undefined => BUILTIN_AGENT_ICONS[a.agent_id]
const customBadgeOf = (a: Agent) => customBadgesByAgent.value.get(a.agent_id) ?? customBadge(a)
function relativeTime(ms: number, refMs: number) {
  const diff = Math.max(0, refMs - ms)
  const sec = Math.floor(diff / 1000)
  if (sec < 60) return '刚刚'
  const min = Math.floor(sec / 60)
  if (min < 60) return min + ' 分钟前'
  const hour = Math.floor(min / 60)
  if (hour < 24) return hour + ' 小时前'
  const days = Math.floor(hour / 24)
  if (days < 7) return days + ' 天前'
  const d = new Date(ms)
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}
function exactTime(ms: number) {
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
}
const now = ref(Date.now())
let clock = 0
function startClock() {
  stopClock()
  now.value = Date.now()
  clock = window.setInterval(() => { now.value = Date.now() }, 30000)
}
function stopClock() {
  if (clock) {
    window.clearInterval(clock)
    clock = 0
  }
}
function issueText(a: Agent) {
  if (!a.issue) return ''
  return agentIssueMessage(a.agent_id, a.issue) || '扫描出现异常，详情见设置中的授权与扫描诊断。'
}
function scanIssueText(agentId: string, s: Status['scans'][number]) {
  if (s.issue) return agentIssueMessage(agentId, s.issue) || '未知异常'
  return resultLabels[s.result] || '未知状态'
}
function restoreDefault() {
  if (!selectedDefault.value) return
  paths.value = [selectedDefault.value]
  shared.value = false
  directoryError.value = ''
}
const step = ref(''),
  path = ref(''),
  saving = ref(false),
  seconds = ref(Number(props.status.scan_interval_seconds)),
  digest = ref(props.status.digest)
watch(
  () => props.status.digest,
  (next) => {
    digest.value = next
  },
)
watch(
  () => props.status.scan_interval_seconds,
  (next, prev) => {
    if (seconds.value === Number(prev)) {
      seconds.value = Number(next)
    }
  },
)
const validInterval = computed(
  () => Number.isInteger(seconds.value) && seconds.value >= 5 && seconds.value <= 3600,
)
const canSave = computed(
  () => !saving.value && validInterval.value && seconds.value !== Number(props.status.scan_interval_seconds),
)
const intervalSaved = ref(false)
let savedTimer = 0
function clearSaved() {
  clearTimeout(savedTimer)
  intervalSaved.value = false
}
watch(seconds, clearSaved)
const sections = computed(() =>
  ['builtin', 'custom'].map((kind) => ({
    kind,
    items: props.status.agents.filter((a) => a.origin === kind),
  })),
)
const titles: Record<string, string> = {
  trust: '信任本地插件',
  enable: '授权会话目录',
  revoke: '撤销插件信任',
  rescan: '重建扫描进度',
}
const confirmLabels: Record<string, string> = {
  trust: '确认信任',
  enable: '授权并启用',
  revoke: '撤销信任',
  rescan: '重建进度',
}
const scansByAgent = computed(() => {
  const map = new Map<string, Status['scans']>()
  for (const r of props.status.scans) {
    let list = map.get(r.agent_id)
    if (!list) {
      list = []
      map.set(r.agent_id, list)
    }
    list.push(r)
  }
  return map
})
const latestByAgent = computed(() => {
  const map = new Map<string, { text: string; exact: string; iso: string }>()
  for (const [id, list] of scansByAgent.value) {
    let peak = 0
    for (const r of list) {
      const ms = Number(r.last_success_ms)
      if (ms > peak) peak = ms
    }
    if (peak > 0) {
      map.set(id, {
        text: relativeTime(peak, now.value),
        exact: exactTime(peak),
        iso: new Date(peak).toISOString(),
      })
    }
  }
  return map
})
const latestOf = (a: Agent) => latestByAgent.value.get(a.agent_id)
const dirsByAgent = computed(() => {
  const map = new Map<string, { raw: string; parts: string[] }[]>()
  if (!settings.value) return map
  for (const a of props.status.agents) {
    const dirs = directories(a)
    map.set(
      a.agent_id,
      dirs.map((raw) => ({ raw, parts: pathParts(raw) })),
    )
  }
  return map
})
const expandedPaths = ref<Record<string, boolean>>({})
const pathsFor = (a: Agent) => dirsByAgent.value.get(a.agent_id) ?? []
// 已启用来源默认只展示首个完整路径，其余目录可展开；未授权前始终展示全部路径。
function pathsCollapsible(a: Agent) {
  return a.enabled && a.authorized && pathsFor(a).length > 1
}
function visiblePaths(a: Agent) {
  const dirs = pathsFor(a)
  if (pathsCollapsible(a) && !expandedPaths.value[a.agent_id]) return dirs.slice(0, 1)
  return dirs
}
function togglePaths(id: string) {
  expandedPaths.value = { ...expandedPaths.value, [id]: !expandedPaths.value[id] }
}
const menuFor = ref('')
const moreButtons = new Map<string, HTMLButtonElement>()
function domId(prefix: string, id: string) {
  return prefix + '-' + id.replace(/[^a-zA-Z0-9_-]/g, '-')
}
function setMoreButton(id: string, el: unknown) {
  if (el instanceof HTMLButtonElement) moreButtons.set(id, el)
  else moreButtons.delete(id)
}
function hasMore(a: Agent, kind: string) {
  return a.enabled || (kind === 'custom' && a.trusted)
}
function menuItems(id: string) {
  const menu = document.getElementById(domId('source-more', id))
  return menu ? Array.from(menu.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')) : []
}
function openMenu(id: string, index = 0) {
  menuFor.value = id
  void nextTick(() => {
    const items = menuItems(id)
    const target = index < 0 ? items[items.length - 1] : (items[index] ?? items[0])
    target?.focus()
  })
}
function closeMenu(refocus = false) {
  const id = menuFor.value
  if (!id) return
  menuFor.value = ''
  if (refocus) void nextTick(() => moreButtons.get(id)?.focus())
}
function toggleMenu(id: string) {
  if (menuFor.value === id) closeMenu()
  else openMenu(id)
}
function runMenu(action: () => void | Promise<void>) {
  closeMenu()
  void action()
}
function menuKeydown(event: KeyboardEvent, id: string) {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeMenu(true)
    return
  }
  if (event.key === 'Tab') {
    closeMenu()
    return
  }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  const items = menuItems(id)
  if (!items.length) return
  event.preventDefault()
  const current = items.indexOf(document.activeElement as HTMLButtonElement)
  let next = current
  if (event.key === 'ArrowDown') next = current < 0 ? 0 : (current + 1) % items.length
  else if (event.key === 'ArrowUp') next = current < 0 ? items.length - 1 : (current - 1 + items.length) % items.length
  else if (event.key === 'Home') next = 0
  else next = items.length - 1
  items[next]?.focus()
}
function onMenuOutside(event: Event) {
  if (event.target instanceof Element && event.target.closest('.more')) return
  closeMenu()
}
function onMenuEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape' || !menuFor.value) return
  event.preventDefault()
  event.stopPropagation()
  closeMenu(true)
}
function attachMenuListeners() {
  document.addEventListener('pointerdown', onMenuOutside, true)
  document.addEventListener('click', onMenuOutside, true)
  document.addEventListener('keydown', onMenuEscape, true)
}
function detachMenuListeners() {
  document.removeEventListener('pointerdown', onMenuOutside, true)
  document.removeEventListener('click', onMenuOutside, true)
  document.removeEventListener('keydown', onMenuEscape, true)
}
watch(menuFor, (id) => {
  if (id) attachMenuListeners()
  else detachMenuListeners()
})
async function load() {
  try {
    settings.value = await props.api.call('settings')
    return true
  } catch (e) {
    emit('error', e)
  }
}
onActivated(() => {
  startClock()
  if (!settings.value || settings.value.config.digest !== props.status.digest) {
    void load()
  }
})
onDeactivated(() => {
  clearSaved()
  stopClock()
  closeMenu()
  detachMenuListeners()
  if (dialog.value?.open) dialog.value.close()
})
onUnmounted(() => {
  clearSaved()
  stopClock()
  closeMenu()
  detachMenuListeners()
})
async function choose(index = paths.value.length) {
  try {
    const p = await props.api.pick()
    if (!p || p === paths.value[index]) return
    if (paths.value.includes(p)) {
      directoryError.value = '该目录已在列表中。'
      return
    }
    paths.value[index] = p
    directoryError.value = ''
  } catch {
    directoryError.value = '无法打开目录选择器，请重试。'
  }
}

// 只授权此刻展示的目录。旧配置或插件已变更时，由宿主拒绝本次请求。
function start(a: Agent) {
  if (saving.value || props.busy || !settings.value) return
  selected.value = a
  paths.value = directories(a)
  shared.value = false
  directoryError.value = ''
  step.value = 'enable'
  if (paths.value.length) void apply('enable', a.agent_id)
}
async function open(op: string, a?: Agent) {
  shared.value = false
  selected.value = a
  step.value = op
  try {
    if (op === 'trust') {
      path.value = await props.api.pick()
      if (!path.value) return
      plugin.value = await props.api.call<Plugin>('inspect', { path: path.value })
    }
    if (op === 'enable' && a) {
      if (!(await load())) return
      paths.value = directories(a)
      directoryError.value = ''
    }
    dialog.value?.showModal()
  } catch (e) {
    emit('error', e)
  }
}
async function apply(op: string, id = selected.value?.agent_id ?? '') {
  if (op === 'rescan') {
    dialog.value?.close()
    emit('scan', id, true)
    return
  }
  if (saving.value || (op === 'enable' && !settings.value)) return
  saving.value = true
  try {
    await props.api.call(op, {
      agent_id: id,
      roots: op === 'enable' ? paths.value : null,
      digest:
        op === 'interval'
          ? digest.value
          : op === 'enable'
            ? settings.value?.config.digest
            : props.status.digest,
      allow_shared_root: op === 'enable' && shared.value,
      interval: op === 'interval' ? seconds.value : 0,
      path: op === 'trust' ? path.value : '',
      fingerprint: op === 'trust'
        ? plugin.value!.fingerprint
        : op === 'enable' ? (settings.value?.fingerprints[id] ?? '') : '',
    })
    dialog.value?.close()
    const messages: Record<string, string> = {
      trust: '已信任插件，请单独授权目录',
      revoke: '已撤销插件信任',
      disable: '已停用来源，历史用量仍保留',
    }
    if (op === 'interval') {
      const st = await props.api.call<Status>('status')
      digest.value = st.digest
      if (Number(st.scan_interval_seconds) === seconds.value) {
        clearSaved()
        intervalSaved.value = true
        savedTimer = window.setTimeout(clearSaved, 1800)
      }
    } else {
      emit('flash', messages[op] ?? '已保存授权目录')
    }
    await load()
    emit('changed', op === 'enable' ? id : undefined, op !== 'interval')
  } catch (e) {
    const code = (e as { code?: string })?.code
    if (op === 'enable' && (code === 'SOURCE_DENIED' || code === 'ROOT_OVERLAP')) {
      directoryError.value = issueMessage(code) || '无法保存授权目录，请重试。'
      if (dialog.value && !dialog.value.open) dialog.value.showModal()
    } else {
      dialog.value?.close()
      if (code === 'CONFIG_CHANGED' || code === 'UNTRUSTED_PLUGIN') {
        await load()
        emit('changed')
      }
      emit('error', e)
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="manage-page">
    <div v-if="!props.settings" class="manage">
    <section v-for="section in sections" :key="section.kind" class="card">
      <div class="group-head">
        <h2 v-if="section.kind === 'builtin'"><Blocks />内置 Agent</h2>
        <h2 v-else><Puzzle />自定义插件</h2>
        <button v-if="section.kind === 'custom'" :disabled="saving" @click="open('trust')">
          <PackageOpen />导入本地插件
        </button>
        <span v-else class="muted small">实验性适配 · “授权并采集”一次确认下方所示目录并立即扫描，原始文件只读</span>
      </div>
      <div v-for="a in section.items" :key="a.agent_id" class="source" role="group" :aria-label="a.name">
        <div class="identity source-identity">
          <span
            v-if="iconOf(a)"
            class="avatar brand"
            :data-agent="a.agent_id"
            aria-hidden="true"
          >
            <img
              class="avatar-mark"
              :class="{ adaptive: iconOf(a)?.adaptive }"
              :src="iconOf(a)?.src"
              alt=""
              draggable="false"
            />
          </span>
          <span
            v-else
            class="avatar"
            data-tone="custom"
            :data-shape="customBadgeOf(a).shape"
            :style="customBadgeOf(a).style"
            aria-hidden="true"
          >{{ customBadgeOf(a).letter }}</span>
          <div class="identity-text">
            <strong class="selectable">{{ a.name }}</strong>
            <p v-if="section.kind === 'custom'" class="selectable">{{ a.agent_id }} · v{{ a.version }}</p>
          </div>
        </div>
        <div class="details grow">
          <div class="state">
            <span
              class="badge"
              :class="{
                active: a.trusted && a.enabled && a.authorized && !a.issue,
                pending: !a.trusted || (a.enabled && !a.authorized) || a.issue,
              }"
            >
              {{ !a.trusted ? '未信任' : !a.enabled ? '已停用' : a.authorized ? '已启用' : '待授权' }}
            </span>
            <span v-if="a.roots !== '0'" class="muted small">{{ a.roots }} 个目录</span>
            <span v-else-if="settings?.default_dirs[a.agent_id]" class="muted small">默认目录</span>
            <time
              v-if="latestOf(a)"
              class="last-success"
              :datetime="latestOf(a)?.iso"
              :title="'上次成功：' + (latestOf(a)?.exact ?? '')"
            >上次成功 {{ latestOf(a)?.text }}</time>
          </div>
          <template v-if="settings">
            <div
              v-if="pathsFor(a).length"
              :id="domId('source-paths', a.agent_id)"
              class="paths"
              :class="{ compact: pathsCollapsible(a) }"
            >
              <code class="root" v-for="dir in visiblePaths(a)" :key="dir.raw">
                <template v-for="(part, i) in dir.parts" :key="i">{{ part }}<wbr /></template>
              </code>
              <button
                v-if="pathsCollapsible(a)"
                type="button"
                class="link path-toggle"
                :aria-expanded="!!expandedPaths[a.agent_id]"
                :aria-controls="domId('source-paths', a.agent_id)"
                @click="togglePaths(a.agent_id)"
              >
                <ChevronDown :class="{ flipped: !expandedPaths[a.agent_id] }" />
                {{ expandedPaths[a.agent_id] ? '收起目录' : '展开其余 ' + (pathsFor(a).length - 1) + ' 个目录' }}
              </button>
            </div>
            <p v-if="a.trusted && !pathsFor(a).length">默认目录不可用，请手动选择。</p>
          </template>
          <p v-if="a.issue" class="issue selectable">{{ issueText(a) }}</p>
        </div>
        <div class="actions">
          <button
            v-if="a.enabled && a.authorized"
            :disabled="busy"
            @click="emit('scan', a.agent_id, false)"
            :title="'扫描 ' + a.name"
            :aria-label="'扫描 ' + a.name"
            class="icon"
          >
            <RefreshCw />
          </button>
          <button v-if="a.trusted" :disabled="saving" @click="open('enable', a)">
            <FolderOpen />{{ a.enabled ? '管理目录' : '修改路径' }}
          </button>
          <button
            v-if="a.trusted && (!a.enabled || !a.authorized) && pathsFor(a).length"
            class="primary"
            :disabled="saving || busy"
            :title="'一键授权并采集 ' + a.name"
            @click="start(a)"
          >授权并采集</button>
          <div v-if="hasMore(a, section.kind)" class="more">
            <button
              :ref="(el) => setMoreButton(a.agent_id, el)"
              type="button"
              class="icon more-trigger"
              aria-haspopup="menu"
              :aria-expanded="menuFor === a.agent_id"
              :aria-controls="menuFor === a.agent_id ? domId('source-more', a.agent_id) : undefined"
              aria-label="更多操作"
              :title="'更多操作：' + a.name"
              :disabled="saving"
              @click="toggleMenu(a.agent_id)"
              @keydown.down.prevent="openMenu(a.agent_id)"
              @keydown.up.prevent="openMenu(a.agent_id, -1)"
            ><Ellipsis /></button>
            <div
              v-if="menuFor === a.agent_id"
              :id="domId('source-more', a.agent_id)"
              class="menu"
              role="menu"
              :aria-label="'更多操作：' + a.name"
              @keydown="menuKeydown($event, a.agent_id)"
            >
              <button
                v-if="a.enabled"
                type="button"
                role="menuitem"
                :disabled="saving"
                @click="runMenu(() => apply('disable', a.agent_id))"
              >停用</button>
              <button
                v-if="section.kind === 'custom' && a.trusted"
                type="button"
                role="menuitem"
                class="danger"
                :disabled="saving"
                @click="runMenu(() => open('revoke', a))"
              >撤销信任</button>
            </div>
          </div>
        </div>
      </div>
      <div v-if="section.kind === 'custom'" class="plugins">
        <p v-if="!section.items.length">尚未导入插件。可选择支持 NDJSON v1 的本地插件目录。</p>
        <p><ShieldCheck />导入时只检查文件。信任并启用后，插件以当前用户权限运行。</p>
        <p class="muted small">“授权并采集”会一次确认下方所示目录并立即扫描；不会修改原始日志。</p>
      </div>
    </section>
  </div>

  <div v-else class="manage">
    <section class="card">
      <div class="group-head"><h2><SlidersHorizontal />偏好设置</h2></div>
      <div class="setting">
        <span class="grow">外观</span>
        <Segments
          label="应用主题"
          :items="themes"
          :model-value="mode"
          @update:model-value="emit('theme', $event)"
        />
      </div>
      <label class="setting motion-setting">
        <span class="grow">减少动态效果</span>
        <span v-if="systemReduced" class="muted small">系统已开启</span>
        <input
          class="switch"
          type="checkbox"
          role="switch"
          aria-label="减少动态效果"
          :checked="reduceMotion || systemReduced"
          :disabled="systemReduced"
          @change="emit('motion', !reduceMotion)"
        />
      </label>
      <div class="setting chart-style-setting">
        <div class="chart-style-top">
          <div class="grow">
            <span>总览图表</span>
            <p>{{ activeChartDesc }}</p>
          </div>
          <Segments
            label="总览图表样式"
            :items="chartStyleItems"
            :model-value="chartStyle"
            @update:model-value="emit('chart-style', $event)"
          />
        </div>
        <div class="chart-preview" aria-label="总览图表样例预览">
          <div class="preview-meta">
            <span class="preview-tag">合成样例 · 可悬停查看、拖动选点，按 Esc 解锁</span>
            <div class="preview-range" role="tablist" aria-label="样例时间范围">
              <button
                type="button"
                role="tab"
                :aria-selected="previewGranularity === 'hour'"
                :class="{ active: previewGranularity === 'hour' }"
                @click="previewGranularity = 'hour'"
              >今日 24h</button>
              <button
                type="button"
                role="tab"
                :aria-selected="previewGranularity === 'day'"
                :class="{ active: previewGranularity === 'day' }"
                @click="previewGranularity = 'day'"
              >近 7 天</button>
            </div>
          </div>
          <UsageChart
            embedded
            :rows="previewData.rows"
            :start="previewData.start"
            :end="previewData.end"
            :granularity="previewGranularity"
            :today="previewGranularity === 'hour'"
            :chart-style="chartStyle"
          />
        </div>
      </div>
      <div class="setting">
        <div class="grow">
          <label for="interval">自动扫描</label>
          <p id="interval-hint" :class="{ issue: !validInterval }">
            窗口运行时生效，间隔为 5 至 3600 秒的整数。
          </p>
        </div>
        <input
          id="interval"
          aria-label="自动扫描间隔"
          aria-describedby="interval-hint"
          :aria-invalid="!validInterval"
          type="number"
          min="5"
          max="3600"
          v-model.number="seconds"
          @keydown.enter.prevent="canSave && apply('interval', '')"
          @keydown.esc="seconds = Number(status.scan_interval_seconds)"
        />
        秒
        <button
          class="save-interval"
          :class="{ confirmed: intervalSaved }"
          aria-label="保存"
          :disabled="!canSave"
          @click="apply('interval', '')"
        >
          <Check v-if="intervalSaved" aria-hidden="true" />
          {{ intervalSaved ? '已保存' : '保存' }}
        </button>
        <span class="status-only" role="status">{{ intervalSaved ? '已保存扫描间隔' : '' }}</span>
      </div>
    </section>
    <section class="card">
      <div class="group-head">
        <h2><HardDrive />本地存储</h2>
        <span class="muted small">TokQuill v{{ status.version }}</span>
      </div>
      <div class="setting">
        <span>工作区</span>
        <code class="workspace">{{ settings?.workspace ?? '—' }}</code>
      </div>
      <div class="setting">
        <div class="grow">
          数据库 {{ size(status.database_bytes) }} · WAL {{ size(status.wal_bytes) }}
          <p>明细保留最近 30 天，日汇总和去重身份长期保留。</p>
        </div>
        <span>{{ number(status.tombstones) }} 条已归档</span>
      </div>
      <div class="setting">
        <div class="grow">
          扫描日志
          <p>只记阶段、状态码、计数与耗时。按 UTC 日轮转，最多保留 7 个文件。</p>
        </div>
        <code>logs/</code>
      </div>
      <div class="setting">
        <span>上次清理</span>
        {{ status.cleanup ? time(status.cleanup.at_ms) : '尚未执行' }}
      </div>
    </section>
    <section class="card">
      <div class="group-head"><h2><Activity />授权与扫描诊断</h2></div>
      <div class="source diagnostic" v-for="a in status.agents" :key="a.agent_id">
        <div class="identity diagnostic-identity">
          <span
            v-if="iconOf(a)"
            class="avatar brand"
            :data-agent="a.agent_id"
            aria-hidden="true"
          >
            <img
              class="avatar-mark"
              :class="{ adaptive: iconOf(a)?.adaptive }"
              :src="iconOf(a)?.src"
              alt=""
              draggable="false"
            />
          </span>
          <span
            v-else
            class="avatar"
            data-tone="custom"
            :data-shape="customBadgeOf(a).shape"
            :style="customBadgeOf(a).style"
            aria-hidden="true"
          >{{ customBadgeOf(a).letter }}</span>
          <div class="identity-text">
            <strong>{{ a.name }}</strong>
            <p>{{ a.roots }} 个目录 · {{ a.authorized ? '已授权' : '未授权' }}</p>
            <p v-if="a.issue" class="issue diagnostic-issue" :title="'诊断代码：' + a.issue">
              {{ agentIssueMessage(a.agent_id, a.issue) || '未知异常' }}
              <code class="issue-code">{{ a.issue }}</code>
            </p>
          </div>
        </div>
        <div class="details grow">
          <p
            v-for="(s, i) in (scansByAgent.get(a.agent_id) ?? [])"
            :key="i"
            class="scan-line selectable"
            :title="s.issue ? '诊断代码：' + s.issue : '扫描状态：' + (resultLabels[s.result] || '未知状态')"
          >
            <span
              class="badge"
              :class="{
                active: !s.issue && s.result === 'success',
                pending: s.issue || ['failed', 'partial', 'interrupted'].includes(s.result),
              }"
              :title="s.issue ? '诊断代码：' + s.issue : undefined"
            >{{ scanIssueText(a.agent_id, s) }}</span>
            <span class="muted small">· 新增 {{ number(s.inserted) }} · 跳过 {{ number(s.skipped) }}</span>
            <code v-if="s.issue" class="issue-code" :title="'诊断代码：' + s.issue">{{ s.issue }}</code>
          </p>
        </div>
        <button v-if="a.enabled && a.authorized" :disabled="busy" @click="open('rescan', a)">
          重建进度
        </button>
      </div>
    </section>
  </div>

  <dialog ref="dialog" aria-labelledby="dialog-title" @cancel="saving && $event.preventDefault()">
    <div class="dialog-title">
      <h2 id="dialog-title">{{ titles[step] }}</h2>
      <button class="icon" :disabled="saving" aria-label="关闭" @click="dialog?.close()"><X /></button>
    </div>
    <div class="dialogbody">
      <template v-if="step === 'trust' && plugin">
        <strong>{{ plugin.display_name }} · {{ plugin.version }}</strong>
        <p class="selectable">{{ plugin.agent_id }} · {{ plugin.entry }}</p>
        <p>默认目录（相对用户主目录）</p>
        <code>{{ plugin.default_dir }}</code>
        <p>复合指纹 SHA-256</p>
        <code class="fingerprint">{{ plugin.fingerprint }}</code>
        <p>签名检查 · {{ plugin.signature === 'intact' ? '校验通过，仍需核实发布者' : '未验证' }}</p>
        <div class="alert">
          插件将以当前用户权限运行。宿主无法限制其联网或访问其他文件。仅信任已审查的程序。
        </div>
      </template>
      <template v-else-if="step === 'enable'">
        <strong>{{ selected?.name }}</strong>
        <p>确认后将用以下列表替换全部授权目录，并立即扫描。</p>
        <div class="path" v-for="(p, i) in paths" :key="p">
          <code class="grow">{{ p }}</code>
          <button class="link" :disabled="saving" @click="choose(i)">更换</button>
          <button class="icon" aria-label="移除目录" :disabled="saving" @click="paths.splice(i, 1); directoryError = ''">
            <Trash2 />
          </button>
        </div>
        <div class="actions">
          <button :disabled="saving" @click="choose()"><Plus />添加目录</button>
          <button
            v-if="selectedDefault"
            class="link"
            :disabled="saving || (paths.length === 1 && paths[0] === selectedDefault)"
            :title="selectedDefault"
            @click="restoreDefault"
          >恢复默认目录</button>
        </div>
        <p v-if="directoryError" class="issue" role="alert">{{ directoryError }}</p>
        <label class="shared">
          <input type="checkbox" v-model="shared" :disabled="saving" />
          允许与其他 Agent 共用目录，可能重复统计同一份用量
        </label>
      </template>
      <p v-else-if="step === 'revoke'">
        停止执行 {{ selected?.name }} 并撤销当前用户所有工作区的授权。历史用量、原始文件和安装副本会保留。
      </p>
      <p v-else>
        重新读取 {{ selected?.name }} 的已授权目录。保留既有事件、日汇总和去重身份。源日志不会被修改。
      </p>
    </div>
    <footer>
      <button autofocus :disabled="saving" @click="dialog?.close()">取消</button>
      <button
        :class="step === 'revoke' ? 'danger' : 'primary'"
        :disabled="saving || (step === 'enable' && (!paths.length || busy)) || (step === 'rescan' && busy)"
        @click="apply(step)"
      >
        {{ saving ? '正在保存…' : confirmLabels[step] }}
      </button>
    </footer>
  </dialog>
  </div>
</template>

<style scoped>
.manage {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space);
  max-width: 1120px;
  margin-inline: auto;
}
section {
  padding: 4px var(--inset);
}
.group-head, .group-head h2, .setting, .source, .state, .actions, .plugins p, .dialog-title, .path, .shared, footer {
  display: flex;
  align-items: center;
  gap: 8px;
}
.group-head, .setting, .dialog-title, .path {
  justify-content: space-between;
}
.group-head {
  min-height: 46px;
  padding-top: 4px;
  flex-wrap: wrap;
}
.group-head h2 svg {
  color: var(--accent);
  width: 18px;
  height: 18px;
}
.setting, .source {
  padding-block: 11px;
}
.chart-style-setting {
  flex-direction: column;
  align-items: stretch;
  gap: 10px;
}
.chart-style-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.chart-preview {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px 12px;
  border-radius: 14px;
  background: var(--canvas);
  border: 1px solid var(--rule);
}
.preview-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.preview-tag {
  font-size: 0.6875rem;
  color: var(--muted);
}
.preview-range {
  display: inline-flex;
  background: var(--well);
  border-radius: var(--radius);
  padding: 2px;
  gap: 2px;
}
.preview-range button {
  height: 22px;
  padding: 0 8px;
  font-size: 0.6875rem;
  border: 0;
  background: transparent;
  color: var(--muted);
  border-radius: calc(var(--radius) - 2px);
}
.preview-range button.active {
  background: var(--raised);
  color: var(--text);
  font-weight: 600;
  box-shadow: var(--switch-shadow);
}
.chart-preview :deep(.chart.embedded) {
  /* 为内部百分比高度提供确定基准，避免 SVG 按固有宽高比溢出预览。 */
  height: clamp(280px, calc(32vh + 24px), 380px);
}
@media (max-height: 740px) {
  .chart-preview :deep(.chart.embedded) {
    height: 210px;
  }
}
.setting + .setting, .source + .source, .source + .plugins {
  border-top: 1px solid var(--rule);
}
.source {
  gap: var(--space);
  padding-block: 16px;
}
.source:not(.diagnostic) {
  align-items: flex-start;
}
.diagnostic {
  padding-block: 11px;
}
.identity {
  width: 20%;
  overflow-wrap: anywhere;
}
.source-identity, .diagnostic-identity {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}
.diagnostic-identity {
  gap: 8px;
}
.identity-text {
  min-width: 0;
}
.identity strong {
  font-size: var(--label);
}
.identity-text strong {
  display: block;
  line-height: 1.35;
}
.diagnostic strong {
  font-size: var(--body);
  font-weight: 500;
}
.details, p {
  overflow-wrap: anywhere;
}
p:not(:first-child) {
  margin-top: 4px;
}
.issue {
  color: var(--amber);
}
.source .issue {
  margin-top: 6px;
}
.state, .actions {
  flex-wrap: wrap;
}
.badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border-radius: var(--pill);
  padding: 2px 9px;
  max-width: 100%;
  color: var(--muted);
  background: var(--hover);
  font-size: var(--caption);
  font-weight: 500;
}
.badge::before {
  content: '';
  flex: none;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}
.badge.active {
  color: var(--success);
  background: var(--success-bg);
}
.badge.pending {
  color: var(--amber);
  background: var(--warn);
}
.avatar {
  --avatar-a: #334155;
  --avatar-b: #0f766e;
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 36px;
  height: 36px;
  border-radius: 11px;
  background: linear-gradient(140deg, var(--avatar-a), var(--avatar-b));
  color: #fff;
  font-size: 0.6875rem;
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1;
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 26%), 0 2px 6px rgb(0 0 0 / 12%);
  -webkit-user-select: none;
  user-select: none;
}
.avatar.brand {
  border-radius: 10px;
  background: var(--brand-bg);
  border: 1px solid var(--edge);
  box-shadow: var(--brand-shadow);
}
.avatar-mark {
  display: block;
  width: 22px;
  height: 22px;
  object-fit: contain;
  pointer-events: none;
}
.avatar-mark.adaptive {
  filter: var(--brand-mono-filter);
}
.avatar[data-shape='0'] { border-radius: 11px 4px 11px 11px; }
.avatar[data-shape='1'] { border-radius: 50% 50% 50% 10px; }
.avatar[data-shape='2'] { border-radius: 4px 11px 11px 11px; }
.avatar[data-shape='3'] { border-radius: 11px 11px 4px 11px; }
.avatar[data-shape='4'] { border-radius: 50%; }
.avatar[data-shape='5'] { border-radius: 11px 11px 11px 4px; }
.diagnostic .avatar {
  width: 28px;
  height: 28px;
  font-size: 0.625rem;
}
.diagnostic .avatar.brand {
  border-radius: 8px;
}
.diagnostic .avatar-mark {
  width: 17px;
  height: 17px;
}
.last-success {
  color: var(--muted);
  font-size: var(--caption);
  white-space: nowrap;
}
.paths {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  max-width: 100%;
  margin-top: 6px;
}
.paths.compact {
  padding: 5px 8px;
  border-radius: var(--radius);
  background: var(--well);
}
.paths .root {
  margin-top: 0;
  max-width: 100%;
}
.path-toggle {
  height: 24px;
  padding: 0 2px;
  gap: 2px;
  font-size: var(--caption);
}
.path-toggle svg {
  width: 12px;
  height: 12px;
  transition: transform 120ms ease;
}
.path-toggle svg.flipped {
  transform: rotate(-90deg);
}
.source .actions {
  justify-content: flex-end;
  max-width: 44%;
}
.actions .danger {
  padding-inline: 6px;
}
.more {
  position: relative;
  display: inline-flex;
}
.more-trigger[aria-expanded='true'] {
  background: var(--hover);
  color: var(--text);
}
.menu {
  position: absolute;
  top: calc(100% + 4px);
  right: 0;
  z-index: 30;
  min-width: 132px;
  display: grid;
  gap: 2px;
  padding: 4px;
  background: var(--raised);
  border: 1px solid var(--edge);
  border-radius: 10px;
  box-shadow: var(--float-shadow);
}
.menu button {
  width: 100%;
  height: 30px;
  justify-content: flex-start;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text);
  font-size: var(--body);
}
.menu button:enabled:hover {
  background: var(--hover);
}
.menu .danger {
  color: var(--danger);
}
.scan-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
}
.issue-code {
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--well);
  color: var(--muted);
  font-size: var(--caption);
}
.plugins {
  padding: 14px 0 16px;
}
.plugins p:first-child {
  font-size: var(--body);
  color: var(--text);
}
.plugins p + p {
  margin-top: 12px;
}
.setting input[type="number"] {
  width: 84px;
  text-align: right;
}
.save-interval { min-width: calc(3em + 46px); }
code {
  font: var(--caption)/1.6 ui-monospace, 'Cascadia Mono', Consolas, monospace;
  overflow-wrap: anywhere;
}
.workspace {
  max-width: 80%;
  text-align: right;
}
dialog {
  width: min(472px, 92vw);
  max-height: 90vh;
  background: var(--raised);
  color: var(--text);
  border: 1px solid var(--edge);
  border-radius: var(--card-radius);
  box-shadow: var(--float-shadow), 0 22px 80px rgb(0 0 0 / 16%);
  padding: 0;
  overflow: hidden;
}
dialog[open] {
  display: flex;
  flex-direction: column;
}
.dialog-title {
  padding: 14px 16px 0 22px;
}
.dialog-title h2 {
  font-size: var(--heading);
}
.dialogbody {
  overflow: auto;
  overflow-wrap: anywhere;
  padding: 14px 22px 20px;
}
.dialogbody p {
  font-size: var(--body);
  color: var(--text);
  line-height: 1.7;
}
.dialogbody p + p {
  margin-top: 12px;
}
.dialogbody .alert {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: var(--radius);
}
.fingerprint, .path {
  background: var(--well);
  border-radius: var(--radius);
  margin: 8px 0;
  padding: 6px 8px;
}
.fingerprint {
  display: block;
}
.path .icon:hover {
  color: var(--danger);
}
.root {
  display: block;
  margin-top: 4px;
  color: var(--text);
  unicode-bidi: isolate;
}
.dialogbody .issue {
  color: var(--amber);
  margin-top: 10px;
}
.dialogbody .actions {
  justify-content: space-between;
  margin-top: 10px;
}
.shared {
  font-size: var(--caption);
  margin-top: 16px;
}
.shared input {
  height: 15px;
  width: 15px;
  flex: none;
  margin: 0;
}
footer {
  padding: 0 22px 18px;
  justify-content: flex-end;
}
footer button {
  min-width: 72px;
}
@media (max-width: 800px) {
  .source { flex-wrap: wrap; }
  .details { min-width: 160px; }
  .source .actions { margin-left: auto; max-width: 100%; }
}
</style>
