import { composition, flexWeight, number, type Bucket, type Metric, type Page } from './data.ts'

export type Row = Page['rows'][number]

export type DetailColumn = {
  key:
    | 'time'
    | 'agent'
    | 'model'
    | 'project'
    | 'input_total'
    | 'output'
    | 'total'
    | 'input'
    | 'cache_read'
    | 'cache_write'
    | 'latency_ms'
  label: string
  kind: 'text' | 'number'
  hideable?: boolean
  min?: number
  cap?: number
}

// 列顺序与默认展示保持：总 Token 在第七列，时延默认最后一列，普通输入与缓存分项默认收起。
export const detailColumns: readonly DetailColumn[] = [
  { key: 'time', label: '时间', kind: 'text' },
  { key: 'agent', label: 'Agent', kind: 'text', hideable: true, min: 92, cap: 200 },
  { key: 'model', label: '模型', kind: 'text', hideable: true, min: 124, cap: 240 },
  { key: 'project', label: '项目', kind: 'text', hideable: true, min: 132, cap: 260 },
  { key: 'input_total', label: '输入合计', kind: 'number', hideable: true },
  { key: 'output', label: '输出', kind: 'number', hideable: true },
  { key: 'total', label: '总 Token', kind: 'number' },
  { key: 'input', label: '普通输入', kind: 'number', hideable: true },
  { key: 'cache_read', label: '缓存读', kind: 'number', hideable: true },
  { key: 'cache_write', label: '缓存写', kind: 'number', hideable: true },
  { key: 'latency_ms', label: '时延 ms', kind: 'number', hideable: true },
]

export const optionalColumns = detailColumns
  .filter((col) => col.hideable)
  .map(({ key, label }) => ({ key, label }))

export const defaultHiddenColumns: readonly string[] = ['input', 'cache_read', 'cache_write']
export const hiddenColumnsKey = 'historyHiddenColumns'

function normalizeHidden(list: unknown): string[] {
  if (!Array.isArray(list)) return [...defaultHiddenColumns]
  const selected = new Set(list.filter((item): item is string => typeof item === 'string'))
  return optionalColumns.map((col) => col.key).filter((key) => selected.has(key))
}

function defaultStorage(): Storage | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

export function loadHiddenColumns(storage?: Storage | null): string[] {
  const store = storage === undefined ? defaultStorage() : storage
  if (!store) return [...defaultHiddenColumns]
  try {
    const raw = store.getItem(hiddenColumnsKey)
    if (raw == null) return [...defaultHiddenColumns]
    return normalizeHidden(JSON.parse(raw))
  } catch {
    return [...defaultHiddenColumns]
  }
}

export function saveHiddenColumns(hidden: readonly string[], storage?: Storage | null): void {
  const store = storage === undefined ? defaultStorage() : storage
  if (!store) return
  try {
    store.setItem(hiddenColumnsKey, JSON.stringify(normalizeHidden(hidden)))
  } catch {
    // 存储不可用时仅保留本次会话内的列显示选择。
  }
}

export type ProjectLabel = {
  key: string
  text: string
  path: string | null
}

function pathSegments(path: string): string[] {
  const segments = path.split(/[\\/]+/).filter(Boolean)
  return segments.length ? segments : [path]
}

// 默认只显示目录末段；同名项目逐级补父目录，仍相同（同一路径对应不同项目键）时附短摘要。
export function projectLabels(
  keys: Iterable<string | null | undefined>,
  paths: Record<string, string>,
): Map<string, ProjectLabel> {
  const all = new Set<string>(Object.keys(paths))
  for (const key of keys) {
    if (key) all.add(key)
  }
  const out = new Map<string, ProjectLabel>()
  type Item = { key: string; path: string; segments: string[]; basename: string }
  const groups = new Map<string, Item[]>()
  for (const key of all) {
    const path = paths[key]
    if (!path) {
      out.set(key, { key, text: key.slice(0, 10), path: null })
      continue
    }
    const segments = pathSegments(path)
    const basename = segments[segments.length - 1]
    const group = groups.get(basename)
    const item = { key, path, segments, basename }
    if (group) group.push(item)
    else groups.set(basename, [item])
  }
  for (const group of groups.values()) {
    if (group.length === 1) {
      const [item] = group
      out.set(item.key, { key: item.key, text: item.basename, path: item.path })
      continue
    }
    // 先按完整路径分组：同一路径对应不同项目键时只附短摘要，不再展开父目录。
    const byPath = new Map<string, Item[]>()
    for (const item of group) {
      const list = byPath.get(item.path)
      if (list) list.push(item)
      else byPath.set(item.path, [item])
    }
    const pathsList = [...byPath.values()]
    const labels = pathsList.map((items) => items[0].basename)
    if (pathsList.length > 1) {
      const maxDepth = Math.max(...pathsList.map((items) => items[0].segments.length))
      let depth = 1
      while (depth <= maxDepth) {
        for (let i = 0; i < pathsList.length; i++) {
          labels[i] = pathsList[i][0].segments.slice(-depth).join('/')
        }
        if (new Set(labels).size === pathsList.length) break
        depth++
      }
    }
    for (let i = 0; i < pathsList.length; i++) {
      const items = pathsList[i]
      const digests = items.length > 1 ? uniqueDigests(items.map((item) => item.key)) : null
      items.forEach((item, index) => {
        out.set(item.key, {
          key: item.key,
          text: digests ? labels[i] + ' · ' + digests[index] : labels[i],
          path: item.path,
        })
      })
    }
  }
  return out
}

function uniqueDigests(keys: string[]): string[] {
  const longest = Math.max(...keys.map((key) => key.length))
  let length = Math.min(8, longest)
  while (length < longest) {
    const seen = new Set<string>()
    let unique = true
    for (const key of keys) {
      const digest = key.slice(0, length)
      if (seen.has(digest)) {
        unique = false
        break
      }
      seen.add(digest)
    }
    if (unique) break
    length = Math.min(length + 4, longest)
  }
  return keys.map((key) => key.slice(0, length))
}

function pad2(n: number) {
  return n < 10 ? '0' + n : String(n)
}

export function fullTime(v?: string | null): string {
  if (!v) return '—'
  const d = new Date(Number(v))
  if (Number.isNaN(d.getTime())) return '—'
  return (
    `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ` +
    `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
  )
}

const countKeys = ['input', 'cache_read', 'cache_write', 'output', 'input_total', 'total'] as const

export function rowBucket(row: Row): Bucket {
  const metrics: Record<string, Metric> = {}
  for (const key of countKeys) {
    const value = row[key]
    metrics[key] =
      value == null
        ? { sum: null, known: '0', quality: 'Unknown' }
        : { sum: value, known: '1', quality: 'Complete' }
  }
  return { key: null, event_count: '1', metrics }
}

export type CompositionPart = {
  key: 'input' | 'cache_read' | 'cache_write' | 'unsplit_input' | 'output'
  label: string
  value: string
  weight: number
}

// 仅复用既有构成的完整性检查；缺失分项不补零，差额只标为未拆分输入。
export function rowComposition(row: Row): CompositionPart[] | null {
  const comp = composition(rowBucket(row))
  if (!comp) return null
  const parts: CompositionPart[] = []
  const add = (key: CompositionPart['key'], label: string, value: string | null | undefined) => {
    if (value == null) return
    parts.push({ key, label, value, weight: flexWeight(value, row.total) })
  }
  add('input', '普通输入', row.input)
  add('cache_read', '缓存读', row.cache_read)
  add('cache_write', '缓存写', row.cache_write)
  if (comp.unsplit_input !== '0') add('unsplit_input', '未拆分输入', comp.unsplit_input)
  add('output', '输出', comp.output)
  return parts
}

export type DetailField = {
  key: string
  label: string
  value: string
  raw?: string
  title?: string
  kind: 'text' | 'count' | 'latency'
  sum?: boolean
}

export type DetailContext = {
  agent?: string
  project?: string
  projectPath?: string | null
}

// 只列出记录中真实存在的字段，缺失值不推导也不补零。
export function detailFields(row: Row, ctx: DetailContext = {}): DetailField[] {
  const out: DetailField[] = []
  if (row.at_ms != null) {
    out.push({
      key: 'at_ms',
      label: '时间',
      value: fullTime(row.at_ms),
      raw: row.at_ms,
      title: row.at_ms,
      kind: 'text',
    })
  }
  if (row.agent_id != null) {
    out.push({
      key: 'agent_id',
      label: 'Agent',
      value: ctx.agent ?? row.agent_id,
      raw: row.agent_id,
      title: row.agent_id,
      kind: 'text',
    })
  }
  if (row.model != null) {
    out.push({ key: 'model', label: '模型', value: row.model, kind: 'text' })
  }
  if (row.project_key != null) {
    const full = ctx.projectPath || null
    const value = full ?? ctx.project ?? row.project_key
    out.push({
      key: 'project_key',
      label: '项目',
      value,
      raw: row.project_key,
      title: value,
      kind: 'text',
    })
  }
  const count = (key: string, label: string, sum = false) => {
    const value = row[key]
    if (value == null) return
    out.push({
      key,
      label,
      value: number(value),
      raw: value,
      title: value + ' token',
      kind: 'count',
      sum,
    })
  }
  count('total', '总 Token', true)
  count('input_total', '输入合计')
  count('output', '输出')
  count('input', '普通输入')
  count('cache_read', '缓存读')
  count('cache_write', '缓存写')
  if (row.latency_ms != null) {
    out.push({
      key: 'latency_ms',
      label: '时延',
      value: number(row.latency_ms) + ' ms',
      raw: row.latency_ms,
      title: row.latency_ms + ' ms',
      kind: 'latency',
    })
  }
  return out
}

export function detailReport(fields: DetailField[], parts: CompositionPart[] | null): string {
  const lines = fields.map((field) =>
    field.kind === 'count' ? `${field.label}: ${field.value} token` : `${field.label}: ${field.value}`,
  )
  if (parts?.length) {
    lines.push('构成:')
    for (const part of parts) lines.push(`${part.label}: ${number(part.value)} token`)
  }
  return lines.join('\n')
}

export function rowIdentity(row: Row): string {
  return JSON.stringify([row.agent_id, row.at_ms, row.project_key, row.model])
}

export function rowSignature(row: Row): string {
  return JSON.stringify([
    row.agent_id,
    row.at_ms,
    row.project_key,
    row.model,
    row.input,
    row.cache_read,
    row.cache_write,
    row.output,
    row.input_total,
    row.total,
    row.latency_ms,
  ])
}

// Wails WebView 中 navigator.clipboard 可能不可用或被拒绝，回退到临时文本域复制。
export async function copyText(text: string): Promise<boolean> {
  try {
    const clipboard = typeof navigator === 'undefined' ? undefined : navigator.clipboard
    if (clipboard?.writeText) {
      await clipboard.writeText(text)
      return true
    }
  } catch {
    // 继续尝试兼容回退路径。
  }
  if (typeof document === 'undefined') return false
  let area: HTMLTextAreaElement | null = null
  try {
    area = document.createElement('textarea')
    area.value = text
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.top = '-1000px'
    area.style.opacity = '0'
    document.body.appendChild(area)
    area.select()
    area.setSelectionRange(0, text.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area?.remove()
  }
}
