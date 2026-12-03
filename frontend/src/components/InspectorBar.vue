<script lang="ts" setup>
import { computed, ref } from 'vue'
import {
  AlertTriangle,
  CheckCircle2,
  CheckSquare,
  ChevronDown,
  ChevronUp,
  FolderSearch,
  Info,
  ShieldAlert,
  X,
  Zap,
} from 'lucide-vue-next'
import { getMessages, type Locale } from '../i18n'
import { formatBytes } from '../utils/format'

export interface InspectorInfo {
  title: string
  badge?: string
  tone?: 'safe' | 'review' | 'danger' | 'neutral'
  summary: string
  impact?: string
  detail?: string
}

export interface BatchBarState {
  count: number
  totalBytes: number
  quietCount: number
  orphanedCount?: number
  busy: boolean
}

const props = defineProps<{
  info: InspectorInfo
  locale: Locale
  totalIndexedBytes?: number
  batch?: BatchBarState | null
}>()

const emit = defineEmits<{
  batchQuiet: []
  batchScanLeftovers: []
  clearSelection: []
}>()

const t = computed(() => getMessages(props.locale))
const collapsed = ref(true)
const inBatchMode = computed(() => Boolean(props.batch && props.batch.count > 0))

function toneIcon(tone?: InspectorInfo['tone']) {
  switch (tone) {
    case 'safe':
      return CheckCircle2
    case 'review':
      return AlertTriangle
    case 'danger':
      return ShieldAlert
    default:
      return Info
  }
}

function toneIconClass(tone?: InspectorInfo['tone']): string {
  switch (tone) {
    case 'safe':
      return 'text-emerald-400'
    case 'review':
      return 'text-amber-400'
    case 'danger':
      return 'text-red-400'
    default:
      return 'text-zinc-400'
  }
}

function toneBadgeClass(tone?: InspectorInfo['tone']): string {
  switch (tone) {
    case 'safe':
      return 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
    case 'review':
      return 'border-amber-500/30 bg-amber-500/10 text-amber-300'
    case 'danger':
      return 'border-red-500/30 bg-red-500/10 text-red-300'
    default:
      return 'border-border bg-canvas text-zinc-400'
  }
}
</script>

<template>
  <footer
    class="shrink-0 z-30 border-t px-6 transition-colors"
    :class="
      inBatchMode
        ? 'border-emerald-500/40 bg-emerald-500/[0.07] py-1.5'
        : collapsed
          ? 'border-border bg-surface py-1.5'
          : 'border-border bg-surface py-2.5'
    "
  >
    <!-- Dynamic Batch Action Bar when checkboxes are selected -->
    <div v-if="batch && batch.count > 0" class="w-full flex items-center justify-between gap-3">
      <div class="flex items-center gap-2 min-w-0">
        <CheckSquare class="w-4 h-4 text-emerald-400 shrink-0" />
        <span class="text-xs font-semibold text-zinc-100 whitespace-nowrap">
          {{ batch.count }} {{ t.uninstaller.actions.selectedCount }}
        </span>
        <span
          v-if="batch.totalBytes > 0"
          class="font-mono text-xs tabular-nums text-emerald-400 whitespace-nowrap"
        >
          ({{ formatBytes(batch.totalBytes) }})
        </span>
      </div>

      <div class="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          :disabled="batch.quietCount === 0 || batch.busy"
          @click="emit('batchQuiet')"
          class="inline-flex items-center gap-1.5 px-3 h-7 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40 transition-colors"
        >
          <Zap class="w-3.5 h-3.5 shrink-0" />
          <span>{{ t.uninstaller.actions.batchQuiet }} ({{ batch.quietCount }})</span>
        </button>

        <button
          v-if="(batch.orphanedCount || 0) > 0"
          type="button"
          :disabled="batch.busy"
          @click="emit('batchScanLeftovers')"
          class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-md border border-amber-500/40 bg-amber-500/15 text-xs font-medium text-amber-300 hover:bg-amber-500/25 disabled:opacity-40 transition-colors"
        >
          <FolderSearch class="w-3.5 h-3.5 shrink-0" />
          <span>{{ t.uninstaller.actions.forceClean }} ({{ batch.orphanedCount }})</span>
        </button>

        <button
          type="button"
          :disabled="batch.busy"
          @click="emit('clearSelection')"
          class="inline-flex items-center gap-1 px-2 h-7 rounded-md text-xs text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          <X class="w-3.5 h-3.5 shrink-0" />
          <span>{{ t.uninstaller.actions.clearSelection }}</span>
        </button>
      </div>
    </div>

    <!-- Normal Status Bar + Live Global Metrics -->
    <div v-else class="w-full flex items-start justify-between gap-4">
      <div class="flex items-center gap-2.5 min-w-0 flex-1" :class="{ '!items-start': !collapsed }">
        <component
          :is="toneIcon(info.tone)"
          class="w-3.5 h-3.5 shrink-0"
          :class="[toneIconClass(info.tone), { 'mt-0.5': !collapsed }]"
        />

        <div class="min-w-0 flex-1" aria-live="polite" aria-atomic="true">
          <div class="flex items-center gap-2 min-w-0">
            <span class="text-xs font-medium text-zinc-100 shrink-0 truncate max-w-[45vw]">{{ info.title }}</span>
            <span
              v-if="info.badge && !collapsed"
              class="text-badge px-2 py-0.2 rounded-full border shrink-0"
              :class="toneBadgeClass(info.tone)"
            >
              {{ info.badge }}
            </span>
            <span v-if="collapsed" class="text-xs text-zinc-500 truncate">
              — {{ info.summary }}
            </span>
          </div>

          <template v-if="!collapsed">
            <p class="text-xs text-zinc-300 mt-0.5 leading-snug">{{ info.summary }}</p>
            <p v-if="info.impact" class="text-micro text-zinc-400 mt-0.5 leading-snug">
              <span class="font-semibold text-zinc-200">{{ t.inspector.impactLabel }}</span>
              {{ info.impact }}
            </p>
            <div v-if="info.detail" class="font-mono text-badge text-zinc-500 truncate mt-0.5">
              {{ info.detail }}
            </div>
          </template>
        </div>
      </div>

      <div class="flex items-center gap-3 shrink-0">
        <span
          v-if="(totalIndexedBytes ?? 0) > 0"
          class="hidden sm:inline font-mono text-micro tabular-nums text-zinc-400"
        >
          {{ t.inspector.status.totalIndexed }}:
          <span class="text-zinc-200">{{ formatBytes(totalIndexedBytes ?? 0) }}</span>
        </span>

        <button
          type="button"
          :title="collapsed ? t.inspector.expand : t.inspector.collapse"
          :aria-expanded="!collapsed"
          @click="collapsed = !collapsed"
          class="inline-flex items-center gap-1 px-2 py-0.5 rounded text-micro text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover shrink-0"
        >
          <span>{{ collapsed ? t.inspector.details : t.inspector.hide }}</span>
          <ChevronUp v-if="collapsed" class="w-3.5 h-3.5" />
          <ChevronDown v-else class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  </footer>
</template>
