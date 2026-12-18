import test from 'node:test'
import assert from 'node:assert/strict'
import { Queries, summaryFilter } from '../src/queries.ts'
import { QueryCache, type Backend } from '../src/data.ts'

const filter = {
  from: '2026-11-01', to: '2026-11-04', group_by: 'agent', agent: 'builtin.codex',
  model: 'test', project: '', cursor: 'next', limit: 50, tz_offset_minutes: 480,
}
const summary = { groups: [] }

test('翻页只读取明细，目录跨模型和游标复用，切换分组只请求缺少的维度', async () => {
  const calls: string[] = []
  const q = new Queries({
    async call(op, req) {
      calls.push(op)
      const f = req!.filter!
      if (op === 'recent') return { rows: [] }
      assert.equal(f.cursor, '')
      assert.equal(f.limit, 0)
      if (op === 'dashboard') return { day: summary, agent: summary, model: summary, catalog: summary }
      assert.equal(f.group_by, 'project')
      return summary
    },
  } as Backend)
  const { signal } = new AbortController()
  await q.dashboard(filter, 'day', signal)
  await q.dashboard({ ...filter, group_by: 'project' }, 'day', signal)
  assert.equal(q.summary(summaryFilter(filter, 'catalog'), signal), summary)
  for (const cursor of ['', 'next']) {
    const f = { ...filter, cursor, model: 'other' }
    await q.recent(f, signal)
    assert.equal(q.summary(summaryFilter(f, 'catalog'), signal), summary)
  }
  assert.deepEqual(calls, ['dashboard', 'overview', 'recent', 'recent'])
})

test('共享读取保留其他订阅，最后一个订阅退出才取消底层任务', async () => {
  const signals: AbortSignal[] = []
  const q = new Queries({
    call(_op, _r, signal) {
      signals.push(signal!)
      return new Promise((_resolve, reject) => signal!.addEventListener('abort', () => reject(signal!.reason)))
    },
  } as Backend)
  const first = new AbortController(), last = new AbortController()
  const a = q.summary(filter, first.signal)
  first.abort()
  const b = q.summary({ ...filter, cursor: '' }, last.signal)
  await assert.rejects(a, { name: 'AbortError' })
  assert.equal(signals.length, 1)
  assert(!signals[0].aborted)
  last.abort()
  await assert.rejects(b, { name: 'AbortError' })
  assert(signals[0].aborted)
})

test('失效后迟到的结果不能覆盖新快照，预算过大的结果不进缓存', async () => {
  let finish: (value: unknown) => void
  let n = 0
  const q = new Queries({
    async call() {
      if (++n === 1) return new Promise(resolve => { finish = resolve })
      return summary
    },
  } as Backend)
  const { signal } = new AbortController()
  const stale = q.summary(filter, signal)
  q.invalidate()
  await q.summary(filter, signal)
  finish!({ groups: [{}] })
  await stale
  assert.equal(q.summary(filter, signal), summary)
  const cache = new QueryCache(10, 5)
  cache.set('a', true, 0, 3)
  cache.set('b', true, 0, 3)
  cache.set('large', true, 0, 6)
  assert.equal(cache.get('a'), undefined)
  assert.equal(cache.get('large'), undefined)
  assert(cache.get('b'))
})
