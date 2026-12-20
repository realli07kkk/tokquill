// 仅供 Vite 本机界面测试。生产入口不导入此文件。
import { createApp } from 'vue'
import App from '../src/App.vue'
import { day, type Backend, type Metric, type Settings } from '../src/data'
const options = new URLSearchParams(location.search)
const empty = options.has('empty')
const partial = options.has('partial')
const holdDaily = options.has('hold-daily')
const incompleteSummary = options.has('incomplete-summary')
let queryFailure = options.has('retry')

type PreviewBridge = {
  dailyHeld: boolean
  dailyServed: boolean
  released: boolean
  releaseDaily: () => void
}
let releaseDailyHold: (() => void) | undefined
const dailyHold = new Promise<void>((resolve) => {
  releaseDailyHold = resolve
})
const previewBridge: PreviewBridge = {
  dailyHeld: false,
  dailyServed: false,
  released: false,
  releaseDaily() {
    previewBridge.released = true
    releaseDailyHold?.()
  },
}
if (holdDaily || options.has('stress')) {
  ;(window as unknown as { __previewBridge?: PreviewBridge }).__previewBridge = previewBridge
}
const agents = ['Codex', 'Claude Code'].map((name, i) => ({
  agent_id: i ? 'builtin.claude-code' : 'builtin.codex',
  name,
  origin: 'builtin',
  enabled: !empty && !options.has('retry'),
  authorized: !empty,
  trusted: true,
  issue: '',
  roots: empty ? '0' : '1',
  version: '0.1.0',
}))
if (options.has('builtins')) {
  for (const [id, name] of [
    ['antigravity', 'Antigravity'],
    ['deepseek-harness', 'DeepSeek Harness'],
    ['icode', 'iCode'],
    ['zcode', 'ZCode'],
  ]) agents.push({ ...agents[0], name, agent_id: 'builtin.' + id })
  agents.sort((a, b) => a.agent_id.localeCompare(b.agent_id))
}
if (options.has('plugin')) {
  agents.push({
    ...agents[0],
    agent_id: 'custom.example.toy',
    name: '示例插件',
    origin: 'custom',
    authorized: !empty && !options.has('pending'),
  })
}
if (options.has('many')) {
  for (let i = 0; i < 20; i++) {
    agents.push({
      ...agents[0],
      agent_id: 'custom.example.source-' + i,
      name: '示例来源 ' + i + (i === 19 ? ' · ' + 'long-name-'.repeat(4) : ''),
      origin: 'custom',
    })
  }
}
const source = options.has('long') ? '/example/' + 'sample-project/'.repeat(15) : '/example/source'
const windows = options.has('windows')
const defaultPath = (path: string) =>
  windows ? 'C:\\Users\\Example\\' + path.replaceAll('/', '\\') : '/Users/Example/' + path
const defaultDirs: Record<string, string> = {
  'builtin.codex': defaultPath('.codex/sessions'),
  'builtin.claude-code': defaultPath('.claude/projects'),
  'builtin.icode': defaultPath(windows ? 'AppData/Roaming/chrys/sessions' : '.chrys/sessions'),
  'builtin.zcode': defaultPath('.zcode/cli/db'),
  'builtin.deepseek-harness': defaultPath('.dsh/sessions'),
  'builtin.antigravity': defaultPath('.gemini/antigravity/conversations'),
  'custom.example.toy': options.has('legacy') ? '' : defaultPath('.example/logs'),
}
const config: Settings['config'] = { digest: '0', agents: {} }
for (const a of agents) {
  if (a.enabled) config.agents[a.agent_id] = { roots: [{ id: '1', path: source }] }
}
let interval = '30'
const scanned = new Set<string>()
let stop: (() => void) | undefined
const row = (key: string, n: number) => {
  const missing: Metric = { sum: null, known: '0', quality: 'Unknown' }
  const metric = (sum: number, incomplete = false): Metric => !n ? missing : ({
    sum: options.has('zero') ? '0' : String(sum),
    known: String(n * (incomplete ? 12 : 14)),
    quality: incomplete ? 'Partial' : 'Complete',
  })
  const outputOnly = options.has('output-only')
  const explicit = outputOnly || options.has('no-parts')
  return {
    key,
    event_count: String(n * 14),
    metrics: {
      input: partial || explicit ? missing : metric(8000 * n),
      input_total: outputOnly ? missing : metric(64020 * n, partial),
      output: metric(19530 * n),
      total: outputOnly ? missing : metric(83550 * n, partial),
      cache_read: outputOnly ? missing : metric(52820 * n),
      cache_write: explicit ? missing : metric(3200 * n),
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
          agents: structuredClone(agents),
          digest: config.digest,
          coverage: agents.some((a) => a.issue) ? 'partial' : empty ? 'none' : options.has('incomplete') ? 'partial' : 'complete',
          scan_interval_seconds: interval,
          scans: agents.filter((a) => !empty || scanned.has(a.agent_id)).map((a) => ({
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
      case 'dashboard': {
        const f = r.filter
        const history = f.group_by === 'history'
        const axis = !history && day(1, f.from) === f.to ? 'hour' : 'day'
        const names = new Set([axis, 'model', history ? 'project' : f.group_by])
        if (f.model) names.add('catalog')
        const entries = await Promise.all([...names].map(async name => {
          const filter = name === 'catalog' ? { ...f, group_by: 'model', model: '' } : { ...f, group_by: name }
          return [name, await api.call('overview', { filter })]
        }))
        return Object.fromEntries(entries)
      }
      case 'overview': {
        if (queryFailure) {
          queryFailure = false
          throw { code: 'BUSY', message: '工作区忙，请稍后重试' }
        }
        const g = r.filter.group_by
        let held = false
        if (
          holdDaily &&
          !previewBridge.dailyHeld &&
          !previewBridge.released &&
          g === 'day' &&
          r.filter.from === day(-6) &&
          r.filter.to === day(1)
        ) {
          previewBridge.dailyHeld = true
          held = true
          await dailyHold
        }
        const modelOf = (i: number) =>
          i > 0
            ? i === 1 ? 'claude-test' : 'custom-' + i
            : options.has('long') ? 'example-model-'.repeat(8) : 'gpt-test'
        const included = agents
          .map((a, i) => ({ ...a, i, model: modelOf(i), units: [11, 5][i] ?? 2 }))
          .filter((a) => !r.filter.agent || r.filter.agent === a.agent_id)
          .filter((a) => !r.filter.model || r.filter.model === a.model)
        const units = included.reduce((sum, a) => sum + a.units, 0)
        const summary = {
          ...row('', empty ? 0 : units),
          coverage:
            incompleteSummary && g !== 'hour' && g !== 'day' ? 'partial' : 'complete',
          groups: empty || !units
            ? []
            : g === 'hour'
              ? [
                  [0, 6],
                  [4, 10],
                  [8, 7],
                  [12, 13],
                  [16, 4],
                  [20, 9],
                  [23, 16],
                ].map(([h, n]) =>
                  row(`${r.filter.from} ${String(h).padStart(2, '0')}`, Math.max(1, Math.round((n * units) / 16))),
                )
              : g === 'day'
              ? [6, 10, 7, 13, 4, 9, 16]
                  .map((n, i) => row(day(i - 6), Math.max(1, Math.round((n * units) / 16))))
                  .filter((b) => b.key >= r.filter.from && b.key < r.filter.to)
              : included.map(({ agent_id, model, i, units }) =>
                  row(
                    g === 'agent'
                      ? agent_id
                      : g === 'project'
                        ? 'abcde' + i
                        : model,
                    units,
                  ),
                ),
        }
        if (options.has('stress')) {
          if (g === 'project') {
            if (!previewBridge.released) await dailyHold
            summary.groups = Array.from({ length: 500 }, (_, i) => row('project-' + i, 500 - i))
          }
          if (g === 'day') {
            summary.groups = Array.from({ length: 1095 }, (_, i) => row(day(-i), i + 1))
              .filter(b => b.key >= r.filter.from && b.key < r.filter.to)
          }
        }
        if (held) previewBridge.dailyServed = true
        return summary
      }
      case 'recent': {
        const rows = Array.from({ length: empty ? 0 : r.filter.cursor ? 14 : r.filter.agent ? 32 : 50 }, (_, i) => ({
          agent_id: r.filter.agent || agents[i % 2].agent_id,
          at_ms: String(Date.now() - (i + (r.filter.cursor ? 50 : 0)) * 360000),
          model: r.filter.model || (options.has('long') ? 'example-model-'.repeat(8) : i % 2 ? 'claude-test' : 'gpt-test'),
          project_key: 'abcdef0123456789',
          input: options.has('large') ? String(9007199254740889 - i) : '10',
          cache_read: '70',
          cache_write: '20',
          total: options.has('large') ? '9007199254740991' : String(112 + i),
          input_total: options.has('large') ? String(9007199254740979 - i) : '100',
          output: String(12 + i),
          latency_ms: i % 2 ? null : String(i),
        }))
        return {
          rows,
          next_cursor: r.filter.cursor || empty || r.filter.agent || r.filter.model ? '' : 'next',
          truncated: options.has('archived'),
          retained_from: day(-29),
        }
      }
      case 'settings':
        return {
          workspace: source,
          default_dirs: defaultDirs,
          fingerprints: { 'custom.example.toy': 'mock-fingerprint' },
          config: structuredClone(config),
        }
      case 'projects':
        if (options.has('stress')) {
          return Object.fromEntries(Array.from({ length: 500 }, (_, i) => ['project-' + i, '/sample/project-' + i]))
        }
        return {
          abcde0: '/Users/Example/workspace/tokquill',
          abcde1: '/Users/Example/workspace/demo-app',
          abcdef0123456789: '/Users/Example/workspace/tokquill',
        }
      case 'enable':
      case 'disable': {
        const a = agents.find((item) => item.agent_id === r.agent_id)!
        if (r.digest !== config.digest) throw { code: 'CONFIG_CHANGED' }
        if (op === 'enable') {
          if (a.origin === 'custom' && r.fingerprint !== 'mock-fingerprint') throw { code: 'UNTRUSTED_PLUGIN' }
          if (options.has('missing') && r.roots.includes(defaultDirs[a.agent_id])) {
            throw { code: 'SOURCE_DENIED' }
          }
          config.agents[a.agent_id] = {
            roots: r.roots.map((path: string, i: number) => ({ id: String(i), path })),
          }
          a.roots = String(r.roots.length)
        }
        a.enabled = a.authorized = op === 'enable'
        config.digest = String(Number(config.digest) + 1)
        return {}
      }
      case 'interval':
        interval = String(r.interval)
        return {}
      case 'inspect':
        return {
          agent_id: 'custom.example.toy',
          display_name: '示例插件',
          default_dir: '.example/logs',
          version: '1.0.0',
          entry: 'example',
          signature: 'intact',
          fingerprint: '1234567890abcdef'.repeat(4),
        }
      case 'rescan':
        if (r.agent_id) scanned.add(r.agent_id)
        if (r.agent_id === 'builtin.antigravity' && options.has('mixed')) {
          agents.find((a) => a.agent_id === r.agent_id)!.issue = 'PARTIAL_SCAN'
          throw { code: 'PARTIAL_SCAN', message: '来源扫描未完成' }
        }
        if (options.has('slow')) {
          await new Promise<void>((resolve) => { stop = resolve })
          throw { code: 'CANCELLED' }
        }
        if (options.has('new-events')) return { results: [{ inserted: '2' }, { inserted: '17' }] }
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
