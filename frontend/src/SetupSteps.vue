<script setup lang="ts">
import { computed } from 'vue'
import { Check } from '@lucide/vue'

export type SetupPhase = 'choose' | 'authorize' | 'scanning' | 'ready' | 'stopped' | 'incomplete'
const props = defineProps<{ phase: SetupPhase }>()
defineEmits<{ overview: [] }>()
const scanLabels = {
  choose: '首次扫描', authorize: '首次扫描', scanning: '首次扫描中',
  ready: '首次扫描完成', stopped: '扫描已停止', incomplete: '扫描未完成',
}
const steps = computed(() => ['选择来源', '授权目录', scanLabels[props.phase]])
const current = computed(() => props.phase === 'choose' ? 0 : props.phase === 'authorize' ? 1 : props.phase === 'ready' ? 3 : 2)
</script>

<template>
  <div class="setup-steps" :class="phase">
    <ol aria-label="首次接入" aria-live="polite">
      <li v-for="(text, i) in steps" :key="i" :class="{ passed: i < current }" :aria-current="i === current ? 'step' : undefined">
        <i aria-hidden="true"><Check v-if="i < current" /><template v-else>{{ i + 1 }}</template></i>
        {{ text }}
      </li>
    </ol>
    <button v-if="phase === 'ready'" class="link" @click="$emit('overview')">查看总览</button>
  </div>
</template>

<style scoped>
.setup-steps, ol, li, i {
  display: flex;
  align-items: center;
  justify-content: center;
}
.setup-steps {
  min-height: 34px;
  margin-bottom: 10px;
  gap: 16px;
  font-size: var(--caption);
  color: var(--muted);
}
ol { list-style: none; padding: 0; margin: 0; }
li { gap: 6px; }
li + li::before {
  content: '';
  width: clamp(20px, 4vw, 56px);
  height: 2px;
  border-radius: 2px;
  margin: 0 4px 0 10px;
  background: linear-gradient(var(--accent), var(--accent)) left / 0 100% no-repeat, var(--border);
  transition: background-size 220ms var(--ease-apple);
}
li[aria-current]::before, li.passed::before { background-size: 100% 100%; }
i {
  width: 21px;
  height: 21px;
  background: var(--well);
  border-radius: 50%;
  font-style: normal;
  font-weight: 600;
  transition: background-color 160ms ease;
}
i svg { width: 13px; stroke-width: 2.5; }
li[aria-current] { color: var(--text); font-weight: 600; }
li[aria-current] i { color: var(--white); background: var(--primary); }
.passed i { color: var(--success); background: var(--success-bg); }
:is(.stopped, .incomplete) li[aria-current] i { color: var(--amber); background: var(--warn); }
</style>
