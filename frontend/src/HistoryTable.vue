<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { number, time, project, windowRows, rowHeight, type Agent, type Page } from './data'

const props = defineProps<{ rows: Page['rows']; agents: Agent[] }>()
const viewport = ref<HTMLElement>()
const top = ref(0),
  height = ref(500)
const visible = computed(() => windowRows(props.rows.length, top.value, height.value))
const names = computed(() => new Map(props.agents.map((a) => [a.agent_id, a.name])))
const columns: Record<string, string> = {
  input: '普通输入',
  cache_read: '缓存读',
  cache_write: '缓存写',
  input_total: '输入合计',
  output: '输出',
  total: '总量',
  latency_ms: '时延 ms',
}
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
        <col style="width: 125px" />
        <col style="width: 125px" />
        <col style="width: 116px" />
        <col style="width: 160px" />
        <col span="7" style="width: 98px" />
      </colgroup>
      <thead>
        <tr aria-rowindex="1">
          <th>时间 · UTC</th>
          <th>Agent</th>
          <th>项目</th>
          <th>模型</th>
          <th v-for="v in columns" :key="v">{{ v }}</th>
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
          <td :title="names.get(row.agent_id!)">{{ names.get(row.agent_id!) ?? row.agent_id }}</td>
          <td>{{ project(row.project_key) }}</td>
          <td :title="row.model ?? ''">{{ row.model ?? '—' }}</td>
          <td v-for="(_, k) in columns" :key="k" :title="number(row[k])">{{ number(row[k]) }}</td>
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
.history {
  table-layout: fixed;
  min-width: 1212px;
}
td {
  overflow: hidden;
  text-overflow: ellipsis;
}
td:nth-child(-n + 4),
th:nth-child(-n + 4) {
  text-align: left;
}
</style>
