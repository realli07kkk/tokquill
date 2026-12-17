import test from 'node:test'
import assert from 'node:assert/strict'
import {
  number, tokens, tokensCompact, time, project, ratio, flexWeight, day, series, hourlySeries, note, scale, windowRows, rowHeight, composition,
  historyRecords, heatmapGrid, QueryCache, shallowEqualRecord, type Bucket, type Metric,
} from '../src/data.ts'
import {
  CHART_STYLES, DEFAULT_CHART_STYLE, normalizeChartStyle, buildChartSlots, normBig, niceCeilingBig,
  cacheHitPercent, avgTokensPerEvent, log10Big, smoothPath, svgMeetClientX, previewChartSample,
} from '../src/chart.ts'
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
