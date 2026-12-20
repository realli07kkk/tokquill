<script setup lang="ts">
import { computed, nextTick, onActivated, onDeactivated, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { Check, ChevronDown, X } from '@lucide/vue'
import {
  avgTokensPerEvent,
  buildChartSlots,
  cacheHitPercent,
  CHART_STYLES,
  isSparseDaily,
  type ChartStyle,
} from './chart'
import { note, number, tokens, value, type Bucket } from './data'
import { bucketHasEvents, detailRetained, slotDate } from './charts/chartUi'
import ButterflyChart from './charts/ButterflyChart.vue'
import MatrixChart from './charts/MatrixChart.vue'
import PulseChart from './charts/PulseChart.vue'
import SparkboardChart from './charts/SparkboardChart.vue'
import StreamChart from './charts/StreamChart.vue'

// 界面回归依赖的稳定选择器与属性：
// - `.chart[data-chart-style][data-locked][data-active-index]`：图表容器、当前样式与锁定态
// - `.style-trigger[aria-label="切换图表样式"][aria-expanded]`：样式下拉触发器，显示当前样式名
// - `.style-picker[role="radiogroup"]`：仅展开时渲染的锚定弹层，内含 `.style-option[data-style][role="radio"]`
// - `.tip[data-pinned]`：固定详情浮层；`.tip-actions` 内 `[data-action="drill-day"]` 与 `[data-action="close-lock"]`
// - 槽位热区：`.slot-zone[data-i]`（脉冲/蝶形/流光）、`.cell[data-i]`（矩阵）、`.zone[data-i]`（四轨）

const props = defineProps<{
  rows: Bucket[]
  start: string
  end: string
  granularity: 'hour' | 'day'
  today: boolean
  chartStyle: ChartStyle
  embedded?: boolean
}>()

const emit = defineEmits<{
  'update:chartStyle': [style: ChartStyle]
  drillDay: [date: string]
}>()

const archivedOnly = computed(
  () => props.granularity === 'hour' && props.rows.length > 0 && props.rows.every((r) => r.key == null),
)
const hasArchivedGap = computed(
  () =>
    props.granularity === 'hour' &&
    props.rows.some((r) => r.key == null) &&
    props.rows.some((r) => r.key != null),
)
const hourly = computed(() => props.granularity === 'hour' && !archivedOnly.value)
const sparse = computed(() => isSparseDaily(props.granularity, props.start, props.end))
const slots = computed(() =>
  buildChartSlots(props.rows, props.start, props.end, props.granularity, archivedOnly.value),
)
const scaledRows = computed(() =>
  hourly.value ? props.rows.filter((r) => r.key != null) : props.rows,
)
const partial = computed(() => scaledRows.value.some((b) => b.metrics.total.quality === 'Partial'))
const heading = computed(() => {
  if (props.granularity === 'hour') {
    if (archivedOnly.value) return '当日用量'
    return props.today ? '今日分时用量' : '分时用量'
  }
  return sparse.value ? '有记录的日期' : '每日用量'
})

type LockedSlot = { index: number; key: string; hasBucket: boolean }
const chart = ref<HTMLElement>()
const hover = ref<number>()
const locked = ref<LockedSlot>()
const lockIndex = computed(() => (locked.value ? locked.value.index : undefined))
const activeIndex = computed(() => lockIndex.value ?? hover.value)
const isLocked = computed(() => lockIndex.value != null)
const focusIndex = ref(Math.max(0, slots.value.length - 1))
const tabStop = computed(() => Math.min(focusIndex.value, Math.max(0, slots.value.length - 1)))
const tipX = ref(12)
const alignLeft = ref(false)
const tipTracking = ref(false)
let chartBounds: DOMRect | null = null
let lastAnchor: { index: number; x: number } | null = null
let chartActive = true
let restorePickerFocus = false
let pickerFocusRecent = false
let pickerFocusTimer: ReturnType<typeof setTimeout> | undefined

const styleOpen = ref(false)
const styleControl = ref<HTMLElement>()
const styleTrigger = ref<HTMLButtonElement>()
const stylePickerId = useId()
const currentStyle = computed(
  () => CHART_STYLES.find((item) => item.value === props.chartStyle) ?? CHART_STYLES[0],
)

function hasModifier(event: KeyboardEvent) {
  return event.altKey || event.ctrlKey || event.metaKey || event.shiftKey
}

// 输入、菜单、对话框与模态层拥有自己的键盘语义，窗口级解锁/导航不得抢占。
const BLOCKED_WINDOW_SHORTCUT =
  'input, select, textarea, [contenteditable="true"], dialog, [role="dialog"], [role="alertdialog"], [aria-modal="true"], [role="menu"], [role="menubar"], [role="menuitem"], [role="listbox"], [role="option"], [role="combobox"]'
const BLOCKED_NAV_SHORTCUT =
  BLOCKED_WINDOW_SHORTCUT +
  ', a, button, [role="radio"], [role="tab"], [role="checkbox"], [role="switch"], summary'

function overlayOpen() {
  const layers = document.querySelectorAll<HTMLElement>(
    'dialog[open], [role="dialog"], [role="alertdialog"], [aria-modal="true"], [role="listbox"], [role="menu"], [aria-haspopup="listbox"][aria-expanded="true"], [aria-haspopup="true"][aria-expanded="true"], [aria-haspopup="menu"][aria-expanded="true"]',
  )
  for (const el of layers) if (el.getClientRects().length > 0) return true
  return false
}

const tipRows = [
  { key: 'total', label: '总 Token', color: 'var(--focus)', bold: true },
  { key: 'cache_read', label: '缓存读取', color: 'var(--read-bar)', bold: false },
  { key: 'input', label: '普通输入', color: 'var(--input-bar)', bold: false },
  { key: 'cache_write', label: '缓存写入', color: 'var(--write-bar)', bold: false },
  { key: 'output', label: '输出', color: 'var(--output-light)', bold: false },
] as const

type TipView = {
  title: string
  hasBucket: boolean
  reqText: string
  rows: { key: string; label: string; color: string; bold: boolean; text: string; note: string }[]
  hitText: string
  avgText: string
}

// 按槽位懒缓存浮层文本，左右扫过图表时不重复执行 BigInt 与字符串格式化。
const tipCache = new Map<number, TipView>()

watch(
  [() => props.start, () => props.end, () => props.granularity],
  () => {
    if (!chartActive) return
    hover.value = undefined
    tipTracking.value = false
    lastAnchor = null
    chartBounds = null
    if (!locked.value) focusIndex.value = Math.max(0, slots.value.length - 1)
  },
)

watch(
  () => props.chartStyle,
  () => {
    cancelScrub()
    hover.value = undefined
    tipTracking.value = false
    lastAnchor = null
    chartBounds = null
    if (!chartActive) return
    if (!locked.value) focusIndex.value = Math.max(0, slots.value.length - 1)
    void nextTick(() => {
      if (locked.value) repositionLocked()
    })
  },
)

function validateLock() {
  const lock = locked.value
  if (!lock) return
  const next = slots.value
  const found = next.findIndex((slot) => slot.key === lock.key)
  const slot = found >= 0 ? next[found] : undefined
  if (!props.rows.length || !slot || (lock.hasBucket && !slot.bucket)) {
    unlock(true)
    lastAnchor = null
    return
  }
  if (found !== lock.index) {
    locked.value = { ...lock, index: found }
    hover.value = found
    focusIndex.value = found
    void nextTick(repositionLocked)
  }
}

watch(slots, () => {
  cancelScrub()
  tipCache.clear()
  if (!chartActive) return
  validateLock()
  if (locked.value) void nextTick(repositionLocked)
})

const detailView = computed<TipView | undefined>(() => {
  const idx = activeIndex.value
  if (idx == null || props.chartStyle === 'sparkboard') return undefined
  const hit = tipCache.get(idx)
  if (hit) return hit
  const slot = slots.value[idx]
  if (!slot) return undefined
  let view: TipView
  if (!slot.bucket) {
    view = { title: slot.title, hasBucket: false, reqText: '', rows: [], hitText: '—', avgText: '—' }
  } else {
    const b = slot.bucket
    const hr = cacheHitPercent(b)
    const avg = avgTokensPerEvent(b)
    view = {
      title: slot.title,
      hasBucket: true,
      reqText: number(b.event_count) + ' 次请求',
      rows: tipRows.map((m) => ({
        ...m,
        text: tokens(value(b, m.key)),
        note: note(b, m.key),
      })),
      hitText: hr == null ? '—' : hr.toFixed(1) + '%',
      avgText: avg == null ? '—' : tokens(String(avg)),
    }
  }
  tipCache.set(idx, view)
  return view
})

const activeDrill = computed<{ date: string; label: string } | null>(() => {
  const idx = activeIndex.value
  if (idx == null) return null
  const slot = slots.value[idx]
  if (!slot || !bucketHasEvents(slot.bucket)) return null
  const date = slotDate(slot)
  if (!date) return null
  return { date, label: detailRetained(date) ? '查看当日明细' : '查看当日汇总' }
})

const sparkAction = computed(() => (props.embedded ? null : activeDrill.value))

function refreshChartBounds() {
  chartBounds = chart.value?.getBoundingClientRect() ?? null
}

function positionTip(anchorClientX: number) {
  const bounds = chartBounds ?? chart.value?.getBoundingClientRect() ?? null
  if (!bounds) return
  chartBounds = bounds
  const anchorX = anchorClientX - bounds.left
  const leftSide = anchorX > bounds.width / 2
  const tipWidth = Math.min(268, Math.max(0, bounds.width - 24))
  const rawX = leftSide ? anchorX - tipWidth - 22 : anchorX + 22
  const maxX = Math.max(12, bounds.width - tipWidth - 12)
  alignLeft.value = leftSide
  tipX.value = Math.min(maxX, Math.max(12, rawX))
}

function anchorForElement(el: Element) {
  const rect = el.getBoundingClientRect()
  return rect.left + rect.width / 2
}

function anchorForIndex(index: number) {
  const nodes = chart.value?.querySelectorAll(`[data-i="${index}"]`)
  if (nodes) {
    for (const el of Array.from(nodes)) {
      const rect = el.getBoundingClientRect()
      if (rect.width > 0) return rect.left + rect.width / 2
    }
  }
  return lastAnchor && lastAnchor.index === index ? lastAnchor.x : undefined
}

function repositionLocked() {
  const lock = locked.value
  if (!lock || props.chartStyle === 'sparkboard') return
  const anchor = anchorForIndex(lock.index)
  if (anchor != null) positionTip(anchor)
}

function unlock(clearHover = true) {
  cancelScrub()
  locked.value = undefined
  if (clearHover) {
    hover.value = undefined
    tipTracking.value = false
  }
}

function slotLock(index: number): LockedSlot | null {
  const slot = slots.value[index]
  if (!slot) return null
  return { index, key: slot.key, hasBucket: Boolean(slot.bucket) }
}

function lockAt(index: number, anchorClientX?: number) {
  const lock = slotLock(index)
  if (!lock) return
  if (props.chartStyle !== 'sparkboard' && anchorClientX != null) positionTip(anchorClientX)
  locked.value = lock
  hover.value = index
  focusIndex.value = index
  tipTracking.value = false
}

function focusSlot(index: number) {
  const el = chart.value?.querySelector<HTMLElement | SVGElement>(`[data-i="${index}"][tabindex]`)
  el?.focus({ preventScroll: true })
}

function navIndex(key: string, current: number, count: number): number | null {
  if (count <= 0) return null
  const last = count - 1
  if (key === 'ArrowLeft') return Math.max(0, current - 1)
  if (key === 'ArrowRight') return Math.min(last, current + 1)
  if (key === 'Home') return 0
  if (key === 'End') return last
  return null
}

function moveLock(index: number) {
  const slot = slots.value[index]
  if (!slot) return
  const anchor = anchorForIndex(index)
  lockAt(index, anchor)
  void nextTick(() => focusSlot(index))
}

function handleInspect(payload: { index: number; anchorX?: number; type: 'hover' | 'focus' }) {
  if (payload.type === 'focus') focusIndex.value = payload.index
  // 锁定后悬停与聚焦只更新可聚焦槽位，不再移动锁定的键位与固定浮层。
  if (locked.value) return
  const prev = activeIndex.value
  if (payload.anchorX != null) lastAnchor = { index: payload.index, x: payload.anchorX }
  if (props.chartStyle !== 'sparkboard' && payload.anchorX != null) {
    positionTip(payload.anchorX)
  }
  tipTracking.value = prev != null && prev !== payload.index
  hover.value = payload.index
}

function handleLeave() {
  hover.value = undefined
  tipTracking.value = false
}

function handleBlur() {
  hover.value = undefined
  tipTracking.value = false
}

function handleMove(payload: { event: KeyboardEvent; index: number }) {
  const { event, index } = payload
  if (event.defaultPrevented || event.isComposing || hasModifier(event)) return
  const last = slots.value.length - 1
  if (last < 0) return
  const keys: Record<string, number> = {
    ArrowLeft: Math.max(0, index - 1),
    ArrowRight: Math.min(last, index + 1),
    Home: 0,
    End: last,
  }
  if (event.key === 'Escape') {
    unlock(true)
    lastAnchor = null
  } else if (event.key in keys) {
    const nextIdx = keys[event.key]
    if (locked.value) {
      moveLock(nextIdx)
    } else {
      const current = event.currentTarget as Element
      const list = current.parentElement?.querySelectorAll<HTMLElement | SVGElement>('[tabindex]')
      const target = list?.[nextIdx]
      if (target) {
        focusIndex.value = nextIdx
        if (target === current) {
          const rect = target.getBoundingClientRect()
          handleInspect({ index: nextIdx, anchorX: rect.left + rect.width / 2, type: 'focus' })
        } else {
          target.focus({ preventScroll: true })
        }
      }
    }
  } else return
  event.preventDefault()
}

function slotTarget(target: EventTarget | null): { el: Element; index: number } | null {
  const start = target instanceof Element ? target : null
  const el = start?.closest('[data-i]')
  if (!el || !chart.value?.contains(el)) return null
  const raw = el.getAttribute('data-i')
  if (raw == null) return null
  const index = Number(raw)
  if (!Number.isInteger(index)) return null
  return slots.value[index] ? { el, index } : null
}

// 只在按下时测量所在轨道。矩阵的间隙、四轨的各自宽度和 SVG 留白都计入坐标。
let scrub: {
  id: number
  origin: number
  step: number
  previous?: LockedSlot
  focus: number
} | undefined

function startScrub(event: PointerEvent) {
  const host = chart.value
  if (!host || scrub || !event.isPrimary || event.button !== 0 || event.ctrlKey) return
  const hit = slotTarget(event.target)
  const lane = hit?.el.parentElement
  const last = slots.value.length - 1
  if (!hit || !lane || last < 1 || !hit.el.matches('.slot-zone, .zone, .cell')) return
  const selector = ':is(.slot-zone, .zone, .cell)'
  const a = lane.querySelector(selector + '[data-i="0"]')?.getBoundingClientRect()
  const b = lane.querySelector(selector + '[data-i="' + last + '"]')?.getBoundingClientRect()
  if (!a || !b || b.left <= a.left) return
  // 流光面积的首尾点在边界，末热区自最后半个间距开始。
  const stream = props.chartStyle === 'stream'
  const origin = stream ? a.left : a.left + a.width / 2
  const step = stream ? (b.left - a.left) / (last - 0.5) : (b.left + b.width / 2 - origin) / last
  host.setPointerCapture(event.pointerId)
  refreshChartBounds()
  scrub = { id: event.pointerId, origin, step, previous: locked.value, focus: focusIndex.value }
  host.toggleAttribute('data-scrubbing', true)
  host.addEventListener('pointermove', moveScrub)
  moveScrub(event)
}

function moveScrub(event: PointerEvent) {
  if (!scrub || event.pointerId !== scrub.id) return
  const { origin, step } = scrub
  const i = Math.max(0, Math.min(slots.value.length - 1, Math.round((event.clientX - origin) / step)))
  if (locked.value?.index !== i) lockAt(i, origin + step * i)
}

function releaseScrub() {
  const host = chart.value
  const id = scrub?.id
  scrub = undefined
  if (!host || id == null) return
  host.removeEventListener('pointermove', moveScrub)
  host.removeAttribute('data-scrubbing')
  if (host.hasPointerCapture(id)) host.releasePointerCapture(id)
}

function cancelScrub(event?: PointerEvent) {
  if (!scrub || (event && event.pointerId !== scrub.id)) return
  locked.value = scrub.previous
  focusIndex.value = scrub.focus
  hover.value = undefined
  releaseScrub()
  if (locked.value) repositionLocked()
}

function finishScrub(event: PointerEvent) {
  if (scrub?.id !== event.pointerId) return
  moveScrub(event)
  releaseScrub()
  if (locked.value) focusSlot(locked.value.index)
}

function onChartClick(event: MouseEvent) {
  const hit = slotTarget(event.target)
  if (!hit) return
  const anchor =
    hover.value === hit.index && lastAnchor && lastAnchor.index === hit.index
      ? lastAnchor.x
      : anchorForElement(hit.el)
  lockAt(hit.index, anchor)
  if (hit.el.hasAttribute('tabindex')) {
    ;(hit.el as HTMLElement | SVGElement).focus({ preventScroll: true })
  } else {
    void nextTick(() => focusSlot(hit.index))
  }
}

// 复用下拉交互模式但保留 radiogroup/radio 与 .style-option[data-style] 选择器；
// 现有 SelectFilter 仅支持 listbox/combobox 语义，无法承载图表样式的单选轨道。
function chooseStyle(style: ChartStyle) {
  if (style !== props.chartStyle) emit('update:chartStyle', style)
}

function focusStyleOption(style: ChartStyle) {
  styleControl.value
    ?.querySelector<HTMLElement>(`.style-option[data-style="${style}"]`)
    ?.focus({ preventScroll: true })
}

function openStylePicker(focusStyle?: ChartStyle) {
  if (props.embedded) return
  styleOpen.value = true
  const target = focusStyle ?? props.chartStyle
  void nextTick(() => focusStyleOption(target))
}

function closeStylePicker(restoreFocus = true) {
  if (!styleOpen.value) return
  styleOpen.value = false
  if (restoreFocus) styleTrigger.value?.focus({ preventScroll: true })
}

function selectStyle(style: ChartStyle) {
  chooseStyle(style)
  closeStylePicker(true)
}

function toggleStylePicker() {
  if (styleOpen.value) closeStylePicker(true)
  else openStylePicker(props.chartStyle)
}

function moveStyleHighlight(key: string, current: ChartStyle, host?: Element | null) {
  const currentIndex = Math.max(
    0,
    CHART_STYLES.findIndex((item) => item.value === current),
  )
  const last = CHART_STYLES.length - 1
  let next: number
  if (key === 'ArrowRight' || key === 'ArrowDown') {
    next = (currentIndex + 1) % CHART_STYLES.length
  } else if (key === 'ArrowLeft' || key === 'ArrowUp') {
    next = (currentIndex - 1 + CHART_STYLES.length) % CHART_STYLES.length
  } else if (key === 'Home') next = 0
  else if (key === 'End') next = last
  else return
  const option = CHART_STYLES[next]
  chooseStyle(option.value)
  const root = host ?? styleControl.value
  root?.querySelector<HTMLElement>(`.style-option[data-style="${option.value}"]`)?.focus({
    preventScroll: true,
  })
}

function onStyleTriggerKeydown(event: KeyboardEvent) {
  if (event.isComposing || hasModifier(event)) return
  if (event.key === 'Escape' && styleOpen.value) {
    event.preventDefault()
    event.stopPropagation()
    closeStylePicker(true)
    return
  }
  if (event.key === 'Tab') {
    if (styleOpen.value) closeStylePicker(false)
    return
  }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  event.stopPropagation()
  if (!styleOpen.value) {
    const last = CHART_STYLES.length - 1
    const index = event.key === 'Home' ? 0 : event.key === 'End' ? last : Math.max(0, CHART_STYLES.findIndex((item) => item.value === props.chartStyle))
    openStylePicker(CHART_STYLES[index].value)
  } else {
    moveStyleHighlight(event.key, props.chartStyle)
  }
}

function onPickerKeydown(event: KeyboardEvent) {
  if (event.isComposing || hasModifier(event)) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeStylePicker(true)
    return
  }
  if (event.key === 'Tab') {
    closeStylePicker(false)
    return
  }
  if (!['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  event.stopPropagation()
  const target = event.target instanceof Element ? event.target : null
  const focused = target?.closest<HTMLElement>('.style-option[data-style]')?.dataset.style as
    | ChartStyle
    | undefined
  moveStyleHighlight(
    event.key,
    focused ?? props.chartStyle,
    target?.closest('.style-picker') ?? styleControl.value,
  )
}

function onPickerOutside(event: PointerEvent) {
  if (!styleOpen.value) return
  const target = event.target instanceof Node ? event.target : null
  if (target && styleControl.value?.contains(target)) return
  const targetEl = event.target instanceof Element ? event.target : null
  const interactive = Boolean(
    targetEl?.closest(
      'a, button, input, select, textarea, summary, [contenteditable="true"], [role="button"], [role="combobox"], [role="radio"], [role="tab"], [role="menuitem"], [role="option"], [tabindex]:not([tabindex="-1"])',
    ),
  )
  if (interactive) {
    closeStylePicker(false)
    retainPickerFocus()
    return
  }
  // 非交互区域点击不会接管焦点，阻止指针默认失焦并把焦点还给触发器。
  event.preventDefault()
  closeStylePicker(true)
}

function onPickerBlur() {
  closeStylePicker(false)
}

function onPickerWindowKey(event: KeyboardEvent) {
  if (!styleOpen.value || event.defaultPrevented || event.isComposing || hasModifier(event)) return
  if (event.key !== 'Escape') return
  const target = event.target instanceof Element ? event.target : null
  if (target?.closest(BLOCKED_WINDOW_SHORTCUT)) return
  event.preventDefault()
  closeStylePicker(true)
}

function markPickerFocus() {
  pickerFocusRecent = true
  if (pickerFocusTimer) {
    clearTimeout(pickerFocusTimer)
    pickerFocusTimer = undefined
  }
}

function retainPickerFocus() {
  pickerFocusRecent = true
  if (pickerFocusTimer) clearTimeout(pickerFocusTimer)
  // 焦点已转向导航或弹层随点击卸载时短暂保留，供随后的 KeepAlive 返回恢复。
  pickerFocusTimer = setTimeout(() => {
    pickerFocusRecent = false
    pickerFocusTimer = undefined
  }, 400)
}

function releasePickerFocus(event: FocusEvent) {
  const next = event.relatedTarget
  if (next instanceof Node && styleControl.value?.contains(next)) return
  if (styleControl.value?.contains(document.activeElement)) return
  if (next instanceof Element && next.closest('nav, header')) {
    retainPickerFocus()
    return
  }
  if (next == null && pickerFocusTimer) return
  clearPickerFocusMemory()
  pickerFocusRecent = false
}

function clearPickerFocusMemory() {
  pickerFocusRecent = false
  if (pickerFocusTimer) {
    clearTimeout(pickerFocusTimer)
    pickerFocusTimer = undefined
  }
}

function attachStyleListeners() {
  document.addEventListener('pointerdown', onPickerOutside, true)
  window.addEventListener('blur', onPickerBlur)
  window.addEventListener('keydown', onPickerWindowKey)
}

function detachStyleListeners() {
  document.removeEventListener('pointerdown', onPickerOutside, true)
  window.removeEventListener('blur', onPickerBlur)
  window.removeEventListener('keydown', onPickerWindowKey)
}

watch(styleOpen, (open) => {
  if (open) attachStyleListeners()
  else detachStyleListeners()
})

function triggerDrill(date: string) {
  if (props.embedded || !date) return
  emit('drillDay', date)
}

function handleSparkLock(index: number) {
  const lock = slotLock(index)
  if (!lock) return
  locked.value = lock
  hover.value = index
  focusIndex.value = index
  tipTracking.value = false
}

function handleSparkUnlock() {
  unlock(true)
}

function onChartKeydown(event: KeyboardEvent) {
  if (event.isComposing || hasModifier(event)) return
  const target = event.target instanceof Element ? event.target : null
  if (!target || target.closest('.style-control')) return
  if (event.key === 'Escape') {
    if (event.defaultPrevented) return
    if (locked.value || hover.value != null) {
      unlock(true)
      lastAnchor = null
      event.preventDefault()
    }
    return
  }
  if (event.key === 'Enter' || event.key === ' ' || event.key === 'Spacebar') {
    if (event.defaultPrevented) return
    const hit = slotTarget(target)
    if (!hit) return
    event.preventDefault()
    const anchor =
      lastAnchor && lastAnchor.index === hit.index ? lastAnchor.x : anchorForElement(hit.el)
    lockAt(hit.index, anchor)
    return
  }
  if (!locked.value || event.defaultPrevented) return
  if (target.closest(BLOCKED_NAV_SHORTCUT)) return
  const next = navIndex(event.key, locked.value.index, slots.value.length)
  if (next == null) return
  event.preventDefault()
  moveLock(next)
}

// 仅在锁定时挂载窗口键盘监听，解锁、失活与卸载时立即移除，避免监听泄漏。
let windowKeyAttached = false
function onWindowKey(event: KeyboardEvent) {
  if (!locked.value || event.defaultPrevented || event.isComposing || hasModifier(event)) return
  if (styleOpen.value || overlayOpen()) return
  const target = event.target instanceof Element ? event.target : null
  if (target?.closest(BLOCKED_WINDOW_SHORTCUT)) return
  if (event.key === 'Escape') {
    unlock(true)
    lastAnchor = null
    return
  }
  if (target?.closest(BLOCKED_NAV_SHORTCUT)) return
  const next = navIndex(event.key, locked.value.index, slots.value.length)
  if (next == null) return
  event.preventDefault()
  moveLock(next)
}
function attachWindowKey() {
  if (windowKeyAttached) return
  window.addEventListener('keydown', onWindowKey)
  windowKeyAttached = true
}
function detachWindowKey() {
  if (!windowKeyAttached) return
  window.removeEventListener('keydown', onWindowKey)
  windowKeyAttached = false
}
watch(locked, (value) => {
  if (value && chartActive) attachWindowKey()
  else detachWindowKey()
})

let lastChartWidth = 0
let lastChartHeight = 0
const resize = new ResizeObserver((entries) => {
  const box = entries[0]?.contentRect
  const width = Math.round(box?.width ?? 0)
  const height = Math.round(box?.height ?? 0)
  chartBounds = null
  const widthChanged = width !== lastChartWidth
  const heightChanged = height !== lastChartHeight
  if (!widthChanged && !heightChanged) return
  lastChartWidth = width
  lastChartHeight = height
  cancelScrub()
  if (widthChanged) {
    hover.value = undefined
    tipTracking.value = false
    lastAnchor = null
  }
  if (locked.value) {
    repositionLocked()
  } else if (heightChanged && hover.value != null && props.chartStyle !== 'sparkboard') {
    const anchor = anchorForIndex(hover.value)
    if (anchor != null) positionTip(anchor)
  }
})
onMounted(() => {
  chartActive = true
  if (chart.value) {
    chartBounds = chart.value.getBoundingClientRect()
    lastChartWidth = Math.round(chartBounds.width)
    lastChartHeight = Math.round(chartBounds.height)
    resize.observe(chart.value)
    if (locked.value) attachWindowKey()
  }
})
onActivated(() => {
  chartActive = true
  chartBounds = null
  validateLock()
  if (locked.value) {
    attachWindowKey()
    repositionLocked()
    void nextTick(repositionLocked)
  }
  if (restorePickerFocus) {
    restorePickerFocus = false
    void nextTick(() => styleTrigger.value?.focus({ preventScroll: true }))
  }
})
onDeactivated(() => {
  cancelScrub()
  chartActive = false
  restorePickerFocus = Boolean(
    styleOpen.value ||
      pickerFocusRecent ||
      (styleControl.value && styleControl.value.contains(document.activeElement)),
  )
  clearPickerFocusMemory()
  closeStylePicker(false)
  detachStyleListeners()
  hover.value = undefined
  tipTracking.value = false
  chartBounds = null
  detachWindowKey()
})
onUnmounted(() => {
  releaseScrub()
  resize.disconnect()
  detachWindowKey()
  detachStyleListeners()
  clearPickerFocusMemory()
})
</script>

<template>
  <div
    class="chart"
    :class="[embedded ? 'embedded' : 'card', { locked: isLocked }]"
    :data-chart-style="chartStyle"
    :data-locked="isLocked ? 'true' : undefined"
    :data-active-index="activeIndex ?? undefined"
    ref="chart"
    @mouseenter="refreshChartBounds"
    @pointerdown="startScrub"
    @pointerup="finishScrub"
    @pointercancel="cancelScrub"
    @lostpointercapture.self="cancelScrub"
    @click="onChartClick"
    @keydown="onChartKeydown"
  >
    <div class="chart-title">
      <h2>{{ heading }}</h2>
      <div class="chart-controls">
        <div
          v-if="!embedded"
          class="style-control"
          ref="styleControl"
          @focusin="markPickerFocus"
          @focusout="releasePickerFocus"
        >
          <button
            ref="styleTrigger"
            type="button"
            class="style-trigger"
            aria-label="切换图表样式"
            aria-haspopup="true"
            :aria-expanded="styleOpen"
            :aria-controls="styleOpen ? stylePickerId : undefined"
            :title="'切换图表样式 · ' + currentStyle.label"
            @click="toggleStylePicker"
            @keydown="onStyleTriggerKeydown"
          >
            <i class="style-mark" :data-style="currentStyle.value" aria-hidden="true"></i>
            <span class="style-current">{{ currentStyle.label }}</span>
            <ChevronDown aria-hidden="true" />
          </button>
          <div
            v-if="styleOpen"
            :id="stylePickerId"
            class="style-picker"
            role="radiogroup"
            aria-label="图表样式"
            @keydown="onPickerKeydown"
          >
            <button
              v-for="item in CHART_STYLES"
              :key="item.value"
              type="button"
              role="radio"
              class="style-option"
              :class="{ active: chartStyle === item.value }"
              :aria-checked="chartStyle === item.value"
              :aria-label="item.label"
              :title="item.label + ' · ' + item.desc"
              :data-style="item.value"
              :tabindex="chartStyle === item.value ? 0 : -1"
              @click="selectStyle(item.value)"
            >
              <i class="style-mark" :data-style="item.value" aria-hidden="true"></i>
              <span>{{ item.label }}</span>
              <Check v-if="chartStyle === item.value" aria-hidden="true" />
            </button>
          </div>
        </div>
        <div class="legend">
          <span v-if="archivedOnly" class="note-pill">已归档 · 按日汇总</span>
          <span v-else-if="hasArchivedGap" class="note-pill">含已归档时段</span>
          <template v-if="chartStyle === 'pulse'">
            <span><i class="swatch-total"></i>Token 用量</span>
            <span><i class="line-req"></i>请求数</span>
          </template>
          <template v-else-if="chartStyle === 'butterfly'">
            <span><i class="swatch-read"></i>缓存读</span>
            <span><i class="swatch-in"></i>普通输入</span>
            <span><i class="swatch-write"></i>缓存写</span>
            <span><i class="swatch-out"></i>输出(放大)</span>
          </template>
          <template v-else-if="chartStyle === 'stream'">
            <span><i class="swatch-read"></i>缓存读</span>
            <span><i class="swatch-in"></i>普通输入</span>
            <span><i class="swatch-write"></i>输出</span>
          </template>
          <template v-else-if="chartStyle === 'matrix'">
            <span><i class="swatch-peak"></i>边框 = 维度峰值</span>
          </template>
          <template v-else>
            <span><i class="swatch-read"></i>基准 90%</span>
            <span><i class="line-req"></i>单次均耗</span>
          </template>
          <span v-if="partial"><i class="partial"></i>已知小计</span>
        </div>
      </div>
    </div>

    <div v-if="!rows.length" class="blank">所选日期内没有事件</div>
    <template v-else>
      <PulseChart
        v-if="chartStyle === 'pulse'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="activeIndex"
        :tab-stop="tabStop"
        :locked="isLocked"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <ButterflyChart
        v-else-if="chartStyle === 'butterfly'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="activeIndex"
        :tab-stop="tabStop"
        :locked="isLocked"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <StreamChart
        v-else-if="chartStyle === 'stream'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="activeIndex"
        :tab-stop="tabStop"
        :locked="isLocked"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <MatrixChart
        v-else-if="chartStyle === 'matrix'"
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="activeIndex"
        :tab-stop="tabStop"
        :locked="isLocked"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
      />
      <SparkboardChart
        v-else
        :slots="slots"
        :rows="scaledRows"
        :hourly="hourly"
        :active-index="activeIndex"
        :tab-stop="tabStop"
        :locked="isLocked"
        :action="sparkAction"
        @inspect="handleInspect"
        @leave="handleLeave"
        @blur="handleBlur"
        @move="handleMove"
        @lock="handleSparkLock"
        @unlock="handleSparkUnlock"
        @drill="triggerDrill"
      />
    </template>

    <div
      v-if="detailView"
      class="tip"
      :class="{ left: alignLeft, tracking: tipTracking, pinned: isLocked }"
      :aria-hidden="isLocked ? undefined : 'true'"
      :data-pinned="isLocked ? 'true' : undefined"
      :style="{ '--tx': tipX + 'px' }"
    >
      <div class="tip-head">
        <strong>{{ detailView.title }}</strong>
        <span v-if="detailView.hasBucket" class="tip-req">{{ detailView.reqText }}</span>
      </div>
      <template v-if="detailView.hasBucket">
        <div v-for="m in detailView.rows" :key="m.key" class="tip-row" :class="{ bold: m.bold }">
          <span class="tip-lbl"><i :style="{ background: m.color }"></i>{{ m.label }}</span>
          <b>{{ m.text }}</b>
          <small v-if="m.note">{{ m.note }}</small>
        </div>
        <div class="tip-sep"></div>
        <div class="tip-row">
          <span class="tip-lbl">缓存命中率</span>
          <b>{{ detailView.hitText }}</b>
        </div>
        <div class="tip-row">
          <span class="tip-lbl">单次均耗</span>
          <b>{{ detailView.avgText }}</b>
        </div>
      </template>
      <div v-else class="tip-empty">无事件</div>
      <div v-if="isLocked && !embedded" class="tip-actions" :class="{ solo: !activeDrill }">
        <button
          v-if="activeDrill"
          type="button"
          class="tip-action"
          data-action="drill-day"
          :data-date="activeDrill.date"
          @click="triggerDrill(activeDrill.date)"
        >
          {{ activeDrill.label }}
        </button>
        <button
          type="button"
          class="tip-action tip-close"
          data-action="close-lock"
          title="关闭（Esc）"
          @click="unlock(true)"
        >
          <X aria-hidden="true" /><span>关闭</span>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.chart :deep(:is(.slot-zone, .zone, .cell[data-i])) {
  touch-action: pan-y;
  cursor: ew-resize;
}
.chart[data-scrubbing] {
  cursor: ew-resize;
}
.chart[data-scrubbing] .tip {
  pointer-events: none;
}
.chart {
  position: relative;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: var(--space) var(--inset);
}
.chart.embedded {
  background: var(--surface);
  border: 1px solid var(--rule);
  border-radius: 12px;
  padding: 12px 14px;
}
.chart-title, .chart-controls, .legend, .legend span {
  display: flex;
  align-items: center;
}
.chart-title {
  position: relative;
  z-index: 7;
  justify-content: space-between;
  gap: 6px 10px;
  flex-wrap: wrap;
}
.chart-controls {
  gap: 8px;
  flex-wrap: wrap;
  justify-content: flex-end;
  min-width: 0;
}
.style-control {
  position: relative;
  display: inline-flex;
  flex: none;
}
.style-trigger {
  height: 26px;
  gap: 5px;
  padding: 0 7px 0 8px;
  border: 1px solid var(--edge);
  border-radius: var(--pill);
  background: var(--surface);
  color: var(--text);
  font-size: 0.6875rem;
  font-weight: 550;
  line-height: 1;
  box-shadow: var(--shadow);
  transition: background-color 140ms ease, color 140ms ease, border-color 140ms ease;
}
.style-trigger:where(:enabled:hover),
.style-trigger[aria-expanded='true'] {
  background: var(--well);
}
.style-trigger svg {
  width: 13px;
  height: 13px;
  color: var(--muted);
  transition: transform 140ms var(--ease-apple);
}
.style-trigger[aria-expanded='true'] svg {
  transform: rotate(180deg);
}
.style-picker {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 8;
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 152px;
  max-width: min(240px, 70vw);
  padding: 5px;
  border: 1px solid var(--edge);
  border-radius: 13px;
  background: var(--glass);
  -webkit-backdrop-filter: blur(16px);
  backdrop-filter: blur(16px);
  box-shadow: var(--float-shadow);
  transform-origin: top right;
  contain: layout style;
  animation: style-pop 160ms var(--ease-apple);
}
@keyframes style-pop {
  from { opacity: 0; transform: translateY(-3px) scale(0.98); }
}
.style-option {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 7px;
  width: 100%;
  height: 30px;
  padding: 0 8px;
  border: 0;
  border-radius: calc(var(--radius) - 1px);
  background: transparent;
  color: var(--text);
  font-size: 0.75rem;
  font-weight: 500;
  line-height: 1;
  text-align: left;
  transition: background-color 120ms ease, color 120ms ease;
}
.style-option:where(:enabled:hover) {
  background: var(--hover);
  color: var(--text);
}
.style-option.active {
  background: var(--selection);
  color: var(--accent);
  font-weight: 600;
}
.style-option > span {
  flex: 1;
}
.style-option > svg {
  width: 13px;
  height: 13px;
  color: var(--accent);
  stroke-width: 2.25;
}
.style-mark[data-style='pulse'] {
  background: linear-gradient(180deg, var(--input-light), var(--focus));
}
.style-mark[data-style='butterfly'] {
  background: linear-gradient(90deg, var(--read-bar) 0 42%, var(--write-bar) 42% 58%, var(--focus) 58%);
}
.style-mark[data-style='stream'] {
  background: linear-gradient(155deg, var(--read-bar), var(--input-bar));
}
.style-mark[data-style='matrix'] {
  background: linear-gradient(135deg, var(--read-bar), var(--focus) 55%, var(--write-bar));
}
.style-mark[data-style='sparkboard'] {
  background: linear-gradient(90deg, var(--focus) 0 46%, var(--read-bar) 46% 56%, var(--m-3) 56%);
}
.legend {
  gap: 12px;
  color: var(--muted);
  font-size: var(--caption);
  flex-wrap: wrap;
}
.legend span {
  gap: 5px;
}
.legend i {
  width: 8px;
  height: 8px;
  border-radius: 2.5px;
  flex: none;
}
.style-mark {
  width: 8px;
  height: 8px;
  border-radius: 2.5px;
  flex: none;
}
.swatch-total {
  background: linear-gradient(var(--input-light), var(--focus));
}
.swatch-read {
  background: var(--read-bar);
}
.swatch-in {
  background: var(--input-bar);
}
.swatch-write {
  background: var(--write-bar);
}
.swatch-out {
  background: var(--focus);
}
.swatch-peak {
  background: transparent;
  box-shadow: inset 0 0 0 1.5px var(--focus);
}
.legend i.line-req {
  width: 12px;
  height: 2.5px;
  border-radius: 2px;
  background: #e08b20;
}
.partial {
  background: repeating-linear-gradient(135deg, var(--highlight) 0 3px, var(--input-bar) 3px 5px);
  box-shadow: inset 0 0 0 1px var(--highlight);
}
.note-pill {
  background: var(--hover);
  border-radius: var(--pill);
  padding: 2px 8px;
}
.blank {
  flex: 1;
}
.tip {
  --width: min(268px, 100% - 24px);
  --ty: -50%;
  position: absolute;
  top: 52%;
  left: 0;
  z-index: 6;
  transform: translate3d(var(--tx), var(--ty), 0);
  width: var(--width);
  padding: 10px 12px;
  color: var(--text);
  border: 1px solid var(--edge);
  background: var(--glass);
  -webkit-backdrop-filter: blur(14px);
  backdrop-filter: blur(14px);
  box-shadow: var(--float-shadow);
  border-radius: 13px;
  font-size: var(--caption);
  pointer-events: none;
  contain: layout style paint;
  will-change: transform;
  animation: reveal 160ms var(--ease-apple);
}
.tip.tracking {
  transition: transform 90ms var(--ease-apple);
}
.tip.pinned {
  pointer-events: auto;
}
@keyframes reveal {
  from { transform: translate3d(var(--tx), var(--ty), 0) scale(0.97); opacity: 0; }
}
.tip-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-bottom: 5px;
  margin-bottom: 4px;
  border-bottom: 1px solid var(--rule);
}
.tip-req {
  font-size: 0.6875rem;
  color: var(--accent);
  background: var(--selection);
  padding: 1px 7px;
  border-radius: var(--pill);
  font-weight: 600;
  white-space: nowrap;
}
.tip-row {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 0 6px;
  margin-top: 3px;
  color: var(--muted);
}
.tip-lbl {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.tip-lbl i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: none;
}
.tip-row b {
  color: var(--text);
  font-weight: 500;
  overflow-wrap: anywhere;
}
.tip-row.bold b {
  font-weight: 650;
}
.tip-row small {
  text-align: right;
  width: 100%;
  font-size: 0.6875rem;
  color: var(--amber);
}
.tip-sep {
  height: 1px;
  background: var(--rule);
  margin: 5px 0 3px;
}
.tip-empty {
  color: var(--muted);
  margin-top: 4px;
}
.tip-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 7px;
  padding-top: 6px;
  border-top: 1px solid var(--rule);
}
.tip-action {
  height: 26px;
  padding: 0 11px;
  border: 1px solid transparent;
  border-radius: var(--pill);
  background: var(--selection);
  color: var(--accent);
  font-size: 0.6875rem;
  font-weight: 600;
}
.tip-action:where(:enabled:hover) {
  background: var(--highlight);
}
.tip-close {
  margin-left: auto;
  gap: 4px;
  padding: 0 8px;
  border-color: var(--rule);
  background: transparent;
  color: var(--muted);
  font-weight: 550;
}
.tip-close:where(:enabled:hover) {
  background: var(--hover);
  color: var(--text);
}
.tip-close svg {
  width: 11px;
  height: 11px;
}
@media (max-height: 740px) {
  .chart {
    padding-block: 10px;
    gap: 5px;
  }
  .chart-title { gap: 4px 8px; }
  .chart-controls { gap: 4px 6px; }
  .legend { gap: 8px; font-size: 0.6875rem; }
  .style-trigger {
    height: 22px;
    gap: 4px;
    padding: 0 6px;
  }
  .style-picker {
    min-width: 144px;
    padding: 4px;
  }
  .style-option {
    height: 26px;
    gap: 6px;
    padding: 0 7px;
    font-size: 0.6875rem;
  }
  .style-mark {
    width: 7px;
    height: 7px;
  }
  .tip {
    top: 42px;
    --ty: 0px;
    padding: 7px 10px;
  }
  .tip-row { margin-top: 2px; }
  .tip-actions {
    margin-top: 5px;
    padding-top: 4px;
  }
  .tip-action {
    height: 22px;
    padding: 0 9px;
  }
  .tip-close {
    padding: 0 7px;
  }
}
@media (prefers-reduced-motion: reduce) {
  .style-picker {
    animation: none;
  }
  .style-trigger svg,
  .style-trigger,
  .style-option,
  .tip.tracking {
    transition: none;
  }
}
</style>
