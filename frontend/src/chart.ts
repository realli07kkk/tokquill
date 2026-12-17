import { day, hourlySeries, scale, series, value, type Bucket } from './data.ts'

export type ChartStyle = 'pulse' | 'butterfly' | 'stream' | 'matrix' | 'sparkboard'

export interface ChartStyleOption {
  value: ChartStyle
  label: string
  desc: string
}

export const CHART_STYLES: readonly ChartStyleOption[] = [
  {
    value: 'pulse',
    label: '脉冲双轴',
    desc: '渐变发光柱 + 请求次数曲线 + 均值线 + 四维指标快切',
  },
  {
    value: 'butterfly',
    label: '镜像蝶形',
    desc: '上轴输入构成堆叠、下轴输出独立比例尺放大与请求点阵',
  },
  {
    value: 'stream',
    label: '流光面积',
    desc: '平滑发光面积 + 线性 / 对数分层 / 100% 构成切换与累计曲线',
  },
  {
    value: 'matrix',
    label: '极光矩阵',
    desc: '顶部总量脊线 + 五维独立色阶发光热力泳道同步对比',
  },
  {
    value: 'sparkboard',
    label: '精密四轨',
    desc: '总量、输出放大、缓存命中率、请求与单次均耗四轨同步准星',
  },
] as const

export const DEFAULT_CHART_STYLE: ChartStyle = 'pulse'

export function normalizeChartStyle(raw?: string | null): ChartStyle {
  return CHART_STYLES.some((item) => item.value === raw)
    ? (raw as ChartStyle)
    : DEFAULT_CHART_STYLE
}

export interface ChartSlot {
  key: string
  label: string
  title: string
  bucket?: Bucket
}

export function buildChartSlots(
  rows: Bucket[],
  start: string,
  end: string,
  granularity: 'hour' | 'day',
  archivedOnly: boolean,
): ChartSlot[] {
  if (granularity === 'hour') {
    if (archivedOnly) {
      return [
        {
          key: start,
          label: start.slice(5).replace('-', '/'),
          title: start,
          bucket: rows[0],
        },
      ]
    }
    return hourlySeries(rows, start)
  }
  return series(rows, start, end).map(({ date, bucket }) => ({
    key: date,
    label: date.slice(5).replace('-', '/'),
    title: date,
    bucket,
  }))
}

export function bigVal(b?: Bucket, key = 'total'): bigint | null {
  const v = value(b, key)
  return v == null ? null : BigInt(v)
}

export function bigEvents(b?: Bucket): bigint {
  return b ? BigInt(b.event_count) : 0n
}

// 将任意大整数安全归一化至 [0, 1]，避免 int64 溢出 JS Number 安全精度。
export function normBig(v: bigint | null | undefined, ceiling: bigint): number {
  if (v == null || v <= 0n || ceiling <= 0n) return 0
  if (v >= ceiling) return 1
  return Number((v * 10000n) / ceiling) / 10000
}

export function scaleMetric(rows: Bucket[], key = 'total') {
  if (key === 'total') return scale(rows)
  const synthetic: Bucket[] = rows.map((r) => ({
    key: r.key,
    event_count: r.event_count,
    metrics: {
      total: r.metrics[key] ?? { sum: null, known: '0', quality: 'Unknown' },
    },
  }))
  return scale(synthetic)
}

export function niceCeilingBig(max: bigint): bigint {
  if (max <= 0n) return 4n
  const quarter = (max + 3n) / 4n
  const unit = 10n ** BigInt(String(quarter).length - 1)
  const step = [10n, 15n, 20n, 25n, 30n, 40n, 50n, 60n, 75n, 80n, 100n]
    .map((n) => (n * unit + 9n) / 10n)
    .find((n) => n >= quarter)!
  return 4n * step
}

export function cacheHitPercent(b?: Bucket): number | null {
  const read = bigVal(b, 'cache_read')
  const inTotal = bigVal(b, 'input_total')
  if (read == null || inTotal == null || inTotal <= 0n) return null
  if (read > inTotal) return 100
  return Number((read * 1000n) / inTotal) / 10
}

export function avgTokensPerEvent(b?: Bucket): bigint | null {
  const total = bigVal(b, 'total')
  const n = bigEvents(b)
  if (total == null || n <= 0n) return null
  return total / n
}

export function shouldShowTick(index: number, count: number, hourly: boolean): boolean {
  if (count <= 7) return true
  if (hourly && count === 24) {
    return index === 0 || index === 6 || index === 12 || index === 18 || index === 23
  }
  const step = Math.min(6, Math.ceil((count - 1) / 6))
  return (count - 1 - index) % step === 0
}

export function isSparseDaily(granularity: 'hour' | 'day', start: string, end: string): boolean {
  return granularity === 'day' && day(89, start) < end
}

// 平滑三次贝塞尔路径，限制控制点不超过底线（避免零值附近出现负向过冲）。
export function smoothPath(pts: readonly [number, number][], baselineY?: number, ceilingY?: number): string {
  if (!pts.length) return ''
  if (pts.length === 1) return `M${pts[0][0].toFixed(1)},${pts[0][1].toFixed(1)}`
  const clampY = (y: number) => {
    let out = y
    if (baselineY != null) out = Math.min(baselineY, out)
    if (ceilingY != null) out = Math.max(ceilingY, out)
    return out
  }
  let d = `M${pts[0][0].toFixed(1)},${pts[0][1].toFixed(1)}`
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[Math.max(0, i - 1)]
    const p1 = pts[i]
    const p2 = pts[i + 1]
    const p3 = pts[Math.min(pts.length - 1, i + 2)]
    const cp1x = p1[0] + (p2[0] - p0[0]) / 6
    const cp1y = clampY(p1[1] + (p2[1] - p0[1]) / 6)
    const cp2x = p2[0] - (p3[0] - p1[0]) / 6
    const cp2y = clampY(p2[1] - (p3[1] - p1[1]) / 6)
    d += ` C${cp1x.toFixed(1)},${cp1y.toFixed(1)} ${cp2x.toFixed(1)},${cp2y.toFixed(1)} ${p2[0].toFixed(1)},${p2[1].toFixed(1)}`
  }
  return d
}

// 安全计算 BigInt 的近似 log10（用于对数分层视图），保留 10^0..10^19 范围精度。
export function log10Big(v: bigint | null): number | null {
  if (v == null || v <= 0n) return null
  const s = v.toString()
  if (s.length <= 15) return Math.log10(Number(s))
  const head = Number(s.slice(0, 15))
  return Math.log10(head) + (s.length - 15)
}

function makeSampleBucket(
  key: string,
  input: number,
  cacheRead: number,
  cacheWrite: number,
  output: number,
  events: number,
): Bucket {
  const inputTotal = input + cacheRead + cacheWrite
  const total = inputTotal + output
  const full = (n: number) => ({ sum: String(n), known: String(events), quality: 'Complete' as const })
  return {
    key,
    event_count: String(events),
    metrics: {
      input: full(input),
      cache_read: full(cacheRead),
      cache_write: full(cacheWrite),
      output: full(output),
      input_total: full(inputTotal),
      total: full(total),
    },
  }
}

// 将 preserveAspectRatio="xMidYMid meet" SVG 的逻辑 X 坐标直接换算为视口 X，避免悬停时逐项触发 getBoundingClientRect 重排。
export function svgMeetClientX(
  svgRect: { left: number; width: number; height: number },
  viewW: number,
  viewH: number,
  svgX: number,
): number {
  if (viewW <= 0 || viewH <= 0) return svgRect.left
  const scale = Math.min(svgRect.width / viewW, svgRect.height / viewH)
  const offsetX = (svgRect.width - viewW * scale) / 2
  return svgRect.left + offsetX + svgX * scale
}

// 供设置页样式选择器即时预览的确定性合成样本，不访问本地工作区或真实记录。
export function previewChartSample(granularity: 'hour' | 'day'): {
  start: string
  end: string
  rows: Bucket[]
} {
  if (granularity === 'hour') {
    const date = '2026-12-17'
    const points: readonly [number, number, number, number, number, number][] = [
      [0, 12000, 480000, 4000, 2600, 4],
      [1, 6000, 220000, 0, 1400, 2],
      [7, 18000, 760000, 12000, 4800, 7],
      [8, 64000, 2480000, 32000, 16500, 18],
      [9, 285000, 3620000, 96000, 32400, 34],
      [10, 192000, 8450000, 74000, 48200, 56],
      [11, 165000, 7320000, 52000, 44600, 49],
      [12, 82000, 3410000, 18000, 19800, 24],
      [13, 134000, 5260000, 41000, 31200, 38],
      [14, 248000, 10840000, 86000, 62800, 71],
      [15, 312000, 14920000, 118000, 89400, 92],
      [16, 268000, 12460000, 92000, 76200, 81],
      [17, 198000, 9180000, 64000, 54800, 62],
      [18, 96000, 4620000, 24000, 26400, 31],
      [19, 78000, 3280000, 16000, 21200, 23],
      [20, 318000, 4560000, 112000, 42600, 44],
      [21, 214000, 9640000, 68000, 58400, 65],
      [22, 142000, 5920000, 38000, 35600, 41],
      [23, 54000, 2180000, 14000, 13200, 15],
    ]
    return {
      start: date,
      end: date,
      rows: points.map(([h, inp, read, write, out, ev]) =>
        makeSampleBucket(`${date} ${String(h).padStart(2, '0')}`, inp, read, write, out, ev),
      ),
    }
  }
  const days: readonly [string, number, number, number, number, number][] = [
    ['2026-12-11', 8420000, 468000000, 3200000, 2480000, 2840],
    ['2026-12-12', 4960000, 246000000, 1850000, 1320000, 1560],
    ['2026-12-13', 9840000, 212000000, 4200000, 1640000, 1790],
    ['2026-12-14', 6120000, 328000000, 2400000, 1880000, 2120],
    ['2026-12-15', 11240000, 648000000, 4850000, 3420000, 3680],
    ['2026-12-16', 5480000, 288000000, 2100000, 1590000, 1840],
    ['2026-12-17', 2390000, 138000000, 780000, 620400, 962],
  ]
  return {
    start: '2026-12-11',
    end: '2026-12-17',
    rows: days.map(([d, inp, read, write, out, ev]) => makeSampleBucket(d, inp, read, write, out, ev)),
  }
}
