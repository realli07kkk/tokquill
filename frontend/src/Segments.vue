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
  transition: transform 200ms var(--ease-apple);
  will-change: transform;
  pointer-events: none;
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
  text-align: center;
  padding-inline: 11px;
  font-size: var(--caption);
  white-space: nowrap;
  border-radius: var(--radius);
  color: var(--muted);
  transition: color 150ms ease, background-color 150ms ease;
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
input:focus-visible + span {
  outline: 2px solid var(--focus);
  outline-offset: 1px;
}
@media (max-width: 1050px) {
  span {
    padding-inline: 5px;
  }
}
@media (forced-colors: active) {
  input:checked + span {
    outline: 1px solid Highlight;
    text-decoration: underline;
  }
}
</style>
