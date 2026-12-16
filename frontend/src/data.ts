import type { Request } from '../bindings/github.com/realli07kkk/tokquill/internal/service/models'
export type Metric = { sum: string | null; known: string; quality: 'Unknown' | 'Partial' | 'Complete' }
export type Bucket = { key: string | null; event_count: string; metrics: Record<string, Metric> }
export type Summary = Bucket & { groups: Bucket[]; coverage: string }
export type Agent = {
  agent_id: string
  name: string
  origin: string
  version: string
  trusted: boolean
  enabled: boolean
  authorized: boolean
  roots: string
  issue: string
}
export type Status = {
  version: string
  agents: Agent[]
  coverage: string
  digest: string
  scan_interval_seconds: string
  database_bytes: string
  wal_bytes: string
  tombstones: string
  cleanup: { at_ms: string } | null
  scans: {
    agent_id: string
    result: string
    last_success_ms: string | null
    issue: string
    inserted: string
    skipped: string
  }[]
}
export type Settings = {
  workspace: string
  default_dirs: Record<string, string>
  fingerprints: Record<string, string>
  config: { digest: string; agents: Record<string, { roots: { id: string; path: string }[] }> }
}
export type Plugin = {
  agent_id: string
  version: string
  entry: string
  fingerprint: string
  signature: string
  display_name: string
  default_dir: string
}
export type Page = {
  rows: Record<string, string | null>[]
  next_cursor: string
  retained_from: string
  truncated: boolean
}
export interface Backend {
  pick(): Promise<string>
  call<T>(op: string, opts?: Partial<Request>): Promise<T>
}
export function day(delta = 0, from = new Date().toISOString().slice(0, 10)) {
  return new Date(Date.parse(from) + delta * 86400000).toISOString().slice(0, 10)
}
export function number(v?: string | null) {
  return v == null ? '—' : BigInt(v).toLocaleString('en-US')
}
export function ratio(v: string | null, top: string | null) {
  if (v == null || !top || BigInt(top) === 0n) return 0
  return Number((BigInt(v) * 10000n) / BigInt(top)) / 100
}
export function value(b?: Bucket, key = 'total') {
  return b?.metrics[key]?.sum ?? null
}
// 输入合计可由来源单独报告。只有六项覆盖同一批事件且精确相符时才绘制构成。
export function composition(b: Bucket) {
  const complete = (key: string) => {
    const m = b.metrics[key]
    return m?.quality === 'Complete' && m.known === b.event_count ? m.sum : null
  }
  const input = complete('input')
  const cache_read = complete('cache_read')
  const cache_write = complete('cache_write')
  const output = complete('output')
  const incoming = complete('input_total')
  const total = complete('total')
  if (total == null || total === '0' || b.event_count === '0') return null
  if (input == null || cache_read == null || cache_write == null || output == null || incoming == null)
    return null
  if (BigInt(input) + BigInt(cache_read) + BigInt(cache_write) !== BigInt(incoming)) return null
  if (BigInt(incoming) + BigInt(output) !== BigInt(total)) return null
  return { input, cache_read, cache_write, output }
}
export function note(b?: Bucket, key = 'total') {
  const m = b?.metrics[key]
  if (m?.quality === 'Partial') return '已知小计 · ' + m.known + '/' + b?.event_count
  if (m?.quality === 'Unknown' && b?.event_count !== '0') return '未知'
  return ''
}
export function time(v?: string | null) {
  return v ? new Date(Number(v)).toISOString().slice(5, 19).replace('T', ' ') : '—'
}
export function size(n: string) {
  return (Number(n) / 1048576).toFixed(2) + ' MB'
}
export function project(k?: string | null) {
  return k ? k.slice(0, 10) : '未知项目'
}
export function series(rows: Bucket[], start: string, end: string) {
  const index = new Map(rows.map((r) => [r.key, r]))
  const days = Math.floor((Date.parse(end) - Date.parse(start)) / 86400000) + 1
  if (days > 90) return rows.map((b) => ({ date: b.key!, bucket: b }))
  return Array.from({ length: days }, (_, i) => {
    const date = day(i, start)
    return { date, bucket: index.get(date) }
  })
}

export const rowHeight = 34
export function windowRows(count: number, top: number, height: number) {
  const overscan = 5
  const start = Math.max(
    0,
    Math.min(count - Math.ceil(height / rowHeight), Math.floor(top / rowHeight)) - overscan,
  )
  return { start, end: Math.min(count, start + Math.ceil(height / rowHeight) + 2 * overscan) }
}

// 刻度用整数计算，缩写仅用于纵轴。柱高、详情和分布仍使用原始十进制值。
export function scale(rows: Bucket[]) {
  const max = rows.reduce((peak, row) => {
    const n = BigInt(value(row) ?? 0)
    return n > peak ? n : peak
  }, 0n)
  const quarter = (max + 3n) / 4n
  const unit = 10n ** BigInt(String(quarter).length - 1)
  const step = [10n, 15n, 20n, 25n, 30n, 40n, 50n, 60n, 75n, 80n, 100n]
    .map((n) => (n * unit + 9n) / 10n)
    .find((n) => n >= quarter)!
  const ceiling = 4n * step
  const power = Math.floor((String(ceiling).length - 1) / 3)
  const suffix = ['', 'K', 'M', 'B', 'T', 'P', 'E'][power]
  const ticks = [4n, 3n, 2n, 1n, 0n].map((n) => {
    const sum = step * n
    return {
      exact: number(String(sum)),
      label: n ? Number((Number(sum) / 1000 ** power).toFixed(3)) + suffix : '0',
    }
  })
  return { ceiling: String(ceiling), ticks }
}
