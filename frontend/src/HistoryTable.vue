<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { number, time, project, windowRows, rowHeight, type Agent, type Page } from './data'

const props = defineProps<{ rows: Page['rows']; agents: Agent[] }>()
const viewport = ref<HTMLElement>()
const top = ref(0)
const height = ref(500)
const visible = computed(() => windowRows(props.rows.length, top.value, height.value))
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
// 按整页预留数字宽度，虚拟行切换时保持列对齐。大数优先横向滚动，不截断。
const widths = computed(() => columns.map(({ key }) => {
  const digits = Math.max(...props.rows.map((row) => row[key]?.length ?? 0))
  const separators = Math.floor((digits - 1) / 3)
  return Math.max(74, 20 + (digits + separators) * 8)
}))
const resize = new ResizeObserver(([entry]) => {
  height.value = entry.contentRect.height
})
onMounted(() => resize.observe(viewport.value!))
onUnmounted(() => resize.disconnect())
function scroll() {
  top.value = viewport.value!.scrollTop
}
</script>

<template>
  <div
    ref="viewport"
    class="tablewrap"
    role="region"
    aria-label="用量明细"
    tabindex="0"
    @scroll.passive="scroll"
  >
    <table class="history" :aria-rowcount="rows.length + 1">
      <colgroup>
        <col style="width: 124px" />
        <col style="width: 102px" />
        <col style="width: 144px" />
        <col style="width: 104px" />
        <col v-for="(col, i) in columns" :key="col.key" :style="{ width: widths[i] + 'px' }" />
      </colgroup>
      <thead>
        <tr aria-rowindex="1">
          <th>时间 · UTC</th>
          <th>Agent</th>
          <th>模型</th>
          <th>项目</th>
          <th v-for="col in columns" :key="col.key">{{ col.label }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-if="visible.start"
          aria-hidden="true"
          :style="{ height: visible.start * rowHeight + 'px' }"
        ></tr>
        <tr
          v-for="(row, i) in rows.slice(visible.start, visible.end)"
          :key="visible.start + i"
          :aria-rowindex="visible.start + i + 2"
          :style="{ height: rowHeight + 'px' }"
        >
          <td>{{ time(row.at_ms) }}</td>
          <td :title="names.get(row.agent_id!) ?? row.agent_id!">
            {{ names.get(row.agent_id!) ?? row.agent_id }}
          </td>
          <td :title="row.model ?? ''">{{ row.model ?? '—' }}</td>
          <td class="muted">{{ project(row.project_key) }}</td>
          <td
            v-for="{ key } in columns"
            :key="key"
            :class="{ muted: row[key] == null, sum: key === 'total' }"
          >{{ number(row[key]) }}</td>
        </tr>
        <tr
          v-if="visible.end < rows.length"
          aria-hidden="true"
          :style="{ height: (rows.length - visible.end) * rowHeight + 'px' }"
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
  scroll-padding-top: 34px;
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
  padding: 0 8px;
  text-align: right;
  white-space: nowrap;
  border-bottom: 1px solid var(--rule);
}
td {
  overflow: hidden;
  text-overflow: ellipsis;
  background: var(--canvas);
}
th {
  position: sticky;
  top: 0;
  height: 34px;
  font-weight: 500;
  background: var(--surface);
  z-index: 2;
  border-bottom-color: var(--line);
}
td:nth-child(-n + 4), th:nth-child(-n + 4) {
  text-align: left;
}
td:first-child, th:first-child {
  position: sticky;
  left: 0;
  padding-left: 16px;
  border-right: 1px solid var(--rule);
  z-index: 1;
}
th:first-child {
  z-index: 3;
}
td:last-child, th:last-child {
  padding-right: 14px;
}
.sum {
  font-weight: 600;
}
tr:hover td {
  background: var(--sidebar);
}
tr:active td {
  background: var(--sidebar);
  color: var(--accent);
}
</style>
