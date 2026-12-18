<script setup lang="ts">
import { computed, ref } from 'vue'
import { flexWeight, note, number, ratio, tokenParts, value, type Bucket } from './data'

const props = defineProps<{
  models: Bucket[]
}>()
const emit = defineEmits<{
  drillModel: [bucket: Bucket]
}>()

const modelPalette = ['var(--m-0)', 'var(--m-1)', 'var(--m-2)', 'var(--m-3)', 'var(--m-4)', 'var(--m-5)']
const sortedModels = computed(() =>
  [...props.models]
    .sort((a, b) => {
      const av = value(a)
      const bv = value(b)
      if (av == null && bv != null) return 1
      if (av != null && bv == null) return -1
      if (av != null && bv != null) {
        const diff = BigInt(bv) - BigInt(av)
        if (diff !== 0n) return diff > 0n ? 1 : -1
      }
      return Number(BigInt(b.event_count) - BigInt(a.event_count))
    })
    .map((bucket, i) => ({
      id: bucket.key ?? '~',
      name: bucket.key || '未知模型',
      color: modelPalette[Math.min(i, modelPalette.length - 1)],
      bucket,
    })),
)
const modelTotalSum = computed(() => {
  const known = sortedModels.value.reduce((sum, item) => sum + BigInt(value(item.bucket) ?? '0'), 0n)
  return known > 0n ? String(known) : null
})
const modelItems = computed(() => {
  const sum = modelTotalSum.value
  return sortedModels.value.map((item) => {
    const raw = value(item.bucket)
    const pct = sum && raw != null ? ratio(raw, sum) : null
    const display = tokenParts(raw)
    const tokText = display.unit ? `${display.value} ${display.unit}` : display.value
    return {
      ...item,
      hasBar: Boolean(raw && raw !== '0'),
      weight: flexWeight(raw, sum),
      display,
      tokensText: tokText,
      pctText: pct != null ? pct.toFixed(1) + '%' : '—',
      meterScale: pct != null ? pct / 100 : 0,
      barTitle: pct != null ? `${item.name} · ${pct.toFixed(1)}% · ${tokText}` : item.name,
      rowTitle: item.name + (raw != null ? ' · ' + number(raw) + ' Token' : ''),
      noteText: note(item.bucket),
    }
  })
})
const modelBarLabel = computed(() => {
  if (!modelTotalSum.value) return '暂无可计算占比的模型用量'
  return (
    '模型用量分布：' +
    modelItems.value
      .filter((item) => item.hasBar)
      .map((item) => item.name + ' ' + item.pctText)
      .join('，')
  )
})

const hoveredModel = ref<string>()
function onHoverOver(event: MouseEvent) {
  const target = (event.target as Element | null)?.closest<HTMLElement>('[data-model-id]')
  const id = target?.dataset.modelId
  if (id !== hoveredModel.value) hoveredModel.value = id
}
function onHoverLeave() {
  hoveredModel.value = undefined
}
</script>

<template>
  <section class="card model-dist" aria-label="模型用量分布">
    <div class="model-head">
      <h2>模型用量分布</h2>
      <span v-if="sortedModels.length" class="pill">{{ sortedModels.length }} 个模型</span>
    </div>
    <div v-if="!modelItems.length" class="blank">所选范围内没有模型记录</div>
    <template v-else>
      <div
        class="model-bar"
        role="img"
        :aria-label="modelBarLabel"
        @mouseover="onHoverOver"
        @mouseleave="onHoverLeave"
      >
        <template v-if="modelTotalSum">
          <i
            v-for="item in modelItems"
            :key="item.id"
            v-show="item.hasBar"
            :data-model-id="item.id"
            :class="{ dimmed: hoveredModel != null && hoveredModel !== item.id }"
            :style="{ flexGrow: item.weight, background: item.color }"
            :title="item.barTitle"
          ></i>
        </template>
      </div>
      <div class="model-list" @mouseover="onHoverOver" @mouseleave="onHoverLeave">
        <button
          v-for="item in modelItems"
          :key="item.id"
          v-memo="[item, hoveredModel === item.id]"
          type="button"
          class="model-row"
          :data-model-id="item.id"
          :class="{ active: hoveredModel === item.id }"
          :title="item.rowTitle"
          @click="emit('drillModel', item.bucket)"
        >
          <div class="model-row-top">
            <span class="model-name">
              <i :style="{ background: item.color }"></i>
              <span class="truncate">{{ item.name }}</span>
            </span>
            <span class="model-val">
              <b>{{ item.display.value }}</b
              ><span v-if="item.display.unit" class="num-unit">{{
                ' ' + item.display.unit
              }}</span>
              <em>{{ item.pctText }}</em>
            </span>
          </div>
          <div class="model-meter">
            <i
              :style="{
                transform: `scaleX(${item.meterScale})`,
                background: item.color,
              }"
            ></i>
          </div>
          <span v-if="item.noteText" class="quality">{{ item.noteText }}</span>
        </button>
      </div>
    </template>
  </section>
</template>

<style scoped>
.model-dist {
  display: flex;
  flex-direction: column;
  padding: 14px var(--inset) 13px;
  min-width: 0;
}
.model-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 20px;
}
.model-head h2 {
  font-size: 0.9375rem;
  font-weight: 650;
  color: var(--text);
  letter-spacing: 0.01em;
}
.model-head .pill {
  font-size: var(--caption);
  color: var(--muted);
  background: var(--well);
  border-radius: var(--pill);
  padding: 2px 9px;
}
.model-bar {
  display: flex;
  gap: 3px;
  height: 8px;
  margin: 12px 0 10px;
  background: var(--well);
  border-radius: var(--pill);
  overflow: hidden;
  flex: none;
}
.model-bar i {
  flex-basis: 0;
  min-width: 3px;
  border-radius: var(--pill);
  transition: flex-grow 240ms var(--ease-apple), opacity 110ms ease;
}
.model-bar i.dimmed {
  opacity: 0.3;
}
.model-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
  min-height: 0;
  max-height: clamp(128px, calc(36vh - 102px), 320px);
  overflow-y: auto;
  margin-inline: -6px;
  padding-inline: 6px;
}
.model-row {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 4px;
  height: auto;
  padding: 6px 8px;
  border: 0;
  border-radius: var(--radius);
  background: transparent;
  text-align: left;
  white-space: normal;
  transition: background-color 80ms ease;
}
.model-row:hover,
.model-row.active {
  background: var(--hover);
}
.model-row-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}
.model-name {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
  font-size: var(--body);
  font-weight: 550;
  color: var(--text);
}
.model-name i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex: none;
}
.model-val {
  display: inline-flex;
  align-items: baseline;
  gap: 4px;
  flex: none;
  font-size: var(--caption);
}
.model-val b {
  color: var(--text);
  font-weight: 650;
}
.model-val .num-unit {
  font-size: var(--caption);
  font-weight: 500;
  color: var(--tertiary);
  margin-right: 2px;
}
.model-val em {
  font-style: normal;
  color: var(--muted);
  min-width: 40px;
  text-align: right;
}
.model-meter {
  height: 4px;
  background: var(--track);
  border-radius: var(--pill);
  overflow: hidden;
}
.model-meter i {
  display: block;
  width: 100%;
  height: 100%;
  border-radius: inherit;
  transform-origin: left center;
  transition: transform 240ms var(--ease-apple);
}
.quality {
  display: block;
  font-size: var(--caption);
  color: var(--amber);
  font-weight: 400;
}
@media (max-height: 740px) {
  .model-dist {
    padding-block: 10px;
  }
  .model-bar {
    margin: 8px 0 6px;
  }
  .model-row {
    padding: 4px 6px;
    gap: 3px;
  }
}
</style>
