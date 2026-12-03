<script lang="ts" setup>
import { computed } from 'vue'
import { HardDrive } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { formatBytes } from '../../utils/format'

const props = withDefaults(
  defineProps<{
    drive: system.DriveVolumeInfo
    selected?: boolean
    disabled?: boolean
    projectedAddBytes?: number
    freeLabel?: string
    sourceBadge?: string
    recommendedBadge?: string
    unsupportedBadge?: string
  }>(),
  {
    selected: false,
    disabled: false,
    projectedAddBytes: 0,
    freeLabel: 'Free',
    sourceBadge: '',
    recommendedBadge: '',
    unsupportedBadge: '',
  }
)

const emit = defineEmits<{
  select: [drive: system.DriveVolumeInfo]
}>()

const usedBytes = computed(() => Math.max(0, (props.drive.totalBytes || 0) - (props.drive.freeBytes || 0)))

const baseUsedPct = computed(() => {
  if (!props.drive.totalBytes) return 0
  return Math.min(100, Math.round((usedBytes.value / props.drive.totalBytes) * 100))
})

const projectedAddPct = computed(() => {
  if (!props.drive.totalBytes || !props.projectedAddBytes) return 0
  const maxRem = Math.max(0, 100 - baseUsedPct.value)
  return Math.min(maxRem, Math.round((props.projectedAddBytes / props.drive.totalBytes) * 100))
})

const hasEnoughSpace = computed(() => (props.drive.freeBytes || 0) >= (props.projectedAddBytes || 0))
</script>

<template>
  <button
    type="button"
    :disabled="disabled || !drive.supportsJunction"
    @click="emit('select', drive)"
    class="text-left rounded-lg border p-3 transition-colors flex flex-col gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
    :class="
      selected
        ? 'border-accent/60 bg-accent/10'
        : 'border-border bg-canvas hover:bg-surfaceHover hover:border-borderStrong'
    "
  >
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-1.5 min-w-0">
        <HardDrive class="w-4 h-4 shrink-0" :class="selected ? 'text-accent-text' : 'text-zinc-400'" />
        <span class="text-xs font-semibold text-zinc-100">{{ drive.letter }}</span>
        <span class="text-micro text-zinc-400 truncate">{{ drive.label || drive.driveType }}</span>
      </div>
      <div class="flex items-center gap-1 shrink-0">
        <span
          class="font-mono text-badge px-1.5 py-0.5 rounded border"
          :class="
            drive.supportsJunction
              ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
              : 'border-danger/30 bg-danger/10 text-danger-text'
          "
        >
          {{ drive.fileSystem || '?' }}
        </span>
      </div>
    </div>

    <div class="h-1.5 w-full rounded-full bg-surfaceHover overflow-hidden flex">
      <div class="h-full bg-zinc-400/75 transition-[width]" :style="{ width: `${baseUsedPct}%` }" />
      <div
        v-if="projectedAddPct > 0"
        class="h-full transition-[width]"
        :class="hasEnoughSpace ? 'bg-accent' : 'bg-danger'"
        :style="{ width: `${projectedAddPct}%` }"
      />
    </div>

    <div class="flex items-center justify-between gap-2 text-micro font-mono tabular-nums">
      <span :class="hasEnoughSpace ? 'text-zinc-300' : 'text-danger-text'">
        {{ formatBytes(drive.freeBytes) }} {{ freeLabel }}
      </span>
      <span class="text-zinc-500">{{ formatBytes(drive.totalBytes) }}</span>
    </div>

    <div v-if="sourceBadge || recommendedBadge || (!drive.supportsJunction && unsupportedBadge)" class="flex flex-wrap gap-1">
      <span
        v-if="sourceBadge"
        class="text-badge px-1.5 py-0.5 rounded border border-borderStrong bg-surface text-zinc-300"
      >
        {{ sourceBadge }}
      </span>
      <span
        v-if="recommendedBadge"
        class="text-badge px-1.5 py-0.5 rounded border border-accent/40 bg-accent/15 text-accent-text"
      >
        {{ recommendedBadge }}
      </span>
      <span
        v-if="!drive.supportsJunction && unsupportedBadge"
        class="text-badge px-1.5 py-0.5 rounded border border-danger/35 bg-danger/10 text-danger-text"
      >
        {{ unsupportedBadge }}
      </span>
    </div>
  </button>
</template>
