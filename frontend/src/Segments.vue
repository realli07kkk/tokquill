<script setup lang="ts" generic="T extends string | number">
import { computed, useId } from 'vue'

const props = defineProps<{
  label: string
  items: { value: T; label: string }[]
  modelValue: T
}>()
defineEmits<{ 'update:modelValue': [value: T] }>()
const name = useId()
const index = computed(() => props.items.findIndex((item) => item.value === props.modelValue))
</script>

<template>
  <div class="segments" role="radiogroup" :aria-label="label" :style="{ '--count': items.length }">
    <i v-if="index >= 0" aria-hidden="true" :style="{ transform: 'translateX(' + index * 100 + '%)' }"></i>
    <label v-for="item in items" :key="item.value">
      <input
        type="radio"
        :name="name"
        :value="item.value"
        :checked="modelValue === item.value"
        @change="$emit('update:modelValue', item.value)"
      />
      <span>{{ item.label }}</span>
    </label>
  </div>
</template>

<style scoped>
.segments {
  --wails-draggable: no-drag;
  display: inline-grid;
  position: relative;
  grid-template-columns: repeat(var(--count), 1fr);
  flex: none;
  background: var(--well);
  border-radius: calc(var(--radius) + 2px);
  padding: 3px;
}
i {
  position: absolute;
  inset: 3px auto 3px 3px;
  width: calc((100% - 6px) / var(--count));
  background: var(--raised);
  border-radius: var(--radius);
  box-shadow: var(--switch-shadow);
  transition: transform 205ms var(--ease-detent), box-shadow 120ms ease;
  pointer-events: none;
}
.segments:active i {
  box-shadow: inset 0 1px 3px var(--quiet);
}
i::after {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: inherit;
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 18%);
}
label {
  position: relative;
}
input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  margin: 0;
  opacity: 0;
  cursor: default;
}
span {
  display: block;
  pointer-events: none;
  text-align: center;
  padding-inline: 11px;
  font-size: var(--caption);
  white-space: nowrap;
  border-radius: var(--radius);
  color: var(--muted);
  transition: color 150ms ease, background-color 150ms ease, transform 150ms var(--ease-detent);
  line-height: calc(var(--control) - 6px);
}
input:hover + span {
  color: var(--text);
}
input:checked + span {
  color: var(--text);
  font-weight: 600;
}
input:active + span {
  background: var(--pressed);
}
@media (prefers-reduced-motion: no-preference) {
  input:active + span { transform: scale(.97); }
}
input:focus-visible + span {
  outline: 2px solid var(--focus);
  outline-offset: 1px;
}
@media (max-width: 1050px) {
  span {
    padding-inline: 3px;
  }
}
@media (forced-colors: active) {
  input:checked + span {
    outline: 1px solid Highlight;
    text-decoration: underline;
  }
}
</style>
