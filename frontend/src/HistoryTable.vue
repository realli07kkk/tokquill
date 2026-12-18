<script setup lang="ts">
import {
  computed,
  nextTick,
  onActivated,
  onDeactivated,
  onMounted,
  onUnmounted,
  ref,
  shallowRef,
  useId,
  watch,
} from 'vue'
import { ChevronDown, Columns3, Copy, X } from '@lucide/vue'
import {
  displayWidth,
  number,
  tokensCompact,
  time,
  windowRows,
  rowHeight,
  type Agent,
  type Page,
} from './data'
import {
  copyText,
  defaultHiddenColumns,
  detailColumns,
  detailFields,
  detailReport,
  fullTime,
  loadHiddenColumns,
  optionalColumns,
  projectLabels,
  rowComposition,
  rowIdentity,
  rowSignature,
  saveHiddenColumns,
  type DetailField,
  type Row,
} from './detail'

const props = defineProps<{ rows: Page['rows']; agents: Agent[]; projectPaths: Record<string, string> }>()
const viewport = ref<HTMLElement>()
const scrolled = ref(false)
const height = ref(500)
const start = ref(0)
const end = ref(0)
let scrollTop = 0

const active = ref(true)
const drawer = ref<HTMLDialogElement>()
const drawerTitleId = useId()
const selected = shallowRef<Row | null>(null)
const drawerFeedback = ref('')
const drawerFeedbackError = ref(false)
const cellFeedback = ref('')
const cellFeedbackError = ref(false)
let returnFocus: HTMLElement | null = null
let drawerFeedbackTimer = 0
let cellFeedbackTimer = 0

const hiddenColumns = ref<string[]>(loadHiddenColumns())
watch(hiddenColumns, (value) => saveHiddenColumns(value), { deep: true })

const columnsOpen = ref(false)
const columnsControl = ref<HTMLElement>()
const columnsTrigger = ref<HTMLButtonElement>()

function syncWindow() {
  const next = windowRows(props.rows.length, scrollTop, height.value)
  if (next.start !== start.value) start.value = next.start
  if (next.end !== end.value) end.value = next.end
}
watch([() => props.rows.length, height], syncWindow, { immediate: true })

function findRefreshedRow(next: Page['rows'], current: Row): Row | null {
  const signature = rowSignature(current)
  const exact = next.find((row) => rowSignature(row) === signature)
  if (exact) return exact
  const identity = rowIdentity(current)
  const same = next.filter((row) => rowIdentity(row) === identity)
  return same.length === 1 ? same[0] : null
}

let lastRows: Page['rows'] = props.rows
watch(
  () => props.rows,
  (next) => {
    const prev = lastRows
    lastRows = next
    const nextSignatures = new Set(next.map(rowSignature))
    const refreshed =
      prev.length > 0 && next.length > 0 && prev.some((row) => nextSignatures.has(rowSignature(row)))
    const el = viewport.value
    if (refreshed) {
      // 后台刷新保持当前滚动位置；抽屉跟随同一请求的新数据，行已消失时关闭以免展示旧详情。
      if (el) {
        scrollTop = el.scrollTop
        scrolled.value = el.scrollLeft > 0
      }
      if (selected.value) {
        const match = findRefreshedRow(next, selected.value)
        if (match) selected.value = match
        else closeDrawerSilently()
      }
      syncWindow()
      return
    }
    scrollTop = 0
    if (el) {
      el.scrollTop = 0
      el.scrollLeft = 0
    }
    scrolled.value = false
    if (selected.value || drawer.value?.open) closeDrawerSilently()
    syncWindow()
  },
)

const names = computed(() => new Map(props.agents.map((a) => [a.agent_id, a.name])))
const projects = computed(() =>
  projectLabels(
    [...Object.keys(props.projectPaths), ...props.rows.map((row) => row.project_key)],
    props.projectPaths,
  ),
)
const visibleColumns = computed(() =>
  detailColumns.filter((col) => !col.hideable || !hiddenColumns.value.includes(col.key)),
)
const columnSignature = computed(() => visibleColumns.value.map((col) => col.key).join('|'))

type Cell = { text: string; title?: string; missing: boolean; sum: boolean }
type FormattedRow = {
  raw: Row
  timeText: string
  timeTitle: string
  agentText: string
  agentTitle: string
  modelMissing: boolean
  modelTitle: string
  modelText: string
  projectText: string
  projectTitle: string
  projectPath: string | null
  cells: Record<string, Cell>
}
const numericKeys = ['input_total', 'output', 'total', 'input', 'cache_read', 'cache_write', 'latency_ms']

function formatCell(key: string, value: string | null | undefined): Cell {
  if (key === 'latency_ms') {
    return {
      text: number(value),
      title: value == null ? undefined : number(value) + ' ms',
      missing: value == null,
      sum: false,
    }
  }
  return {
    text: tokensCompact(value),
    title: value == null ? undefined : number(value) + ' token',
    missing: value == null,
    sum: key === 'total',
  }
}

const formattedRows = computed<FormattedRow[]>(() =>
  props.rows.map((row) => {
    const cells: Record<string, Cell> = {}
    for (const key of numericKeys) cells[key] = formatCell(key, row[key])
    const projectKey = row.project_key
    const info = projectKey ? projects.value.get(projectKey) : undefined
    const projectPath = info?.path ?? null
    const projectText = !projectKey ? '未知项目' : (info?.text ?? projectKey.slice(0, 10))
    return {
      raw: row,
      timeText: time(row.at_ms),
      timeTitle: fullTime(row.at_ms),
      agentText: row.agent_id == null ? '—' : (names.value.get(row.agent_id) ?? row.agent_id),
      agentTitle: row.agent_id ?? '',
      modelMissing: row.model == null,
      modelTitle: row.model ?? '',
      modelText: row.model ?? '—',
      projectText,
      projectTitle: projectPath ?? projectText,
      projectPath,
      cells,
    }
  }),
)
const visibleRows = computed(() => formattedRows.value.slice(start.value, end.value))

function cellText(row: FormattedRow, key: string) {
  switch (key) {
    case 'time':
      return row.timeText
    case 'agent':
      return row.agentText
    case 'model':
      return row.modelText
    case 'project':
      return row.projectText
    default:
      return row.cells[key]?.text ?? ''
  }
}

// 按整页预留数字宽度，虚拟行切换时保持列对齐；文本列设上限，长名称可完整查看与复制，不挤压数字列。
const widths = computed(() => {
  const result: Record<string, number> = {}
  const maxWidth: Record<string, number> = {}
  for (const row of formattedRows.value) {
    for (const col of visibleColumns.value) {
      const width = displayWidth(cellText(row, col.key))
      if (width > (maxWidth[col.key] ?? 0)) maxWidth[col.key] = width
    }
  }
  for (const col of visibleColumns.value) {
    if (col.key === 'time') {
      result[col.key] = 122
      continue
    }
    const content = Math.max(displayWidth(col.label), maxWidth[col.key] ?? 0)
    if (col.kind === 'text') {
      const extra = col.key === 'project' ? 22 : 0
      result[col.key] = Math.min(col.cap ?? 240, Math.max(col.min ?? 92, 18 + extra + content))
    } else {
      const padding = col.key === 'latency_ms' ? 24 : 18
      result[col.key] = Math.max(72, padding + content)
    }
  }
  return result
})

const resize = new ResizeObserver(([entry]) => {
  const nextH = entry.contentRect.height
  if (nextH > 0 && nextH !== height.value) height.value = nextH
  const el = viewport.value
  if (el) {
    const nextScrolled = el.scrollLeft > 0
    if (nextScrolled !== scrolled.value) scrolled.value = nextScrolled
  }
})
onMounted(() => {
  const el = viewport.value
  if (!el) return
  if (el.clientHeight > 0) height.value = el.clientHeight
  resize.observe(el)
})
onActivated(() => {
  active.value = true
  const el = viewport.value
  if (!el) return
  if (el.clientHeight > 0 && el.clientHeight !== height.value) height.value = el.clientHeight
  scrollTop = el.scrollTop
  scrolled.value = el.scrollLeft > 0
  syncWindow()
})
onDeactivated(() => {
  columnsOpen.value = false
  cellFeedback.value = ''
  cellFeedbackError.value = false
  clearTimeout(cellFeedbackTimer)
  closeDrawerSilently()
  active.value = false
})
onUnmounted(() => {
  resize.disconnect()
  closeDrawerSilently()
  clearTimeout(drawerFeedbackTimer)
  clearTimeout(cellFeedbackTimer)
  detachColumnsListeners()
})
function scroll() {
  const el = viewport.value
  if (!el) return
  scrollTop = el.scrollTop
  const nextScrolled = el.scrollLeft > 0
  if (nextScrolled !== scrolled.value) scrolled.value = nextScrolled
  syncWindow()
}

function setCellFeedback(message: string, error = false) {
  cellFeedback.value = message
  cellFeedbackError.value = error
  clearTimeout(cellFeedbackTimer)
  cellFeedbackTimer = window.setTimeout(() => {
    cellFeedback.value = ''
    cellFeedbackError.value = false
  }, 3200)
}

function setDrawerFeedback(message: string, error = false) {
  drawerFeedback.value = message
  drawerFeedbackError.value = error
  clearTimeout(drawerFeedbackTimer)
  drawerFeedbackTimer = window.setTimeout(() => (drawerFeedback.value = ''), 3200)
}

function finishDrawerClose(suppressFocus = false, target = returnFocus) {
  selected.value = null
  drawerFeedback.value = ''
  drawerFeedbackError.value = false
  clearTimeout(drawerFeedbackTimer)
  if (returnFocus === target) returnFocus = null
  if (suppressFocus || !target) return
  if (target.isConnected) target.focus({ preventScroll: true })
  else if (viewport.value?.isConnected) viewport.value.focus({ preventScroll: true })
}

function closeDrawer() {
  const target = returnFocus
  if (drawer.value?.open) drawer.value.close()
  finishDrawerClose(false, target)
}

function closeDrawerSilently() {
  if (drawer.value?.open) drawer.value.close()
  finishDrawerClose(true)
}

function openRow(row: Row, trigger?: HTMLElement | null) {
  const selection = window.getSelection()
  if (selection && !selection.isCollapsed) return
  const signature = rowSignature(row)
  const current = props.rows.find((item) => item === row || rowSignature(item) === signature)
  if (!current) return
  selected.value = current
  returnFocus = trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null)
  drawerFeedback.value = ''
  drawerFeedbackError.value = false
  columnsOpen.value = false
  void nextTick(() => {
    const el = drawer.value
    if (!el || !selected.value) return
    if (!el.open) el.showModal()
  })
}

function rowClick(event: MouseEvent, row: Row) {
  openRow(row, event.currentTarget as HTMLElement | null)
}

function rowKeydown(event: KeyboardEvent, row: Row, index: number) {
  if (event.isComposing) return
  if (event.key === 'Enter' || event.key === ' ') {
    if (event.repeat) return
    event.preventDefault()
    openRow(row, event.currentTarget as HTMLElement | null)
  } else if (event.key === 'ArrowDown') {
    event.preventDefault()
    void focusRow(index + 1)
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    void focusRow(index - 1)
  }
}

async function focusRow(index: number) {
  if (index < 0 || index >= props.rows.length) return
  const el = viewport.value
  if (!el) return
  const selector = `tbody tr[data-index="${index}"]`
  let target = el.querySelector<HTMLElement>(selector)
  if (!target) {
    el.scrollTop = Math.max(0, index * rowHeight - height.value / 2 + rowHeight)
    scroll()
    await nextTick()
    target = el.querySelector<HTMLElement>(selector)
  }
  target?.focus({ preventScroll: true })
}

function drawerClick(event: MouseEvent) {
  if (event.target === drawer.value) closeDrawer()
}

const detail = computed(() => {
  const row = selected.value
  if (!row) return null
  const info = row.project_key ? projects.value.get(row.project_key) : undefined
  const agentName =
    row.agent_id == null ? undefined : (names.value.get(row.agent_id) ?? row.agent_id)
  const fields = detailFields(row, {
    agent: agentName,
    project: info?.text,
    projectPath: info?.path ?? null,
  })
  const composition = rowComposition(row)
  return {
    row,
    projectPath: info?.path ?? null,
    meta: fields.filter((field) => field.kind !== 'count'),
    counts: fields.filter((field) => field.kind === 'count'),
    composition,
    report: detailReport(fields, composition),
  }
})

const compositionSummary = computed(() =>
  detail.value?.composition?.map((part) => `${part.label} ${number(part.value)} token`).join('，') ?? '',
)

async function copyProjectPath(path: string | null | undefined) {
  if (!path) return
  const ok = await copyText(path)
  const message = ok ? '已复制完整路径' : '复制失败，请手动选择文本'
  if (drawer.value?.open) setDrawerFeedback(message, !ok)
  else setCellFeedback(message, !ok)
}

async function copyStats() {
  const data = detail.value
  if (!data) return
  const ok = await copyText(data.report)
  setDrawerFeedback(ok ? '已复制统计' : '复制失败，请手动选择文本', !ok)
}

function toggleColumn(key: string, checked: boolean) {
  const next = new Set(hiddenColumns.value)
  if (checked) next.delete(key)
  else next.add(key)
  hiddenColumns.value = [...next]
}

function onColumnChange(key: string, event: Event) {
  toggleColumn(key, event.target instanceof HTMLInputElement && event.target.checked)
}

function resetColumns() {
  hiddenColumns.value = [...defaultHiddenColumns]
}

function outsideColumns(event: PointerEvent) {
  if (columnsOpen.value && columnsControl.value && !columnsControl.value.contains(event.target as Node)) {
    columnsOpen.value = false
  }
}

function columnsKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && columnsOpen.value) {
    event.preventDefault()
    event.stopPropagation()
    columnsOpen.value = false
    columnsTrigger.value?.focus()
  }
}

function closeColumnsOnBlur() {
  columnsOpen.value = false
}

function detachColumnsListeners() {
  document.removeEventListener('pointerdown', outsideColumns, true)
  window.removeEventListener('blur', closeColumnsOnBlur)
}

watch(columnsOpen, (open) => {
  if (open) {
    document.addEventListener('pointerdown', outsideColumns, true)
    window.addEventListener('blur', closeColumnsOnBlur)
  } else {
    detachColumnsListeners()
  }
})

function fieldTitle(field: DetailField) {
  return field.title
}
</script>

<template>
  <div
    ref="viewport"
    class="card tablewrap"
    :class="{ scrolled }"
    :style="{ '--row-height': rowHeight + 'px' }"
    role="region"
    aria-label="用量明细"
    tabindex="0"
    @scroll.passive="scroll"
  >
    <Teleport v-if="active" to=".content.history">
      <div class="history-toolbar" role="toolbar" aria-label="明细工具栏">
        <span
          class="copyfeedback cellfeedback"
          :class="{ error: cellFeedbackError }"
          role="status"
          aria-live="polite"
        >{{ cellFeedback }}</span>
        <div ref="columnsControl" class="columns-control" @keydown="columnsKeydown">
          <button
            ref="columnsTrigger"
            type="button"
            class="columns-trigger"
            aria-haspopup="true"
            :aria-expanded="columnsOpen"
            aria-controls="history-columns-menu"
            @click="columnsOpen = !columnsOpen"
          >
            <Columns3 /><span>列显示</span><ChevronDown class="chev" />
          </button>
          <div
            v-if="columnsOpen"
            id="history-columns-menu"
            class="columns-menu"
            role="group"
            aria-label="选择显示列"
          >
            <label v-for="col in optionalColumns" :key="col.key" class="column-option">
              <input
                type="checkbox"
                :checked="!hiddenColumns.includes(col.key)"
                :data-column="col.key"
                @change="onColumnChange(col.key, $event)"
              />
              <span>{{ col.label }}</span>
            </label>
            <button type="button" class="link reset-columns" @click="resetColumns">恢复默认</button>
          </div>
        </div>
      </div>
    </Teleport>

    <Teleport v-if="active" to=".shell">
      <dialog
        ref="drawer"
        class="request-drawer"
        :aria-labelledby="drawerTitleId"
        @cancel.prevent="closeDrawer"
        @close="finishDrawerClose(true)"
        @click="drawerClick"
      >
        <div v-if="detail" class="drawer-shell">
          <header class="drawer-head">
            <h2 :id="drawerTitleId">请求详情</h2>
            <button type="button" class="icon" aria-label="关闭" title="关闭" autofocus @click="closeDrawer">
              <X />
            </button>
          </header>
          <div class="drawer-body">
            <dl v-if="detail.meta.length" class="meta">
              <div v-for="field in detail.meta" :key="field.key" class="field">
                <dt>{{ field.label }}</dt>
                <dd :title="fieldTitle(field)" :data-raw="field.raw">{{ field.value }}</dd>
              </div>
            </dl>
            <section v-if="detail.counts.length" class="section">
              <h3>精确计数</h3>
              <dl class="counts">
                <div v-for="field in detail.counts" :key="field.key" class="field" :class="{ sum: field.sum }">
                  <dt>{{ field.label }}</dt>
                  <dd :title="fieldTitle(field)" :data-raw="field.raw">
                    {{ field.value }}<span class="unit"> token</span>
                  </dd>
                </div>
              </dl>
            </section>
            <section v-if="detail.composition" class="section">
              <h3>构成</h3>
              <div class="composition-bar" role="img" :aria-label="compositionSummary">
                <span
                  v-for="part in detail.composition"
                  :key="part.key"
                  :class="'part-' + part.key"
                  :style="{ flexGrow: part.weight }"
                ></span>
              </div>
              <dl class="counts composition-list">
                <div v-for="part in detail.composition" :key="part.key" class="field">
                  <dt><i class="swatch" :class="'part-' + part.key"></i>{{ part.label }}</dt>
                  <dd :title="number(part.value) + ' token'">
                    {{ number(part.value) }}<span class="unit"> token</span>
                  </dd>
                </div>
              </dl>
            </section>
            <p v-if="!detail.meta.length && !detail.counts.length && !detail.composition" class="muted">
              该记录没有可显示的字段。
            </p>
            <div class="drawer-actions">
              <button type="button" @click="copyStats"><Copy />复制统计</button>
              <button v-if="detail.projectPath" type="button" @click="copyProjectPath(detail.projectPath)">
                <Copy />复制完整路径
              </button>
            </div>
            <p
              class="copyfeedback"
              :class="{ error: drawerFeedbackError }"
              role="status"
              aria-live="polite"
            >{{ drawerFeedback }}</p>
          </div>
        </div>
      </dialog>
    </Teleport>

    <table class="history" :aria-rowcount="rows.length + 1">
      <colgroup>
        <col v-for="col in visibleColumns" :key="col.key" :style="{ width: (widths[col.key] ?? 72) + 'px' }" />
      </colgroup>
      <thead>
        <tr aria-rowindex="1">
          <th
            v-for="col in visibleColumns"
            :key="col.key"
            :class="{ text: col.kind === 'text', sum: col.key === 'total' }"
          >{{ col.label }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="start" aria-hidden="true" :style="{ height: start * rowHeight + 'px' }"></tr>
        <tr
          v-for="(row, i) in visibleRows"
          :key="start + i"
          v-memo="[row, columnSignature]"
          :aria-rowindex="start + i + 2"
          :data-index="start + i"
          tabindex="0"
          @click="rowClick($event, row.raw)"
          @keydown="rowKeydown($event, row.raw, start + i)"
        >
          <template v-for="col in visibleColumns" :key="col.key">
            <td v-if="col.key === 'time'" class="text time" :title="row.timeTitle">{{ row.timeText }}</td>
            <td v-else-if="col.key === 'agent'" class="text agent" :title="row.agentTitle">{{ row.agentText }}</td>
            <td
              v-else-if="col.key === 'model'"
              class="text model"
              :class="{ missing: row.modelMissing }"
              :title="row.modelTitle"
            >{{ row.modelText }}</td>
            <td v-else-if="col.key === 'project'" class="text project" :title="row.projectTitle">
              <span class="projectcell">
                <span class="projectname">{{ row.projectText }}</span>
                <span
                  v-if="row.projectPath"
                  class="copy-path"
                  role="button"
                  tabindex="0"
                  aria-label="复制完整路径"
                  title="复制完整路径"
                  @click.stop="copyProjectPath(row.projectPath)"
                  @keydown.enter.stop.prevent="copyProjectPath(row.projectPath)"
                  @keydown.space.stop.prevent="copyProjectPath(row.projectPath)"
                ></span>
              </span>
            </td>
            <td
              v-else
              :class="{ missing: row.cells[col.key]?.missing, sum: row.cells[col.key]?.sum }"
              :title="row.cells[col.key]?.title"
            >{{ row.cells[col.key]?.text }}</td>
          </template>
        </tr>
        <tr
          v-if="end < rows.length"
          aria-hidden="true"
          :style="{ height: (rows.length - end) * rowHeight + 'px' }"
        ></tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.tablewrap {
  overflow: auto;
  flex: 1;
  min-height: 110px;
  overscroll-behavior: contain;
  scroll-padding-top: var(--row-height);
  contain: layout style;
}
.tablewrap:focus-visible {
  outline-offset: -2px;
}
.history-toolbar {
  order: -1;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex: none;
  position: relative;
  z-index: 5;
}
.cellfeedback {
  margin-right: auto;
}
.columns-control {
  position: relative;
}
.columns-trigger {
  height: 28px;
  padding: 0 10px;
  gap: 6px;
  font-size: var(--caption);
  border-radius: var(--pill);
  border: 1px solid var(--edge);
  color: var(--muted);
  background: var(--surface);
  box-shadow: var(--shadow);
}
.columns-trigger svg {
  width: 14px;
  height: 14px;
}
.columns-trigger .chev {
  transition: transform 120ms ease;
}
.columns-trigger[aria-expanded='true'] {
  color: var(--text);
  background: var(--raised);
}
.columns-trigger[aria-expanded='true'] .chev {
  transform: rotate(180deg);
}
.columns-menu {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 20;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 172px;
  padding: 8px;
  background: var(--raised);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--float-shadow);
}
.column-option {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 6px;
  border-radius: 6px;
  font-size: var(--caption);
  color: var(--text);
  white-space: nowrap;
  cursor: default;
}
.column-option:hover {
  background: var(--hover);
}
.column-option input {
  width: 15px;
  height: 15px;
  padding: 0;
  margin: 0;
  border-radius: 4px;
  accent-color: var(--accent);
}
.reset-columns {
  height: 28px;
  justify-content: flex-start;
  padding: 4px 6px;
  margin-top: 4px;
  border: 0;
  background: transparent;
  font-size: var(--caption);
}
.reset-columns:enabled:hover {
  background: var(--hover);
  text-decoration: none;
}
.copyfeedback {
  margin: 0;
  font-size: var(--caption);
  color: var(--success);
}
.copyfeedback.error {
  color: var(--danger);
}
table {
  table-layout: fixed;
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
  font-size: var(--caption);
}
td, th {
  height: var(--row-height);
  padding: 0 8px;
  text-align: right;
  white-space: nowrap;
  border-bottom: 1px solid var(--rule);
  background: var(--surface);
}
td {
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
}
th {
  position: sticky;
  top: 0;
  font-weight: 500;
  z-index: 2;
}
td.text, th.text {
  text-align: left;
}
td:first-child, th:first-child {
  position: sticky;
  left: 0;
  padding-left: 16px;
  overflow: visible;
  z-index: 1;
}
th:first-child {
  z-index: 3;
}
/* 阴影跟随固定的时间列，滚回起点后不再分隔数据。 */
td:first-child::after, th:first-child::after {
  content: '';
  position: absolute;
  inset: 0 auto -1px 100%;
  width: 12px;
  pointer-events: none;
  background: linear-gradient(90deg, var(--column-shadow), transparent);
  opacity: 0;
  transition: opacity 150ms ease;
}
.scrolled td:first-child::after, .scrolled th:first-child::after {
  opacity: 1;
}
td:last-child, th:last-child {
  padding-right: 14px;
}
.projectcell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.projectname {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.copy-path {
  position: relative;
  flex: none;
  width: 16px;
  height: 16px;
  border-radius: 4px;
  opacity: 0.55;
  cursor: pointer;
  transition: opacity 120ms ease, background-color 120ms ease;
}
.copy-path::before, .copy-path::after {
  content: '';
  position: absolute;
  width: 8px;
  height: 9px;
  border: 1.5px solid var(--muted);
  border-radius: 2px;
}
.copy-path::before {
  left: 2px;
  top: 5px;
}
.copy-path::after {
  left: 5px;
  top: 2px;
  background: var(--surface);
}
tr:hover .copy-path::after {
  background: var(--row-hover);
}
tr:hover .copy-path, tr:focus-within .copy-path, .copy-path:focus-visible {
  opacity: 1;
}
.copy-path:hover, .copy-path:focus-visible {
  background: var(--hover);
}
.copy-path:focus-visible {
  outline: 2px solid var(--focus);
  outline-offset: 1px;
}
.agent, .model, .sum {
  color: var(--text);
  font-weight: 500;
}
.agent, td.sum {
  font-size: var(--body);
}
.sum {
  font-weight: 600;
}
.missing {
  color: var(--tertiary);
  font-weight: 400;
}
tr[data-index]:focus-visible {
  outline: 2px solid var(--focus);
  outline-offset: -2px;
}
tr:hover td {
  background: var(--row-hover);
}
tr:active td {
  color: var(--accent);
}

.request-drawer {
  position: fixed;
  inset: 0 0 0 auto;
  margin: 0;
  width: min(440px, 100vw);
  max-width: 100vw;
  height: 100dvh;
  max-height: 100dvh;
  padding: 0;
  border: 0;
  border-left: 1px solid var(--border);
  border-radius: 0;
  background: var(--surface);
  color: var(--text);
  font: var(--body)/1.5 -apple-system, BlinkMacSystemFont, 'Segoe UI Variable', 'Segoe UI',
    'PingFang SC', 'Microsoft YaHei UI', 'Microsoft YaHei', sans-serif;
  font-variant-numeric: tabular-nums;
  box-shadow: var(--float-shadow);
  overflow: hidden;
}
.request-drawer[open] {
  display: flex;
  flex-direction: column;
  animation: drawer-in 220ms var(--ease-apple);
}
.request-drawer::backdrop {
  background: var(--scrim);
  -webkit-backdrop-filter: blur(4px);
  backdrop-filter: blur(4px);
  animation: dim 160ms ease;
}
@keyframes drawer-in {
  from {
    opacity: 0.6;
    transform: translateX(100%);
  }
}
@keyframes dim {
  from {
    opacity: 0;
  }
}
.drawer-shell {
  display: flex;
  flex-direction: column;
  min-height: 0;
  height: 100%;
}
.drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex: none;
  padding: 14px 14px 12px 22px;
  border-bottom: 1px solid var(--rule);
}
.drawer-head h2 {
  font-size: var(--heading);
}
.drawer-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 16px 22px 24px;
}
.meta, .counts {
  margin: 0;
  display: grid;
  gap: 10px;
}
.field {
  display: grid;
  grid-template-columns: minmax(64px, max-content) minmax(0, 1fr);
  gap: 12px;
  align-items: baseline;
}
.field dt {
  color: var(--muted);
  font-size: var(--caption);
  white-space: nowrap;
}
.field dd {
  margin: 0;
  min-width: 0;
  color: var(--text);
  font-size: var(--body);
  overflow-wrap: anywhere;
}
.section h3 {
  margin: 0 0 8px;
  color: var(--muted);
  font-size: var(--caption);
  font-weight: 600;
}
.counts .field {
  grid-template-columns: 1fr auto;
}
.counts dd {
  text-align: right;
  white-space: nowrap;
}
.counts .sum dd {
  font-size: var(--label);
  font-weight: 600;
}
.unit {
  color: var(--muted);
  font-size: var(--caption);
  font-weight: 400;
}
.composition-bar {
  display: flex;
  height: 10px;
  margin-bottom: 12px;
  border-radius: var(--pill);
  overflow: hidden;
  background: var(--well);
}
.composition-bar span {
  flex-basis: 0;
  min-width: 0;
}
.part-input {
  background: var(--input-light);
}
.part-cache_read {
  background: var(--read-bar);
}
.part-cache_write {
  background: var(--write-bar);
}
.part-unsplit_input {
  background: var(--tertiary);
}
.part-output {
  background: var(--output-light);
}
.swatch {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 6px;
  border-radius: 2px;
  vertical-align: middle;
}
.drawer-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.drawer-actions button {
  height: var(--control);
  font-size: var(--caption);
}
.drawer-actions svg {
  width: 14px;
  height: 14px;
}
.drawer-body .copyfeedback {
  min-height: 1.2em;
  margin-top: -8px;
}
</style>
