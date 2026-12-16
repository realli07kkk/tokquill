// 仅供 Vite 本机界面测试。生产入口不导入此文件。
import { createApp } from 'vue'
import App from '../src/App.vue'
import { day, type Backend, type Metric } from '../src/data'
const options = new URLSearchParams(location.search)
const empty = options.has('empty')
const partial = options.has('partial')
let queryFailure = options.has('retry')
const agents = ['Codex', 'Claude Code'].map((name, i) => ({
  agent_id: i ? 'builtin.claude-code' : 'builtin.codex',
  name,
  origin: 'builtin',
  enabled: !empty && !options.has('retry'),
  authorized: !empty,
  trusted: true,
  roots: empty ? '0' : '1',
  version: '0.1.0',
}))
if (options.has('plugin')) {
  agents.push({
    ...agents[0],
    agent_id: 'custom.example',
    name: '示例插件',
    origin: 'custom',
  })
}
const source = options.has('long') ? '/example/' + 'sample-project/'.repeat(15) : '/example/source'
let interval = '30'
let stop: (() => void) | undefined
const row = (key: string, n: number) => {
  const metric = (sum: number): Metric => ({
    sum: String(sum),
    known: String(n * 14),
    quality: 'Complete',
  })
  return {
    key,
    event_count: String(n * 14),
    metrics: {
      input: partial ? { sum: null, known: '0', quality: 'Unknown' } : metric(8000 * n),
      input_total: metric(64020 * n),
      output: metric(19530 * n),
      total: partial
        ? { sum: String(83550 * n), known: String(n * 12), quality: 'Partial' }
        : metric(83550 * n),
      cache_read: metric(52820 * n),
      cache_write: metric(3200 * n),
    },
  }
}
const api = {
  async pick() {
    return source
  },
  async call(op: string, r: any = {}) {
    switch (op) {
      case 'status':
        return {
          version: '0.1.0',
          agents,
          coverage: empty ? 'none' : options.has('incomplete') ? 'partial' : 'complete',
          scan_interval_seconds: interval,
          scans: empty
            ? []
            : agents.map((a) => ({
                agent_id: a.agent_id,
                last_success_ms: String(Date.now()),
                result: 'success',
                inserted: '0',
                skipped: '0',
              })),
          tombstones: '321',
          database_bytes: '234567',
          wal_bytes: '1000',
        }
      case 'overview': {
        if (queryFailure) {
          queryFailure = false
          throw { code: 'BUSY', message: '工作区忙，请稍后重试' }
        }
        const g = r.filter.group_by
        return {
          ...row('', empty ? 0 : 16),
          groups: empty
            ? []
            : g === 'day'
              ? [6, 10, 7, 13, 4, 9, 16]
                  .map((n, i) => row(day(i - 6), n))
                  .filter((b) => b.key >= r.filter.from && b.key < r.filter.to)
              : agents.map((a, i) =>
                  row(
                    g === 'agent'
                      ? a.agent_id
                      : g === 'project'
                        ? 'abcde' + i
                        : i
                          ? 'claude-test'
                          : options.has('long') ? 'example-model-'.repeat(8) : 'gpt-test',
                    i ? 5 : 11,
                  ),
                ),
        }
      }
      case 'recent':
        return {
          rows: Array.from({ length: empty ? 0 : r.filter.cursor ? 14 : 50 }, (_, i) => ({
            agent_id: agents[i % 2].agent_id,
            at_ms: String(Date.now() - (i + (r.filter.cursor ? 50 : 0)) * 360000),
            model: options.has('long') ? 'example-model-'.repeat(8) : i % 2 ? 'claude-test' : 'gpt-test',
            project_key: 'abcdef0123456789',
            input: '10',
            cache_read: '70',
            cache_write: '20',
            total: String(112 + i),
            input_total: '100',
            output: String(12 + i),
            latency_ms: i % 2 ? null : String(i),
          })),
          next_cursor: r.filter.cursor || empty ? '' : 'next',
          truncated: options.has('archived'),
          retained_from: day(-29),
        }
      case 'settings':
        return { workspace: source, config: { agents: {} } }
      case 'interval':
        interval = String(r.interval)
        return {}
      case 'inspect':
        return {
          agent_id: 'custom.example',
          display_name: '示例插件',
          version: '1.0.0',
          entry: 'example',
          signature: 'intact',
          fingerprint: '1234567890abcdef'.repeat(4),
        }
      case 'rescan':
        if (options.has('slow')) {
          await new Promise<void>((resolve) => { stop = resolve })
          throw { code: 'CANCELLED' }
        }
        return { results: [] }
      case 'progress':
        return '8'
      case 'cancel':
        stop?.()
        return {}
    }
  },
} as Backend
createApp(App, { api }).mount('#app')
