<script setup lang="ts">
import { computed } from 'vue'
import { ChevronRight } from '@lucide/vue'
import { composition, number, note, ratio, value, type Bucket, type Summary } from './data'
import Segments from './Segments.vue'
import UsageChart from './UsageChart.vue'

const props = defineProps<{
  summary: Summary
  daily: Bucket[]
  start: string
  end: string
  today: boolean
  group: string
  names: Record<string, string>
  label: (key: string | null, by: string) => string | null
  pending: boolean
  failed: boolean
}>()
const emit = defineEmits<{ 'update:group': [group: string]; drill: [bucket: Bucket] }>()
const dimensions = computed(() =>
  Object.entries(props.names).map(([value, label]) => ({ value, label })),
)
const metrics = [
  { key: 'input', title: '普通输入' },
  { key: 'cache_read', title: '缓存读取' },
  { key: 'cache_write', title: '缓存写入' },
  { key: 'output', title: '输出' },
] as const
const parts = computed(() => composition(props.summary))
const compositionLabel = computed(() => {
  if (!parts.value) {
    if (props.summary.event_count === '0') return '无事件'
    return value(props.summary) === '0' && !note(props.summary)
      ? '总量为零，无占比'
      : '数据不完整，暂不显示构成占比'
  }
  return metrics.map(({ key, title }) =>
    title + ' ' + ratio(value(props.summary, key), value(props.summary)).toFixed(1) + '%',
  ).join('，')
})
const groups = computed(() =>
  [...props.summary.groups].sort((a, b) =>
    Number(BigInt(value(b) ?? '0') - BigInt(value(a) ?? '0')),
  ),
)
const total = computed(() => number(value(props.summary)))
function drill(event: MouseEvent, bucket: Bucket) {
  // 允许拖选数字后用系统菜单复制，松开鼠标时留在当前页。
  if (event.detail && window.getSelection()?.type === 'Range') return
  emit('drill', bucket)
}
</script>

<template>
  <div class="overview">
    <section class="card summary">
      <div class="summary-head">
        <h2>总 Token</h2>
        <span>{{ number(summary.event_count) }} 次请求</span>
      </div>
      <div class="summary-main">
        <strong class="figure selectable" :class="{ long: total.length > 16, muted: value(summary) == null }">
          {{ total }}
        </strong>
        <span v-if="note(summary)" class="quality">{{ note(summary) }}</span>
        <div class="input-total">
          输入合计 <strong class="selectable">{{ number(value(summary, 'input_total')) }}</strong>
          <span v-if="note(summary, 'input_total')" class="quality">{{ note(summary, 'input_total') }}</span>
        </div>
      </div>
      <div
        class="composition"
        role="img"
        :aria-label="'Token 构成，' + compositionLabel"
        :title="compositionLabel"
      >
        <template v-if="parts">
          <i
            v-for="m in metrics"
            :key="m.key"
            :class="m.key"
            :style="{ flexGrow: parts[m.key] }"
          ></i>
        </template>
      </div>
      <dl>
        <div v-for="m in metrics" :key="m.key">
          <dt><i :class="parts ? m.key : undefined"></i>{{ m.title }}</dt>
          <dd class="selectable">
            {{ number(value(summary, m.key)) }}
            <span v-if="note(summary, m.key)" class="quality">{{ note(summary, m.key) }}</span>
          </dd>
        </div>
      </dl>
    </section>
    <UsageChart :rows="daily" :start="start" :end="end" :today="today" />
    <section class="card distribution-card">
      <div class="distribution">
        <h2>用量分布</h2>
        <Segments
          label="用量分组"
          :items="dimensions"
          :model-value="group"
          @update:model-value="$emit('update:group', $event)"
        />
      </div>
      <div v-if="pending" class="blank" role="status">{{ failed ? '无法读取分组' : '正在读取分组…' }}</div>
      <div v-else-if="!groups.length" class="blank">所选日期和筛选条件下没有事件</div>
      <div v-else class="breakdown">
        <table aria-label="用量分布">
          <thead>
            <tr>
              <th>{{ names[group] }}</th>
              <th>事件数</th>
              <th>输入合计</th>
              <th>输出</th>
              <th>总 Token</th>
              <th>已知总量占比</th>
              <th aria-label="查看明细"></th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="b in groups"
              :key="b.key ?? -1"
              @click="drill($event, b)"
            >
              <td>
                <button
                  class="link"
                  :title="b.key || undefined"
                  :aria-label="'查看明细 · ' + label(b.key, group)"
                >
                  <span class="truncate">{{ label(b.key, group) }}</span>
                </button>
              </td>
              <td>{{ number(b.event_count) }}</td>
              <td v-for="m in ['input_total', 'output', 'total']" :key="m" :class="{ sum: m === 'total' }">
                {{ number(value(b, m)) }}
                <span v-if="note(b, m)" class="quality">{{ note(b, m) }}</span>
              </td>
              <td>
                <div class="share">
                  <span><i :style="{ width: ratio(value(b), value(summary)) + '%' }"></i></span>
                  {{
                    value(b) == null || value(summary) == null || value(summary) === '0'
                      ? '—'
                      : ratio(value(b), value(summary)).toFixed(1) + '%'
                  }}
                </div>
              </td>
              <td><ChevronRight /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
  <p class="footnote">— 表示未知。已知小计只统计该项有记录的事件。</p>
</template>

<style scoped>
.overview {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space);
}
.summary {
  padding: var(--space) var(--inset);
}
.summary-head, .summary-main, .distribution, .share {
  display: flex;
  align-items: center;
  gap: 10px;
}
.summary-head, .input-total, dt, .footnote {
  font-size: var(--caption);
  color: var(--muted);
}
.summary-head h2 {
  font-size: inherit;
  font-weight: 500;
}
.summary-head span {
  background: var(--hover);
  border-radius: var(--pill);
  padding: 2px 9px;
}
.summary-main {
  margin-top: 4px;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 12px;
}
.figure {
  font-family: 'SF Pro Display', -apple-system, BlinkMacSystemFont, 'Segoe UI Variable', sans-serif;
  font-weight: 650;
  font-size: clamp(2.75rem, 4.2vw, 3.25rem);
  line-height: 1.08;
  letter-spacing: -0.04em;
  overflow-wrap: anywhere;
}
.figure.long {
  font-size: clamp(1.75rem, 3.3vw, 2.5rem);
}
.input-total {
  margin-left: auto;
  text-align: right;
}
.input-total strong {
  color: var(--text);
  margin-left: 4px;
  font-size: var(--label);
}
.quality {
  display: block;
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
.input-total .quality, dd .quality {
  display: inline;
  margin-left: 4px;
}
.composition {
  display: flex;
  margin: var(--space) 0 12px;
  height: 8px;
  background: var(--well);
  border-radius: var(--pill);
  overflow: hidden;
}
.composition i {
  flex-basis: 0;
  transition: flex-grow 240ms var(--ease-apple);
}
dl {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  margin: 0;
}
dt {
  display: flex;
  align-items: center;
  gap: 6px;
}
dt i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--quiet);
}
.input {
  background: var(--input-bar);
}
.cache_read {
  background: var(--read-bar);
}
.cache_write {
  background: var(--write-bar);
}
.output {
  background: var(--focus);
}
dd {
  margin: 2px 0 0;
  font-size: var(--heading);
  font-weight: 600;
  line-height: 1.3;
  overflow-wrap: anywhere;
}
.distribution-card {
  padding-block: var(--space) 6px;
}
.distribution, .share {
  justify-content: space-between;
}
.distribution {
  padding: 0 var(--inset) 8px;
}
.breakdown {
  overflow: auto;
}
table {
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
}
th, td {
  padding-inline: clamp(6px, 1vw, 16px);
  white-space: nowrap;
  text-align: right;
}
th {
  font-size: var(--caption);
  font-weight: 500;
  height: 30px;
}
td {
  padding-block: 6px;
  color: var(--muted);
  transition: background-color 150ms ease;
}
td:first-child, th:first-child {
  text-align: left;
  padding-left: var(--inset);
  width: 24%;
}
td:last-child, th:last-child {
  width: 24px;
  color: var(--tertiary);
  padding: 0 var(--inset) 0 0;
}
tr:hover td, tr:focus-within td {
  background: var(--hover);
}
tr:active td {
  background: var(--selection);
}
.link {
  max-width: clamp(112px, 16vw, 320px);
  color: var(--text);
  font-weight: 500;
}
tr:hover .link, tr:focus-within .link, tr:hover svg {
  color: var(--accent);
  text-decoration: none;
}
td svg {
  transition: transform 150ms var(--ease-apple), color 150ms ease;
}
@media (prefers-reduced-motion: no-preference) {
  tr:hover svg, tr:focus-within svg {
    transform: translateX(2px);
  }
}
.sum {
  font-weight: 600;
  color: var(--text);
}
.share {
  width: clamp(110px, 13vw, 200px);
  margin-left: auto;
  font-size: var(--caption);
  color: var(--text);
}
.share span {
  width: calc(100% - 54px);
  height: 6px;
  background: var(--well);
  border-radius: var(--pill);
  overflow: hidden;
}
.share i {
  display: block;
  height: 100%;
  background: linear-gradient(90deg, var(--input-bar), var(--focus));
  border-radius: inherit;
}
.footnote {
  margin: 10px 4px 0;
}
@media (max-height: 740px) {
  .summary-main { margin-top: 0; }
  .composition { margin-block: 8px; }
  .footnote { margin-top: 6px; }
  .figure:not(.long) { font-size: 2.75rem; }
  dd { font-size: var(--label); }
  .distribution-card { padding-block: 10px 4px; }
  .distribution { padding-bottom: 3px; }
  td { padding-block: 2px; line-height: 1.25; }
  th { height: 26px; }
}
@media (max-width: 760px) {
  dl { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
