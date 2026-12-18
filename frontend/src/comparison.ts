import { localDay, tokenParts, type Bucket, type Summary } from './data.ts'

export const MAX_COMPARISON_DAYS = 365

export type ComparisonGranularity = 'hour' | 'day'
// 半开区间 [from, to)，与后端统计区间一致。
export type ComparisonWindow = { from: string; to: string }

export type ComparisonPlan =
  | {
      kind: 'today'
      groupBy: 'hour'
      currentDate: string
      yesterday: string
      hours: number
      cutoff: string
      currentWindow: ComparisonWindow
      periodWindow: ComparisonWindow
      yoyWindow: null
    }
  | {
      kind: 'days'
      groupBy: 'day'
      days: number
      excludedToday: boolean
      currentWindow: ComparisonWindow
      periodWindow: ComparisonWindow
      yoyWindow: ComparisonWindow | null
    }

export type ComparisonPlanInput = {
  start: string
  end: string
  granularity: ComparisonGranularity
  today?: boolean
  now?: Date | number
  todayDate?: string
  currentHour?: number
}

export type ComparisonDelta = {
  current: bigint
  baseline: bigint
  delta: bigint
  direction: 'up' | 'down' | 'flat'
  percent: number
  percentText: string
}

export type OverviewComparison = {
  kind: 'today' | 'days'
  plan: ComparisonPlan
  period: ComparisonDelta | null
  yoy: ComparisonDelta | null
}

export type ComparisonBuildInput = {
  plan: ComparisonPlan
  currentRows: readonly Bucket[]
  currentGranularity: ComparisonGranularity
  baselinePeriod: Summary | null
  baselineYoy?: Summary | null
  coverage?: string | null
}

export type ComparisonDescription = {
  cutoff: string | null
  periodLabel: string
  periodTitle: string | null
  yoyTitle: string | null
  title: string
}

const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/
const HOUR_RE = /^(\d{4}-\d{2}-\d{2}) (\d{2})$/
const DAY_MS = 86_400_000
const MIN_YEAR = 1970
const MAX_YEAR = 9999

const pad2 = (n: number) => String(n).padStart(2, '0')

function formatDayMs(ms: number): string | null {
  if (!Number.isFinite(ms)) return null
  const d = new Date(ms)
  if (!Number.isFinite(d.getTime())) return null
  const y = d.getUTCFullYear()
  return y < MIN_YEAR || y > MAX_YEAR ? null : `${y}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`
}

// 桌面端只支持 1970 年及以后；用 UTC 毫秒往返校验日期，闰年与月末自动拒绝。
function parseDayMs(date: string): number | null {
  const match = DATE_RE.exec(date)
  if (!match) return null
  const [y, m, d] = match.slice(1).map(Number)
  if (y < MIN_YEAR || y > MAX_YEAR) return null
  const ms = Date.UTC(y, m - 1, d)
  return formatDayMs(ms) === date ? ms : null
}

export function validDate(date: string): boolean {
  return parseDayMs(date) != null
}

export function addDays(date: string, delta: number): string | null {
  const ms = parseDayMs(date)
  if (ms == null || !Number.isSafeInteger(delta)) return null
  const target = ms + delta * DAY_MS
  return Number.isSafeInteger(target) ? formatDayMs(target) : null
}

export function addYears(date: string, years: number): string | null {
  const ms = parseDayMs(date)
  if (ms == null || !Number.isSafeInteger(years)) return null
  const d = new Date(ms)
  const next = `${d.getUTCFullYear() + years}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`
  return parseDayMs(next) != null ? next : null
}

// 半开日期区间 [from, to) 的天数；非法或倒序返回 null。
export function daySpan(from: string, to: string): number | null {
  const a = parseDayMs(from)
  const b = parseDayMs(to)
  if (a == null || b == null) return null
  const days = Math.round((b - a) / DAY_MS)
  return days >= 0 ? days : null
}

export function parseHourKey(key: string): { date: string; hour: number } | null {
  const match = HOUR_RE.exec(key)
  if (!match || !validDate(match[1])) return null
  const hour = Number(match[2])
  return hour >= 0 && hour <= 23 ? { date: match[1], hour } : null
}

// 仅在完整、已知数覆盖全部事件且总量明确时接受该桶。
export function completeTotal(bucket: Bucket | null | undefined, key = 'total'): bigint | null {
  const metric = bucket?.metrics?.[key]
  if (!metric || metric.quality !== 'Complete' || metric.sum == null) return null
  if (metric.known == null || metric.known !== bucket?.event_count) return null
  try {
    return BigInt(metric.sum)
  } catch {
    return null
  }
}

function countEvents(raw: string | null | undefined): bigint | null {
  if (raw == null || raw === '') return null
  try {
    const n = BigInt(raw)
    return n >= 0n ? n : null
  } catch {
    return null
  }
}

// 汇总窗口内完整桶的总量与事件数；后端接口稀疏，缺失的日/小时按零处理，窗口外的行忽略。
function foldWindow(
  rows: readonly Bucket[],
  from: string,
  to: string,
  granularity: ComparisonGranularity,
  maxHourExclusive = 24,
): { sum: bigint; events: bigint } | null {
  if (daySpan(from, to) == null) return null
  if (granularity !== 'day' && granularity !== 'hour') return null
  if (!Number.isInteger(maxHourExclusive) || maxHourExclusive < 0 || maxHourExclusive > 24) {
    return null
  }
  let sum = 0n
  let events = 0n
  const seen = new Set<string>()
  for (const row of rows) {
    if (!row || typeof row.key !== 'string') return null
    const key = row.key
    const parsed =
      granularity === 'day'
        ? validDate(key)
          ? { date: key, hour: 0 }
          : null
        : parseHourKey(key)
    if (!parsed) return null
    if (parsed.date < from || parsed.date >= to) continue
    if (granularity === 'hour' && parsed.hour >= maxHourExclusive) continue
    if (seen.has(key)) return null
    seen.add(key)
    const total = completeTotal(row)
    const count = countEvents(row.event_count)
    if (total == null || count == null) return null
    sum += total
    events += count
  }
  return { sum, events }
}

// 汇总窗口内完整桶的总量。缺少键、未知/部分质量、重复键均返回 null；窗口外的行忽略。
export function sumPeriodRows(
  rows: readonly Bucket[],
  from: string,
  to: string,
  granularity: ComparisonGranularity,
  maxHourExclusive = 24,
): bigint | null {
  return foldWindow(rows, from, to, granularity, maxHourExclusive)?.sum ?? null
}

export function makeDelta(current: bigint, baseline: bigint): ComparisonDelta | null {
  if (baseline <= 0n) return null
  const delta = current - baseline
  const abs = delta < 0n ? -delta : delta
  // 以 BigInt 计算到 0.1%，四舍五入，避免超大整数转 Number 丢失精度。
  const tenths = (abs * 1000n + baseline / 2n) / baseline
  const whole = tenths / 10n
  const frac = tenths % 10n
  const sign = delta > 0n ? '+' : delta < 0n ? '-' : ''
  const percentText = `${sign}${whole}.${frac}%`
  const percent = delta === 0n ? 0 : Number(`${sign}${whole}.${frac}`)
  const direction = delta > 0n ? 'up' : delta < 0n ? 'down' : 'flat'
  return { current, baseline, delta, direction, percent, percentText }
}

function rowsInsideHours(rows: readonly Bucket[], from: string, to: string): boolean {
  return rows.every((row) => {
    const parsed = typeof row?.key === 'string' ? parseHourKey(row.key) : null
    return parsed != null && parsed.date >= from && parsed.date < to
  })
}

function planDayWindow(from: string, to: string, excludedToday: boolean): ComparisonPlan | null {
  const days = daySpan(from, to)
  if (days == null || days <= 0 || days > MAX_COMPARISON_DAYS) return null
  const periodFrom = addDays(from, -days)
  const inclusiveEnd = addDays(to, -1)
  if (!periodFrom || !inclusiveEnd) return null
  let yoyWindow: ComparisonWindow | null = null
  const yoyFrom = addYears(from, -1)
  const yoyEnd = addYears(inclusiveEnd, -1)
  const yoyTo = yoyEnd ? addDays(yoyEnd, 1) : null
  if (yoyFrom && yoyTo && daySpan(yoyFrom, yoyTo) === days) yoyWindow = { from: yoyFrom, to: yoyTo }
  return {
    kind: 'days',
    groupBy: 'day',
    days,
    excludedToday,
    currentWindow: { from, to },
    periodWindow: { from: periodFrom, to: from },
    yoyWindow,
  }
}

export function planComparison(input: ComparisonPlanInput): ComparisonPlan | null {
  const { start, end, granularity } = input
  if (!validDate(start) || !validDate(end) || start > end) return null
  const now = new Date(input.now ?? Date.now())
  const todayDate = input.todayDate ?? localDay(now)
  if (!validDate(todayDate)) return null
  const currentHour = input.currentHour ?? now.getHours()
  if (!Number.isInteger(currentHour) || currentHour < 0 || currentHour > 23) return null

  if (start === end) {
    if (start === todayDate) {
      if (granularity !== 'hour' || currentHour <= 0) return null
      const yesterday = addDays(start, -1)
      const next = addDays(start, 1)
      if (!yesterday || !next) return null
      const cutoff = `${pad2(currentHour)}:00`
      return {
        kind: 'today',
        groupBy: 'hour',
        currentDate: start,
        yesterday,
        hours: currentHour,
        cutoff,
        currentWindow: { from: start, to: next },
        periodWindow: { from: yesterday, to: start },
        yoyWindow: null,
      }
    }
    if (start > todayDate) return null
    const next = addDays(end, 1)
    return next ? planDayWindow(start, next, false) : null
  }

  if (end > todayDate) return null
  const excludedToday = end === todayDate
  const currentTo = excludedToday ? todayDate : addDays(end, 1)
  return currentTo ? planDayWindow(start, currentTo, excludedToday) : null
}

function coverageBlocked(coverage?: string | null): boolean {
  if (coverage == null || coverage === '') return false
  return coverage.toLowerCase() !== 'complete'
}

function baselineSum(
  summary: Summary | null | undefined,
  window: ComparisonWindow,
  granularity: ComparisonGranularity,
  maxHourExclusive = 24,
  requireRoot = true,
): bigint | null {
  if (!summary || !Array.isArray(summary.groups) || !summary.groups.length) return null
  if (coverageBlocked(summary.coverage)) return null
  if (requireRoot) {
    const total = completeTotal(summary)
    if (total == null || total <= 0n) return null
  }
  const fold = foldWindow(summary.groups, window.from, window.to, granularity, maxHourExclusive)
  return fold && fold.sum > 0n && fold.events > 0n ? fold.sum : null
}

export function buildComparison(input: ComparisonBuildInput): OverviewComparison | null {
  const { plan } = input
  const { from, to } = plan.currentWindow
  if (coverageBlocked(input.coverage)) return null
  if (plan.kind === 'today') {
    if (!rowsInsideHours(input.currentRows, from, to)) return null
    const current = foldWindow(input.currentRows, from, to, 'hour', plan.hours)
    // 本期窗口无事件（或仅有未完成时段）时不展示 -100%。
    if (!current || current.events <= 0n) return null
    // 昨日整日可能含未完成时段；只校验对比窗口内（0..截至小时）的分组质量。
    const baseline = baselineSum(input.baselinePeriod, plan.periodWindow, 'hour', plan.hours, false)
    const period = baseline == null ? null : makeDelta(current.sum, baseline)
    return period ? { kind: 'today', plan, period, yoy: null } : null
  }

  if (input.currentGranularity === 'hour' && !rowsInsideHours(input.currentRows, from, to)) {
    return null
  }
  const current = foldWindow(input.currentRows, from, to, input.currentGranularity)
  // 本期窗口无事件时隐藏整组对比；显式完整零值（有事件、总量为零）仍作为有效分子。
  if (!current || current.events <= 0n) return null
  const periodBaseline = baselineSum(input.baselinePeriod, plan.periodWindow, 'day')
  const period = periodBaseline == null ? null : makeDelta(current.sum, periodBaseline)
  const yoyBaseline = plan.yoyWindow ? baselineSum(input.baselineYoy, plan.yoyWindow, 'day') : null
  const yoy = yoyBaseline == null ? null : makeDelta(current.sum, yoyBaseline)
  return period || yoy ? { kind: 'days', plan, period, yoy } : null
}

export function windowRangeLabel(from: string, to: string): string {
  const end = addDays(to, -1)
  if (!end) return `${from} – ${to}`
  return from === end ? from : `${from} – ${end}`
}

export function describeComparison(comparison: OverviewComparison): ComparisonDescription {
  const plan = comparison.plan
  if (plan.kind === 'today') {
    const periodTitle = `本期 ${plan.currentDate} 00:00–${plan.cutoff}（截至${plan.cutoff}）；对比 昨日 ${plan.yesterday} 00:00–${plan.cutoff}`
    return {
      cutoff: `截至${plan.cutoff}`,
      periodLabel: '较昨日',
      periodTitle: comparison.period ? periodTitle : null,
      yoyTitle: null,
      title: periodTitle,
    }
  }
  const current = windowRangeLabel(plan.currentWindow.from, plan.currentWindow.to)
  const scope = plan.excludedToday ? '（不含今日）' : ''
  const base = plan.days === 1 ? '前一日' : '上期'
  const periodLabel = plan.days === 1 ? '较前一日' : '较上期'
  const periodTitle = comparison.period
    ? `本期 ${current}${scope}；对比 ${base} ${windowRangeLabel(plan.periodWindow.from, plan.periodWindow.to)}`
    : null
  const yoyTitle =
    comparison.yoy && plan.yoyWindow
      ? `本期 ${current}${scope}；同比 ${windowRangeLabel(plan.yoyWindow.from, plan.yoyWindow.to)}`
      : null
  return {
    cutoff: null,
    periodLabel,
    periodTitle,
    yoyTitle,
    title: [periodTitle, yoyTitle].filter(Boolean).join('；'),
  }
}

export function formatCompactTokens(raw?: string | null): string {
  const parts = tokenParts(raw)
  return parts.unit ? `${parts.value} ${parts.unit}` : parts.value
}

export function figureParts(raw?: string | null) {
  const parts = tokenParts(raw)
  return {
    value: parts.value,
    unit: parts.scaled ? `${parts.unit} Token` : '',
    scaled: parts.scaled,
  }
}
