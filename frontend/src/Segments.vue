<script setup lang="ts" generic="T extends string | number">
import { useId } from 'vue'

defineProps<{
  label: string
  items: { value: T; label: string }[]
  modelValue: T
}>()
defineEmits<{ 'update:modelValue': [value: T] }>()
const name = useId()
</script>

<template>
  <div class="segments" role="radiogroup" :aria-label="label">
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
  display: inline-flex;
  flex: none;
  background: var(--hover);
  border-radius: var(--radius);
  padding: 2px;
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
  padding-inline: var(--segment-padding, 13px);
  font-size: var(--caption);
  white-space: nowrap;
  border-radius: 4px;
  color: var(--muted);
  border: 1px solid transparent;
  line-height: calc(var(--control) - 6px);
}
input:hover + span {
  color: var(--text);
}
input:checked + span {
  color: var(--text);
  background: var(--canvas);
  border-color: var(--line);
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
  .segments {
    --segment-padding: 9px;
  }
}
@media (forced-colors: active) {
  input:checked + span {
    border-color: Highlight;
    text-decoration: underline;
  }
}
</style>
