<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { Check, ChevronDown } from '@lucide/vue'
import type { Agent } from './data'

const props = defineProps<{ agents: Agent[]; modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [id: string] }>()
const root = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const listId = useId()
const open = ref(false)
const options = computed(() => [
  { agent_id: '', name: '全部 Agent' },
  ...props.agents,
])
const label = computed(() =>
  options.value.find((a) => a.agent_id === props.modelValue)?.name ?? props.modelValue,
)

// 键盘预览只移动高亮，确认后再刷新查询和重置分页。
const highlighted = ref('')
let prefix = ''
let typedAt = 0
const index = computed(() => Math.max(0, options.value.findIndex((a) => a.agent_id === highlighted.value)))
const activeId = computed(() => open.value ? listId + '-' + index.value : undefined)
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
function choose(id: string) {
  close()
  if (id !== props.modelValue) emit('update:modelValue', id)
  trigger.value?.focus({ preventScroll: true })
}
function outside(event: PointerEvent) {
  if (open.value && !root.value?.contains(event.target as Node)) close()
}
function keydown(event: KeyboardEvent) {
  if (event.isComposing || event.ctrlKey || event.metaKey) return
  const last = options.value.length - 1
  switch (event.key) {
    case 'Escape':
      if (!open.value) return
      close()
      break
    case 'Enter':
    case ' ':
      if (event.repeat) break
      if (open.value) choose(options.value[index.value].agent_id)
      else show()
      break
    case 'ArrowUp':
    case 'ArrowDown':
      prefix = ''
      if (!open.value) show()
      else {
        const next = index.value + (event.key === 'ArrowUp' ? -1 : 1)
        highlighted.value = options.value[Math.max(0, Math.min(next, last))].agent_id
      }
      break
    case 'Home':
    case 'End':
      prefix = ''
      if (!open.value) show()
      highlighted.value = options.value[event.key === 'Home' ? 0 : last].agent_id
      break
    default:
      // 保留系统选择框的前缀定位，输入时不自动改变统计范围。
      if (event.altKey || event.key.length !== 1) return
      if (!open.value) show()
      if (event.timeStamp - typedAt > 700) prefix = ''
      typedAt = event.timeStamp
      prefix += event.key.toLowerCase()
      const match = options.value.find((a) => a.name.toLowerCase().startsWith(prefix))
      if (match) highlighted.value = match.agent_id
  }
  event.preventDefault()
}
onMounted(() => {
  document.addEventListener('pointerdown', outside, true)
  window.addEventListener('blur', close)
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', outside, true)
  window.removeEventListener('blur', close)
})
</script>

<template>
  <div ref="root" class="agentselect">
    <button
      ref="trigger"
      type="button"
      role="combobox"
      aria-label="筛选 Agent"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="listId"
      :aria-activedescendant="activeId"
      :title="label"
      @click="open ? close() : show()"
      @keydown="keydown"
      @blur="close"
    >
      <span class="truncate">{{ label }}</span>
      <ChevronDown aria-hidden="true" />
    </button>
    <div v-show="open" :id="listId" role="listbox" aria-label="Agent" @mousedown.prevent>
      <div
        v-for="(a, i) in options"
        :id="listId + '-' + i"
        :key="a.agent_id"
        role="option"
        :aria-selected="modelValue === a.agent_id"
        :class="{ highlighted: index === i }"
        @pointermove="highlighted = a.agent_id"
        @click="choose(a.agent_id)"
      >
        {{ a.name }}
        <Check v-if="modelValue === a.agent_id" aria-hidden="true" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.agentselect {
  --wails-draggable: no-drag;
  position: relative;
  flex: none;
}
button {
  min-width: 120px;
  max-width: clamp(128px, 13vw, 180px);
  justify-content: space-between;
  padding: 0 11px 0 14px;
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
