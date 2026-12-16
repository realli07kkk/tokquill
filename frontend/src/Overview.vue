<script setup lang="ts">
import { computed } from 'vue'
import { ChevronRight } from '@lucide/vue'
import { number, note, ratio, value, type Bucket, type Summary } from './data'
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
  { key: 'input_total', title: '输入合计' },
  { key: 'input', title: '普通输入', part: true },
  { key: 'cache_read', title: '缓存读取', part: true },
  { key: 'cache_write', title: '缓存写入', part: true },
  { key: 'output', title: '输出' },
]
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
    <div class="summary">
      <div class="summary-head">
        <h2>总 Token</h2><span>{{ number(summary.event_count) }} 条事件</span>
      </div>
      <strong
        class="figure selectable"
        :class="{ compact: total.length > 11, long: total.length > 16 }"
      >{{ total }}</strong>
      <span v-if="note(summary)" class="quality">{{ note(summary) }}</span>
      <dl>
        <div v-for="m in metrics" :key="m.key" :class="{ part: m.part }">
          <dt>{{ m.title }}</dt>
          <dd class="selectable">
            {{ number(value(summary, m.key)) }}
            <span v-if="note(summary, m.key)" class="quality">{{ note(summary, m.key) }}</span>
          </dd>
        </div>
      </dl>
    </div>
    <UsageChart :rows="daily" :start="start" :end="end" :today="today" />
  </div>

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
                value(b) == null || !Number(value(summary))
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
  <p class="footnote">— 表示未知。已知小计只统计该项有记录的事件。</p>
</template>

<style scoped>
.overview {
  display: grid;
  grid-template-columns: minmax(228px, 32%) minmax(0, 1fr);
  gap: var(--gutter);
  padding: clamp(22px, 4vh, 40px) 0;
  border-bottom: 1px solid var(--line);
}
.summary {
  border-right: 1px solid var(--line);
  padding-right: var(--gutter);
}
.summary-head, dl div, .distribution, .share {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.summary-head span, .footnote {
  font-size: var(--caption);
  color: var(--muted);
}
.figure {
  display: block;
  font-size: clamp(1.875rem, 3.1vw, 2.625rem);
  line-height: 1.25;
  letter-spacing: -0.03em;
  margin-top: 6px;
  overflow-wrap: anywhere;
}
.figure.compact {
  font-size: clamp(1.35rem, 2vw, 1.875rem);
}
.figure.long {
  font-size: var(--heading);
}
.quality {
  display: block;
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
dl {
  margin: 18px 0 0;
}
dl div {
  min-height: 29px;
  align-items: baseline;
  font-weight: 500;
}
dt {
  flex: none;
}
dd {
  margin: 0;
  text-align: right;
  font-size: var(--label);
  font-weight: 600;
  overflow-wrap: anywhere;
}
.part {
  position: relative;
  padding-left: 18px;
  font-weight: 400;
  color: var(--muted);
  min-height: 25px;
}
.part::before {
  content: '';
  position: absolute;
  inset: 0 auto 0 4px;
  width: 1px;
  background: var(--line);
}
.part dd {
  font-size: var(--body);
  font-weight: 400;
}
dl div:last-child {
  margin-top: 6px;
  min-height: 0;
}
.distribution {
  padding-block: 21px 14px;
}
.breakdown {
  overflow: auto;
}
table {
  width: 100%;
  border-collapse: collapse;
}
th, td {
  padding-inline: clamp(8px, 1.1vw, 16px);
  white-space: nowrap;
  text-align: right;
}
th {
  background: var(--surface);
  font-size: var(--caption);
  font-weight: 500;
  height: 34px;
  border-block: 1px solid var(--line);
}
td {
  padding-block: 7px;
  border-bottom: 1px solid var(--rule);
}
td:first-child, th:first-child {
  text-align: left;
  width: 24%;
}
td:last-child, th:last-child {
  width: 24px;
  color: var(--muted);
  padding-left: 0;
}
tr:hover td, tr:focus-within td {
  background: var(--hover);
}
tr:active td {
  background: var(--selection);
}
.link {
  max-width: clamp(112px, 17vw, 320px);
  color: var(--text);
  font-weight: 500;
}
tr:hover .link, tr:focus-within .link, tr:hover svg {
  color: var(--accent);
  text-decoration: none;
}
.sum {
  font-weight: 600;
}
.share {
  width: clamp(110px, 13vw, 200px);
  margin-left: auto;
  font-size: var(--caption);
}
.share span {
  width: calc(100% - 54px);
  height: 5px;
  background: var(--line);
  border-radius: 2px;
  overflow: hidden;
}
.share i {
  display: block;
  height: 100%;
  background: var(--accent);
}
.footnote {
  margin-top: 13px;
}
@media (min-height: 760px) {
  dl { margin-top: 24px; }
  dl div { min-height: 34px; }
  .part { min-height: 30px; }
  .distribution { padding-block: 24px 16px; }
  td { padding-block: 9px; }
}
@media (max-height: 690px) {
  .overview { padding-block: 20px; }
  .distribution { padding-top: 14px; }
}
@media (max-width: 730px) {
  .overview {
    grid-template-columns: minmax(0, 1fr);
  }
  .summary {
    border: 0;
    padding: 0;
  }
}
</style>
