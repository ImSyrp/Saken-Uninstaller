<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue'
import {
  AlertTriangle,
  Ban,
  CheckCircle2,
  Circle,
  Info,
  Loader2,
  ShieldCheck,
  Sparkles,
} from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import BaseModal from './BaseModal.vue'

export interface CleanupProgressRow {
  id: string
  name: string
  estimatedBytes: number
  status: 'pending' | 'cleaning' | 'done' | 'error' | 'cancelled'
  freedBytes: number
  removedCount: number
  skippedCount: number
  error?: string
}

const props = withDefaults(
  defineProps<{
    open: boolean
    locale: Locale
    running: boolean
    cancelling: boolean
    cancelled: boolean
    cancellable?: boolean
    titleRunning?: string
    titleDone?: string
    titleCancelled?: string
    subtitle?: string
    items: CleanupProgressRow[]
    completedCount: number
    totalCount: number
    freedBytes: number
    removedCount: number
    skippedCount: number
    backupPath?: string
    elapsedMs?: number
    etaSeconds?: number | null
    errors: string[]
  }>(),
  {
    cancellable: true,
    titleRunning: '',
    titleDone: '',
    titleCancelled: '',
    subtitle: '',
    backupPath: '',
    elapsedMs: 0,
    etaSeconds: null,
  }
)

const emit = defineEmits<{
  cancel: []
  close: []
}>()

const t = computed(() => getMessages(props.locale))

function formatDuration(totalSec: number): string {
  const sec = Math.max(0, Math.round(totalSec))
  if (sec < 60) return `${sec}s`
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${m}m ${String(s).padStart(2, '0')}s`
}

const timeHint = computed(() => {
  const p = t.value.cleanupProgress
  if (props.running) {
    if (props.etaSeconds !== null && props.etaSeconds !== undefined) {
      return p.etaRemaining.replace('{time}', formatDuration(props.etaSeconds))
    }
    return p.etaEstimating
  }
  if ((props.elapsedMs || 0) >= 500) {
    return `${p.elapsedLabel} ${formatDuration((props.elapsedMs || 0) / 1000)}`
  }
  return ''
})

const listFilter = ref<'all' | 'issues'>('all')
const rowRefs = new Map<string, HTMLElement>()

function setRowRef(id: string, el: HTMLElement | null) {
  if (el) {
    rowRefs.set(id, el)
  } else {
    rowRefs.delete(id)
  }
}

const activeItem = computed(() => props.items.find((item) => item.status === 'cleaning') || null)

const issueItems = computed(() =>
  props.items.filter(
    (item) => item.status === 'error' || item.status === 'cancelled' || item.skippedCount > 0
  )
)

const showFilterBar = computed(
  () => !props.running && props.items.length > 8 && issueItems.value.length > 0
)

const visibleItems = computed(() =>
  showFilterBar.value && listFilter.value === 'issues' ? issueItems.value : props.items
)

watch(
  () => [props.open, props.running] as const,
  ([isOpen, isRunning]) => {
    if (isOpen || isRunning) {
      listFilter.value = 'all'
    }
    if (!isOpen) {
      rowRefs.clear()
    }
  }
)

watch(
  () => activeItem.value?.id,
  async (activeId) => {
    if (!activeId || !props.open) return
    await nextTick()
    rowRefs.get(activeId)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }
)

const progressPct = computed(() => {
  if (props.totalCount <= 0) return 0
  return Math.min(100, Math.round((props.completedCount / props.totalCount) * 100))
})

const headerTitle = computed(() => {
  const p = t.value.cleanupProgress
  if (props.running) return props.titleRunning || p.titleRunning
  if (props.cancelled) return props.titleCancelled || p.titleCancelled
  return props.titleDone || p.titleDone
})

const statusLabel = computed(() => {
  const p = t.value.cleanupProgress
  if (props.running) {
    if (props.cancelling) return p.stoppingStatus
    return activeItem.value
      ? p.cleaningItem.replace('{name}', activeItem.value.name)
      : p.preparingStatus
  }
  if (props.cancelled) return p.cancelledStatus
  return p.doneStatus
})

function handleCloseAttempt() {
  if (props.running) return
  emit('close')
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="lg"
    panel-class="max-h-[85vh] overflow-hidden"
    :close-on-escape="!running"
    :close-on-backdrop="false"
    @close="handleCloseAttempt"
  >
    <!-- Header -->
    <div class="shrink-0 flex items-start justify-between gap-3">
      <div class="flex items-start gap-3 min-w-0">
        <div
          class="h-9 w-9 rounded-md border flex items-center justify-center shrink-0"
          :class="
            cancelled
              ? 'border-amber-500/40 bg-amber-500/10 text-amber-400'
              : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-400'
          "
        >
          <Loader2 v-if="running" class="w-4 h-4 animate-spin" />
          <AlertTriangle v-else-if="cancelled" class="w-4 h-4" />
          <CheckCircle2 v-else class="w-4 h-4" />
        </div>

        <div class="min-w-0 flex-1">
          <h3 class="text-sm font-semibold text-zinc-100">{{ headerTitle }}</h3>
          <p v-if="subtitle" class="text-xs text-zinc-400 leading-relaxed mt-0.5 break-words">
            {{ subtitle }}
          </p>
        </div>
      </div>

      <span
        v-if="!running"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-micro font-mono shrink-0"
        :class="
          cancelled
            ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
            : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
        "
      >
        <Sparkles class="w-3 h-3" />
        <span>{{ cancelled ? t.cleanupProgress.cancelledBadge : t.cleanupProgress.doneBadge }}</span>
      </span>
    </div>

    <!-- Hero Counters -->
    <div class="shrink-0 grid grid-cols-2 gap-3">
      <div class="rounded-lg border border-border bg-canvas p-3.5">
        <div class="text-micro font-mono uppercase tracking-wider text-zinc-500">
          {{ t.cleanupProgress.freedLabel }}
        </div>
        <div class="font-mono text-2xl font-semibold tabular-nums text-emerald-400 mt-1">
          {{ formatBytes(freedBytes) }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-canvas p-3.5">
        <div class="text-micro font-mono uppercase tracking-wider text-zinc-500">
          {{ t.cleanupProgress.removedLabel }}
        </div>
        <div class="flex items-baseline gap-2 mt-1">
          <span class="font-mono text-2xl font-semibold tabular-nums text-zinc-100">
            {{ removedCount.toLocaleString() }}
          </span>
          <span
            v-if="skippedCount > 0"
            class="font-mono text-micro tabular-nums text-zinc-400"
          >
            · {{ skippedCount.toLocaleString() }} {{ t.cleanupProgress.skippedShort }}
          </span>
        </div>
      </div>
    </div>

    <!-- Overall Progress Bar -->
    <div class="shrink-0 flex flex-col gap-1.5">
      <div class="flex items-center justify-between gap-2 text-xs">
        <span class="text-zinc-300 truncate">{{ statusLabel }}</span>
        <span class="font-mono text-micro tabular-nums text-zinc-400 shrink-0">
          {{ completedCount }}/{{ totalCount }} · {{ progressPct }}%<template v-if="timeHint"> · {{ timeHint }}</template>
        </span>
      </div>
      <div class="h-2 rounded-full bg-canvas border border-border overflow-hidden">
        <div
          class="h-full transition-all duration-300"
          :class="cancelled ? 'bg-amber-400' : 'bg-emerald-500'"
          :style="{ width: `${running ? Math.max(4, progressPct) : 100}%` }"
        />
      </div>
    </div>

    <!-- Optional Filter Bar for Long Runs -->
    <div
      v-if="showFilterBar"
      class="shrink-0 flex items-center justify-between gap-2 text-micro"
    >
      <div class="inline-flex items-center p-0.5 rounded-md border border-border bg-canvas gap-0.5">
        <button
          type="button"
          @click="listFilter = 'all'"
          class="px-2.5 py-1 rounded transition-colors font-medium"
          :class="
            listFilter === 'all'
              ? 'bg-zinc-100 text-zinc-950 font-semibold'
              : 'text-zinc-400 hover:text-zinc-200'
          "
        >
          {{ t.cleanupProgress.filterAll }} ({{ items.length }})
        </button>
        <button
          type="button"
          @click="listFilter = 'issues'"
          class="px-2.5 py-1 rounded transition-colors font-medium"
          :class="
            listFilter === 'issues'
              ? 'bg-zinc-100 text-zinc-950 font-semibold'
              : 'text-zinc-400 hover:text-zinc-200'
          "
        >
          {{ t.cleanupProgress.filterIssues }} ({{ issueItems.length }})
        </button>
      </div>
    </div>

    <!-- Per-Item Checklist -->
    <div class="min-h-0 flex-1 max-h-56 overflow-y-auto overscroll-contain divide-y divide-border rounded-lg border border-border bg-canvas">
      <div
        v-for="item in visibleItems"
        :key="item.id"
        :ref="(el) => setRowRef(item.id, el as HTMLElement | null)"
        class="px-3.5 py-2.5 flex items-center justify-between gap-3 text-xs"
      >
        <div class="flex items-center gap-2.5 min-w-0 flex-1">
          <Loader2
            v-if="item.status === 'cleaning'"
            class="w-3.5 h-3.5 text-emerald-400 animate-spin shrink-0"
          />
          <CheckCircle2
            v-else-if="item.status === 'done'"
            class="w-3.5 h-3.5 text-emerald-400 shrink-0"
          />
          <AlertTriangle
            v-else-if="item.status === 'error'"
            class="w-3.5 h-3.5 text-amber-400 shrink-0"
          />
          <Ban
            v-else-if="item.status === 'cancelled'"
            class="w-3.5 h-3.5 text-zinc-500 shrink-0"
          />
          <Circle
            v-else
            class="w-3.5 h-3.5 text-zinc-500/60 shrink-0"
          />

          <span
            class="truncate"
            :class="item.status === 'cleaning' ? 'text-zinc-100 font-medium' : 'text-zinc-300'"
          >
            {{ item.name }}
          </span>
        </div>

        <div class="flex items-center gap-2 shrink-0 font-mono text-micro tabular-nums">
          <span v-if="item.status === 'pending'" class="text-zinc-500">
            {{ item.estimatedBytes > 0 ? `~${formatBytes(item.estimatedBytes)}` : t.cleanupProgress.queuedTag }}
          </span>
          <span v-else-if="item.status === 'cleaning'" class="text-emerald-400">
            {{ item.freedBytes > 0 ? formatBytes(item.freedBytes) : t.cleanupProgress.workingTag }}
          </span>
          <span v-else-if="item.status === 'cancelled'" class="text-zinc-500">
            {{ t.cleanupProgress.cancelledBadge }}
          </span>
          <template v-else>
            <span v-if="item.skippedCount > 0" class="text-zinc-400">
              {{ item.skippedCount }} {{ t.cleanupProgress.skippedShort }}
            </span>
            <span class="text-emerald-400 font-medium">
              {{ item.freedBytes > 0 ? formatBytes(item.freedBytes) : `${item.removedCount} ✓` }}
            </span>
          </template>
        </div>
      </div>
    </div>

    <!-- Registry Backup Confirmation -->
    <div
      v-if="!running && backupPath"
      class="shrink-0 px-3 py-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-xs text-emerald-300 flex items-center gap-2 min-w-0"
    >
      <ShieldCheck class="w-4 h-4 shrink-0" />
      <span class="truncate font-mono text-micro">{{ t.cleanupProgress.backupSaved }}: {{ backupPath }}</span>
    </div>

    <!-- Calm Note for Skipped In-Use Files -->
    <div
      v-if="!running && skippedCount > 0"
      class="shrink-0 px-3 py-2.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 flex items-start gap-2"
    >
      <Info class="w-4 h-4 text-zinc-400 shrink-0 mt-0.5" />
      <p class="leading-relaxed">
        {{ t.cleanupProgress.skippedNotice.replace('{count}', String(skippedCount)) }}
      </p>
    </div>

    <!-- Non-fatal Errors -->
    <div
      v-if="!running && errors.length > 0"
      class="shrink-0 max-h-24 overflow-y-auto px-3 py-2 rounded-md border border-amber-500/30 bg-amber-500/10 text-micro font-mono text-amber-300 flex flex-col gap-1"
    >
      <div v-for="(err, idx) in errors" :key="idx">{{ err }}</div>
    </div>

    <!-- Footer -->
    <div class="shrink-0 flex items-center justify-between gap-3 pt-1">
      <span class="text-micro text-zinc-500">
        {{ running ? t.cleanupProgress.lockedSafeHint : '' }}
      </span>

      <button
        v-if="running && cancellable"
        type="button"
        :disabled="cancelling"
        @click="emit('cancel')"
        class="px-3.5 py-1.5 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
      >
        {{ cancelling ? t.cleanupProgress.cancellingBtn : t.cleanupProgress.cancelBtn }}
      </button>

      <button
        v-else-if="!running"
        type="button"
        autofocus
        @click="emit('close')"
        class="px-4 py-1.5 rounded-md bg-emerald-500 hover:bg-emerald-400 text-zinc-950 text-xs font-semibold transition-colors"
      >
        {{ t.cleanupProgress.doneBtn }}
      </button>
    </div>
  </BaseModal>
</template>
