// 仅供 Vite 本机界面测试。生产入口不导入此文件。
import { createApp } from 'vue'
import App from '../src/App.vue'
import { day, type Backend } from '../src/data'
const empty = location.search === '?empty'
const agents = ['Codex', 'Claude Code'].map((name, i) => ({
  agent_id: i ? 'builtin.claude-code' : 'builtin.codex',
  name,
  origin: 'builtin',
  enabled: !empty,
  authorized: !empty,
  trusted: true,
  roots: empty ? '0' : '1',
  version: '0.1.0',
}))
const metric = (sum: number) => ({ sum: String(sum), known: '28', quality: 'Complete' })
const row = (key: string, n: number) => ({
  key,
  event_count: String(n * 14),
  metrics: {
    input_total: metric(64020 * n),
    output: metric(19530 * n),
    total: metric(83550 * n),
    cache_read: metric(52820 * n),
    cache_write: metric(3200 * n),
  },
})
const api = {
  async pick() {
    return '/example/source'
  },
  async call(op: string, r: any = {}) {
    switch (op) {
      case 'status':
        return {
          version: '0.1.0',
          agents,
          coverage: empty ? 'none' : 'complete',
          scan_interval_seconds: '30',
          scans: empty
            ? []
            : agents.map((a) => ({ agent_id: a.agent_id, last_success_ms: String(Date.now()) })),
          tombstones: '321',
          database_bytes: '234567',
          wal_bytes: '1000',
        }
      case 'overview': {
        const g = r.filter.group_by
        return {
          ...row('', empty ? 0 : 16),
          groups: empty
            ? []
            : g === 'day'
              ? [6, 10, 7, 13, 4, 9, 16].map((n, i) => row(day(i - 6), n))
              : agents.map((a, i) =>
                  row(
                    g === 'agent'
                      ? a.agent_id
                      : g === 'project'
                        ? 'abcde' + i
                        : i
                          ? 'claude-test'
                          : 'gpt-test',
                    i ? 5 : 11,
                  ),
                ),
        }
      }
      case 'recent':
        return {
          rows: Array.from({ length: 50 }, (_, i) => ({
            agent_id: agents[i % 2].agent_id,
            at_ms: String(Date.now() - i * 360000),
            model: 'test-model',
            total: '112',
            input_total: '100',
            output: '12',
          })),
          next_cursor: r.filter.cursor ? '' : 'next',
        }
      case 'settings':
        return { workspace: '/example', config: { agents: {} } }
      case 'rescan':
        return { results: [] }
    }
  },
} as Backend
createApp(App, { api }).mount('#app')
