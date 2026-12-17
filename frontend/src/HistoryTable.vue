<script setup lang="ts">
import { computed, onActivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { displayWidth, number, tokens, time, project, windowRows, rowHeight, type Agent, type Page } from './data'

const props = defineProps<{ rows: Page['rows']; agents: Agent[]; projectPaths: Record<string, string> }>()
const viewport = ref<HTMLElement>()
const scrolled = ref(false)
const height = ref(500)
const start = ref(0)
const end = ref(0)
let scrollTop = 0

function syncWindow() {
  const next = windowRows(props.rows.length, scrollTop, height.value)
  if (next.start !== start.value) start.value = next.start
  if (next.end !== end.value) end.value = next.end
}
watch([() => props.rows.length, height], syncWindow, { immediate: true })
watch(
  () => props.rows,
  () => {
    scrollTop = 0
    if (viewport.value) {
      viewport.value.scrollTop = 0
      viewport.value.scrollLeft = 0
    }
    scrolled.value = false
    syncWindow()
  },
)

const names = computed(() => new Map(props.agents.map((a) => [a.agent_id, a.name])))
const columns = [
  { key: 'input_total', label: '输入合计' },
  { key: 'output', label: '输出' },
  { key: 'total', label: '总 Token' },
  { key: 'input', label: '普通输入' },
  { key: 'cache_read', label: '缓存读' },
  { key: 'cache_write', label: '缓存写' },
  { key: 'latency_ms', label: '时延 ms' },
]
const formatCell = (key: string, v: string | null) =>
  key === 'latency_ms' ? number(v) : tokens(v)
const cellTitle = (key: string, v: string | null) =>
  v == null ? undefined : key === 'latency_ms' ? number(v) + ' ms' : number(v) + ' token'

const formattedRows = computed(() =>
  props.rows.map((row) => ({
    timeText: time(row.at_ms),
    agentText: names.value.get(row.agent_id!) ?? row.agent_id!,
    modelMissing: row.model == null,
    modelTitle: row.model ?? '',
    modelText: row.model ?? '—',
    projectText: project(row.project_key, props.projectPaths),
    cells: columns.map(({ key }) => ({
      key,
      missing: row[key] == null,
      sum: key === 'total',
      title: cellTitle(key, row[key]),
      text: formatCell(key, row[key]),
    })),
  })),
)
const visibleRows = computed(() => formattedRows.value.slice(start.value, end.value))

// 按整页预留数字宽度，虚拟行切换时保持列对齐。大数优先横向滚动，不截断。
const widths = computed(() =>
  columns.map(({ key, label }, ci) => {
    const headerWidth = displayWidth(label)
    let cellWidth = 0
    for (const row of formattedRows.value) {
      const w = displayWidth(row.cells[ci].text)
      if (w > cellWidth) cellWidth = w
    }
    const padding = key === 'latency_ms' ? 24 : 18
    return Math.max(72, padding + Math.max(headerWidth, cellWidth))
  }),
)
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
  const el = viewport.value
  if (!el) return
  if (el.clientHeight > 0 && el.clientHeight !== height.value) height.value = el.clientHeight
  scrollTop = el.scrollTop
  scrolled.value = el.scrollLeft > 0
  syncWindow()
})
onUnmounted(() => {
  resize.disconnect()
})
function scroll() {
  const el = viewport.value
  if (!el) return
  scrollTop = el.scrollTop
  const nextScrolled = el.scrollLeft > 0
  if (nextScrolled !== scrolled.value) scrolled.value = nextScrolled
  syncWindow()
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
    <table class="history" :aria-rowcount="rows.length + 1">
      <colgroup>
        <col style="width: 122px" />
        <col style="width: 92px" />
        <col style="width: 124px" />
        <col style="width: 132px" />
        <col v-for="(col, i) in columns" :key="col.key" :style="{ width: widths[i] + 'px' }" />
      </colgroup>
      <thead>
        <tr aria-rowindex="1">
          <th>时间</th>
          <th>Agent</th>
          <th>模型</th>
          <th>项目</th>
          <th v-for="col in columns" :key="col.key" :class="{ sum: col.key === 'total' }">{{ col.label }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-if="start"
          aria-hidden="true"
          :style="{ height: start * rowHeight + 'px' }"
        ></tr>
        <tr
          v-for="(row, i) in visibleRows"
          :key="start + i"
          v-memo="[row]"
          :aria-rowindex="start + i + 2"
        >
          <td>{{ row.timeText }}</td>
          <td class="agent" :title="row.agentText">
            {{ row.agentText }}
          </td>
          <td class="model" :class="{ missing: row.modelMissing }" :title="row.modelTitle">
            {{ row.modelText }}
          </td>
          <td :title="row.projectText">{{ row.projectText }}</td>
          <td
            v-for="cell in row.cells"
            :key="cell.key"
            :class="{ missing: cell.missing, sum: cell.sum }"
            :title="cell.title"
          >{{ cell.text }}</td>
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
td:nth-child(-n + 4), th:nth-child(-n + 4) {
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
tr:hover td {
  background: var(--row-hover);
}
tr:active td {
  color: var(--accent);
}
</style>
