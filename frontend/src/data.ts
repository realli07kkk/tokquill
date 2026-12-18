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
  call<T>(op: string, opts?: Partial<Request>, signal?: AbortSignal): Promise<T>
}
function pad2(n: number) {
  return n < 10 ? '0' + n : String(n)
}
export function localDay(d = new Date()) {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}
export function tzOffset() {
  return -new Date().getTimezoneOffset()
}
function parseUtcDayMs(iso: string) {
  return Date.UTC(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1, Number(iso.slice(8, 10)))
}
const sharedUtcDate = new Date(0)
function formatUtcDayMs(ms: number) {
  sharedUtcDate.setTime(ms)
  return `${sharedUtcDate.getUTCFullYear()}-${pad2(sharedUtcDate.getUTCMonth() + 1)}-${pad2(sharedUtcDate.getUTCDate())}`
}
export function day(delta = 0, from = localDay()) {
  if (delta === 0) return from
  return formatUtcDayMs(parseUtcDayMs(from) + delta * 86400000)
}
// 纯字符串千分位分组，避免高频调用 BigInt.toLocaleString 反复初始化 Intl 格式化器。
function groupDigits(digits: string) {
  const len = digits.length
  if (len <= 3) return digits
  let i = len % 3
  let out = i > 0 ? digits.slice(0, i) : ''
  for (; i < len; i += 3) {
    if (out) out += ','
    out += digits.slice(i, i + 3)
  }
  return out
}
function formatBigInt(raw: bigint) {
  if (raw < 0n) return '-' + groupDigits((-raw).toString())
  return groupDigits(raw.toString())
}
export function number(v?: string | null) {
  if (v == null) return '—'
  return formatBigInt(BigInt(v))
}

// 1 万以下原样展示，千万以下统一用万，千万至亿前用千万，过亿用亿；使用 BigInt 舍入避免大整数精度损失。
const tokenUnits: readonly [bigint, string, bigint][] = [
  [10_000n, '万', 100_000n],
  [10_000_000n, '千万', 1_000n],
  [100_000_000n, '亿', 0n],
]

export type TokenDisplay = { value: string; unit: string; scaled: boolean }

type TokenScale = { negative: boolean; whole: string; frac: bigint | null; unit: string | null }

function scaleToken(v?: string | null): TokenScale | null {
  if (v == null) return null
  let raw: bigint
  try {
    raw = BigInt(v)
  } catch {
    return null
  }
  const negative = raw < 0n
  const abs = negative ? -raw : raw
  if (abs < 10_000n) return { negative, whole: groupDigits(abs.toString()), frac: null, unit: null }
  let idx = 0
  for (let i = tokenUnits.length - 1; i >= 0; i--) {
    if (abs >= tokenUnits[i][0]) {
      idx = i
      break
    }
  }
  let divisor = tokenUnits[idx][0]
  let scaled = (abs * 100n + divisor / 2n) / divisor
  const promoteAt = tokenUnits[idx][2]
  if (promoteAt > 0n && scaled >= promoteAt) {
    idx++
    divisor = tokenUnits[idx][0]
    scaled = (abs * 100n + divisor / 2n) / divisor
  }
  return {
    negative,
    whole: groupDigits((scaled / 100n).toString()),
    frac: scaled % 100n,
    unit: tokenUnits[idx][1],
  }
}

function tokenNumber(scale: TokenScale, fixed: boolean) {
  const sign = scale.negative ? '-' : ''
  if (scale.unit == null || scale.frac == null) return sign + scale.whole
  let decimal = ''
  if (fixed) decimal = '.' + (scale.frac < 10n ? '0' + String(scale.frac) : String(scale.frac))
  else if (scale.frac !== 0n) {
    decimal =
      scale.frac % 10n === 0n
        ? '.' + String(scale.frac / 10n)
        : '.' + (scale.frac < 10n ? '0' + String(scale.frac) : String(scale.frac))
  }
  return sign + scale.whole + decimal
}

function formatTokenScale(v: string | null | undefined, compact: boolean) {
  const scale = scaleToken(v)
  if (!scale) return '—'
  const num = tokenNumber(scale, false)
  if (scale.unit == null) return num
  return compact ? num + scale.unit : num + ' ' + scale.unit + ' token'
}

export function tokens(v?: string | null) {
  return formatTokenScale(v, false)
}

export function tokensCompact(v?: string | null) {
  return formatTokenScale(v, true)
}

export function tokenParts(raw?: string | null): TokenDisplay {
  const scale = scaleToken(raw)
  if (!scale) return { value: '—', unit: '', scaled: false }
  return {
    value: tokenNumber(scale, true),
    unit: scale.unit ?? '',
    scaled: scale.unit != null,
  }
}

// 为同列带中文量级单位的数值计算统一单位槽位宽度，使主数字右缘与单位左缘垂直对齐。
export function unitSlotWidth(units: Iterable<string>): string {
  let maxLen = 0
  for (const unit of units) {
    const len = Array.from(unit.trim()).length
    if (len > maxLen) maxLen = len
  }
  if (maxLen === 0) return ''
  return `${maxLen + 0.05}em`
}

export function displayWidth(text: string) {
  let width = 0
  for (const ch of text) width += ch.charCodeAt(0) > 0x7f ? 13 : 8
  return width
}
export function ratio(v: string | null, top: string | null) {
  if (v == null || !top || BigInt(top) === 0n) return 0
  return Number((BigInt(v) * 10000n) / BigInt(top)) / 100
}
// 归一化到 0..100 的安全小数，避免把百亿级原始 Token 数直接塞入 WebKit 32-bit float flex-grow 导致精度丢失。
export function flexWeight(v: string | null | undefined, total: string | null | undefined) {
  if (v == null || !total) return 0
  const denom = BigInt(total)
  if (denom <= 0n) return 0
  const num = BigInt(v)
  if (num <= 0n) return 0
  return Number((num * 1_000_000n) / denom) / 10_000
}
export function value(b?: Bucket, key = 'total') {
  return b?.metrics[key]?.sum ?? null
}
// 当总量、输入合计与输出均完整且精确相符时绘制构成；输入分项不全时将差额单独标为未拆分输入，不倒推分项。
export function composition(b: Bucket) {
  const complete = (key: string) => {
    const m = b.metrics[key]
    return m?.quality === 'Complete' && m.known === b.event_count ? m.sum : null
  }
  const incoming = complete('input_total')
  const output = complete('output')
  const total = complete('total')
  if (total == null || total === '0' || b.event_count === '0') return null
  if (incoming == null || output == null) return null
  if (BigInt(incoming) + BigInt(output) !== BigInt(total)) return null

  const part = (key: string) => {
    const m = b.metrics[key]
    return m && m.quality !== 'Unknown' && m.sum != null ? m.sum : '0'
  }
  const input = part('input')
  const cache_read = part('cache_read')
  const cache_write = part('cache_write')
  const knownParts = BigInt(input) + BigInt(cache_read) + BigInt(cache_write)
  const inSum = BigInt(incoming)
  if (knownParts > inSum) return null
  const unsplit_input = String(inSum - knownParts)
  return { input, cache_read, cache_write, unsplit_input, output }
}
export function note(b?: Bucket, key = 'total') {
  const m = b?.metrics[key]
  if (m?.quality === 'Partial') return '已知小计 · ' + m.known + '/' + b?.event_count
  if (m?.quality === 'Unknown' && b?.event_count !== '0') return '未知'
  return ''
}
export function time(v?: string | null) {
  if (!v) return '—'
  const d = new Date(Number(v))
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
}
export function size(n: string) {
  return (Number(n) / 1048576).toFixed(2) + ' MB'
}
export function project(k?: string | null, paths?: Record<string, string>) {
  if (!k) return '未知项目'
  return paths?.[k] || k.slice(0, 10)
}
export function series(rows: Bucket[], start: string, end: string) {
  const index = new Map(rows.map((r) => [r.key, r]))
  const startMs = parseUtcDayMs(start)
  const days = Math.floor((parseUtcDayMs(end) - startMs) / 86400000) + 1
  if (days > 90) return rows.map((b) => ({ date: b.key!, bucket: b }))
  const out = new Array<{ date: string; bucket?: Bucket }>(days)
  for (let i = 0; i < days; i++) {
    const date = formatUtcDayMs(startMs + i * 86400000)
    out[i] = { date, bucket: index.get(date) }
  }
  return out
}

export function hourlySeries(rows: Bucket[], date: string) {
  const index = new Map(rows.filter((r) => r.key != null).map((r) => [r.key!, r]))
  return Array.from({ length: 24 }, (_, hour) => {
    const hh = pad2(hour)
    const key = `${date} ${hh}`
    return {
      key,
      label: `${hh}:00`,
      title: `${date} ${hh}:00–${hh}:59`,
      bucket: index.get(key),
    }
  })
}

export const rowHeight = 38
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
  const ticks = [4n, 3n, 2n, 1n, 0n].map((n) => {
    const sum = step * n
    const raw = String(sum)
    return {
      exact: number(raw),
      label: n ? tokensCompact(raw) : '0',
    }
  })
  return { ceiling: String(ceiling), ticks }
}

export type HistoryRecords = {
  maxDay: Bucket | null
  maxDailyRequests: Bucket | null
  maxProject: Bucket | null
  maxModel: Bucket | null
}

function pickMaxTotal(rows: Bucket[], preferKnownKey: boolean, preferLatestKey = false): Bucket | null {
  const valid = rows.filter((b) => value(b) != null)
  if (!valid.length) return null
  const known = preferKnownKey ? valid.filter((b) => b.key != null) : valid
  const pool = known.length ? known : valid
  return pool.reduce((best, row) => {
    const a = BigInt(value(row)!)
    const b = BigInt(value(best)!)
    if (a !== b) return a > b ? row : best
    if (preferLatestKey) return (row.key ?? '') > (best.key ?? '') ? row : best
    const na = BigInt(row.event_count)
    const nb = BigInt(best.event_count)
    if (na !== nb) return na > nb ? row : best
    return (row.key ?? '') < (best.key ?? '') ? row : best
  })
}

export function historyRecords(days: Bucket[], projects: Bucket[], models: Bucket[]): HistoryRecords {
  const activeDays = days.filter((b) => BigInt(b.event_count) > 0n)
  const maxDailyRequests = activeDays.length
    ? activeDays.reduce((best, row) => {
        const a = BigInt(row.event_count)
        const b = BigInt(best.event_count)
        if (a !== b) return a > b ? row : best
        const ta = BigInt(value(row) ?? '0')
        const tb = BigInt(value(best) ?? '0')
        if (ta !== tb) return ta > tb ? row : best
        return (row.key ?? '') > (best.key ?? '') ? row : best
      })
    : null
  return {
    maxDay: pickMaxTotal(days, false, true),
    maxDailyRequests,
    maxProject: pickMaxTotal(projects, true),
    maxModel: pickMaxTotal(models, true),
  }
}

export type HeatmapCell = {
  date: string
  bucket?: Bucket
  level: 0 | 1 | 2 | 3 | 4
  unknown: boolean
  outOfRange: boolean
}

export type HeatmapGrid = {
  weeks: HeatmapCell[][]
  months: { week: number; label: string }[]
  windowStart: string
  windowEnd: string
  clipped: boolean
  activeDays: number
}

export function heatmapGrid(rows: Bucket[], start: string, end: string): HeatmapGrid {
  const startMs = parseUtcDayMs(start)
  const endMs = parseUtcDayMs(end)
  const daysSpan = Math.floor((endMs - startMs) / 86400000) + 1
  const clipped = daysSpan > 365
  const windowStartMs = clipped ? endMs - 364 * 86400000 : startMs
  const windowStart = clipped ? formatUtcDayMs(windowStartMs) : start
  const windowEnd = end
  const index = new Map(rows.map((r) => [r.key, r]))
  const positives: bigint[] = []
  let activeDays = 0
  for (const row of rows) {
    if (!row.key || row.key < windowStart || row.key > windowEnd) continue
    if (BigInt(row.event_count) > 0n) activeDays++
    const total = value(row)
    if (total != null) {
      const n = BigInt(total)
      if (n > 0n) positives.push(n)
    }
  }
  positives.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
  const maxVal = positives.length ? positives[positives.length - 1] : 0n
  const q1 = positives.length >= 4 ? positives[Math.floor((positives.length - 1) * 0.25)] : 0n
  const q2 = positives.length >= 4 ? positives[Math.floor((positives.length - 1) * 0.5)] : 0n
  const q3 = positives.length >= 4 ? positives[Math.floor((positives.length - 1) * 0.75)] : 0n

  const levelOf = (bucket?: Bucket): { level: 0 | 1 | 2 | 3 | 4; unknown: boolean } => {
    if (!bucket) return { level: 0, unknown: false }
    const total = value(bucket)
    if (total == null) return { level: 0, unknown: BigInt(bucket.event_count) > 0n }
    const n = BigInt(total)
    if (n <= 0n || maxVal <= 0n) return { level: 0, unknown: false }
    if (positives.length >= 4) {
      if (n === maxVal && q1 === maxVal) return { level: 4, unknown: false }
      if (n <= q1) return { level: 1, unknown: false }
      if (n <= q2) return { level: 2, unknown: false }
      if (n <= q3) return { level: 3, unknown: false }
      return { level: 4, unknown: false }
    }
    const scaled = n * 4n
    if (scaled <= maxVal) return { level: 1, unknown: false }
    if (scaled <= maxVal * 2n) return { level: 2, unknown: false }
    if (scaled <= maxVal * 3n) return { level: 3, unknown: false }
    return { level: 4, unknown: false }
  }

  const mondayOffsetMs = (ms: number) => {
    sharedUtcDate.setTime(ms)
    return (sharedUtcDate.getUTCDay() + 6) % 7
  }
  const gridStartMs = windowStartMs - mondayOffsetMs(windowStartMs) * 86400000
  const gridEndMs = endMs + (6 - mondayOffsetMs(endMs)) * 86400000
  const totalDays = Math.floor((gridEndMs - gridStartMs) / 86400000) + 1
  const weekCount = Math.ceil(totalDays / 7)
  const weeks: HeatmapCell[][] = new Array(weekCount)
  const months: { week: number; label: string }[] = []
  let lastMonth = ''
  let lastLabelWeek = -4

  for (let w = 0; w < weekCount; w++) {
    const col: HeatmapCell[] = new Array(7)
    let monthMark: string | null = null
    const weekBaseMs = gridStartMs + w * 7 * 86400000
    for (let d = 0; d < 7; d++) {
      const date = formatUtcDayMs(weekBaseMs + d * 86400000)
      const outOfRange = date < windowStart || date > windowEnd
      const bucket = outOfRange ? undefined : index.get(date)
      const { level, unknown } = outOfRange ? { level: 0 as const, unknown: false } : levelOf(bucket)
      col[d] = { date, bucket, level, unknown, outOfRange }
      if (!outOfRange && monthMark == null) {
        const ym = date.slice(0, 7)
        if (ym !== lastMonth && (date.endsWith('-01') || w === 0)) {
          monthMark = ym
        }
      }
    }
    if (monthMark) {
      if (w - lastLabelWeek >= 3) {
        const m = Number(monthMark.slice(5, 7))
        const label = m === 1 && lastMonth ? monthMark.slice(0, 4) + '/1' : m + '月'
        months.push({ week: w, label })
        lastLabelWeek = w
      }
      lastMonth = monthMark
    }
    weeks[w] = col
  }

  return { weeks, months, windowStart, windowEnd, clipped, activeDays }
}

// 轻量 LRU 查询缓存，按数据代际（epoch）自动失效，消除切页与切回筛选项时的重复 IPC 与重绘。
export class QueryCache {
  private entries = new Map<string, { data: unknown; rows: number }>()
  private epochValue = 0
  private rows = 0
  private readonly maxSize: number
  private readonly maxRows: number

  constructor(maxSize = 64, maxRows = 8192) {
    this.maxSize = Math.max(1, maxSize)
    this.maxRows = maxRows
  }

  get epoch() {
    return this.epochValue
  }

  get<T>(key: string): T | undefined {
    const entry = this.entries.get(key)
    if (!entry) return undefined
    this.entries.delete(key)
    this.entries.set(key, entry)
    return entry.data as T
  }

  private remove(key: string) {
    this.rows -= this.entries.get(key)?.rows ?? 0
    this.entries.delete(key)
  }

  set<T>(key: string, data: T, expectedEpoch = this.epochValue, rows = 1) {
    if (expectedEpoch !== this.epochValue) return
    this.remove(key)
    if (rows > this.maxRows) return
    while (this.entries.size >= this.maxSize || this.rows + rows > this.maxRows) {
      const oldest = this.entries.keys().next().value
      if (oldest === undefined) break
      this.remove(oldest)
    }
    this.entries.set(key, { data, rows })
    this.rows += rows
  }

  invalidate() {
    this.epochValue++
    this.entries.clear()
    this.rows = 0
  }
}

export function shallowEqualRecord(a: Record<string, string>, b: Record<string, string>) {
  if (a === b) return true
  const keysA = Object.keys(a)
  const keysB = Object.keys(b)
  if (keysA.length !== keysB.length) return false
  for (const k of keysA) {
    if (a[k] !== b[k]) return false
  }
  return true
}
