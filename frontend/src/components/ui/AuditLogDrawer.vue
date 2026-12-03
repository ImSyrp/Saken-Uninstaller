<script lang="ts" setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  AppWindow,
  BellOff,
  Check,
  Copy,
  Cpu,
  FileCode2,
  Flame,
  Folder,
  KeyRound,
  Link2,
  Package,
  PackageX,
  Puzzle,
  Search,
  ShieldAlert,
  User,
} from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'

const props = withDefaults(
  defineProps<{
    items: system.HistoryRemovedItem[]
    truncatedCount?: number
    locale: Locale
  }>(),
  {
    truncatedCount: 0,
  }
)

const t = computed(() => getMessages(props.locale))
const filterQuery = ref('')
const copied = ref(false)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

onBeforeUnmount(() => {
  if (copiedTimer !== null) clearTimeout(copiedTimer)
})

const filteredItems = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  if (!q) return props.items
  return props.items.filter((item) =>
    `${item.path} ${item.label || ''} ${item.account || ''} ${item.kind}`.toLowerCase().includes(q)
  )
})

function kindLabel(kind: string): string {
  const map = t.value.activityModal.itemKinds as Record<string, string>
  return map[kind] || kind
}

function kindIcon(kind: string) {
  switch (kind) {
    case 'folder':
      return Folder
    case 'file':
      return FileCode2
    case 'shortcut':
      return Link2
    case 'registry':
    case 'registry_value':
      return KeyRound
    case 'firewall':
      return Flame
    case 'service':
      return Cpu
    case 'app':
      return AppWindow
    case 'package':
      return Package
    case 'extension':
      return Puzzle
    case 'notification':
      return BellOff
    case 'installer':
      return PackageX
    default:
      return ShieldAlert
  }
}

async function copyAllPaths() {
  const lines = filteredItems.value
    .map((item) => (item.label && item.label !== item.path ? `${item.path} (${item.label})` : item.path))
    .filter(Boolean)
    .join('\n')
  if (!lines) return

  let ok = false
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(lines)
      ok = true
    }
  } catch {
    ok = false
  }
  if (!ok) {
    const area = document.createElement('textarea')
    area.value = lines
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.appendChild(area)
    area.select()
    ok = document.execCommand('copy')
    document.body.removeChild(area)
  }
  if (ok) {
    copied.value = true
    if (copiedTimer !== null) clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      copied.value = false
    }, 1800)
  }
}
</script>

<template>
  <div @click.stop class="border-t border-border/70 bg-surface/80 px-4 py-2.5 flex flex-col gap-2 text-xs">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2 min-w-0 flex-1">
        <span class="font-mono text-micro tabular-nums text-zinc-400 shrink-0">
          {{ t.activityModal.detailsCount.replace('{count}', String(filteredItems.length)) }}
        </span>
        <div v-if="items.length > 8" class="relative flex-1 max-w-[240px]">
          <Search class="w-3 h-3 text-zinc-500 absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="filterQuery"
            type="text"
            :placeholder="t.activityModal.filterItemsPlaceholder"
            class="w-full h-6 pl-6 pr-2 rounded border border-border bg-canvas font-mono text-micro text-zinc-200 placeholder:text-zinc-500"
          />
        </div>
      </div>

      <button
        type="button"
        @click="copyAllPaths"
        class="inline-flex items-center gap-1 px-2 h-6 rounded border border-border bg-canvas text-micro font-mono text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-colors shrink-0"
      >
        <Check v-if="copied" class="w-3 h-3 text-accent-text" />
        <Copy v-else class="w-3 h-3 text-zinc-400" />
        <span>{{ copied ? t.activityModal.copiedBtn : t.activityModal.copyPathsBtn }}</span>
      </button>
    </div>

    <div class="sk-table-scroll max-h-52 overflow-y-auto space-y-1 pr-1">
      <div
        v-for="(item, idx) in filteredItems"
        :key="`${item.kind}-${item.path}-${idx}`"
        class="shrink-0 flex items-baseline justify-between gap-3 py-1 border-b border-border/40 last:border-b-0 font-mono text-micro"
      >
        <div class="flex items-baseline gap-2 min-w-0 flex-1">
          <span class="inline-flex items-center gap-1 px-1.5 py-0.2 rounded border border-border bg-canvas text-badge text-zinc-400 shrink-0">
            <component :is="kindIcon(item.kind)" class="w-2.5 h-2.5 shrink-0" />
            <span>{{ kindLabel(item.kind) }}</span>
          </span>
          <span class="text-zinc-200 break-all select-text min-w-0">{{ item.path }}</span>
          <span
            v-if="item.label && item.label.toLowerCase() !== item.path.toLowerCase()"
            class="text-zinc-500 shrink-0 max-w-[180px] truncate"
          >
            ({{ item.label }})
          </span>
          <span
            v-if="item.account"
            class="inline-flex items-center gap-1 px-1.5 py-0.2 rounded border border-accent/30 bg-accent/10 text-badge text-accent-text shrink-0"
          >
            <User class="w-2.5 h-2.5 shrink-0" />
            <span>{{ item.account }}</span>
          </span>
        </div>

        <span v-if="(item.sizeBytes || 0) > 0" class="text-zinc-400 tabular-nums shrink-0">
          {{ formatBytes(item.sizeBytes || 0) }}
        </span>
      </div>
    </div>

    <div v-if="(truncatedCount || 0) > 0" class="font-mono text-micro text-zinc-500">
      {{ t.activityModal.truncatedNotice.replace('{count}', String(truncatedCount)) }}
    </div>
  </div>
</template>
