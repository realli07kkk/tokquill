import { onDeactivated, onUnmounted, shallowRef } from 'vue'
import { copyText } from './detail'

type Trigger = 'total' | 'report' | 'path' | number

// 只保留触发位置和固定提示。换页、关闭或再次复制时，忽略旧操作的异步结果。
export function useCopyFeedback() {
  const feedback = shallowRef<{ key: Trigger; ok: boolean; message: string }>()
  let generation = 0
  let timer = 0

  function resetCopy() {
    generation++
    clearTimeout(timer)
    feedback.value = undefined
  }

  async function copy(key: Trigger, text: string | null | undefined) {
    if (!text) return
    resetCopy()
    const current = generation
    const ok = await copyText(text)
    if (current !== generation) return
    const success = key === 'total' ? '已复制精确值' : key === 'report' ? '已复制统计' : '已复制完整路径'
    feedback.value = { key, ok, message: ok ? success : '复制失败，请手动选择文本' }
    timer = window.setTimeout(resetCopy, ok ? 1800 : 3200)
  }

  onDeactivated(resetCopy)
  onUnmounted(resetCopy)
  return { copy, feedback, resetCopy }
}
