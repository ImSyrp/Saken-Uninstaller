<script lang="ts" setup>
import { onBeforeUnmount, ref, watch } from 'vue'
import { CheckCircle2, X } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    message: string
    duration?: number
    closeLabel?: string
  }>(),
  {
    duration: 3800,
    closeLabel: 'Dismiss',
  }
)

const emit = defineEmits<{
  dismiss: []
}>()

const visible = ref(false)
let dismissTimer: ReturnType<typeof setTimeout> | null = null

function clearTimer() {
  if (dismissTimer) {
    clearTimeout(dismissTimer)
    dismissTimer = null
  }
}

function startTimer() {
  clearTimer()
  if (!props.message || props.duration <= 0) return
  dismissTimer = setTimeout(() => {
    visible.value = false
    dismissTimer = null
    emit('dismiss')
  }, props.duration)
}

function dismissNow() {
  clearTimer()
  visible.value = false
  emit('dismiss')
}

watch(
  () => props.message,
  (val) => {
    if (val && val.trim().length > 0) {
      visible.value = true
      startTimer()
    } else {
      visible.value = false
      clearTimer()
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  clearTimer()
})
</script>

<template>
  <Transition name="sk-toast">
    <div
      v-if="visible && message"
      role="status"
      aria-live="polite"
      @mouseenter="clearTimer"
      @mouseleave="startTimer"
      class="fixed bottom-12 right-6 z-50 pl-3.5 pr-2 py-2 rounded-lg border border-emerald-500/40 bg-surface/95 backdrop-blur-md shadow-2xl text-xs text-emerald-300 flex items-center gap-2 max-w-md pointer-events-auto"
    >
      <CheckCircle2 class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
      <span class="min-w-0 truncate">{{ message }}</span>
      <button
        type="button"
        :aria-label="closeLabel"
        @click="dismissNow"
        class="p-1 rounded text-emerald-400/70 hover:text-emerald-200 hover:bg-emerald-500/15 transition-colors shrink-0"
      >
        <X class="w-3 h-3" />
      </button>
    </div>
  </Transition>
</template>
