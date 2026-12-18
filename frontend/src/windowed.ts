import {
  computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted,
  ref, shallowRef, watch, type ComputedRef,
} from 'vue'

// 复用页面滚动容器，保留整表的滚动高度。已测行用实际高度，兼容换行的质量标记和字体缩放。
export function useWindowedRows<T>(items: ComputedRef<T[]>, estimate: number) {
  const target = ref<HTMLElement>()
  const size = computed(() => items.value.length)
  const large = computed(() => size.value > 48)
  const start = ref(0)
  const end = ref(32)
  const rowHeight = ref(estimate)
  const offsets = shallowRef<Float64Array>()
  const heights = new Map<number, number>()
  const offset = (i: number) => offsets.value?.[i] ?? i * rowHeight.value
  const view = computed(() => {
    const count = size.value
    const first = large.value ? Math.min(start.value, Math.max(0, count - 1)) : 0
    const last = large.value ? Math.min(end.value, count) : count
    return {
      first,
      count,
      before: offset(first),
      after: offset(count) - offset(last),
      rows: items.value.slice(first, last),
    }
  })
  function indexAt(y: number) {
    let lo = 0, hi = size.value
    while (lo < hi) {
      const mid = (lo + hi) >>> 1
      if (offset(mid + 1) <= y) lo = mid + 1
      else hi = mid
    }
    return lo
  }

  let root: HTMLElement | null = null
  let observer: ResizeObserver | undefined
  let frame = 0
  let active = false
  let width = 0
  function measure() {
    frame = 0
    const body = target.value
    if (!root || !body || !large.value) return
    const rect = body.getBoundingClientRect()
    if (!rect.width) return
    // 等高时只需乘法，出现换行后才维护偏移表。滚动过程中只记录高度有差异的行。
    const mounted = body.querySelectorAll<HTMLElement>('[data-row]')
    let changed = false
    if (width !== rect.width && mounted.length) {
      width = rect.width
      heights.clear()
      rowHeight.value = mounted[0].getBoundingClientRect().height || estimate
      changed = true
    }
    for (const row of mounted) {
      const i = Number(row.dataset.row)
      const h = row.getBoundingClientRect().height
      if (h && (heights.get(i) ?? rowHeight.value) !== h) {
        if (h === rowHeight.value) heights.delete(i)
        else heights.set(i, h)
        changed = true
      }
    }
    if (changed && heights.size) {
      const next = new Float64Array(size.value + 1)
      for (let i = 0; i < size.value; i++) next[i + 1] = next[i] + (heights.get(i) ?? rowHeight.value)
      offsets.value = next
    } else if (changed) {
      offsets.value = undefined
    }
    const top = root.getBoundingClientRect().top - rect.top
    const first = indexAt(top)
    const last = indexAt(top + root.clientHeight)
    // 缓冲区尚有余量时不触发 Vue 重绘。表格完全离屏时保留首尾的一小段以供 Tab 进入。
    if (first >= start.value + 3 && last < end.value - 3) return
    start.value = Math.max(0, first - 8)
    end.value = Math.min(size.value, last + 9)
  }
  function schedule() {
    if (root && !frame) frame = requestAnimationFrame(measure)
  }
  function detach() {
    root?.removeEventListener('scroll', schedule)
    root = null
    observer?.disconnect()
    observer = undefined
    cancelAnimationFrame(frame)
    frame = 0
  }
  function attach() {
    detach()
    const body = target.value
    if (!active || !body || !large.value) return
    root = body.closest('.content')
    if (!root) return
    root.addEventListener('scroll', schedule, { passive: true })
    observer = new ResizeObserver(schedule)
    observer.observe(root)
    observer.observe(body)
    if (root.firstElementChild) observer.observe(root.firstElementChild)
    schedule()
  }
  function activate() {
    if (active) return
    active = true
    attach()
  }
  function stop() {
    active = false
    detach()
  }
  onMounted(activate)
  onActivated(activate)
  onBeforeUnmount(stop)
  onDeactivated(stop)
  watch([target, large], attach, { flush: 'post' })
  watch(items, () => {
    heights.clear()
    offsets.value = undefined
    width = 0
    start.value = 0
    end.value = 32
    schedule()
  }, { flush: 'sync' })
  watch([start, end], schedule, { flush: 'post' })

  async function focus(i: number) {
    if (i < 0 || i >= size.value) return
    if (large.value && (i < start.value || i >= end.value)) {
      start.value = Math.max(0, i - 8)
      end.value = Math.min(size.value, i + 9)
      await nextTick()
    }
    target.value?.querySelector<HTMLButtonElement>('[data-row="' + i + '"] button')?.focus()
  }
  function keydown(event: KeyboardEvent) {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    const row = (event.target as HTMLElement).closest<HTMLElement>('[data-row]')
    if (!row) return
    const i = Number(row.dataset.row)
    const keys: Record<string, number> = {
      Home: 0, End: size.value - 1, ArrowDown: i + 1, ArrowUp: i - 1,
    }
    if (!Object.hasOwn(keys, event.key)) return
    event.preventDefault()
    void focus(keys[event.key])
  }
  return { target, view, keydown, focus }
}
