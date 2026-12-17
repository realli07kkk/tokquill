<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, useId, watch } from 'vue'
import { Check, ChevronDown } from '@lucide/vue'

export type FilterOption = { value: string; label: string }

const props = defineProps<{
  options: FilterOption[]
  modelValue: string
  label: string
  listLabel: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const root = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const listId = useId()
const open = ref(false)
const currentLabel = computed(
  () => props.options.find((item) => item.value === props.modelValue)?.label ?? props.modelValue,
)

// 键盘预览只移动高亮，确认后再刷新查询和重置分页。
const highlighted = ref('')
let prefix = ''
let typedAt = 0
const index = computed(() =>
  Math.max(0, props.options.findIndex((item) => item.value === highlighted.value)),
)
const activeId = computed(() => (open.value ? listId + '-' + index.value : undefined))
watch(activeId, async (id) => {
  if (!id) return
  // 首次按 End 打开时，等 v-show 恢复布局后再定位选项。
  await nextTick()
  document.getElementById(id)?.scrollIntoView({ block: 'nearest' })
})

function show() {
  trigger.value?.focus({ preventScroll: true })
  prefix = ''
  highlighted.value = props.modelValue
  open.value = true
}
function close() {
  open.value = false
}
function choose(value: string) {
  close()
  if (value !== props.modelValue) emit('update:modelValue', value)
  trigger.value?.focus({ preventScroll: true })
}
function outside(event: PointerEvent) {
  if (open.value && !root.value?.contains(event.target as Node)) close()
}
function keydown(event: KeyboardEvent) {
  if (event.isComposing || event.ctrlKey || event.metaKey) return
  const last = props.options.length - 1
  if (last < 0) return
  switch (event.key) {
    case 'Escape':
      if (!open.value) return
      close()
      break
    case 'Enter':
    case ' ':
      if (event.repeat) break
      if (open.value) choose(props.options[index.value].value)
      else show()
      break
    case 'ArrowUp':
    case 'ArrowDown':
      prefix = ''
      if (!open.value) show()
      else {
        const next = index.value + (event.key === 'ArrowUp' ? -1 : 1)
        highlighted.value = props.options[Math.max(0, Math.min(next, last))].value
      }
      break
    case 'Home':
    case 'End':
      prefix = ''
      if (!open.value) show()
      highlighted.value = props.options[event.key === 'Home' ? 0 : last].value
      break
    default:
      // 保留系统选择框的前缀定位，输入时不自动改变统计范围。
      if (event.altKey || event.key.length !== 1) return
      if (!open.value) show()
      if (event.timeStamp - typedAt > 700) prefix = ''
      typedAt = event.timeStamp
      prefix += event.key.toLowerCase()
      const match = props.options.find((item) => item.label.toLowerCase().startsWith(prefix))
      if (match) highlighted.value = match.value
  }
  event.preventDefault()
}
function detachGlobal() {
  document.removeEventListener('pointerdown', outside, true)
  window.removeEventListener('blur', close)
}
watch(open, (isOpen) => {
  if (isOpen) {
    document.addEventListener('pointerdown', outside, true)
    window.addEventListener('blur', close)
  } else {
    detachGlobal()
  }
})
onUnmounted(detachGlobal)
</script>

<template>
  <div ref="root" class="selectfilter">
    <button
      ref="trigger"
      type="button"
      role="combobox"
      :aria-label="props.label"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="listId"
      :aria-activedescendant="activeId"
      :title="currentLabel"
      @click="open ? close() : show()"
      @keydown="keydown"
      @blur="close"
    >
      <span class="truncate">{{ currentLabel }}</span>
      <ChevronDown aria-hidden="true" />
    </button>
    <div v-show="open" :id="listId" role="listbox" :aria-label="listLabel" @mousedown.prevent>
      <div
        v-for="(item, i) in options"
        :id="listId + '-' + i"
        :key="item.value"
        role="option"
        :aria-selected="modelValue === item.value"
        :class="{ highlighted: index === i }"
        @pointerenter="highlighted = item.value"
        @click="choose(item.value)"
      >
        {{ item.label }}
        <Check v-if="modelValue === item.value" aria-hidden="true" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.selectfilter {
  --wails-draggable: no-drag;
  position: relative;
  flex: none;
}
button {
  min-width: 86px;
  max-width: clamp(156px, 16vw, 200px);
  justify-content: space-between;
  gap: 4px;
  padding: 0 8px 0 10px;
  border-color: var(--edge);
  border-radius: var(--pill);
  background: var(--surface);
  box-shadow: var(--shadow);
}
button:hover, button[aria-expanded='true'] {
  background: var(--well);
}
button svg {
  color: var(--muted);
  width: 14px;
}
[role='listbox'] {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 6;
  width: max-content;
  min-width: max(100%, 176px);
  max-width: min(320px, 60vw);
  max-height: min(340px, 50vh);
  overflow: auto;
  overscroll-behavior: contain;
  scroll-padding-block: 5px;
  padding: 5px;
  border: 1px solid var(--edge);
  border-radius: 13px;
  background: var(--glass);
  -webkit-backdrop-filter: blur(16px);
  backdrop-filter: blur(16px);
  box-shadow: var(--float-shadow);
  transform-origin: top right;
  contain: layout style;
  animation: show 180ms var(--ease-apple);
}
@keyframes show {
  from { opacity: 0; transform: translateY(-3px) scale(0.98); }
}
[role='option'] {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 32px;
  gap: 12px;
  padding: 6px 10px;
  border-radius: var(--radius);
  overflow-wrap: anywhere;
}
[role='option'] svg {
  color: var(--accent);
  stroke-width: 2.25;
}
.highlighted {
  background: var(--selection);
  color: var(--accent);
}
@media (forced-colors: active) {
  .highlighted { outline: 1px solid Highlight; }
}
</style>
