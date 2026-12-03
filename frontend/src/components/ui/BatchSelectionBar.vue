<script lang="ts" setup>
import { CheckSquare, Trash2 } from 'lucide-vue-next'
import { formatBytes } from '../../utils/format'

const props = withDefaults(
  defineProps<{
    selectedCount: number
    selectedBytes?: number
    selectedLabel: string
    primaryLabel: string
    primaryTone?: 'accent' | 'danger'
    primaryDisabled?: boolean
    selectAllLabel?: string
    clearLabel: string
    busy?: boolean
  }>(),
  {
    selectedBytes: 0,
    primaryTone: 'danger',
    primaryDisabled: false,
    busy: false,
  }
)

const emit = defineEmits<{
  primary: []
  selectAll: []
  clear: []
}>()
</script>

<template>
  <Transition name="sk-banner">
    <div
      v-if="selectedCount > 0"
      class="shrink-0 rounded-lg border border-border bg-surface px-4 py-2.5 flex flex-wrap items-center justify-between gap-3"
    >
      <div class="flex flex-wrap items-center gap-2.5 text-xs">
        <span class="font-mono font-semibold tabular-nums text-zinc-100">
          {{ selectedCount }} {{ selectedLabel }}
        </span>
        <span
          v-if="selectedBytes > 0"
          class="font-mono tabular-nums text-accent-text"
        >
          ({{ formatBytes(selectedBytes) }})
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <button
          v-if="selectAllLabel"
          type="button"
          :disabled="busy"
          @click="emit('selectAll')"
          class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-canvas text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40 transition-colors"
        >
          <CheckSquare class="w-3.5 h-3.5" />
          <span>{{ selectAllLabel }}</span>
        </button>

        <button
          type="button"
          :disabled="busy"
          @click="emit('clear')"
          class="px-2.5 h-8 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          {{ clearLabel }}
        </button>

        <button
          type="button"
          :disabled="primaryDisabled || busy"
          @click="emit('primary')"
          class="inline-flex items-center gap-1.5 px-3.5 h-8 rounded-md text-ui font-semibold disabled:opacity-40 transition-colors"
          :class="
            primaryTone === 'accent'
              ? 'bg-accent-solid text-accent-fg hover:bg-accent-hover'
              : 'border border-red-500/45 bg-red-500/15 text-red-300 hover:bg-red-500/25'
          "
        >
          <Trash2 class="w-3.5 h-3.5" />
          <span>{{ primaryLabel }}</span>
        </button>
      </div>
    </div>
  </Transition>
</template>
