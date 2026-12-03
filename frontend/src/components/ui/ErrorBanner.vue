<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import { AlertTriangle, ChevronDown, ChevronUp, RotateCw, ShieldAlert, X } from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'
import { describeActionableError } from '../../utils/errors'

const props = withDefaults(
  defineProps<{
    message: string
    locale: Locale
    isElevated?: boolean
    canRetry?: boolean
    canElevate?: boolean
  }>(),
  {
    isElevated: false,
    canRetry: false,
    canElevate: false,
  }
)

const emit = defineEmits<{
  dismiss: []
  retry: []
  requireAdmin: [reason: string]
}>()

const t = computed(() => getMessages(props.locale))
const parsed = computed(() => describeActionableError(props.message, t.value.errors))
const detailsOpen = ref(false)

watch(
  () => props.message,
  () => {
    detailsOpen.value = false
  }
)

const showElevateBtn = computed(
  () => parsed.value.suggestElevate && props.canElevate && !props.isElevated
)
</script>

<template>
  <Transition name="sk-banner">
    <div
      v-if="message"
      role="alert"
      class="shrink-0 rounded-md border border-danger/35 bg-danger/10 px-4 py-2.5 text-danger-text flex flex-col gap-1.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0 flex-1">
          <AlertTriangle class="w-4 h-4 shrink-0" />
          <span class="text-xs font-medium truncate">{{ parsed.title }}</span>
          <span
            v-if="parsed.detail && parsed.detail !== parsed.title && !detailsOpen"
            class="hidden sm:inline text-micro font-mono opacity-80 truncate min-w-0 flex-1"
            :title="parsed.detail"
          >
            — {{ parsed.detail }}
          </span>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <button
            v-if="showElevateBtn"
            type="button"
            @click="emit('requireAdmin', parsed.title)"
            class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-amber-500/40 bg-amber-500/15 text-micro font-medium text-amber-300 hover:bg-amber-500/25 transition-colors"
          >
            <ShieldAlert class="w-3 h-3 shrink-0" />
            <span>{{ t.errors.elevateBtn }}</span>
          </button>

          <button
            v-if="canRetry"
            type="button"
            @click="emit('retry')"
            class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-danger/35 bg-surface/60 text-micro font-medium text-danger-text hover:bg-danger/15 transition-colors"
          >
            <RotateCw class="w-3 h-3 shrink-0" />
            <span>{{ t.errors.retryBtn }}</span>
          </button>

          <button
            v-if="parsed.detail"
            type="button"
            :aria-expanded="detailsOpen"
            @click="detailsOpen = !detailsOpen"
            class="inline-flex items-center gap-1 px-2 h-7 rounded-md text-micro text-danger-text/85 hover:text-danger-text hover:bg-danger/15 transition-colors"
          >
            <span>{{ detailsOpen ? t.errors.hideDetails : t.errors.showDetails }}</span>
            <ChevronUp v-if="detailsOpen" class="w-3 h-3" />
            <ChevronDown v-else class="w-3 h-3" />
          </button>

          <button
            type="button"
            :aria-label="t.app.windowControls.dismiss"
            @click="emit('dismiss')"
            class="p-1 rounded hover:bg-danger/20 shrink-0 transition-colors"
          >
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      <p
        v-if="detailsOpen && parsed.detail"
        class="text-micro font-mono opacity-90 break-all pl-6 leading-relaxed select-text"
      >
        {{ parsed.detail }}
      </p>
    </div>
  </Transition>
</template>
