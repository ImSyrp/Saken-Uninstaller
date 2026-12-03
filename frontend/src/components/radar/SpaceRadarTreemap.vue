<script lang="ts" setup>
import { computed } from 'vue'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'

const TREEMAP_PALETTE = [
  'border-emerald-500/35 bg-emerald-500/15 hover:bg-emerald-500/25 text-emerald-700 dark:text-emerald-300',
  'border-sky-500/35 bg-sky-500/15 hover:bg-sky-500/25 text-sky-700 dark:text-sky-300',
  'border-amber-500/35 bg-amber-500/15 hover:bg-amber-500/25 text-amber-700 dark:text-amber-300',
  'border-violet-500/35 bg-violet-500/15 hover:bg-violet-500/25 text-violet-700 dark:text-violet-300',
  'border-rose-500/35 bg-rose-500/15 hover:bg-rose-500/25 text-rose-700 dark:text-rose-300',
]

const props = defineProps<{
  folders: system.HeavyFolderItem[]
  locale: Locale
  disabled?: boolean
}>()

const emit = defineEmits<{
  inspect: [folder: system.HeavyFolderItem]
  drillDown: [path: string]
}>()

const t = computed(() => getMessages(props.locale))

const treemapTiles = computed(() => {
  const list = props.folders.slice(0, 8)
  const total = list.reduce((sum, folder) => sum + (folder.sizeBytes || 0), 0)
  if (total <= 0) return []
  return list.map((folder, idx) => {
    const share = (folder.sizeBytes / total) * 100
    const flexGrow = Math.max(12, Math.round(share * 10))
    return {
      folder,
      sharePct: share < 1 ? '<1%' : `${Math.round(share)}%`,
      flexGrow,
      toneClass: TREEMAP_PALETTE[idx % TREEMAP_PALETTE.length],
    }
  })
})
</script>

<template>
  <div
    v-if="treemapTiles.length > 0"
    class="rounded-lg border border-border bg-surface p-3.5 flex flex-col gap-2.5"
  >
    <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
      <span class="font-medium text-zinc-200">{{ t.spaceRadar.treemapTitle }}</span>
      <span class="text-micro text-zinc-500">{{ t.spaceRadar.treemapHint }}</span>
    </div>
    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="tile in treemapTiles"
        :key="tile.folder.path"
        type="button"
        :disabled="disabled"
        :style="{ flexGrow: tile.flexGrow, flexBasis: '140px' }"
        :title="`${tile.folder.name} (${formatBytes(tile.folder.sizeBytes)})`"
        @mouseenter="emit('inspect', tile.folder)"
        @click="emit('drillDown', tile.folder.path)"
        class="min-w-[130px] rounded-md border px-3 py-2.5 text-left transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-wait flex flex-col justify-between gap-1"
        :class="tile.toneClass"
      >
        <div class="flex items-center justify-between gap-2 text-xs font-medium text-zinc-100">
          <span class="truncate">{{ tile.folder.name }}</span>
          <span class="font-mono text-micro opacity-80 shrink-0">{{ tile.sharePct }}</span>
        </div>
        <div class="font-mono text-xs font-semibold tabular-nums">
          {{ formatBytes(tile.folder.sizeBytes) }}
        </div>
      </button>
    </div>
  </div>
</template>
