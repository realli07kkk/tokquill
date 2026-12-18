import type { ChartSlot } from '../chart'
import type { Bucket } from '../data'

// 明细仅保留今天及此前 29 个 UTC 日，更早日期只保留按日汇总。
export const DETAIL_RETENTION_DAYS = 30

function pad2(n: number) {
  return n < 10 ? '0' + n : String(n)
}

function utcDay(ms: number) {
  const d = new Date(ms)
  return `${d.getUTCFullYear()}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`
}

export function detailCutoff(now = Date.now()) {
  const d = new Date(now)
  const todayMs = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate())
  return utcDay(todayMs - (DETAIL_RETENTION_DAYS - 1) * 86400000)
}

export function detailRetained(date: string, now = Date.now()): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return false
  return date >= detailCutoff(now)
}

// 分时槽位也取整日，跳转明细时查看当日而不是单个小时。
export function slotDate(slot?: Pick<ChartSlot, 'key' | 'title'> | null): string | null {
  if (!slot) return null
  const raw = slot.key || slot.title || ''
  const date = raw.slice(0, 10)
  return /^\d{4}-\d{2}-\d{2}$/.test(date) ? date : null
}

export function bucketHasEvents(bucket?: Bucket): boolean {
  if (!bucket) return false
  try {
    return BigInt(bucket.event_count) > 0n
  } catch {
    return false
  }
}

// 以保守的字符宽度估算文本宽度，用于自适应轴边距与刻度抽稀，避免标签被裁切或重叠。
export function estimateTextWidth(text: string, fontSize: number): number {
  let units = 0
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0
    if (code > 0x2e7f) units += 1.02
    else if (ch === ',' || ch === '.' || ch === ':' || ch === '/' || ch === ' ') units += 0.38
    else if (code >= 0x30 && code <= 0x39) units += 0.64
    else if (ch === '%') units += 0.78
    else if (ch === '-') units += 0.42
    else units += 0.62
  }
  return units * fontSize
}

// 根据可用宽度挑选不重叠的刻度下标；数量从末位对齐，必要时优先保留首尾与整点。
export function pickTickIndices(
  count: number,
  plotW: number,
  maxLabelWidth: number,
  hourly: boolean,
  gap = 10,
): number[] {
  if (count <= 0) return []
  if (count === 1) return [0]
  const slotW = plotW / count
  const minGap = maxLabelWidth + gap
  if (hourly && count === 24) {
    const gaps = [6 * slotW, 6 * slotW, 6 * slotW, 5 * slotW]
    if (Math.min(...gaps) >= minGap) return [0, 6, 12, 18, 23]
    if (12 * slotW >= minGap) return [0, 12, 23]
    return 23 * slotW >= minGap ? [0, 23] : [23]
  }
  const fit = Math.max(2, Math.floor(plotW / (minGap + 2)) + 1)
  if (count <= fit) return Array.from({ length: count }, (_, i) => i)
  if (fit === 2) return [0, count - 1]
  const out: number[] = []
  let prev = -1
  for (let k = 0; k < fit; k++) {
    const idx = Math.round((k * (count - 1)) / (fit - 1))
    if (idx !== prev) {
      out.push(idx)
      prev = idx
    }
  }
  return out
}
