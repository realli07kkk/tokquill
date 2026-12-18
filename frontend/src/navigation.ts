export type FilterKey = 'agent' | 'project' | 'model'
export type FilterState = Record<FilterKey, string>

export type ScrollState = {
  contentTop: number
  contentLeft: number
  tableTop: number
  tableLeft: number
}

export type NavSnapshot = {
  page: number
  start: string
  end: string
  span: number
  historySpan: number
  group: string
  filters: FilterState
  drill: FilterState
  cursor: string
  previous: string[]
  scroll: ScrollState
}

export const MAX_NAV_HISTORY = 40

export function emptyFilters(): FilterState {
  return { agent: '', project: '', model: '' }
}

export function emptyScroll(): ScrollState {
  return { contentTop: 0, contentLeft: 0, tableTop: 0, tableLeft: 0 }
}

// 临时下钻筛选优先于用户在页头主动选择的全局筛选。
export function mergeFilters(filters: FilterState, drill: FilterState): FilterState {
  return {
    agent: drill.agent || filters.agent,
    project: drill.project || filters.project,
    model: drill.model || filters.model,
  }
}

export function hasDrill(drill: FilterState): boolean {
  return Boolean(drill.agent || drill.project || drill.model)
}

export function sameFilters(a: FilterState, b: FilterState): boolean {
  return a.agent === b.agent && a.project === b.project && a.model === b.model
}

export function cloneSnapshot(snapshot: NavSnapshot): NavSnapshot {
  return {
    ...snapshot,
    filters: { ...snapshot.filters },
    drill: { ...snapshot.drill },
    previous: [...snapshot.previous],
    scroll: { ...snapshot.scroll },
  }
}

export function sameLocation(a: NavSnapshot, b: NavSnapshot): boolean {
  return (
    a.page === b.page &&
    a.start === b.start &&
    a.end === b.end &&
    a.span === b.span &&
    a.historySpan === b.historySpan &&
    a.group === b.group &&
    a.cursor === b.cursor &&
    sameFilters(a.filters, b.filters) &&
    sameFilters(a.drill, b.drill) &&
    a.previous.length === b.previous.length &&
    a.previous.every((value, index) => value === b.previous[index])
  )
}

export function monthRange(month: string): { start: string; end: string } | null {
  const match = /^(\d{4})-(\d{2})$/.exec(month)
  if (!match) return null
  const year = Number(match[1])
  const monthIndex = Number(match[2])
  if (monthIndex < 1 || monthIndex > 12) return null
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0)
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
  const lastDay = days[monthIndex - 1]
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return {
    start: `${match[1]}-${match[2]}-01`,
    end: `${match[1]}-${match[2]}-${pad(lastDay)}`,
  }
}

export class NavHistory {
  private backStack: NavSnapshot[] = []
  private forwardStack: NavSnapshot[] = []

  get canGoBack(): boolean {
    return this.backStack.length > 0
  }

  get canGoForward(): boolean {
    return this.forwardStack.length > 0
  }

  push(snapshot: NavSnapshot): void {
    this.append(this.backStack, snapshot)
    this.forwardStack = []
  }

  back(current: NavSnapshot): NavSnapshot | null {
    const previous = this.backStack.pop()
    if (!previous) return null
    this.append(this.forwardStack, current)
    return cloneSnapshot(previous)
  }

  forward(current: NavSnapshot): NavSnapshot | null {
    const next = this.forwardStack.pop()
    if (!next) return null
    this.append(this.backStack, current)
    return cloneSnapshot(next)
  }

  latestScrollForPage(page: number): ScrollState | null {
    for (let i = this.backStack.length - 1; i >= 0; i--) {
      const entry = this.backStack[i]
      if (entry.page === page && !hasDrill(entry.drill)) return { ...entry.scroll }
    }
    for (let i = this.backStack.length - 1; i >= 0; i--) {
      const entry = this.backStack[i]
      if (entry.page === page) return { ...entry.scroll }
    }
    return null
  }

  private append(stack: NavSnapshot[], snapshot: NavSnapshot): void {
    stack.push(cloneSnapshot(snapshot))
    if (stack.length > MAX_NAV_HISTORY) stack.splice(0, stack.length - MAX_NAV_HISTORY)
  }
}
