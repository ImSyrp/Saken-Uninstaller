<script lang="ts" setup>
import { X } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    closeLabel?: string
    closeDisabled?: boolean
  }>(),
  {
    subtitle: '',
    closeLabel: 'Close',
    closeDisabled: false,
  }
)

const emit = defineEmits<{
  close: []
}>()
</script>

<template>
  <div class="px-5 py-4 border-b border-border flex flex-col gap-3 shrink-0">
    <div class="flex items-start justify-between gap-3">
      <div class="flex items-start gap-3 min-w-0 flex-1">
        <div
          v-if="$slots.icon"
          class="h-9 w-9 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 mt-0.5"
        >
          <slot name="icon" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-base font-semibold tracking-tight text-zinc-100 leading-snug">{{ title }}</h2>
            <slot name="title-extra" />
          </div>
          <p v-if="subtitle" class="text-xs text-zinc-400 leading-relaxed mt-0.5 break-words">
            {{ subtitle }}
          </p>
        </div>
      </div>

      <button
        type="button"
        :disabled="closeDisabled"
        :aria-label="closeLabel"
        @click="emit('close')"
        class="p-1.5 rounded-md border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors shrink-0"
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <slot name="bottom" />
  </div>
</template>
