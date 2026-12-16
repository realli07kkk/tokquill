<script setup lang="ts">
import { ref, onMounted, computed } from 'vue'
import {
  Plus,
  FolderPlus,
  PackageOpen,
  RefreshCw,
  ShieldCheck,
  Power,
  Folder,
  Trash2,
  Box,
  Command,
  Sparkles,
  Settings2,
  X,
} from '@lucide/vue'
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
}>()
const emit = defineEmits<{
  theme: [v: string]
  changed: [id?: string]
  scan: [id: string, replay: boolean]
  error: [e: unknown]
  flash: [msg: string]
}>()
const settings = ref<Settings>(),
  dialog = ref<HTMLDialogElement>(),
  plugin = ref<Plugin>(),
  selected = ref<Agent>(),
  paths = ref<string[]>([])
const shared = ref(false)
const step = ref(''),
  path = ref(''),
  saving = ref(false),
  seconds = ref(Number(props.status.scan_interval_seconds)),
  digest = ref(props.status.digest)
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
const latest = (a: Agent) =>
  Math.max(
    0,
    ...props.status.scans.filter((r) => r.agent_id === a.agent_id).map((r) => Number(r.last_success_ms)),
  )
async function load() {
  try {
    settings.value = await props.api.call('settings')
  } catch (e) {
    emit('error', e)
  }
}
onMounted(load)
async function choose() {
  try {
    const p = await props.api.pick()
    if (p && !paths.value.includes(p)) paths.value.push(p)
  } catch (e) {
    emit('error', e)
  }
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
      await load()
      paths.value = (settings.value?.config.agents[a.agent_id]?.roots ?? []).map((r) => r.path)
      if (!paths.value.length) {
        await choose()
        if (!paths.value.length) return
      }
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
      fingerprint: op === 'trust' ? plugin.value!.fingerprint : '',
    })
    emit('flash', op === 'trust' ? '已信任，请单独授权目录' : '设置已保存')
    if (op === 'interval') {
      const st = await props.api.call<Status>('status')
      digest.value = st.digest
    }
    await load()
    emit('changed', op === 'enable' ? id : undefined)
  } catch (e) {
    emit('error', e)
  } finally {
    dialog.value?.close()
    saving.value = false
  }
}
</script>
<template>
  <template v-if="!props.settings">
    <div v-for="section in sections" :key="section.kind" class="card block">
      <div class="sectionhead">
        <h2>{{ section.kind === 'builtin' ? '内置 Agent' : '自定义插件' }}</h2>
        <button v-if="section.kind === 'custom'" @click="open('trust')">
          <PackageOpen />导入本地插件
        </button>
        <span v-else class="muted small">实验性适配 · 仅扫描已授权目录</span>
      </div>
      <div v-for="a in section.items" :key="a.agent_id" class="agentrow">
        <span class="agentmark" :class="{ cl: a.agent_id.includes('claude') }"
          ><Box v-if="section.kind === 'custom'" /><Sparkles
            v-else-if="a.agent_id.includes('claude')" /><Command v-else
        /></span>
        <div class="grow details">
          <strong :title="a.name" class="truncate">{{ a.name }}</strong>
          <span class="badge" :class="{ good: a.enabled && a.authorized && !a.issue }">{{
            !a.trusted ? '未信任' : !a.enabled ? '已停用' : a.authorized ? '已启用' : '待授权'
          }}</span>
          <p v-if="a.issue" class="quality">{{ a.issue }}</p>
          <p v-else>
            {{ section.kind === 'custom' ? a.agent_id + ' · v' + a.version + ' · ' : ''
            }}{{ a.roots }} 个目录 ·
            {{
              latest(a)
                ? '上次成功 ' + time(String(latest(a))) + ' UTC'
                : a.agent_id === 'builtin.codex'
                  ? '建议选择 ~/.codex/sessions'
                  : a.agent_id === 'builtin.claude-code'
                    ? '建议选择 ~/.claude/projects'
                    : '暂无扫描记录'
            }}
          </p>
        </div>
        <button
          v-if="a.enabled && a.authorized"
          :disabled="busy"
          @click="emit('scan', a.agent_id, false)"
          title="扫描此 Agent"
          aria-label="扫描此 Agent"
          class="icon"
        >
          <RefreshCw />
        </button>
        <button v-if="a.trusted" @click="open('enable', a)">
          <FolderPlus />{{ a.enabled ? '管理目录' : '选择目录' }}
        </button>
        <button
          v-if="a.enabled"
          @click="apply('disable', a.agent_id)"
          title="停用"
          aria-label="停用"
          class="icon"
        >
          <Power />
        </button>
        <button
          v-if="section.kind === 'custom' && a.trusted"
          @click="open('revoke', a)"
          class="link danger"
        >
          撤销
        </button>
      </div>
      <div v-if="!section.items.length" class="blank">
        <Box />尚未安装插件，支持导入符合 NDJSON v1 的本地程序。
      </div>
    </div>
    <p class="footnote"><ShieldCheck />导入只检查文件。信任并启用后，插件以当前用户权限运行。</p>
  </template>
  <template v-else>
    <div class="card block">
      <div class="sectionhead">
        <h2>偏好设置</h2>
        <Settings2 />
      </div>
      <div class="setting">
        <div class="grow">
          <strong>外观</strong>
          <p>应用主题</p>
        </div>
        <div class="seg">
          <button
            v-for="(v, k) in { auto: '跟随系统', light: '浅色', dark: '深色' }"
            :key="k"
            :class="{ selected: mode === k }"
            @click="emit('theme', k)"
          >
            {{ v }}
          </button>
        </div>
      </div>
      <div class="setting">
        <div class="grow">
          <strong>自动扫描</strong>
          <p>仅窗口运行时生效，间隔 5–3600 秒</p>
        </div>
        <input aria-label="自动扫描间隔" type="number" min="5" max="3600" v-model.number="seconds" /> 秒
        <button
          :disabled="
            saving ||
            seconds === Number(status.scan_interval_seconds) ||
            !Number.isInteger(seconds) ||
            seconds < 5 ||
            seconds > 3600
          "
          @click="apply('interval', '')"
        >
          保存
        </button>
      </div>
    </div>
    <div class="card block">
      <div class="sectionhead">
        <h2>本地存储</h2>
        <span>v{{ status.version }}</span>
      </div>
      <div class="setting">
        <Folder /><span>工作区</span><span class="grow"></span
        ><code class="truncate" :title="settings?.workspace">{{ settings?.workspace }}</code>
      </div>
      <div class="setting">
        <div class="grow">
          <strong>{{ size(status.database_bytes) }} 数据库 · {{ size(status.wal_bytes) }} WAL</strong>
          <p>保留 30 个 UTC 日期的明细，日汇总和去重身份长期保留。</p>
        </div>
        <span>{{ number(status.tombstones) }} 条已归档</span>
      </div>
      <div class="setting">
        <div class="grow">
          <strong>扫描日志</strong>
          <p>仅记录阶段、状态码、计数与耗时。按 UTC 日轮转，最多保留 7 个文件。</p>
        </div>
        <code>logs/</code>
      </div>
      <div class="setting">
        <span>上次清理</span><span class="grow"></span
        >{{ status.cleanup ? time(status.cleanup.at_ms) + ' UTC' : '尚未执行' }}
      </div>
    </div>
    <div class="card block">
      <div class="sectionhead"><h2>授权与扫描诊断</h2></div>
      <div class="setting" v-for="a in status.agents" :key="a.agent_id">
        <div class="grow details">
          <strong>{{ a.name }}</strong>
          <p>{{ a.roots }} 个目录 · {{ a.authorized ? '已授权' : '未授权' }}</p>
          <p v-for="(s, i) in status.scans.filter((r) => r.agent_id === a.agent_id)" :key="i">
            新增 {{ s.inserted }} · 跳过 {{ s.skipped }} ·
            {{ s.issue || resultLabels[s.result] || s.result }}
          </p>
        </div>
        <button v-if="a.enabled && a.authorized" :disabled="busy" @click="open('rescan', a)">
          重建进度
        </button>
      </div>
    </div>
  </template>
  <dialog ref="dialog">
    <div class="sectionhead">
      <h2>{{ titles[step] }}</h2>
      <button class="icon" aria-label="关闭" @click="dialog?.close()"><X /></button>
    </div>
    <div class="dialogbody">
      <template v-if="step === 'trust' && plugin">
        <strong>{{ plugin.display_name }} · {{ plugin.version }}</strong>
        <p>{{ plugin.agent_id }} · {{ plugin.entry }}</p>
        <p>复合指纹 SHA-256</p>
        <code>{{ plugin.fingerprint }}</code>
        <p>签名检查 · {{ plugin.signature === 'intact' ? '校验通过，仍需核实发布者' : '未验证' }}</p>
        <div class="alert">
          插件将以当前用户权限运行。宿主无法限制其联网或访问其他文件。仅信任已审查的程序。
        </div>
      </template>
      <template v-else-if="step === 'enable'">
        <strong>{{ selected?.name }}</strong>
        <p>确认后将使用以下完整目录列表，并立即扫描。</p>
        <div class="path" v-for="(p, i) in paths" :key="p">
          <code>{{ p }}</code><button class="icon" aria-label="移除目录" @click="paths.splice(i, 1)">
            <Trash2 />
          </button>
        </div>
        <button @click="choose"><Plus />添加目录</button>
        <label class="shared"
          ><input type="checkbox" v-model="shared" />允许与其他 Agent
          共用目录，可能重复统计同一份用量</label
        >
      </template>
      <p v-else-if="step === 'revoke'">
        停止执行 {{ selected?.name }} 并撤销该用户所有工作区的授权。保留历史用量、原始文件和安装副本。
      </p>
      <p v-else>
        重新读取 {{ selected?.name }} 的已授权目录。保留既有事件、日汇总和去重身份。源日志不会被修改。
      </p>
    </div>
    <footer>
      <button @click="dialog?.close()">取消</button
      ><button
        class="primary"
        :disabled="saving || (step === 'enable' && !paths.length)"
        @click="apply(step)"
      >
        {{ step === 'trust' ? '确认信任' : step === 'enable' ? '授权并启用' : '确认' }}
      </button>
    </footer>
  </dialog>
</template>
