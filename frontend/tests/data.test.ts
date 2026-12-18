import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  number, tokens, tokensCompact, tokenParts, unitSlotWidth, time, project, ratio, flexWeight, day, series, hourlySeries, note, scale, windowRows, rowHeight, composition,
  historyRecords, heatmapGrid, QueryCache, shallowEqualRecord, type Bucket, type HeatmapCell, type Metric, type Summary,
} from '../src/data.ts'
import {
  CHART_STYLES, DEFAULT_CHART_STYLE, normalizeChartStyle, buildChartSlots, normBig, niceCeilingBig,
  cacheHitPercent, avgTokensPerEvent, log10Big, smoothPath, svgMeetClientX, previewChartSample,
} from '../src/chart.ts'
import {
  planComparison, buildComparison, makeDelta, sumPeriodRows, completeTotal, formatCompactTokens,
} from '../src/comparison.ts'
import {
  dailyAverage, activeStreaks, heatCellState, projectLabels as historyProjectLabels,
  retentionStart, isRetainedDay, monthForWeek, monthTitle,
} from '../src/historyInsights.ts'
import {
  emptyFilters, emptyScroll, mergeFilters, hasDrill, sameFilters, cloneSnapshot, monthRange,
  NavHistory, MAX_NAV_HISTORY, type NavSnapshot,
} from '../src/navigation.ts'
import {
  optionalColumns, defaultHiddenColumns, hiddenColumnsKey, loadHiddenColumns, saveHiddenColumns,
  projectLabels as detailProjectLabels,
} from '../src/detail.ts'
import { issueMessage, agentIssueMessage } from '../src/issues.ts'
import { DETAIL_RETENTION_DAYS, detailCutoff, detailRetained } from '../src/charts/chartUi.ts'

const mkMetric = (
  sum: string | null,
  quality: Metric['quality'] = sum == null ? 'Unknown' : 'Complete',
  known = sum == null ? '0' : '1',
): Metric => ({ sum, quality, known })
const mkBucket = (
  key: string | null,
  sum: string | null,
  events = '1',
  quality: Metric['quality'] = sum == null ? 'Unknown' : 'Complete',
  known = sum == null ? '0' : events,
): Bucket => ({ key, event_count: events, metrics: { total: mkMetric(sum, quality, known) } })
const mkSummary = (groups: Bucket[], coverage = 'Complete', total = '1000'): Summary => ({
  key: null,
  event_count: '10',
  coverage,
  metrics: { total: mkMetric(total, 'Complete', '10') },
  groups,
})
test('整数精度和缺项', () => {
  assert.equal(number('9223372036854775807'), '9,223,372,036,854,775,807')
  assert.equal(number(null), '—')
  assert.equal(number('0'), '0')
  assert.equal(ratio('1', '4'), 25)
  assert.equal(flexWeight('845120', '1336800'), 63.2196)
  assert.equal(flexWeight('9223372036854775806', '9223372036854775807'), 99.9999)
  assert.equal(flexWeight('0', '100'), 0)
  assert.equal(flexWeight(null, '100'), 0)
  assert.equal(
    note({
      event_count: '2',
      key: null,
      metrics: { total: { sum: '7', known: '1', quality: 'Partial' } },
    }),
    '已知小计 · 1/2',
  )
})
test('UTC 跨年与缺失日期', () => {
  assert.equal(day(1, '2025-12-31'), '2026-01-01')
  const days = series([], '2026-01-01', '2026-01-07')
  assert.equal(days.length, 7)
  assert.equal(days[5].bucket, undefined)
})

test('按小时序列固定 24 小时并忽略空键归档桶', () => {
  const b = (key: string | null, sum: string): Bucket => ({
    key,
    event_count: '1',
    metrics: { total: { sum, known: '1', quality: 'Complete' } },
  })
  const hours = hourlySeries([b(null, '999'), b('2026-12-17 09', '120'), b('2026-12-17 23', '340')], '2026-12-17')
  assert.equal(hours.length, 24)
  assert.equal(hours[0].label, '00:00')
  assert.equal(hours[0].bucket, undefined)
  assert.equal(hours[9].key, '2026-12-17 09')
  assert.equal(hours[9].title, '2026-12-17 09:00–09:59')
  assert.equal(hours[9].bucket?.metrics.total.sum, '120')
  assert.equal(hours[23].label, '23:00')
  assert.equal(hours[23].bucket?.metrics.total.sum, '340')
})

test('构成条在总量、输入合计与输出完整时保留已知分项并单列未拆分输入，不倒推分项', () => {
  const full = (sum: string): Metric => ({ sum, known: '2', quality: 'Complete' })
  const bucket: Bucket = {
    key: null, event_count: '2',
    metrics: {
      input: full('30'), cache_read: full('70'), cache_write: full('0'), output: full('12'),
      input_total: full('100'), total: full('112'),
    },
  }
  const { metrics } = bucket
  assert.deepEqual(composition(bucket), {
    input: '30', cache_read: '70', cache_write: '0', unsplit_input: '0', output: '12',
  })
  // 顶层三项（输入合计、输出、总量）缺失或不完整时不得绘制构成
  for (const key of ['input_total', 'output', 'total'] as const) {
    for (const incomplete of [
      { sum: null, known: '0', quality: 'Unknown' },
      { sum: '0', known: '1', quality: 'Partial' },
    ] as const) {
      assert.equal(composition({ ...bucket, metrics: { ...metrics, [key]: incomplete } }), null)
    }
  }
  // 输入分项部分已知或未知时，保留已知部分并将差额归入未拆分输入
  assert.deepEqual(
    composition({
      ...bucket,
      metrics: {
        ...metrics,
        input: { sum: '20', known: '1', quality: 'Partial' },
        cache_write: { sum: null, known: '0', quality: 'Unknown' },
      },
    }),
    { input: '20', cache_read: '70', cache_write: '0', unsplit_input: '10', output: '12' },
  )
  // 已知分项之和大于输入合计时拒绝绘制
  assert.equal(composition({ ...bucket, metrics: { ...metrics, input: full('40') } }), null)
  assert.equal(composition({ ...bucket, metrics: { ...metrics, input_total: full('101') } }), null)
  assert.equal(composition({ ...bucket, event_count: '3' }), null, '已知数必须匹配事件数')
  assert.equal(composition({ key: null, event_count: '0', metrics: {} }), null)
  for (const key of Object.keys(metrics)) metrics[key] = full('0')
  assert.equal(composition(bucket), null, '总量为零时没有占比')
  metrics.input = metrics.input_total = full('9223372036854775806')
  metrics.output = full('1')
  metrics.total = full('9223372036854775807')
  assert.equal(composition(bucket)?.input, '9223372036854775806')
  assert.equal(composition(bucket)?.unsplit_input, '0')
  metrics.output = full('2')
  assert.equal(composition(bucket), null, '超过安全整数时仍能识别 1 Token 的差异')
})

test('明细只渲染可视行并覆盖末行', () => {
  assert.deepEqual(windowRows(50, 0, rowHeight * 10), { start: 0, end: 20 })
  assert.deepEqual(windowRows(50, rowHeight * 40, rowHeight * 10), { start: 35, end: 50 })
  assert.deepEqual(windowRows(2, rowHeight * 40, rowHeight * 10), { start: 0, end: 2 })
})

test('趋势轴覆盖极值，保留整数精度且不把空值当事件', () => {
  const bucket = (sum: string | null): Bucket => ({
    key: null,
    event_count: '1',
    metrics: { total: { sum, known: sum == null ? '0' : '1', quality: sum == null ? 'Unknown' : 'Complete' } },
  })
  assert.equal(scale([]).ceiling, '4')
  assert.deepEqual(scale([bucket(null), bucket('0')]).ticks.map((t) => t.label), ['4', '3', '2', '1', '0'])
  assert.deepEqual(scale([bucket('1998702')]).ticks.map((t) => t.label), ['200万', '150万', '100万', '50万', '0'])
  const max = scale([bucket('9223372036854775807')])
  assert.equal(max.ticks[0].exact, '10,000,000,000,000,000,000')
  assert.equal(max.ticks[0].label, '100,000,000,000亿')
  assert.equal(max.ceiling, '10000000000000000000')
})

test('Token 中文量级格式覆盖万、千万、亿档位、进位边界和大整数', () => {
  assert.equal(tokens(null), '—')
  assert.equal(tokens('0'), '0')
  assert.equal(tokens('112'), '112')
  assert.equal(tokens('9999'), '9,999')
  assert.equal(tokens('10000'), '1 万 token')
  assert.equal(tokens('12345'), '1.23 万 token')
  assert.equal(tokens('99999'), '10 万 token')
  assert.equal(tokens('100000'), '10 万 token')
  assert.equal(tokens('417750'), '41.78 万 token')
  assert.equal(tokens('919050'), '91.91 万 token')
  assert.equal(tokens('1024320'), '102.43 万 token')
  assert.equal(tokens('1336800'), '133.68 万 token')
  assert.equal(tokens('9999949'), '999.99 万 token')
  assert.equal(tokens('9999950'), '1 千万 token')
  assert.equal(tokens('10000000'), '1 千万 token')
  assert.equal(tokens('12345678'), '1.23 千万 token')
  assert.equal(tokens('99949999'), '9.99 千万 token')
  assert.equal(tokens('99950000'), '1 亿 token')
  assert.equal(tokens('123456789'), '1.23 亿 token')
  assert.equal(tokens('9007199254740991'), '90,071,992.55 亿 token')
  assert.equal(tokens('9223372036854775807'), '92,233,720,368.55 亿 token')
  assert.equal(tokensCompact('1600000'), '160万')
  assert.equal(tokensCompact('800000'), '80万')
  assert.equal(tokensCompact('12000000'), '1.2千万')
  assert.equal(tokensCompact('5000'), '5,000')
})

test('本地时区时间显示与项目路径解析', () => {
  const ms = 1767225600000
  const d = new Date(ms)
  const pad = (n: number) => String(n).padStart(2, '0')
  const expected = `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
  assert.equal(time(String(ms)), expected)
  assert.equal(time(null), '—')
  const map = { abcdef0123456789: '/Users/Example/work/app' }
  assert.equal(project('abcdef0123456789', map), '/Users/Example/work/app')
  assert.equal(project('1234567890abcdef', map), '1234567890')
  assert.equal(project(null, map), '未知项目')
})

test('历史极值统计正确处理空值、零值、同值与未知维度回退', () => {
  const b = (key: string | null, sum: string | null, count = '10'): Bucket => ({
    key,
    event_count: count,
    metrics: {
      total: { sum, known: sum == null ? '0' : count, quality: sum == null ? 'Unknown' : 'Complete' },
    },
  })
  const empty = historyRecords([], [], [])
  assert.equal(empty.maxDay, null)
  assert.equal(empty.maxDailyRequests, null)
  assert.equal(empty.maxProject, null)
  assert.equal(empty.maxModel, null)

  const rec = historyRecords(
    [b('2026-12-01', null, '50'), b('2026-12-02', '50000', '10'), b('2026-12-03', '50000', '8')],
    [b(null, '900000', '40'), b('proj_a', '120000', '5'), b('proj_b', '120000', '9')],
    [b(null, '500000', '20'), b('model-a', '0', '3')],
  )
  assert.equal(rec.maxDay?.key, '2026-12-03', '总量相同时取较近日期')
  assert.equal(rec.maxDailyRequests?.key, '2026-12-01', '单日请求数独立于未知总量')
  assert.equal(rec.maxProject?.key, 'proj_b', '已知项目优先于未知桶，且同总量取事件多者')
  assert.equal(rec.maxModel?.key, 'model-a', '零值有效且已知模型优先')

  const fallback = historyRecords([], [b(null, '800', '2')], [b(null, '800', '2')])
  assert.equal(fallback.maxProject?.key, null)
  assert.equal(fallback.maxModel?.key, null)
})

test('热力图按周对齐并区分未知、零值、多档活跃度与超长截断', () => {
  const b = (key: string, sum: string | null, count = '1'): Bucket => ({
    key,
    event_count: count,
    metrics: {
      total: { sum, known: sum == null ? '0' : count, quality: sum == null ? 'Unknown' : 'Complete' },
    },
  })
  const rows = [
    b('2026-12-01', null, '2'),
    b('2026-12-02', '0', '1'),
    b('2026-12-03', '100', '1'),
    b('2026-12-04', '200', '1'),
    b('2026-12-05', '300', '1'),
    b('2026-12-06', '400', '1'),
  ]
  const grid = heatmapGrid(rows, '2026-12-01', '2026-12-10')
  assert.equal(grid.clipped, false)
  assert.equal(grid.activeDays, 6)
  assert.equal(grid.weeks.every((w) => w.length === 7), true)
  const cells = grid.weeks.flat()
  const byDate = (d: string) => cells.find((c) => c.date === d)!
  assert.equal(byDate('2026-12-01').unknown, true)
  assert.equal(byDate('2026-12-01').level, 0)
  assert.equal(byDate('2026-12-02').level, 0)
  assert.equal(byDate('2026-12-02').unknown, false)
  assert.equal(byDate('2026-12-03').level, 1)
  assert.equal(byDate('2026-12-04').level, 2)
  assert.equal(byDate('2026-12-05').level, 3)
  assert.equal(byDate('2026-12-06').level, 4)
  assert.equal(byDate('2026-12-11').outOfRange, true)

  const longGrid = heatmapGrid(rows, '2020-01-01', '2026-12-10')
  assert.equal(longGrid.clipped, true)
  assert.equal(longGrid.windowStart, '2025-12-11')
})

test('图表样式规范化、大整数归一化、缓存命中率、对数与归档单日回退', () => {
  assert.equal(CHART_STYLES.length, 5)
  assert.equal(normalizeChartStyle('butterfly'), 'butterfly')
  assert.equal(normalizeChartStyle('sparkboard'), 'sparkboard')
  assert.equal(normalizeChartStyle('unknown-style'), DEFAULT_CHART_STYLE)
  assert.equal(normalizeChartStyle(null), DEFAULT_CHART_STYLE)

  assert.equal(normBig(9223372036854775807n, 9223372036854775807n), 1)
  assert.equal(normBig(500n, 1000n), 0.5)
  assert.equal(normBig(0n, 1000n), 0)
  assert.equal(normBig(null, 1000n), 0)
  assert.equal(niceCeilingBig(0n), 4n)
  assert.equal(niceCeilingBig(1998702n), 2000000n)

  const bucket: Bucket = {
    key: '2026-12-17 15',
    event_count: '4',
    metrics: {
      cache_read: { sum: '950', known: '4', quality: 'Complete' },
      input_total: { sum: '1000', known: '4', quality: 'Complete' },
      total: { sum: '1020', known: '4', quality: 'Complete' },
    },
  }
  assert.equal(cacheHitPercent(bucket), 95)
  assert.equal(avgTokensPerEvent(bucket), 255n)
  assert.equal(cacheHitPercent({ key: null, event_count: '1', metrics: { input_total: { sum: '0', known: '1', quality: 'Complete' }, cache_read: { sum: '0', known: '1', quality: 'Complete' } } }), null)

  assert.equal(log10Big(null), null)
  assert.equal(log10Big(0n), null)
  assert(Math.abs((log10Big(1000000n) ?? 0) - 6) < 1e-9)
  assert(Math.abs((log10Big(10n ** 18n) ?? 0) - 18) < 1e-6)
  assert.match(smoothPath([[0, 100], [50, 20], [100, 100]], 100, 0), /^M0\.0,100\.0 C/)

  const archivedSlots = buildChartSlots(
    [{ key: null, event_count: '5', metrics: { total: { sum: '100', known: '5', quality: 'Complete' } } }],
    '2026-01-01',
    '2026-01-01',
    'hour',
    true,
  )
  assert.equal(archivedSlots.length, 1)
  assert.equal(archivedSlots[0].label, '01/01')

  const sampleH = previewChartSample('hour')
  assert.equal(sampleH.start, sampleH.end)
  assert(sampleH.rows.length > 0 && sampleH.rows.every((r) => r.key?.startsWith(sampleH.start + ' ')))
  const sampleD = previewChartSample('day')
  assert.equal(sampleD.rows.length, 7)
})

test('查询 LRU 缓存、代际失效、浅比较与 SVG 坐标映射', () => {
  assert.equal(number('-1234567'), '-1,234,567')
  assert.equal(tokens('-12345'), '-1.23 万 token')
  assert.equal(tokensCompact('-9999'), '-9,999')

  const cache = new QueryCache(2)
  assert.equal(cache.epoch, 0)
  cache.set('a', 1)
  cache.set('b', 2)
  assert.equal(cache.get('a'), 1) // 刷新 a 的最近访问顺序
  cache.set('c', 3) // 淘汰最久未用的 b
  assert.equal(cache.get('b'), undefined)
  assert.equal(cache.get('a'), 1)
  assert.equal(cache.get('c'), 3)

  const staleEpoch = cache.epoch
  cache.invalidate()
  assert.equal(cache.epoch, 1)
  assert.equal(cache.get('a'), undefined)
  cache.set('d', 4, staleEpoch) // 旧代际回包不得污染新代际缓存
  assert.equal(cache.get('d'), undefined)
  cache.set('d', 4, cache.epoch)
  assert.equal(cache.get('d'), 4)

  assert.equal(shallowEqualRecord({ a: '1', b: '2' }, { b: '2', a: '1' }), true)
  assert.equal(shallowEqualRecord({ a: '1' }, { a: '2' }), false)
  assert.equal(shallowEqualRecord({ a: '1' }, { a: '1', b: '2' }), false)

  // 宽度冗余时 xMidYMid meet 居中缩放：height=200/viewH=200 => scale=1，offsetX=(800-680)/2=60
  assert.equal(svgMeetClientX({ left: 100, width: 800, height: 200 }, 680, 200, 340), 500)
  // 高度冗余时按宽度缩放：width=340/viewW=680 => scale=0.5，offsetX=0
  assert.equal(svgMeetClientX({ left: 20, width: 340, height: 400 }, 680, 200, 100), 70)
})

test('今日对比仅汇总已完成小时并区分无活动、显式零与部分来源', () => {
  const plan = planComparison({
    start: '2026-12-17', end: '2026-12-17', granularity: 'hour',
    todayDate: '2026-12-17', currentHour: 10,
  })
  assert.equal(plan?.kind, 'today')
  if (!plan || plan.kind !== 'today') return
  assert.equal(plan.hours, 10)
  assert.equal(plan.cutoff, '10:00')
  assert.equal(plan.yesterday, '2026-12-16')
  assert.deepEqual(plan.currentWindow, { from: '2026-12-17', to: '2026-12-18' })
  assert.deepEqual(plan.periodWindow, { from: '2026-12-16', to: '2026-12-17' })
  assert.equal(plan.yoyWindow, null)
  assert.equal(planComparison({ start: '2026-12-17', end: '2026-12-17', granularity: 'day', todayDate: '2026-12-17', currentHour: 10 }), null)
  assert.equal(planComparison({ start: '2026-12-17', end: '2026-12-17', granularity: 'hour', todayDate: '2026-12-17', currentHour: 0 }), null)

  const baseline = mkSummary([
    mkBucket('2026-12-16 09', '90'),
    mkBucket('2026-12-16 10', '500'), // 尚未完成的时段不参与
  ])
  const build = (rows: Bucket[], overrides: Partial<Parameters<typeof buildComparison>[0]> = {}) =>
    buildComparison({ plan, currentRows: rows, currentGranularity: 'hour', baselinePeriod: baseline, ...overrides })

  const sparse = build([
    mkBucket('2026-12-17 09', '120'),
    mkBucket('2026-12-17 10', null, '1', 'Unknown', '0'), // 未完成时段即使未知也忽略
  ])
  assert.equal(sparse?.period?.current, 120n)
  assert.equal(sparse?.period?.baseline, 90n)
  assert.equal(sparse?.period?.percentText, '+33.3%')
  assert.equal(sparse?.period?.direction, 'up')
  assert.equal(sparse?.yoy, null)

  assert.equal(build([]), null, '本期无活动不显示 -100%')
  assert.equal(build([mkBucket('2026-12-17 09', '0', '0', 'Complete', '0')]), null, '零事件仍视为无活动')
  const explicitZero = build([mkBucket('2026-12-17 09', '0')])
  assert.equal(explicitZero?.period?.current, 0n)
  assert.equal(explicitZero?.period?.percentText, '-100.0%')
  assert.equal(explicitZero?.period?.direction, 'down')

  assert.equal(build([mkBucket('2026-12-16 09', '120')]), null, '跨日行拒绝')
  assert.equal(build([mkBucket('2026-12-17 09', '120', '2', 'Partial', '1')]), null)
  assert.equal(build([mkBucket('2026-12-17 09', '120')], { coverage: 'Partial' }), null)
  assert.equal(build([mkBucket('2026-12-17 09', '120')], { baselinePeriod: mkSummary([mkBucket('2026-12-16 09', '90')], 'Partial') }), null)
  assert.equal(build([mkBucket('2026-12-17 09', '120')], { baselinePeriod: mkSummary([mkBucket('2026-12-16 09', '0')]) }), null, '零基线不比较')
  assert.equal(build([mkBucket('2026-12-17 09', '120')], { baselinePeriod: mkSummary([mkBucket('2026-12-16 09', '90', '2', 'Partial', '1')]) }), null)

  const huge = build(
    [mkBucket('2026-12-17 09', '9907919180215100')],
    { baselinePeriod: mkSummary([mkBucket('2026-12-16 09', '9007199254741000')]) },
  )
  assert.equal(huge?.period?.delta, 900719925474100n)
  assert.equal(huge?.period?.percentText, '+10.0%')
  assert.equal(huge?.period?.percent, 10)

  assert.equal(makeDelta(5n, 0n), null)
  assert.equal(makeDelta(5n, -1n), null)
  assert.deepEqual(makeDelta(5n, 5n), {
    current: 5n, baseline: 5n, delta: 0n, direction: 'flat', percent: 0, percentText: '0.0%',
  })
  assert.equal(makeDelta(1n, 3n)?.percentText, '-66.7%')
  assert.equal(makeDelta(5n, 3n)?.percentText, '+66.7%')
})

test('区间对比支持稀疏日、显式零、零/部分基线与同比闰月边界', () => {
  const plan = planComparison({
    start: '2026-02-26', end: '2026-02-28', granularity: 'day', todayDate: '2026-03-10',
  })
  assert.equal(plan?.kind, 'days')
  if (!plan || plan.kind !== 'days') return
  assert.equal(plan.days, 3)
  assert.equal(plan.excludedToday, false)
  assert.deepEqual(plan.currentWindow, { from: '2026-02-26', to: '2026-03-01' })
  assert.deepEqual(plan.periodWindow, { from: '2026-02-23', to: '2026-02-26' })
  assert.deepEqual(plan.yoyWindow, { from: '2025-02-26', to: '2025-03-01' })

  const build = (rows: Bucket[], overrides: Partial<Parameters<typeof buildComparison>[0]> = {}) =>
    buildComparison({
      plan,
      currentRows: rows,
      currentGranularity: 'day',
      baselinePeriod: mkSummary([mkBucket('2026-02-24', '50')]),
      baselineYoy: mkSummary([mkBucket('2025-02-27', '200')]),
      ...overrides,
    })

  const cmp = build([
    mkBucket('2026-02-26', '100'),
    mkBucket('2026-02-28', '0'), // 显式零计入事件与总量
  ])
  assert.equal(cmp?.kind, 'days')
  assert.equal(cmp?.period?.current, 100n)
  assert.equal(cmp?.period?.baseline, 50n)
  assert.equal(cmp?.period?.percentText, '+100.0%')
  assert.equal(cmp?.yoy?.baseline, 200n)
  assert.equal(cmp?.yoy?.percentText, '-50.0%')

  assert.equal(build([]), null)
  assert.equal(build([mkBucket('2026-02-26', '0', '0', 'Complete', '0')]), null, '零事件不算显式零')
  const explicitZero = build([mkBucket('2026-02-26', '0')])
  assert.equal(explicitZero?.period?.current, 0n)
  assert.equal(explicitZero?.period?.percentText, '-100.0%')
  assert.equal(explicitZero?.yoy?.percentText, '-100.0%')

  const zeroBase = build([mkBucket('2026-02-26', '100')], {
    baselinePeriod: mkSummary([mkBucket('2026-02-24', '0')]),
  })
  assert.equal(zeroBase?.period, null)
  assert.equal(zeroBase?.yoy?.baseline, 200n)
  const partialBase = build([mkBucket('2026-02-26', '100')], {
    baselinePeriod: mkSummary([mkBucket('2026-02-24', '50', '2', 'Partial', '1')]),
  })
  assert.equal(partialBase?.period, null)
  assert.equal(partialBase?.yoy?.baseline, 200n)
  assert.equal(build([mkBucket('2026-02-26', '100')], {
    baselinePeriod: mkSummary([mkBucket('2026-02-24', '50')], 'Partial'),
  })?.period, null)
  const partialRoot = mkSummary([mkBucket('2026-02-24', '50')])
  partialRoot.metrics.total = mkMetric('50', 'Partial', '9')
  assert.equal(build([mkBucket('2026-02-26', '100')], { baselinePeriod: partialRoot })?.period, null)
  const partialYoy = build([mkBucket('2026-02-26', '100')], {
    baselineYoy: mkSummary([mkBucket('2025-02-27', '200')], 'Partial'),
  })
  assert.equal(partialYoy?.yoy, null)
  assert.equal(partialYoy?.period?.baseline, 50n)
  assert.equal(build([mkBucket('2026-02-26', '100')], { coverage: 'Partial' }), null)
  assert.equal(build([mkBucket('2026-02-26', '100', '2', 'Partial', '1')]), null)
  assert.equal(build([mkBucket('2026-02-26', '100'), mkBucket('2026-02-26', '100')]), null, '重复日键拒绝')
  assert.equal(build([mkBucket('2026-02-30', '100')]), null, '非法日期拒绝')
  assert.equal(build([mkBucket('2026-02-25', '100')]), null, '仅窗口外行视为无活动')

  const leapDay = planComparison({ start: '2024-02-29', end: '2024-02-29', granularity: 'day', todayDate: '2024-03-10' })
  assert.equal(leapDay?.kind === 'days' ? leapDay.yoyWindow : 'wrong', null, '2023-02-29 不存在时取消同比')
  const leapYoY = planComparison({ start: '2023-02-28', end: '2023-02-28', granularity: 'day', todayDate: '2023-03-10' })
  assert.deepEqual(leapYoY?.kind === 'days' ? leapYoY.yoyWindow : null, { from: '2022-02-28', to: '2022-03-01' })

  const cap = planComparison({ start: '2025-01-01', end: '2025-12-31', granularity: 'day', todayDate: '2026-01-10' })
  assert.equal(cap?.kind, 'days')
  if (cap?.kind === 'days') {
    assert.equal(cap.days, 365)
    assert.equal(cap.yoyWindow, null, '闰年同比跨度为 366 天不匹配')
  }
  assert.equal(planComparison({ start: '2025-01-01', end: '2026-01-01', granularity: 'day', todayDate: '2026-01-10' }), null, '超过 365 天拒绝')
})

test('区间汇总拒绝未知、重复与非法键并忽略窗口外行', () => {
  assert.equal(sumPeriodRows([], '2026-01-01', '2026-01-02', 'day'), 0n)
  assert.equal(sumPeriodRows([
    mkBucket('2026-01-01', '5'),
    mkBucket('2026-01-03', null),
  ], '2026-01-01', '2026-01-03', 'day'), 5n)
  assert.equal(sumPeriodRows([
    mkBucket('2026-01-01', '5'), mkBucket('2026-01-01', '5'),
  ], '2026-01-01', '2026-01-02', 'day'), null)
  assert.equal(sumPeriodRows([
    mkBucket('2026-01-01', '5', '2', 'Partial', '1'),
  ], '2026-01-01', '2026-01-02', 'day'), null)
  assert.equal(sumPeriodRows([mkBucket('bad', '5')], '2026-01-01', '2026-01-02', 'day'), null)
  assert.equal(sumPeriodRows([mkBucket('2026-01-01 01', '5')], '2026-01-01', '2026-01-02', 'hour'), 5n)
  assert.equal(sumPeriodRows([mkBucket('2026-01-01 02', null)], '2026-01-01', '2026-01-02', 'hour', 2), 0n)
  assert.equal(completeTotal(mkBucket('2026-01-01', '5')), 5n)
  assert.equal(completeTotal(mkBucket('2026-01-01', '5', '2', 'Complete', '1')), null)
  assert.equal(completeTotal(mkBucket('2026-01-01', 'bad')), null)
})

test('tokenParts 固定两位小数缩放并处理紧凑格式与未知值', () => {
  assert.deepEqual(tokenParts('112'), { value: '112', unit: '', scaled: false })
  assert.deepEqual(tokenParts('9999'), { value: '9,999', unit: '', scaled: false })
  assert.deepEqual(tokenParts('12345'), { value: '1.23', unit: '万', scaled: true })
  assert.deepEqual(tokenParts('-12345'), { value: '-1.23', unit: '万', scaled: true })
  assert.deepEqual(tokenParts('9999950'), { value: '1.00', unit: '千万', scaled: true })
  assert.deepEqual(tokenParts('9223372036854775807'), { value: '92,233,720,368.55', unit: '亿', scaled: true })
  assert.deepEqual(tokenParts(null), { value: '—', unit: '', scaled: false })
  assert.deepEqual(tokenParts('not-a-number'), { value: '—', unit: '', scaled: false })
  assert.equal(formatCompactTokens('12345'), '1.23 万')
  assert.equal(formatCompactTokens('112'), '112')
  assert.equal(formatCompactTokens(null), '—')
  assert.equal(tokensCompact(null), '—')
  assert.equal(tokensCompact('not-a-number'), '—')
})

test('热力图单元状态区分无事件、零用量、未知与已知用量', () => {
  const cell = (bucket?: Bucket): HeatmapCell => ({
    date: '2026-12-01', bucket, level: 0, unknown: false, outOfRange: false,
  })
  assert.equal(heatCellState(cell()), 'empty')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', '0', '0', 'Complete', '0'))), 'empty')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', null, '2'))), 'unknown')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', '0', '2', 'Unknown', '0'))), 'unknown')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', '0'))), 'zero')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', '5', '2', 'Partial', '1'))), 'usage')
  assert.equal(heatCellState(cell(mkBucket('2026-12-01', 'bad'))), 'unknown')
})

test('日均与活跃连续天数按活跃日、完整度与锚点口径计算', () => {
  assert.deepEqual(dailyAverage([]), {
    activeDays: 0, completeDays: 0, partialDays: 0, unknownDays: 0, knownDays: 0,
    knownSum: 0n, average: null, quality: 'Empty', lowerBound: false,
  })
  const complete = dailyAverage([
    mkBucket('2026-12-01', '10'),
    mkBucket('2026-12-02', '11'),
    mkBucket('2026-12-03', '0', '0', 'Complete', '0'),
  ])
  assert.equal(complete.activeDays, 2)
  assert.equal(complete.knownSum, 21n)
  assert.equal(complete.average, 11n)
  assert.equal(complete.quality, 'Complete')
  assert.equal(complete.lowerBound, false)

  const partial = dailyAverage([
    mkBucket('2026-12-01', '10'),
    mkBucket('2026-12-02', '5', '2', 'Partial', '1'),
  ])
  assert.equal(partial.activeDays, 2)
  assert.equal(partial.completeDays, 1)
  assert.equal(partial.partialDays, 1)
  assert.equal(partial.average, 7n, '部分数据向下取整为下限')
  assert.equal(partial.quality, 'Partial')
  assert.equal(partial.lowerBound, true)

  const withUnknown = dailyAverage([
    mkBucket('2026-12-01', '10'),
    mkBucket('2026-12-02', null, '1', 'Unknown', '0'),
    mkBucket('2026-12-03', 'bad'),
  ])
  assert.equal(withUnknown.activeDays, 3)
  assert.equal(withUnknown.unknownDays, 2)
  assert.equal(withUnknown.knownSum, 10n)
  assert.equal(withUnknown.average, 3n, '分母仍为全部活跃日')
  assert.equal(withUnknown.quality, 'Partial')

  const unknownOnly = dailyAverage([mkBucket('2026-12-01', null, '1', 'Unknown', '0')])
  assert.equal(unknownOnly.average, null)
  assert.equal(unknownOnly.quality, 'Unknown')
  assert.equal(unknownOnly.lowerBound, true)

  const zeroComplete = dailyAverage([mkBucket('2026-12-01', '0')])
  assert.equal(zeroComplete.average, 0n)
  assert.equal(zeroComplete.quality, 'Complete')
  assert.equal(zeroComplete.lowerBound, false)

  const huge = dailyAverage([
    mkBucket('2026-12-01', '9223372036854775807'),
    mkBucket('2026-12-02', '9223372036854775805'),
  ])
  assert.equal(huge.knownSum, 18446744073709551612n)
  assert.equal(huge.average, 9223372036854775806n)

  const streak = activeStreaks([
    mkBucket('2026-02-27', '1'),
    mkBucket('2026-02-28', '1'),
    mkBucket('2026-03-01', '1'),
    mkBucket('2026-03-01', '1'),
    mkBucket('2026-03-02', '1'),
    mkBucket('2026-03-03', '0', '0', 'Complete', '0'),
    mkBucket('2026-03-04', '1'),
    mkBucket('not-a-day', '1'),
  ], '2026-03-04')
  assert.equal(streak.activeDays, 5)
  assert.equal(streak.longest, 4)
  assert.equal(streak.longestStart, '2026-02-27')
  assert.equal(streak.longestEnd, '2026-03-02')
  assert.equal(streak.current, 1)
  assert.equal(streak.currentStart, '2026-03-04')
  assert.equal(streak.currentEnd, '2026-03-04')

  const anchored = activeStreaks([
    mkBucket('2024-02-28', '1'),
    mkBucket('2024-02-29', '1'),
    mkBucket('2024-03-01', '1'),
  ], '2024-03-01')
  assert.equal(anchored.longest, 3)
  assert.equal(anchored.current, 3)
  assert.equal(anchored.currentStart, '2024-02-28')
  assert.equal(anchored.currentEnd, '2024-03-01')

  const stale = activeStreaks([mkBucket('2026-03-01', '1'), mkBucket('2026-03-02', '1')], '2026-03-05')
  assert.equal(stale.current, 0)
  assert.equal(stale.currentStart, null)
  assert.equal(activeStreaks([]).activeDays, 0)
})

test('明细项目标签在同名目录、重复路径与缺失路径下保持唯一', () => {
  const sameBase = detailProjectLabels(['ka', 'kb', 'kc'], {
    ka: '/work/alpha/app',
    kb: '/work/beta/app',
    kc: 'C:\\Users\\app',
  })
  assert.equal(sameBase.get('ka')?.text, 'alpha/app')
  assert.equal(sameBase.get('kb')?.text, 'beta/app')
  assert.equal(sameBase.get('kc')?.text, 'Users/app')
  assert.equal(sameBase.get('ka')?.path, '/work/alpha/app')

  const deep = detailProjectLabels(['ka', 'kb'], {
    ka: '/one/shared/app',
    kb: '/two/shared/app',
  })
  assert.equal(deep.get('ka')?.text, 'one/shared/app')
  assert.equal(deep.get('kb')?.text, 'two/shared/app')

  const samePath = detailProjectLabels(['abcdefghij1', 'abcdefghij2'], {
    abcdefghij1: '/repo/app',
    abcdefghij2: '/repo/app',
  })
  assert.equal(samePath.get('abcdefghij1')?.text, 'app · abcdefghij1')
  assert.equal(samePath.get('abcdefghij2')?.text, 'app · abcdefghij2')
  const shortDup = detailProjectLabels(['abc1', 'abc2'], { abc1: '/repo/app', abc2: '/repo/app' })
  assert.equal(shortDup.get('abc1')?.text, 'app · abc1')

  const single = detailProjectLabels([], { only: '/srv/one' })
  assert.equal(single.get('only')?.text, 'one')
  assert.equal(single.get('only')?.path, '/srv/one')
  const missing = detailProjectLabels(['1234567890abcdef'], {})
  assert.deepEqual(missing.get('1234567890abcdef'), {
    key: '1234567890abcdef', text: '1234567890', path: null,
  })
})

test('历史项目标签为同尾部路径和同路径多键自动加长', () => {
  const samePath = historyProjectLabels(
    [mkBucket('aaaaaaaaaa', '1'), mkBucket('bbbbbbbbbb', '1')],
    { aaaaaaaaaa: '/repo/app', bbbbbbbbbb: '/repo/app' },
  )
  assert.equal(samePath.get('aaaaaaaaaa')?.label, 'repo/app · aaaaaa')
  assert.equal(samePath.get('bbbbbbbbbb')?.label, 'repo/app · bbbbbb')
  assert.equal(samePath.get('aaaaaaaaaa')?.title, '/repo/app · aaaaaaaaaa')
  assert.equal(samePath.get('aaaaaaaaaa')?.full, '/repo/app')

  const collidedTail = historyProjectLabels(
    [mkBucket('ka', '1'), mkBucket('kb', '1')],
    { ka: '/x/y/app', kb: '/z/y/app' },
  )
  assert.equal(collidedTail.get('ka')?.label, 'x/y/app')
  assert.equal(collidedTail.get('kb')?.label, 'z/y/app')

  const unknown = historyProjectLabels([mkBucket(null, '1')], {})
  assert.equal(unknown.get('~')?.label, '未知项目')
  assert.equal(unknown.get('~')?.title, '未知项目')

  const noPath = historyProjectLabels(
    [mkBucket('0123456789aaaa', '1'), mkBucket('0123456789bbbb', '1')],
    {},
  )
  assert.equal(noPath.get('0123456789aaaa')?.label, '0123456789aaaa')
  assert.equal(noPath.get('0123456789bbbb')?.label, '0123456789bbbb')
})

test('列显示偏好读取时清洗未知项、非法存储并容忍异常', () => {
  const defaults = ['input', 'cache_read', 'cache_write']
  assert.deepEqual([...defaultHiddenColumns], defaults)
  assert.deepEqual(loadHiddenColumns(null), defaults)
  const data = new Map<string, string>()
  const storage = {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => { data.set(key, value) },
  } as unknown as Storage
  assert.deepEqual(loadHiddenColumns(storage), defaults)

  data.set(hiddenColumnsKey, '{bad')
  assert.deepEqual(loadHiddenColumns(storage), defaults)
  data.set(hiddenColumnsKey, '{"total":true}')
  assert.deepEqual(loadHiddenColumns(storage), defaults)
  data.set(hiddenColumnsKey, JSON.stringify(['total', 'latency_ms', 'input', 42, 'bogus', 'input']))
  assert.deepEqual(loadHiddenColumns(storage), ['input', 'latency_ms'])

  saveHiddenColumns(['latency_ms', 'bogus', 'input', 'latency_ms'], storage)
  assert.equal(data.get(hiddenColumnsKey), JSON.stringify(['input', 'latency_ms']))
  assert.deepEqual(loadHiddenColumns(storage), ['input', 'latency_ms'])

  const throwing = {
    getItem: () => { throw new Error('denied') },
    setItem: () => { throw new Error('denied') },
  } as unknown as Storage
  assert.deepEqual(loadHiddenColumns(throwing), defaults)
  assert.doesNotThrow(() => saveHiddenColumns(['input'], throwing))
  assert.equal(optionalColumns.length, 9)
  const all = loadHiddenColumns({
    getItem: () => JSON.stringify(optionalColumns.map((col) => col.key)),
    setItem: () => {},
  } as unknown as Storage)
  assert.deepEqual(all, optionalColumns.map((col) => col.key))
})

test('UTC 保留截止按 30 个 UTC 日计算并拒绝非法日期', () => {
  assert.equal(DETAIL_RETENTION_DAYS, 30)
  const now = Date.UTC(2026, 0, 30, 23, 59, 59)
  assert.equal(detailCutoff(now), '2026-01-01')
  assert.equal(detailRetained('2026-01-01', now), true)
  assert.equal(detailRetained('2025-12-31', now), false)
  assert.equal(detailRetained('2026-1-1', now), false)
  assert.equal(detailRetained('bad', now), false)
  assert.equal(detailCutoff(Date.UTC(2026, 0, 31, 0, 0, 0)), '2026-01-02')
  assert.equal(detailCutoff(Date.UTC(2026, 0, 31, 0, 0, 0) - 1), '2026-01-01')

  assert.equal(retentionStart('2026-03-30'), '2026-03-01')
  assert.equal(isRetainedDay('2026-03-01', '2026-03-30'), true)
  assert.equal(isRetainedDay('2026-02-28', '2026-03-30'), false)
  assert.equal(isRetainedDay('2026-3-1', '2026-03-30'), false)
  assert.equal(retentionStart('2024-03-01'), '2024-02-01')
  assert.equal(retentionStart('2023-03-01'), '2023-01-31')
})

test('月份范围处理闰年二月与非法输入，周标签回退到范围内日期', () => {
  assert.deepEqual(monthRange('2024-02'), { start: '2024-02-01', end: '2024-02-29' })
  assert.deepEqual(monthRange('2026-02'), { start: '2026-02-01', end: '2026-02-28' })
  assert.deepEqual(monthRange('2000-02'), { start: '2000-02-01', end: '2000-02-29' })
  assert.deepEqual(monthRange('1900-02'), { start: '1900-02-01', end: '1900-02-28' })
  assert.deepEqual(monthRange('2026-04'), { start: '2026-04-01', end: '2026-04-30' })
  assert.equal(monthRange('2026-13'), null)
  assert.equal(monthRange('2026-00'), null)
  assert.equal(monthRange('2026-2'), null)

  const grid = heatmapGrid([], '2026-01-01', '2026-01-15')
  assert.equal(monthForWeek(grid, 0), '2026-01')
  assert.equal(monthForWeek(grid, 1), '2026-01')
  assert.equal(monthForWeek(grid, 99), null)
  assert.equal(monthTitle('2026-01'), '2026 年 1 月')
  assert.equal(monthTitle('bad'), 'bad')
})

test('导航筛选合并、快照克隆与前进后退栈隔离', () => {
  const filters = { agent: 'a1', project: 'p1', model: 'm1' }
  assert.deepEqual(emptyFilters(), { agent: '', project: '', model: '' })
  assert.deepEqual(emptyScroll(), { contentTop: 0, contentLeft: 0, tableTop: 0, tableLeft: 0 })
  assert.deepEqual(mergeFilters(filters, { agent: '', project: 'p2', model: '' }), {
    agent: 'a1', project: 'p2', model: 'm1',
  })
  assert.deepEqual(mergeFilters(filters, emptyFilters()), filters)
  assert.equal(hasDrill(emptyFilters()), false)
  assert.equal(hasDrill({ agent: '', project: '', model: 'm1' }), true)
  assert.equal(sameFilters(filters, { ...filters }), true)
  assert.equal(sameFilters(filters, { ...filters, model: '' }), false)

  const snap = (page: number, overrides: Partial<NavSnapshot> = {}): NavSnapshot => ({
    page, start: '2026-12-01', end: '2026-12-07', span: 7, historySpan: 30, group: 'day',
    filters: { ...filters }, drill: emptyFilters(), cursor: '', previous: ['p0'],
    scroll: { ...emptyScroll() }, ...overrides,
  })
  const original = snap(1)
  const cloned = cloneSnapshot(original)
  assert.deepEqual(cloned, original)
  for (const key of ['filters', 'drill', 'previous', 'scroll'] as const) {
    assert.notEqual(cloned[key], original[key])
  }
  cloned.filters.agent = 'x'
  cloned.drill.model = 'm'
  cloned.previous.push('p1')
  cloned.scroll.tableTop = 9
  assert.equal(original.filters.agent, 'a1')
  assert.equal(original.drill.model, '')
  assert.deepEqual(original.previous, ['p0'])
  assert.equal(original.scroll.tableTop, 0)

  const history = new NavHistory()
  assert.equal(history.canGoBack, false)
  assert.equal(history.canGoForward, false)
  const s1 = snap(1)
  const s2 = snap(2, { filters: { agent: 'b', project: '', model: '' } })
  history.push(s1)
  history.push(s2)
  s2.filters.agent = 'mutated-after-push'
  const back = history.back(s1)
  assert.equal(back?.page, 2)
  assert.equal(back?.filters.agent, 'b', '入栈后修改原快照不影响历史')
  assert.notEqual(back, s2)
  assert.notEqual(back?.filters, s2.filters)
  assert.equal(history.canGoBack, true)
  assert.equal(history.canGoForward, true)
  const forward = history.forward(s1)
  assert.equal(forward?.page, 1)
  assert.equal(history.canGoBack, true)
  assert.equal(history.canGoForward, false)
  history.push(snap(3))
  assert.equal(history.canGoForward, false, '新导航清空前进栈')

  const limited = new NavHistory()
  for (let i = 0; i <= MAX_NAV_HISTORY + 2; i++) limited.push(snap(i))
  let count = 0
  let oldest: NavSnapshot | null = null
  while (limited.canGoBack) {
    oldest = limited.back(snap(0))
    count++
  }
  assert.equal(count, MAX_NAV_HISTORY)
  assert.equal(oldest?.page, 3)

  const scrolled = new NavHistory()
  scrolled.push(snap(2, {
    drill: { agent: 'a', project: '', model: '' },
    scroll: { contentTop: 1, contentLeft: 1, tableTop: 1, tableLeft: 1 },
  }))
  scrolled.push(snap(2, { scroll: { contentTop: 2, contentLeft: 2, tableTop: 2, tableLeft: 2 } }))
  assert.deepEqual(scrolled.latestScrollForPage(2), {
    contentTop: 2, contentLeft: 2, tableTop: 2, tableLeft: 2,
  })
  const returned = scrolled.latestScrollForPage(2)!
  returned.tableTop = 99
  assert.equal(scrolled.latestScrollForPage(2)?.tableTop, 2)
  assert.equal(scrolled.latestScrollForPage(7), null)
  const drillOnly = new NavHistory()
  drillOnly.push(snap(4, {
    drill: { agent: 'a', project: '', model: '' },
    scroll: { contentTop: 0, contentLeft: 0, tableTop: 5, tableLeft: 0 },
  }))
  assert.equal(drillOnly.latestScrollForPage(4)?.tableTop, 5)
})

test('告警文案未知代码回退空字符串并支持 Agent 专属说明', () => {
  assert.equal(issueMessage('LOCK_TIMEOUT'), '等待工作区超时，请稍后重试。')
  assert.equal(issueMessage('UNKNOWN_CODE'), '')
  assert.equal(issueMessage(''), '')
  assert.equal(issueMessage('toString'), '')
  assert.equal(issueMessage('__proto__'), '')
  assert.equal(agentIssueMessage('builtin.antigravity', 'PARTIAL_SCAN'), '已读取会话数据库，旧版 .pb 会话未计入。')
  assert.equal(agentIssueMessage('builtin.antigravity', 'LOCK_TIMEOUT'), '等待工作区超时，请稍后重试。')
  assert.equal(agentIssueMessage('builtin.claude', 'PARTIAL_SCAN'), issueMessage('PARTIAL_SCAN'))
  assert.equal(agentIssueMessage('builtin.antigravity', 'NOT_A_CODE'), '')
})

test('unitSlotWidth 按整列最宽中文单位计算对齐槽位且全无单位返回空', () => {
  assert.equal(unitSlotWidth([]), '')
  assert.equal(unitSlotWidth(['', '']), '')
  assert.equal(unitSlotWidth(['万', '', '亿']), '1.05em')
  assert.equal(unitSlotWidth(['亿', '千万', '万', '']), '2.05em')
})

test('内置 Agent 官方 SVG 图标齐全且为离线安全矢量资源', () => {
  const dir = resolve(import.meta.dirname, '../src/assets/agents')
  const agentIconsSource = readFileSync(resolve(import.meta.dirname, '../src/agentIcons.ts'), 'utf8')
  const expected = [
    ['builtin.codex', 'codex.svg'],
    ['builtin.claude-code', 'claude-code.svg'],
    ['builtin.icode', 'icode.svg'],
    ['builtin.zcode', 'zcode.svg'],
    ['builtin.deepseek-harness', 'deepseek-harness.svg'],
    ['builtin.antigravity', 'antigravity.svg'],
  ] as const
  for (const [id, file] of expected) {
    assert(agentIconsSource.includes(`'${id}'`), `缺少内置映射 ${id}`)
    assert(agentIconsSource.includes(`./assets/agents/${file}`), `缺少资源导入 ${file}`)
    const svg = readFileSync(resolve(dir, file), 'utf8').trim()
    assert(svg.startsWith('<svg ') && svg.endsWith('</svg>'), `${file} 须为合法 SVG 文档`)
    assert(svg.includes('viewBox='), `${file} 缺少 viewBox`)
    assert(!/<script\b/i.test(svg), `${file} 禁止包含脚本`)
    assert(!/<image\b/i.test(svg), `${file} 禁止嵌入位图`)
    assert(!/href\s*=\s*["']https?:/i.test(svg), `${file} 禁止引用外链资源`)
  }
})
