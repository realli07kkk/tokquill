<script setup lang="ts">
import { computed } from 'vue'
import { describeComparison, type OverviewComparison } from './comparison'

const props = defineProps<{
  comparison: OverviewComparison
}>()

const desc = computed(() => describeComparison(props.comparison))
</script>

<template>
  <div class="comparison" role="group" aria-label="用量对比" :title="desc.title">
    <span v-if="desc.cutoff" class="cmp-chip cmp-cutoff">{{ desc.cutoff }}</span>
    <span
      v-if="comparison.plan.kind === 'days' && comparison.plan.excludedToday"
      class="cmp-chip cmp-scope"
      >不含今日</span
    >
    <span
      v-if="comparison.period"
      class="cmp-chip cmp-period"
      :class="comparison.period.direction"
      :title="desc.periodTitle ?? undefined"
      :aria-label="desc.periodTitle ?? undefined"
    >
      <span class="cmp-label">{{ desc.periodLabel }}</span>
      <b class="cmp-value">{{ comparison.period.percentText }}</b>
    </span>
    <span
      v-if="comparison.yoy"
      class="cmp-chip cmp-yoy"
      :class="comparison.yoy.direction"
      :title="desc.yoyTitle ?? undefined"
      :aria-label="desc.yoyTitle ?? undefined"
    >
      <span class="cmp-label">同比</span>
      <b class="cmp-value">{{ comparison.yoy.percentText }}</b>
    </span>
  </div>
</template>

<style scoped>
.comparison {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
  min-width: 0;
}
.cmp-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 9px;
  border-radius: var(--pill);
  background: var(--cmp-flat-bg);
  color: var(--cmp-flat);
  font-size: var(--caption);
  font-weight: 500;
  line-height: 1;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.cmp-cutoff,
.cmp-scope {
  background: var(--well);
  color: var(--muted);
  font-weight: 500;
}
.cmp-period.up,
.cmp-yoy.up {
  background: var(--cmp-up-bg);
  color: var(--cmp-up);
}
.cmp-period.down,
.cmp-yoy.down {
  background: var(--cmp-down-bg);
  color: var(--cmp-down);
}
.cmp-label {
  color: inherit;
  font-weight: 500;
}
.cmp-value {
  color: inherit;
  font-weight: 650;
  letter-spacing: -0.01em;
}
@media (max-height: 740px) {
  .cmp-chip {
    height: 20px;
    padding: 0 7px;
  }
  .comparison {
    gap: 4px;
  }
}
</style>
