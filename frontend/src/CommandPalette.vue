<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { Search, X } from '@lucide/vue'

type PaletteCommand = {
  id: string
  action: string
  payload?: string
  section: string
  sectionLabel: string
  label: string
  hint?: string
  title?: string
  keywords?: string
  shortcut?: string
  safe?: boolean
  active?: boolean
  disabled?: boolean
}

const props = defineProps<{ commands: PaletteCommand[] }>()
const emit = defineEmits<{ select: [command: PaletteCommand]; closed: [] }>()

const dialog = ref<HTMLDialogElement>()
const input = ref<HTMLInputElement>()
const query = ref('')
const activeIndex = ref(0)
const recentIds = ref<string[]>([])
const listId = useId()
let lastFocus: HTMLElement | null = null

type GroupItem = { cmd: PaletteCommand; key: string; domId: string }
type Group = { id: string; label: string; items: GroupItem[] }

const domSafe = (value: string) => value.replace(/[^a-zA-Z0-9_-]/g, '-')
const sectionId = (id: string) => domSafe(`${listId}-section-${id}`)
const optionId = (groupId: string, commandId: string) => domSafe(`${listId}-option-${groupId}-${commandId}`)

const normalizedQuery = computed(() => query.value.trim().toLowerCase())

const recentCommands = computed(() => {
  if (normalizedQuery.value) return []
  const seen = new Set<string>()
  const result: PaletteCommand[] = []
  for (const id of recentIds.value) {
    if (seen.has(id)) continue
    const command = props.commands.find((item) => item.id === id)
    if (!command) continue
    seen.add(id)
    result.push(command)
    if (result.length >= 5) break
  }
  return result
})

const compact = (value: string) => value.toLowerCase().replace(/\s+/g, '')
const matched = computed(() => {
  const tokens = normalizedQuery.value.split(/\s+/).filter(Boolean)
  if (!tokens.length) return props.commands
  return props.commands.filter((command) => {
    const haystack = [command.label, command.sectionLabel, command.hint, command.keywords]
      .filter(Boolean)
      .join(' ')
      .toLowerCase()
    const dense = compact(haystack)
    return tokens.every((token) => haystack.includes(token) || dense.includes(compact(token)))
  })
})

const groups = computed<Group[]>(() => {
  const result: Group[] = []
  const pushGroup = (id: string, label: string, commands: PaletteCommand[]) => {
    if (!commands.length) return
    result.push({
      id,
      label,
      items: commands.map((cmd) => ({
        cmd,
        key: `${id}:${cmd.id}`,
        domId: optionId(id, cmd.id),
      })),
    })
  }
  pushGroup('recent', '最近使用', recentCommands.value)
  const bySection = new Map<string, { label: string; commands: PaletteCommand[] }>()
  for (const command of matched.value) {
    const entry = bySection.get(command.section)
    if (entry) entry.commands.push(command)
    else bySection.set(command.section, { label: command.sectionLabel, commands: [command] })
  }
  for (const [id, entry] of bySection) pushGroup(id, entry.label, entry.commands)
  return result
})

const flat = computed(() => groups.value.flatMap((group) => group.items))
const activeItem = computed(() => flat.value[activeIndex.value])

watch([normalizedQuery, () => props.commands], () => {
  activeIndex.value = 0
})
watch(
  () => flat.value.length,
  (length) => {
    if (activeIndex.value >= length) activeIndex.value = Math.max(0, length - 1)
  },
)
watch(
  () => activeItem.value?.domId,
  async (id) => {
    if (!id || !dialog.value?.open) return
    await nextTick()
    document.getElementById(id)?.scrollIntoView({ block: 'nearest' })
  },
)

function move(step: number) {
  const total = flat.value.length
  if (!total) return
  activeIndex.value = (activeIndex.value + step + total) % total
}

function choose(command: PaletteCommand) {
  if (command.disabled) return
  if (command.safe) {
    recentIds.value = [command.id, ...recentIds.value.filter((id) => id !== command.id)].slice(0, 6)
  }
  emit('select', command)
  close()
}

function onKeydown(event: KeyboardEvent) {
  if (event.isComposing) return
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    move(1)
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    move(-1)
  } else if (event.key === 'Enter') {
    event.preventDefault()
    const item = activeItem.value
    if (item) choose(item.cmd)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    close()
  }
}

function open() {
  lastFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  query.value = ''
  activeIndex.value = 0
  if (!dialog.value?.open) dialog.value?.showModal()
  void nextTick(() => {
    input.value?.focus({ preventScroll: true })
    input.value?.select()
  })
}

function close() {
  if (!dialog.value?.open) return
  dialog.value.close()
  emit('closed')
}

function onClosed() {
  if (dialog.value?.open) return
  const target = lastFocus
  lastFocus = null
  void nextTick(() => {
    if (target && target.isConnected && typeof target.focus === 'function') {
      target.focus({ preventScroll: true })
    } else {
      document.querySelector<HTMLElement>('[aria-label="命令面板"]')?.focus({ preventScroll: true })
    }
  })
}

function onClick(event: MouseEvent) {
  if (event.target === dialog.value) close()
}

function hover(item: GroupItem) {
  const index = flat.value.findIndex((entry) => entry.key === item.key)
  if (index >= 0) activeIndex.value = index
}

defineExpose({ open, close })
</script>

<template>
  <dialog
    ref="dialog"
    class="command-palette"
    aria-label="命令面板"
    @cancel.prevent="close"
    @close="onClosed"
    @click="onClick"
  >
    <div class="palette">
      <div class="palette-search">
        <Search aria-hidden="true" />
        <input
          ref="input"
          v-model="query"
          type="text"
          role="combobox"
          aria-label="搜索命令"
          aria-autocomplete="list"
          aria-expanded="true"
          :aria-controls="listId"
          :aria-activedescendant="activeItem?.domId"
          placeholder="搜索命令、页面、筛选或设置…"
          autocomplete="off"
          spellcheck="false"
          @keydown="onKeydown"
        />
        <button
          type="button"
          class="icon palette-close"
          aria-label="关闭命令面板"
          title="关闭"
          @click="close()"
        >
          <X aria-hidden="true" />
        </button>
      </div>
      <div :id="listId" class="palette-results" role="listbox" aria-label="命令结果">
        <template v-if="groups.length">
          <div
            v-for="group in groups"
            :key="group.id"
            class="palette-section"
            role="group"
            :aria-labelledby="sectionId(group.id)"
          >
            <div :id="sectionId(group.id)" class="palette-section-title">{{ group.label }}</div>
            <div
              v-for="item in group.items"
              :id="item.domId"
              :key="item.key"
              role="option"
              class="palette-option"
              :class="{
                active: activeItem?.key === item.key,
                current: item.cmd.active,
                disabled: item.cmd.disabled,
              }"
              :aria-label="item.cmd.label"
              :aria-selected="activeItem?.key === item.key"
              :aria-disabled="item.cmd.disabled || undefined"
              :title="item.cmd.title"
              @mousedown.prevent
              @pointerenter="hover(item)"
              @click="choose(item.cmd)"
            >
              <span class="palette-option-label">{{ item.cmd.label }}</span>
              <span v-if="item.cmd.hint" class="palette-option-hint">{{ item.cmd.hint }}</span>
              <span v-if="item.cmd.active" class="palette-current">当前</span>
              <kbd v-if="item.cmd.shortcut" aria-hidden="true">{{ item.cmd.shortcut }}</kbd>
            </div>
          </div>
        </template>
        <div v-else class="palette-empty">没有匹配的命令</div>
      </div>
      <div class="palette-foot" aria-hidden="true">
        <span>↑↓ 选择</span>
        <span>Enter 执行</span>
        <span>Esc 关闭</span>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
dialog.command-palette {
  --wails-draggable: no-drag;
  width: min(580px, 92vw);
  max-height: 82vh;
  margin: auto;
  padding: 0;
  border: 1px solid var(--edge);
  border-radius: var(--card-radius);
  background: var(--raised);
  color: var(--text);
  box-shadow: var(--float-shadow), 0 22px 80px rgb(0 0 0 / 18%);
  overflow: hidden;
}
dialog.command-palette[open] {
  display: flex;
  flex-direction: column;
}
.palette {
  display: flex;
  flex-direction: column;
  min-height: 0;
  max-height: min(72vh, 560px);
}
.palette-search {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  flex: none;
  padding: 10px 10px 10px 14px;
  border-bottom: 1px solid var(--rule);
}
.palette-search > svg {
  width: 18px;
  height: 18px;
  color: var(--muted);
}
.palette-search input {
  flex: 1;
  min-width: 0;
  height: 34px;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: var(--label);
}
.palette-search input:focus-visible {
  outline: none;
}
.palette-search:focus-within {
  box-shadow: inset 0 -1px 0 var(--focus);
  background: linear-gradient(0deg, var(--selection), transparent 65%);
}
.palette-search:focus-within > svg { color: var(--accent); }
.palette-search:focus-within::after {
  content: '';
  position: absolute;
  inset: auto 0 -1px;
  height: 2px;
  background: linear-gradient(90deg, transparent, var(--focus), var(--input-light), var(--focus), transparent);
  transform-origin: left;
  animation: focus-light 280ms var(--ease-apple);
  pointer-events: none;
}
@keyframes focus-light {
  from { opacity: 0; transform: scaleX(.1); }
}
@media (forced-colors: active) {
  .palette-search input:focus-visible { outline: 2px solid Highlight; }
}
.palette-close {
  width: 28px;
  height: 28px;
  flex: none;
}
.palette-results {
  flex: 1;
  min-height: 0;
  overflow: auto;
  overscroll-behavior: contain;
  padding: 6px;
  scroll-padding-block: 6px;
}
.palette-section + .palette-section {
  margin-top: 4px;
  padding-top: 4px;
  border-top: 1px solid var(--rule);
}
.palette-section-title {
  padding: 6px 10px 4px;
  color: var(--tertiary);
  font-size: 0.6875rem;
  font-weight: 600;
  letter-spacing: 0.02em;
}
.palette-option {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 36px;
  padding: 6px 10px;
  border-radius: var(--radius);
  overflow-wrap: anywhere;
}
.palette-option.active {
  background: var(--selection);
  color: var(--accent);
}
.palette-option.current .palette-option-label {
  font-weight: 600;
}
.palette-option.disabled {
  opacity: 0.48;
}
.palette-option-label {
  flex: none;
  max-width: 72%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.palette-option-hint {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--tertiary);
  font-size: var(--caption);
  text-align: right;
}
.palette-option.active .palette-option-hint {
  color: inherit;
  opacity: 0.78;
}
.palette-current {
  flex: none;
  padding: 1px 6px;
  border-radius: var(--pill);
  background: var(--success-bg);
  color: var(--success);
  font-size: 0.6875rem;
  font-weight: 500;
}
.palette-option kbd {
  flex: none;
  padding: 1px 5px;
  border: 1px solid var(--edge);
  border-radius: 5px;
  background: var(--surface);
  color: var(--tertiary);
  font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
  font-size: 0.6875rem;
  line-height: 1.35;
  white-space: nowrap;
}
.palette-empty {
  padding: 34px 16px;
  text-align: center;
  color: var(--muted);
  font-size: var(--body);
}
.palette-foot {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: none;
  padding: 8px 14px;
  border-top: 1px solid var(--rule);
  color: var(--tertiary);
  font-size: var(--caption);
}
@media (forced-colors: active) {
  .palette-option.active {
    outline: 1px solid Highlight;
  }
}
</style>
