import test from 'node:test'
import assert from 'node:assert/strict'
import { number, ratio, day, series, note } from '../src/data.ts'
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

import { windowRows, rowHeight } from '../src/data.ts'
test('明细只渲染可视行并覆盖末行', () => {
  assert.deepEqual(windowRows(50, 0, rowHeight * 10), { start: 0, end: 20 })
  assert.deepEqual(windowRows(50, rowHeight * 40, rowHeight * 10), { start: 35, end: 50 })
  assert.deepEqual(windowRows(2, rowHeight * 40, rowHeight * 10), { start: 0, end: 2 })
})
