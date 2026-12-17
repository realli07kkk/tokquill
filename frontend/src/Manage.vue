<script setup lang="ts">
import { ref, shallowRef, onActivated, onDeactivated, onMounted, computed, watch } from 'vue'
import {
  Activity, Blocks, FolderOpen, HardDrive, PackageOpen, Plus, Puzzle, RefreshCw, ShieldCheck,
  SlidersHorizontal, Trash2, X,
} from '@lucide/vue'
import Segments from './Segments.vue'
import UsageChart from './UsageChart.vue'
import { CHART_STYLES, previewChartSample, type ChartStyle } from './chart'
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
  chartStyle: ChartStyle
}>()
const emit = defineEmits<{
  theme: [v: string]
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
function issueText(a: Agent) {
  if (a.agent_id === 'builtin.antigravity') {
    if (a.issue === 'PARTIAL_SCAN') return '已读取会话数据库，旧版 .pb 会话未计入。'
    if (a.issue === 'UNSUPPORTED_SOURCE') return '请选择含会话数据库的 conversations 目录。旧版 .pb 文件暂不支持。'
  }
  if (a.issue === 'SOURCE_CHANGED') return '来源文件正在更新，下次扫描将重试。'
  return a.issue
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
const latestTextByAgent = computed(() => {
  const map = new Map<string, string>()
  for (const [id, list] of scansByAgent.value) {
    let peak = 0
    for (const r of list) {
      const ms = Number(r.last_success_ms)
      if (ms > peak) peak = ms
    }
    if (peak > 0) map.set(id, time(String(peak)))
  }
  return map
})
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
async function load() {
  try {
    settings.value = await props.api.call('settings')
    return true
  } catch (e) {
    emit('error', e)
  }
}
onMounted(() => { void load() })
onActivated(() => {
  if (!settings.value || settings.value.config.digest !== props.status.digest) {
    void load()
  }
})
onDeactivated(() => {
  if (dialog.value?.open) dialog.value.close()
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
      interval: '已保存扫描间隔',
    }
    emit('flash', messages[op] ?? '已保存授权目录')
    if (op === 'interval') {
      const st = await props.api.call<Status>('status')
      digest.value = st.digest
    }
    await load()
    emit('changed', op === 'enable' ? id : undefined, op !== 'interval')
  } catch (e) {
    const code = (e as { code?: string })?.code
    if (op === 'enable' && (code === 'SOURCE_DENIED' || code === 'ROOT_OVERLAP')) {
      directoryError.value = code === 'SOURCE_DENIED'
        ? '无法访问目录，请更换路径或检查目录权限。'
        : '目录重复、嵌套或受保护，请核对授权范围。'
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
        <span v-else class="muted small">实验性适配 · 开始采集即授权下方所示目录</span>
      </div>
      <div v-for="a in section.items" :key="a.agent_id" class="source" role="group" :aria-label="a.name">
        <div class="identity">
          <strong class="selectable">{{ a.name }}</strong>
          <p v-if="section.kind === 'custom'" class="selectable">{{ a.agent_id }} · v{{ a.version }}</p>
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
          </div>
          <template v-if="settings">
            <code class="root" v-for="dir in dirsByAgent.get(a.agent_id)" :key="dir.raw">
              <template v-for="(part, i) in dir.parts" :key="i">{{ part }}<wbr /></template>
            </code>
            <p v-if="a.trusted && !(dirsByAgent.get(a.agent_id)?.length)">默认目录不可用，请手动选择。</p>
          </template>
          <p v-if="a.issue" class="issue selectable" :title="a.issue">{{ issueText(a) }}</p>
          <p v-else-if="latestTextByAgent.get(a.agent_id)">上次成功 {{ latestTextByAgent.get(a.agent_id) }}</p>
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
            v-if="a.trusted && (!a.enabled || !a.authorized) && (dirsByAgent.get(a.agent_id)?.length)"
            class="primary"
            :disabled="saving || busy"
            :title="'授权所示目录并开始采集 ' + a.name"
            @click="start(a)"
          >开始采集</button>
          <button v-if="a.enabled" :disabled="saving" @click="apply('disable', a.agent_id)">
            停用
          </button>
          <button
            v-if="section.kind === 'custom' && a.trusted"
            :disabled="saving"
            @click="open('revoke', a)"
            class="link danger"
          >撤销信任</button>
        </div>
      </div>
      <div v-if="section.kind === 'custom'" class="plugins">
        <p v-if="!section.items.length">尚未导入插件。可选择支持 NDJSON v1 的本地插件目录。</p>
        <p><ShieldCheck />导入时只检查文件。信任并启用后，插件以当前用户权限运行。</p>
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
            <span class="preview-tag">样例预览 · 合成数据（支持悬停与内部交互）</span>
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
        <button :disabled="!canSave" @click="apply('interval', '')">保存</button>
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
        <div class="identity">
          <strong>{{ a.name }}</strong>
          <p>{{ a.roots }} 个目录 · {{ a.authorized ? '已授权' : '未授权' }}</p>
        </div>
        <div class="details grow">
          <p
            v-for="(s, i) in (scansByAgent.get(a.agent_id) ?? [])"
            :key="i"
            class="selectable"
          >
            <span
              class="badge"
              :class="{
                active: !s.issue && s.result === 'success',
                pending: s.issue || ['failed', 'partial', 'interrupted'].includes(s.result),
              }"
            >{{ s.issue || resultLabels[s.result] || s.result }}</span>
            · 新增 {{ number(s.inserted) }} · 跳过 {{ number(s.skipped) }}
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
  min-height: 268px;
}
@media (max-height: 740px) {
  .chart-preview :deep(.chart.embedded) {
    min-height: 172px;
  }
}
.setting + .setting, .source + .source, .source + .plugins {
  border-top: 1px solid var(--rule);
}
.source {
  gap: var(--space);
  padding-block: 16px;
}
.diagnostic {
  padding-block: 11px;
}
.identity {
  width: 20%;
  overflow-wrap: anywhere;
}
.identity strong {
  font-size: var(--label);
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
.source .actions {
  justify-content: flex-end;
  max-width: 44%;
}
.actions .danger {
  padding-inline: 6px;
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
.setting input {
  width: 84px;
  text-align: right;
}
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
  animation: present 200ms var(--ease-apple);
}
dialog::backdrop {
  background: var(--scrim);
  -webkit-backdrop-filter: blur(10px);
  backdrop-filter: blur(10px);
  animation: dim 200ms ease;
}
@keyframes present {
  from { opacity: 0; transform: scale(0.96); }
}
@keyframes dim {
  from { opacity: 0; }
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
