<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Cpu,
  FileCode2,
  Flame,
  Folder,
  KeyRound,
  Link2,
  Loader2,
  ShieldAlert,
  Trash2,
  User,
  X,
} from 'lucide-vue-next'
import { InspectLeftoverItem, RemoveLeftovers } from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { isInteractiveEventTarget } from '../utils/dom'
import BaseModal from './ui/BaseModal.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import { getMessages, type Locale } from '../i18n'
import { localizeReason } from '../i18n/catalog'
import { formatBytes } from '../utils/format'

type LeftoverFilterTab = 'all' | 'folders' | 'registry' | 'system'

const props = defineProps<{
  open: boolean
  subject: string
  items: system.LeftoverItem[]
  locale: Locale
  checkAllByDefault: boolean
  defaultBackup: boolean
  deleteToBin?: boolean
  isElevated: boolean
}>()

const emit = defineEmits<{
  close: []
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  requireAdmin: [reason: string]
}>()

const t = computed(() => getMessages(props.locale))
const selectedIds = ref<Set<string>>(new Set())
const filterTab = ref<LeftoverFilterTab>('all')
const expandedId = ref<string | null>(null)
const detailCache = ref<Record<string, system.LeftoverDetailEntry[]>>({})
const detailLoadingId = ref<string | null>(null)
const detailErrorMap = ref<Record<string, string>>({})
const progress = useCleanupProgress('leftovers', (active) => emit('busyChange', active))
const isDeleting = computed(() => progress.running.value)
const completedCleanResult = ref<system.CleanResult | null>(null)
const confirmSkipOpen = ref(false)
const confirmDeleteOpen = ref(false)
const errorMsg = ref('')
const createBackup = ref(true)

watch(
  () => [props.open, props.items, props.checkAllByDefault, props.defaultBackup] as const,
  ([isOpen, list, checkAll, backupDefault]) => {
    if (!isOpen) return
    errorMsg.value = ''
    confirmSkipOpen.value = false
    confirmDeleteOpen.value = false
    completedCleanResult.value = null
    filterTab.value = 'all'
    expandedId.value = null
    detailLoadingId.value = null
    detailErrorMap.value = {}
    const seededDetails: Record<string, system.LeftoverDetailEntry[]> = {}
    const defaults = new Set<string>()
    for (const item of list) {
      if (checkAll || item.risk === 'safe') {
        defaults.add(item.id)
      }
      if (item.details && item.details.length > 0) {
        seededDetails[item.id] = item.details
      }
    }
    detailCache.value = seededDetails
    createBackup.value = backupDefault
    selectedIds.value = defaults
  },
  { immediate: true }
)

function itemGroup(kind: string): Exclude<LeftoverFilterTab, 'all'> {
  switch (kind) {
    case 'folder':
    case 'file':
    case 'shortcut':
      return 'folders'
    case 'registry':
    case 'registry_value':
      return 'registry'
    default:
      return 'system'
  }
}

const filterCounts = computed(() => {
  let folders = 0
  let registry = 0
  let systemCount = 0
  for (const item of props.items) {
    const grp = itemGroup(item.kind)
    if (grp === 'folders') folders++
    else if (grp === 'registry') registry++
    else systemCount++
  }
  return {
    all: props.items.length,
    folders,
    registry,
    system: systemCount,
  }
})

const filteredItems = computed(() => {
  if (filterTab.value === 'all') return props.items
  return props.items.filter((item) => itemGroup(item.kind) === filterTab.value)
})

const selectedItems = computed(() =>
  props.items.filter((item) => selectedIds.value.has(item.id))
)

const selectedBytes = computed(() =>
  selectedItems.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

const hasRegistrySelected = computed(() =>
  selectedItems.value.some(
    (item) =>
      item.kind === 'registry' ||
      item.kind === 'registry_value' ||
      item.kind === 'firewall' ||
      item.kind === 'service'
  )
)

function toggleItem(id: string) {
  const next = new Set(selectedIds.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  selectedIds.value = next
}

async function toggleInspectItem(item: system.LeftoverItem) {
  if (expandedId.value === item.id) {
    expandedId.value = null
    return
  }
  expandedId.value = item.id
  if (detailCache.value[item.id]) {
    return
  }
  detailLoadingId.value = item.id
  detailErrorMap.value = { ...detailErrorMap.value, [item.id]: '' }
  try {
    const entries = await InspectLeftoverItem(item)
    detailCache.value = {
      ...detailCache.value,
      [item.id]: entries || [],
    }
  } catch (err) {
    detailErrorMap.value = {
      ...detailErrorMap.value,
      [item.id]: err instanceof Error ? err.message : String(err),
    }
  } finally {
    if (detailLoadingId.value === item.id) {
      detailLoadingId.value = null
    }
  }
}

function selectSafe() {
  if (filterTab.value === 'all') {
    const next = new Set<string>()
    for (const item of props.items) {
      if (item.risk === 'safe') next.add(item.id)
    }
    selectedIds.value = next
    return
  }
  const next = new Set(selectedIds.value)
  for (const item of filteredItems.value) {
    if (item.risk === 'safe') next.add(item.id)
  }
  selectedIds.value = next
}

function selectAll() {
  if (filterTab.value === 'all') {
    selectedIds.value = new Set(props.items.map((item) => item.id))
    return
  }
  const next = new Set(selectedIds.value)
  for (const item of filteredItems.value) {
    next.add(item.id)
  }
  selectedIds.value = next
}

function clearAll() {
  if (filterTab.value === 'all') {
    selectedIds.value = new Set()
    return
  }
  const next = new Set(selectedIds.value)
  for (const item of filteredItems.value) {
    next.delete(item.id)
  }
  selectedIds.value = next
}

function onRowKeyDown(item: system.LeftoverItem, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  void toggleInspectItem(item)
}

function kindLabel(kind: string): string {
  const map = t.value.leftovers.kinds as Record<string, string>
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
    case 'firewall':
      return Flame
    case 'registry':
    case 'registry_value':
      return KeyRound
    case 'service':
      return Cpu
    default:
      return ShieldAlert
  }
}

function itemSummaryStat(item: system.LeftoverItem): string {
  if (item.kind === 'folder') {
    const parts: string[] = []
    const files = item.fileCount || 0
    if (files > 0) {
      parts.push(`${files.toLocaleString()} ${t.value.leftovers.meta.files}`)
    }
    if (item.sizeBytes > 0) {
      parts.push(formatBytes(item.sizeBytes))
    }
    return parts.join(' · ')
  }
  if (item.kind === 'file' || item.kind === 'shortcut') {
    return item.sizeBytes > 0 ? formatBytes(item.sizeBytes) : ''
  }
  if (item.kind === 'registry') {
    const sub = item.subkeyCount || 0
    const val = item.valueCount || 0
    if (sub > 0 || val > 0) {
      return `${sub} ${t.value.leftovers.meta.subkeys} · ${val} ${t.value.leftovers.meta.values}`
    }
  }
  return ''
}

function needsAdminForLeftover(item: system.LeftoverItem): boolean {
  if (item.kind === 'service' || item.kind === 'task' || item.kind === 'firewall') return true
  if (item.account) return true
  const upperPath = (item.path || '').trim().toUpperCase()
  if (item.kind === 'registry' || item.kind === 'registry_value') {
    return (
      upperPath.startsWith('HKLM\\') ||
      upperPath.startsWith('HKEY_LOCAL_MACHINE\\') ||
      upperPath.startsWith('HKU\\') ||
      upperPath.startsWith('HKEY_USERS\\')
    )
  }
  return (
    upperPath.includes('\\PROGRAM FILES\\') ||
    upperPath.includes('\\PROGRAM FILES (X86)\\') ||
    upperPath.includes('\\PROGRAMDATA\\') ||
    upperPath.includes('\\WINDOWS\\')
  )
}

function requestDelete() {
  if (selectedItems.value.length === 0 || isDeleting.value) return
  if (!props.isElevated && selectedItems.value.some(needsAdminForLeftover)) {
    emit('requireAdmin', t.value.elevation.leftoversReason)
    return
  }
  confirmDeleteOpen.value = true
}

async function executeDelete() {
  confirmDeleteOpen.value = false
  if (selectedItems.value.length === 0 || isDeleting.value) return
  const snapshot = selectedItems.value.map((item) => ({
    id: item.id,
    name: item.kind === 'registry_value' && item.valueName ? item.valueName : item.path.split(/[\\/]/).filter(Boolean).pop() || item.path,
    estimatedBytes: item.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))
  errorMsg.value = ''
  completedCleanResult.value = null
  progress.start(snapshot)
  try {
    const result = await RemoveLeftovers(selectedItems.value, createBackup.value, props.subject)
    progress.finish(result)
    completedCleanResult.value = result
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

function handleProgressDone() {
  if (progress.running.value) return
  progress.close()
  if (completedCleanResult.value) {
    const finalResult = completedCleanResult.value
    completedCleanResult.value = null
    emit('cleaned', finalResult)
  }
}

function requestClose() {
  if (isDeleting.value) return
  if (props.items.length > 0) {
    confirmSkipOpen.value = true
    return
  }
  emit('close')
}

function confirmSkipCleanup() {
  confirmSkipOpen.value = false
  emit('close')
}

function handleModalClose() {
  if (isDeleting.value || progress.open.value) return
  if (confirmDeleteOpen.value) {
    confirmDeleteOpen.value = false
    return
  }
  if (confirmSkipOpen.value) {
    confirmSkipOpen.value = false
    return
  }
  requestClose()
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="4xl"
    :padded="false"
    panel-class="relative h-[640px] max-h-[88vh] overflow-hidden shadow-2xl"
    :close-on-escape="!isDeleting && !progress.open.value && !confirmDeleteOpen && !confirmSkipOpen"
    @close="handleModalClose"
  >
    <div class="px-5 py-4 border-b border-border flex items-start justify-between gap-4 shrink-0">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-semibold text-zinc-100">{{ t.leftovers.title }}</h2>
            <span class="font-mono text-xs px-2 py-0.5 rounded border border-border bg-canvas text-zinc-300 truncate max-w-xs">
              {{ subject }}
            </span>
          </div>
          <p class="text-xs text-zinc-400 mt-1">
            {{ t.leftovers.subtitle }} · <span class="text-zinc-500">{{ t.leftovers.meta.expandHint }}</span>
          </p>
        </div>
        <button
          type="button"
          :disabled="isDeleting"
          @click="requestClose"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 disabled:opacity-50 shrink-0"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <!-- Category Filter Tabs + Selection Controls -->
      <div class="px-5 py-2.5 border-b border-border bg-canvas flex flex-wrap items-center justify-between gap-2.5 shrink-0">
        <div class="inline-flex items-center p-0.5 rounded-md bg-surface border border-border">
          <button
            v-for="tab in ([
              { id: 'all', label: t.leftovers.filters.all, count: filterCounts.all },
              { id: 'folders', label: t.leftovers.filters.folders, count: filterCounts.folders },
              { id: 'registry', label: t.leftovers.filters.registry, count: filterCounts.registry },
              { id: 'system', label: t.leftovers.filters.system, count: filterCounts.system },
            ] as const)"
            :key="tab.id"
            type="button"
            @click="filterTab = tab.id"
            class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-xs transition-colors"
            :class="
              filterTab === tab.id
                ? 'bg-zinc-100 text-zinc-950 font-semibold'
                : 'text-zinc-400 hover:text-zinc-200'
            "
          >
            <span>{{ tab.label }}</span>
            <span
              class="font-mono text-badge tabular-nums"
              :class="filterTab === tab.id ? 'text-zinc-900 opacity-75' : 'text-zinc-500'"
            >
              {{ tab.count }}
            </span>
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2 text-xs">
          <button
            type="button"
            @click="selectSafe"
            class="px-2.5 py-1 rounded border border-border bg-surface text-zinc-200 hover:bg-surfaceHover"
          >
            {{ t.leftovers.selectSafe }}
          </button>
          <button
            type="button"
            @click="selectAll"
            class="px-2.5 py-1 rounded border border-border bg-surface text-zinc-200 hover:bg-surfaceHover"
          >
            {{ t.leftovers.selectAll }}
          </button>
          <button
            type="button"
            @click="clearAll"
            class="px-2.5 py-1 rounded border border-border bg-surface text-zinc-400 hover:text-zinc-200"
          >
            {{ t.leftovers.clear }}
          </button>
        </div>
      </div>

      <!-- Selection Summary & Delete Mode -->
      <div class="px-5 py-2 border-b border-border bg-surface/60 flex flex-wrap items-center justify-between gap-2 text-xs font-mono text-zinc-400 shrink-0">
        <span class="px-2 py-0.5 rounded border border-border bg-canvas text-micro text-zinc-400">
          {{ props.deleteToBin !== false ? t.leftovers.deleteModeRecycle : t.leftovers.deleteModePermanent }}
        </span>
        <span class="tabular-nums">{{ selectedItems.length }} / {{ items.length }} · {{ formatBytes(selectedBytes) }}</span>
      </div>

      <div
        v-if="hasRegistrySelected"
        class="px-5 py-2 border-b border-border text-xs flex items-center justify-between gap-3 shrink-0"
        :class="createBackup ? 'bg-emerald-500/10 text-emerald-300' : 'bg-amber-500/10 text-amber-300'"
      >
        <div class="flex items-center gap-2 min-w-0">
          <CheckCircle2 v-if="createBackup" class="w-3.5 h-3.5 shrink-0" />
          <AlertTriangle v-else class="w-3.5 h-3.5 shrink-0" />
          <span>{{ createBackup ? t.leftovers.backupNotice : t.leftovers.backupDisabledNotice }}</span>
        </div>
        <button
          type="button"
          role="checkbox"
          :aria-checked="createBackup"
          @click="createBackup = !createBackup"
          class="inline-flex items-center gap-2 shrink-0 cursor-pointer select-none group"
        >
          <SakenCheckbox size="sm" :interactive="false" :checked="createBackup" />
          <span>{{ t.leftovers.backupToggleLabel }}</span>
        </button>
      </div>

      <!-- Items List with Inline Accordion Expansion -->
      <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain p-4">
        <div
          v-if="items.length === 0"
          class="h-full flex items-center justify-center text-center text-xs font-mono text-zinc-400"
        >
          {{ t.leftovers.noItems }}
        </div>
        <div
          v-else-if="filteredItems.length === 0"
          class="h-full flex items-center justify-center text-center text-xs font-mono text-zinc-400"
        >
          {{ t.leftovers.emptyFilter }}
        </div>

        <div v-else class="space-y-2.5">
        <div
          v-for="item in filteredItems"
          :key="item.id"
          class="shrink-0 rounded-md border transition-colors overflow-hidden"
          :class="
            selectedIds.has(item.id)
              ? 'border-accent/50 bg-accent/[0.06]'
              : expandedId === item.id
                ? 'border-accent/45 bg-canvas'
                : 'border-border bg-canvas/50 hover:bg-surfaceHover'
          "
        >
          <div
            role="button"
            tabindex="0"
            @click="toggleInspectItem(item)"
            @keydown.enter="onRowKeyDown(item, $event)"
            class="flex items-start gap-3 p-3 cursor-pointer"
          >
            <SakenCheckbox
              :checked="selectedIds.has(item.id)"
              @toggle="toggleItem(item.id)"
              class="mt-0.5 shrink-0"
            />

            <component :is="kindIcon(item.kind)" class="w-4 h-4 mt-0.5 text-zinc-400 shrink-0" />

            <div class="flex-1 min-w-0">
              <div class="flex flex-wrap items-center gap-2 mb-1">
                <span class="font-mono text-micro px-1.5 py-0.5 rounded border border-border bg-surface text-zinc-300">
                  {{ kindLabel(item.kind) }}
                </span>
                <span
                  class="text-micro px-2 py-0.5 rounded-full border"
                  :class="
                    item.risk === 'safe'
                      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
                      : 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                  "
                >
                  {{ item.risk === 'safe' ? t.badges.safe : t.badges.review }}
                </span>
                <span
                  v-if="item.account"
                  :title="t.leftovers.userAccountTooltip.replace('{user}', item.account)"
                  class="inline-flex items-center gap-1 font-mono text-micro px-1.5 py-0.5 rounded border border-accent/30 bg-accent/10 text-accent-text"
                >
                  <User class="w-3 h-3 shrink-0" />
                  <span>{{ item.account }}</span>
                </span>

                <span
                  v-if="itemSummaryStat(item)"
                  class="font-mono tabular-nums text-micro text-zinc-400 ml-auto"
                >
                  {{ itemSummaryStat(item) }}
                </span>
                <ChevronDown v-if="expandedId === item.id" class="w-3.5 h-3.5 text-emerald-400 shrink-0" :class="{ 'ml-auto': !itemSummaryStat(item) }" />
                <ChevronRight v-else class="w-3.5 h-3.5 text-zinc-500 shrink-0" :class="{ 'ml-auto': !itemSummaryStat(item) }" />
              </div>

              <div class="font-mono text-xs text-zinc-100 break-all select-text">
                {{ item.path }}<span v-if="item.valueName" class="text-emerald-400"> [{{ item.valueName }}]</span>
              </div>
              <div class="text-micro text-zinc-400 mt-0.5">{{ localizeReason(t, item.reason) }}</div>
            </div>
          </div>

          <!-- Inline Accordion Drawer -->
          <div
            v-if="expandedId === item.id"
            class="border-t border-border/70 bg-surface/80 px-4 py-2.5 flex flex-col gap-1.5 text-xs"
          >
            <div v-if="detailLoadingId === item.id" aria-busy="true" :aria-label="t.leftovers.meta.loadingDetails" class="space-y-1.5 py-0.5">
              <div
                v-for="idx in 3"
                :key="idx"
                class="flex items-center justify-between gap-3 py-1 border-b border-border/40 last:border-b-0"
              >
                <div class="flex items-center gap-2 min-w-0 flex-1">
                  <div class="h-4 w-12 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 45}ms` }" />
                  <div
                    class="h-3 rounded sk-skeleton shrink-0"
                    :style="{ width: `${20 + ((idx * 9) % 16)}%`, '--sk-delay': `${idx * 45}ms` }"
                  />
                  <div
                    class="h-2.5 rounded sk-skeleton-subtle flex-1"
                    :style="{ maxWidth: `${45 + ((idx * 11) % 30)}%`, '--sk-delay': `${idx * 45}ms` }"
                  />
                </div>
                <div class="h-2.5 w-12 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 45}ms` }" />
              </div>
            </div>
            <div v-else-if="detailErrorMap[item.id]" class="font-mono text-micro text-red-300">
              {{ detailErrorMap[item.id] }}
            </div>
            <div v-else-if="(detailCache[item.id] || []).length === 0" class="font-mono text-micro text-zinc-500 py-1">
              {{ t.leftovers.meta.noDetails }}
            </div>
            <div v-else class="sk-table-scroll max-h-44 overflow-y-auto space-y-1 pr-1">
              <div
                v-for="(entry, idx) in detailCache[item.id]"
                :key="`${item.id}-${idx}`"
                class="shrink-0 flex items-baseline justify-between gap-3 py-1 border-b border-border/40 last:border-b-0 font-mono text-micro"
              >
                <div class="flex items-baseline gap-2 min-w-0 flex-1">
                  <span class="px-1.5 py-0.2 rounded border border-border bg-canvas text-badge uppercase text-zinc-400 shrink-0">
                    {{ entry.kind }}
                  </span>
                  <span class="text-zinc-200 truncate shrink-0 max-w-[220px]">{{ entry.label }}</span>
                  <span class="text-zinc-500 truncate min-w-0 flex-1 select-text">{{ entry.detail }}</span>
                </div>
                <span v-if="entry.sizeBytes > 0" class="text-zinc-400 tabular-nums shrink-0">
                  {{ formatBytes(entry.sizeBytes) }}
                </span>
              </div>
            </div>
          </div>
        </div>
        </div>
      </div>

      <div
        v-if="errorMsg"
        class="px-5 py-2 border-t border-border bg-red-500/10 text-red-300 text-xs flex items-center gap-2 shrink-0"
      >
        <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
        <span class="font-mono">{{ errorMsg }}</span>
      </div>

      <div class="px-5 py-3 border-t border-border bg-surface flex items-center justify-end gap-2 shrink-0">
        <button
          type="button"
          :disabled="isDeleting"
          @click="requestClose"
          class="px-3 py-1.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-50"
        >
          {{ t.leftovers.skipCleanup }}
        </button>
        <button
          type="button"
          :disabled="selectedItems.length === 0 || isDeleting"
          @click="requestDelete"
          class="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-md text-xs font-medium bg-red-600 text-white hover:bg-red-500 disabled:opacity-40"
        >
          <Loader2 v-if="isDeleting" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>{{ isDeleting ? t.leftovers.deleting : t.leftovers.deleteSelected }}</span>
        </button>
      </div>
  </BaseModal>

  <ConfirmModal
    :open="confirmSkipOpen"
    :title="t.leftovers.skipConfirm.title"
    :body="t.leftovers.skipConfirm.body.replace('{count}', String(items.length))"
    :cancel-label="t.leftovers.skipConfirm.keepReviewing"
    :confirm-label="t.leftovers.skipConfirm.confirmSkip"
    tone="warning"
    icon="alert"
    @cancel="confirmSkipOpen = false"
    @confirm="confirmSkipCleanup"
  />

  <CleanupProgressModal
    :open="progress.open.value"
    :locale="locale"
    :running="progress.running.value"
    :cancelling="progress.cancelling.value"
    :cancelled="progress.cancelled.value"
    :title-running="t.cleanupProgress.leftoversTitleRunning"
    :subtitle="subject"
    :items="progress.rows.value"
    :completed-count="progress.completedCount.value"
    :total-count="progress.totalCount.value"
    :freed-bytes="progress.freedBytes.value"
    :removed-count="progress.removedCount.value"
    :skipped-count="progress.skippedCount.value"
    :backup-path="progress.backupPath.value"
    :elapsed-ms="progress.elapsedMs.value"
    :eta-seconds="progress.etaSeconds.value"
    :errors="progress.errors.value"
    @cancel="progress.cancel"
    @close="handleProgressDone"
  />

  <ConfirmModal
    :open="confirmDeleteOpen"
    :title="t.leftovers.deleteConfirm.title"
    :body="deleteToBin ? t.leftovers.deleteConfirm.bodyRecycle : t.leftovers.deleteConfirm.bodyPermanent"
    :cancel-label="t.leftovers.deleteConfirm.cancelBtn"
    :confirm-label="`${t.leftovers.deleteConfirm.confirmBtn} (${selectedItems.length})`"
    tone="danger"
    icon="shield"
    max-width="lg"
    @cancel="confirmDeleteOpen = false"
    @confirm="executeDelete"
  >
    <div class="flex flex-col gap-2">
      <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-44 overflow-y-auto">
        <li
          v-for="item in selectedItems"
          :key="item.id"
          class="flex items-center justify-between gap-2 text-xs font-mono"
          :class="item.risk === 'safe' ? 'text-zinc-200' : 'text-amber-300'"
        >
          <span class="truncate">{{ kindLabel(item.kind) }} · {{ item.path }}</span>
          <span v-if="item.sizeBytes > 0" class="shrink-0">{{ formatBytes(item.sizeBytes) }}</span>
        </li>
      </ul>
      <p v-if="hasRegistrySelected && createBackup" class="text-micro text-emerald-400 leading-relaxed">
        {{ t.leftovers.deleteConfirm.backupNote }}
      </p>
    </div>
  </ConfirmModal>
</template>
