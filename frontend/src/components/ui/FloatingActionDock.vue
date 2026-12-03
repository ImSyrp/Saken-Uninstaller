<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowUp, Check, Loader2, RefreshCw, Trash2 } from 'lucide-vue-next'
import { formatBytes } from '../../utils/format'

const props = withDefaults(
  defineProps<{
    sentinel: HTMLElement | null
    enabled?: boolean
    selectedCount: number
    selectedLabel: string
    selectedBytes?: number
    primaryLabel: string
    primaryTone?: 'accent' | 'danger'
    primaryDisabled?: boolean
    busy?: boolean
    secondaryLabel?: string
    clearLabel: string
    rescanLabel?: string
    backToTopLabel: string
    showRescan?: boolean
  }>(),
  {
    enabled: true,
    selectedBytes: 0,
    primaryTone: 'accent',
    primaryDisabled: false,
    busy: false,
    showRescan: true,
  }
)

const emit = defineEmits<{
  primary: []
  secondary: []
  clear: []
  rescan: []
}>()

const scrolledPast = ref(false)
let observer: IntersectionObserver | null = null

function disconnectObserver() {
  if (observer) {
    observer.disconnect()
    observer = null
  }
}

watch(
  () => [props.sentinel, props.enabled] as const,
  ([el, enabled]) => {
    disconnectObserver()
    scrolledPast.value = false
    if (!el || enabled === false || typeof IntersectionObserver === 'undefined') return

    const scrollRoot = el.closest('[data-kb-scroll-root]') ?? el.closest('main')
    observer = new IntersectionObserver(
      (entries) => {
        const entry = entries[0]
        if (!entry) return
        // v-show hides inactive views cleanly via height=0; only show dock when actively scrolled past.
        if (entry.boundingClientRect.height <= 0) {
          scrolledPast.value = false
          return
        }
        const rootTop = entry.rootBounds?.top ?? 0
        scrolledPast.value = !entry.isIntersecting && entry.boundingClientRect.bottom <= rootTop + 16
      },
      { root: scrollRoot, threshold: 0 }
    )
    observer.observe(el)
  },
  { immediate: true }
)

onBeforeUnmount(disconnectObserver)

const showDock = computed(() => props.enabled !== false && scrolledPast.value)

function scrollToTop() {
  const scrollRoot = props.sentinel?.closest('[data-kb-scroll-root]') ?? props.sentinel?.closest('main')
  if (scrollRoot) {
    scrollRoot.scrollTo({ top: 0, behavior: 'smooth' })
  }
}
</script>

<template>
  <Transition name="sk-dock">
    <div
      v-if="showDock"
      class="sticky bottom-3 z-30 pointer-events-none flex justify-center pt-1"
    >
      <div class="pointer-events-auto inline-flex flex-wrap items-center gap-2 max-w-full rounded-xl border border-borderStrong bg-surface/95 backdrop-blur-md shadow-2xl px-3 py-2 text-xs">
        <div class="flex items-center gap-2 px-1">
          <span
            class="w-4 h-4 rounded-full inline-flex items-center justify-center shrink-0"
            :class="selectedCount > 0 ? 'bg-accent/15 text-accent-text' : 'bg-canvas text-zinc-500'"
          >
            <Check v-if="selectedCount > 0" class="w-2.5 h-2.5" :stroke-width="3" />
            <span v-else class="w-1.5 h-1.5 rounded-full bg-zinc-500" />
          </span>
          <span class="font-mono font-semibold tabular-nums text-zinc-100">{{ selectedCount }}</span>
          <span class="text-zinc-400">{{ selectedLabel }}</span>
          <span
            v-if="selectedBytes > 0"
            class="font-mono font-semibold tabular-nums text-accent-text whitespace-nowrap"
          >
            · {{ formatBytes(selectedBytes) }}
          </span>
        </div>

        <div class="w-px h-5 bg-border shrink-0" />

        <div class="flex items-center gap-1.5">
          <button
            v-if="selectedCount === 0 && secondaryLabel"
            type="button"
            :disabled="busy"
            @click="emit('secondary')"
            class="px-2.5 h-8 rounded-md border border-border bg-canvas text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40 transition-colors"
          >
            {{ secondaryLabel }}
          </button>

          <button
            v-if="selectedCount > 0"
            type="button"
            :disabled="busy"
            @click="emit('clear')"
            class="px-2.5 h-8 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            {{ clearLabel }}
          </button>

          <button
            v-if="showRescan"
            type="button"
            :disabled="busy"
            :title="rescanLabel"
            :aria-label="rescanLabel"
            @click="emit('rescan')"
            class="w-8 h-8 rounded-md border border-border bg-canvas text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40 inline-flex items-center justify-center transition-colors shrink-0"
          >
            <RefreshCw class="w-3.5 h-3.5" />
          </button>

          <button
            type="button"
            :disabled="primaryDisabled || busy"
            @click="emit('primary')"
            class="inline-flex items-center gap-1.5 px-3.5 h-8 rounded-md font-semibold disabled:opacity-40 transition-colors whitespace-nowrap"
            :class="
              primaryTone === 'danger'
                ? 'border border-danger/40 bg-danger/15 text-danger-text hover:bg-danger/25'
                : 'bg-accent-solid text-accent-fg hover:bg-accent-hover'
            "
          >
            <Loader2 v-if="busy" class="w-3.5 h-3.5 animate-spin shrink-0" />
            <Trash2 v-else class="w-3.5 h-3.5 shrink-0" />
            <span>{{ primaryLabel }}</span>
          </button>

          <button
            type="button"
            :title="backToTopLabel"
            :aria-label="backToTopLabel"
            @click="scrollToTop"
            class="w-8 h-8 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover inline-flex items-center justify-center transition-colors shrink-0"
          >
            <ArrowUp class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>
