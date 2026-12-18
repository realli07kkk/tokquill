import type { Bucket, HeatmapCell, HeatmapGrid } from './data'

export const DAY_MS = 86_400_000

const dayPattern = /^\d{4}-\d{2}-\d{2}$/

export function isDayKey(key: string | null | undefined): key is string {
  return typeof key === 'string' && dayPattern.test(key)
}

function dayMs(iso: string) {
  return Date.UTC(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1, Number(iso.slice(8, 10)))
}

function formatUtcDay(ms: number) {
  return new Date(ms).toISOString().slice(0, 10)
}

export function utcDay(at = new Date()) {
  return at.toISOString().slice(0, 10)
}

export function shiftUtcDay(iso: string, delta: number) {
  return formatUtcDay(dayMs(iso) + delta * DAY_MS)
}

// 明细保留今天及此前 29 个 UTC 日，共 30 个 UTC 日；更早只保留日汇总桶。
export function retentionStart(todayIso = utcDay()) {
  return shiftUtcDay(todayIso, -29)
}

export function isRetainedDay(date: string, todayIso = utcDay()) {
  // 只按 UTC 30 日下界判断；本地日期可能比 UTC 日期早/晚一天，不把近期本地日误判为归档。
  return isDayKey(date) && date >= retentionStart(todayIso)
}

export function big(v: string | null | undefined) {
  if (v == null || v === '') return 0n
  try {
    return BigInt(v)
  } catch {
    return 0n
  }
}

export function isActiveDay(b: Bucket) {
  return big(b.event_count) > 0n
}

export type ActiveStreak = {
  activeDays: number
  longest: number
  current: number
  longestStart: string | null
  longestEnd: string | null
  currentStart: string | null
  currentEnd: string | null
}

// 活跃日按日期键的 86400000 步长连续计算；当前连续以所选范围结束日为锚点。
export function activeStreaks(days: Bucket[], end?: string): ActiveStreak {
  const dates = [
    ...new Set(
      days
        .filter(isActiveDay)
        .map((b) => b.key)
        .filter(isDayKey),
    ),
  ].sort()
  let longest = 0
  let longestStart: string | null = null
  let longestEnd: string | null = null
  let runStart: string | null = null
  let runLength = 0
  let previousMs = Number.NaN
  for (const date of dates) {
    const ms = dayMs(date)
    if (runLength > 0 && ms - previousMs === DAY_MS) {
      runLength++
    } else {
      runStart = date
      runLength = 1
    }
    if (runLength > longest) {
      longest = runLength
      longestStart = runStart
      longestEnd = date
    }
    previousMs = ms
  }
  let current = 0
  let currentStart: string | null = null
  let currentEnd: string | null = null
  if (dates.length) {
    const latest = dates[dates.length - 1]
    const anchor = isDayKey(end) ? end : latest
    if (latest === anchor) {
      current = 1
      currentStart = latest
      currentEnd = latest
      let expectedMs = dayMs(latest) - DAY_MS
      for (let i = dates.length - 2; i >= 0; i--) {
        if (dayMs(dates[i]) !== expectedMs) break
        current++
        currentStart = dates[i]
        expectedMs -= DAY_MS
      }
    }
  }
  return {
    activeDays: dates.length,
    longest,
    current,
    longestStart,
    longestEnd,
    currentStart,
    currentEnd,
  }
}

export type DailyAverage = {
  activeDays: number
  completeDays: number
  partialDays: number
  unknownDays: number
  knownDays: number
  knownSum: bigint
  average: bigint | null
  quality: 'Empty' | 'Complete' | 'Partial' | 'Unknown'
  lowerBound: boolean
}

// 日均只按活跃日计算；日均分母始终是全部活跃日，部分或未知日只给出已知小计下限。
export function dailyAverage(days: Bucket[]): DailyAverage {
  let activeDays = 0
  let completeDays = 0
  let partialDays = 0
  let unknownDays = 0
  let knownDays = 0
  let knownSum = 0n
  for (const b of days) {
    if (!isActiveDay(b)) continue
    activeDays++
    const metric = b.metrics?.total
    const sum = metric?.sum
    if (sum == null) {
      unknownDays++
      continue
    }
    let n: bigint
    try {
      n = BigInt(sum)
    } catch {
      unknownDays++
      continue
    }
    if (metric?.quality === 'Unknown') {
      unknownDays++
      continue
    }
    const complete = metric?.quality === 'Complete' && metric.known === b.event_count
    if (complete) {
      completeDays++
    } else {
      partialDays++
    }
    knownDays++
    knownSum += n
  }
  if (!activeDays) {
    return {
      activeDays: 0,
      completeDays: 0,
      partialDays: 0,
      unknownDays: 0,
      knownDays: 0,
      knownSum: 0n,
      average: null,
      quality: 'Empty',
      lowerBound: false,
    }
  }
  if (!knownDays) {
    return {
      activeDays,
      completeDays,
      partialDays,
      unknownDays,
      knownDays,
      knownSum,
      average: null,
      quality: 'Unknown',
      lowerBound: true,
    }
  }
  const complete = completeDays === activeDays && partialDays === 0 && unknownDays === 0
  const divisor = BigInt(activeDays)
  // 完整数据四舍五入到整数 Token；部分数据向下取整，避免把下限抬高成看似精确的值。
  const average = complete ? (knownSum + divisor / 2n) / divisor : knownSum / divisor
  return {
    activeDays,
    completeDays,
    partialDays,
    unknownDays,
    knownDays,
    knownSum,
    average,
    quality: complete ? 'Complete' : 'Partial',
    lowerBound: !complete,
  }
}

export function bucketTotal(b: Bucket): bigint | null {
  const sum = b.metrics?.total?.sum
  if (sum == null) return null
  try {
    return BigInt(sum)
  } catch {
    return null
  }
}

// 按总 Token 降序，未知值始终排在最后；同值按事件数、键名稳定排序。
export function compareBucketTotal(a: Bucket, b: Bucket): number {
  const av = bucketTotal(a)
  const bv = bucketTotal(b)
  if (av == null && bv != null) return 1
  if (av != null && bv == null) return -1
  if (av != null && bv != null) {
    const diff = bv - av
    if (diff !== 0n) return diff > 0n ? 1 : -1
  }
  const events = big(b.event_count) - big(a.event_count)
  if (events !== 0n) return events > 0n ? 1 : -1
  return (a.key ?? '~').localeCompare(b.key ?? '~')
}

export type ProjectLabel = {
  key: string | null
  id: string
  full: string
  title: string
  label: string
  parts: string[]
}

function splitPath(path: string) {
  return path.split(/[\\/]+/).filter(Boolean)
}

function compactPath(segments: string[], take: number) {
  const sliced = segments.slice(-take)
  return (segments.length > take ? '…/' : '') + sliced.join('/')
}

function labelParts(text: string) {
  return text.match(/[^/\\]*[/\\]|[^/\\]+$/g) ?? [text]
}

// 生成简短路径标签并补齐完整标题；同名尾部或同一路径不同键时自动加长或追加键前缀。
export function projectLabels(
  rows: Bucket[],
  paths: Record<string, string> = {},
): Map<string, ProjectLabel> {
  type State = {
    key: string | null
    id: string
    path: string
    full: string
    rawTitle: string
    segments: string[] | null
    take: number
    keyCut: number
    label: string
  }
  const states: State[] = rows.map((row) => {
    const key = row.key
    const id = key ?? '~'
    const path = key ? paths[key] ?? '' : ''
    const full = !key ? '未知项目' : path || key.slice(0, 10)
    const segments = path ? splitPath(path) : null
    const take = segments ? Math.min(2, Math.max(1, segments.length)) : 0
    const keyCut = !key || path ? 0 : Math.min(10, key.length)
    const base = !key
      ? '未知项目'
      : segments && segments.length
        ? compactPath(segments, take)
        : path || (key.slice(0, keyCut) || key)
    return {
      key,
      id,
      path,
      full,
      rawTitle: !key ? '未知项目' : path || key,
      segments: segments && segments.length ? segments : null,
      take,
      keyCut,
      label: base,
    }
  })
  const labelOf = (s: State) => {
    if (!s.key) return '未知项目'
    if (s.segments) {
      const base = compactPath(s.segments, s.take)
      return s.keyCut ? `${base} · ${s.key.slice(0, s.keyCut)}` : base
    }
    return s.key.slice(0, s.keyCut || Math.min(10, s.key.length))
  }
  for (let guard = 0; guard < 32; guard++) {
    const groups = new Map<string, State[]>()
    for (const s of states) {
      s.label = labelOf(s)
      const group = groups.get(s.label)
      if (group) group.push(s)
      else groups.set(s.label, [s])
    }
    let duplicate = false
    for (const group of groups.values()) {
      if (group.length < 2) continue
      duplicate = true
      let changed = false
      for (const s of group) {
        if (s.segments && s.take < s.segments.length) {
          s.take++
          changed = true
        }
      }
      if (changed) continue
      for (const s of group) {
        if (!s.key) continue
        if (s.segments) {
          const base = Math.min(6, s.key.length)
          const next = s.keyCut
            ? Math.min(s.key.length, Math.max(s.keyCut * 2, s.keyCut + 4))
            : base
          if (next > s.keyCut) {
            s.keyCut = next
            changed = true
          }
        } else {
          const next = Math.min(s.key.length, Math.max(s.keyCut + 6, s.keyCut * 2))
          if (next > s.keyCut) {
            s.keyCut = next
            changed = true
          }
        }
      }
      if (!changed) break
    }
    if (!duplicate) break
  }
  for (const s of states) s.label = labelOf(s)
  const titleGroups = new Map<string, State[]>()
  for (const s of states) {
    const group = titleGroups.get(s.rawTitle)
    if (group) group.push(s)
    else titleGroups.set(s.rawTitle, [s])
  }
  const out = new Map<string, ProjectLabel>()
  for (const s of states) {
    const titleGroup = titleGroups.get(s.rawTitle)!
    const title =
      titleGroup.length > 1 && s.key ? `${s.rawTitle} · ${s.key}` : s.rawTitle
    out.set(s.id, {
      key: s.key,
      id: s.id,
      full: s.full,
      title,
      label: s.label,
      parts: labelParts(s.label),
    })
  }
  return out
}

export type RankedProject = ProjectLabel & {
  bucket: Bucket
  total: bigint | null
  events: bigint
}

export function rankProjects(
  rows: Bucket[],
  paths: Record<string, string> = {},
): RankedProject[] {
  const labels = projectLabels(rows, paths)
  return [...rows].sort(compareBucketTotal).map((bucket) => {
    const id = bucket.key ?? '~'
    const label = labels.get(id)!
    return {
      ...label,
      bucket,
      total: bucketTotal(bucket),
      events: big(bucket.event_count),
    }
  })
}

export type HeatCellState = 'empty' | 'zero' | 'unknown' | 'usage'

// 热力图区分无事件、零用量、未知用量与已知用量，部分小计仍归入已知用量并由提示说明覆盖。
export function heatCellState(cell: HeatmapCell): HeatCellState {
  const bucket = cell.bucket
  if (!bucket || !isActiveDay(bucket)) return 'empty'
  const metric = bucket.metrics?.total
  if (metric?.sum == null || metric.quality === 'Unknown') return 'unknown'
  try {
    return BigInt(metric.sum) === 0n ? 'zero' : 'usage'
  } catch {
    return 'unknown'
  }
}

// 月份标签所在周可能跨月；优先取该周的一号，其次取第一个在范围内的日期。
export function monthForWeek(grid: HeatmapGrid, week: number): string | null {
  const row = grid.weeks[week]
  if (!row) return null
  for (const cell of row) {
    if (!cell.outOfRange && cell.date.endsWith('-01')) return cell.date.slice(0, 7)
  }
  for (const cell of row) {
    if (!cell.outOfRange) return cell.date.slice(0, 7)
  }
  return null
}

export function monthTitle(iso: string) {
  if (!/^\d{4}-\d{2}$/.test(iso)) return iso
  return `${iso.slice(0, 4)} 年 ${Number(iso.slice(5, 7))} 月`
}
