import test from 'node:test'
import assert from 'node:assert/strict'
import {
  number, ratio, day, series, note, scale, windowRows, rowHeight, composition, type Bucket, type Metric,
} from '../src/data.ts'
test('整数精度和缺项', () => {
  assert.equal(number('9223372036854775807'), '9,223,372,036,854,775,807')
  assert.equal(number(null), '—')
  assert.equal(number('0'), '0')
  assert.equal(ratio('1', '4'), 25)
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

test('构成条要求总量、输入合计与四项同时完整，保留零和大整数', () => {
  const full = (sum: string): Metric => ({ sum, known: '2', quality: 'Complete' })
  const bucket: Bucket = {
    key: null, event_count: '2',
    metrics: {
      input: full('30'), cache_read: full('70'), cache_write: full('0'), output: full('12'),
      input_total: full('100'), total: full('112'),
    },
  }
  const { metrics } = bucket
  assert.deepEqual(composition(bucket), { input: '30', cache_read: '70', cache_write: '0', output: '12' })
  for (const key of Object.keys(metrics)) {
    for (const incomplete of [
      { sum: null, known: '0', quality: 'Unknown' },
      { sum: '0', known: '1', quality: 'Partial' },
    ] as const) {
      assert.equal(composition({ ...bucket, metrics: { ...metrics, [key]: incomplete } }), null)
    }
  }
  assert.equal(composition({ ...bucket, metrics: { ...metrics, input_total: full('101') } }), null)
  assert.equal(composition({ ...bucket, event_count: '3' }), null, '已知数必须匹配事件数')
  assert.equal(composition({ key: null, event_count: '0', metrics: {} }), null)
  for (const key of Object.keys(metrics)) metrics[key] = full('0')
  assert.equal(composition(bucket), null, '总量为零时没有占比')
  metrics.input = metrics.input_total = full('9223372036854775806')
  metrics.output = full('1')
  metrics.total = full('9223372036854775807')
  assert.equal(composition(bucket)?.input, '9223372036854775806')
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
  assert.deepEqual(scale([bucket('1998702')]).ticks.map((t) => t.label), ['2M', '1.5M', '1M', '0.5M', '0'])
  const max = scale([bucket('9223372036854775807')])
  assert.equal(max.ticks[0].exact, '10,000,000,000,000,000,000')
  assert.equal(max.ceiling, '10000000000000000000')
})
