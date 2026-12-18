import type { Filter } from '../bindings/github.com/realli07kkk/tokquill/internal/storage/models'
import { QueryCache, type Backend, type Page, type Summary } from './data.ts'

export type Dashboard = Record<string, Summary>

export function summaryFilter(f: Filter, dimension: string): Filter {
  // 目录忽略当前模型，所有汇总都不依赖明细的分页位置。
  return {
    ...f,
    model: dimension === 'catalog' ? '' : f.model,
    group_by: dimension === 'catalog' ? 'model' : dimension,
    cursor: '',
    limit: 0,
  }
}

function key(op: string, f: Filter) {
  return JSON.stringify([op, f.from, f.to, f.agent, f.model, f.project, f.group_by, f.tz_offset_minutes ?? 0, f.cursor, f.limit])
}

type Pending = { controller: AbortController; users: number; promise: Promise<unknown> }

export class Queries {
  private api: Backend
  private cache = new QueryCache()
  private pending = new Map<string, Pending>()

  constructor(api: Backend) {
    this.api = api
  }

  invalidate() {
    this.cache.invalidate()
    for (const job of this.pending.values()) job.controller.abort()
    this.pending.clear()
  }

  // 同步切换视图时先让新订阅者接手同一查询，最后一个订阅者离开才取消 Wails 调用。
  private share<T>(id: string, signal: AbortSignal, start: (signal: AbortSignal) => Promise<T>): Promise<T> {
    if (signal.aborted) return Promise.reject(signal.reason)
    let job = this.pending.get(id)
    if (!job) {
      const controller = new AbortController()
      const promise = start(controller.signal).finally(() => {
        if (this.pending.get(id)?.controller === controller) this.pending.delete(id)
      })
      job = { controller, promise, users: 0 }
      this.pending.set(id, job)
    }
    const current = job
    current.users++
    return new Promise<T>((resolve, reject) => {
      const abort = () => {
        reject(signal.reason)
        if (--current.users === 0) {
          queueMicrotask(() => {
            if (current.users || this.pending.get(id) !== current) return
            this.pending.delete(id)
            current.controller.abort()
          })
        }
      }
      signal.addEventListener('abort', abort, { once: true })
      current.promise.then(
        value => { signal.removeEventListener('abort', abort); resolve(value as T) },
        error => { signal.removeEventListener('abort', abort); reject(error) },
      )
    })
  }

  private fetch<T extends Summary | Page>(op: 'recent' | 'overview', f: Filter, signal: AbortSignal): T | Promise<T> {
    const id = key(op, f)
    const cached = this.cache.get<T>(id)
    if (cached) return cached
    const epoch = this.cache.epoch
    return this.share(id, signal, async cancel => {
      const data = await this.api.call<T>(op, { filter: f }, cancel)
      if (!cancel.aborted) this.cache.set(id, data, epoch, 'groups' in data ? data.groups.length : data.rows.length)
      return data
    })
  }

  recent(f: Filter, signal: AbortSignal) {
    return this.fetch<Page>('recent', { ...f, group_by: '' }, signal)
  }

  summary(f: Filter, signal: AbortSignal) {
    return this.fetch<Summary>('overview', summaryFilter(f, f.group_by), signal)
  }

  dashboard(f: Filter, axis: 'day' | 'hour', signal: AbortSignal): Dashboard | Promise<Dashboard> {
    const dimensions = new Set([axis, f.group_by === 'history' ? 'project' : f.group_by, 'model'])
    if (f.model) dimensions.add('catalog')
    const result: Dashboard = {}
    const missing: string[] = []
    for (const name of dimensions) {
      const cached = this.cache.get<Summary>(key('overview', summaryFilter(f, name)))
      if (cached) result[name] = cached
      else missing.push(name)
    }
    if (!missing.length) return result
    if (missing.length === 1) {
      const name = missing[0]
      return Promise.resolve(this.summary(summaryFilter(f, name), signal)).then(value => ({ ...result, [name]: value }))
    }
    const filter = summaryFilter(f, f.group_by)
    const epoch = this.cache.epoch
    return this.share(key('dashboard', filter), signal, async cancel => {
      const data = await this.api.call<Dashboard>('dashboard', { filter }, cancel)
      for (const name of dimensions) {
        if (!Array.isArray(data[name]?.groups)) throw new Error('Invalid dashboard')
      }
      if (!cancel.aborted) {
        for (const name of dimensions) {
          this.cache.set(key('overview', summaryFilter(f, name)), data[name], epoch, data[name].groups.length)
        }
      }
      return data
    })
  }
}
