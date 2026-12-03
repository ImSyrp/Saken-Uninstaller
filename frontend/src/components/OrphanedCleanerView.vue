<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  EyeOff,
  FolderSearch,
  KeyRound,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  CleanOrphanedFolders,
  GetIgnoredOrphanedFolders,
  IgnoreOrphanedFolder,
  InspectOrphanedFolder,
  InvalidateCache,
  OpenRegistryKey,
  RestoreOrphanedFolder,
  RevealInExplorer,
  ScanOrphanedFolders,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { getMessages, type Locale } from '../i18n'
import { localizeReason } from '../i18n/catalog'
import { formatBytes } from '../utils/format'
import { isInteractiveEventTarget } from '../utils/dom'
import type { InspectorInfo } from './InspectorBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

type OrphanFilter = 'all' | 'safe' | 'review' | 'registry' | 'ignored'
const HEAVY_BYTES = 1024 * 1024 * 1024
const BREAKDOWN_PALETTE = [
  'bg-amber-400',
  'bg-emerald-500',
  'bg-sky-400',
  'bg-violet-400',
]

const props = defineProps<{
  locale: Locale
  isElevated: boolean
}>()

const emit = defineEmits<{
  orphansCount: [count: number]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
}>()

const t = computed(() => getMessages(props.locale))
const orphans = ref<system.OrphanedFolderItem[]>([])
const ignoredOrphans = ref<system.OrphanedFolderItem[]>([])
const loading = ref(false)
const rootRef = ref<HTMLElement | null>(null)
const toolbarRef = ref<HTMLElement | null>(null)
const progress = useCleanupProgress('orphaned', (active) => emit('busyChange', active))
const busy = computed(() => progress.running.value)
const errorMsg = ref('')
const searchQuery = ref('')
const filterPill = ref<OrphanFilter>('all')
const selectedPaths = ref<Set<string>>(new Set())
const confirmOpen = ref(false)
const searchInputRef = ref<HTMLInputElement | null>(null)

const expandedPath = ref<string | null>(null)
const inspectLoading = ref(false)
const inspectError = ref('')
const inspectData = ref<system.OrphanedFolderInspection | null>(null)
const inspectQuery = ref('')

const undoToastItem = ref<system.OrphanedFolderItem | null>(null)
let undoTimer: ReturnType<typeof setTimeout> | null = null

useSearchShortcut(searchInputRef)

const rangeSelection = useRangeSelection()

watch([filterPill, searchQuery], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => filterPill.value !== 'ignored' && selectedPaths.value.size > 0 && !loading.value && !busy.value,
  () => {
    selectedPaths.value = new Set()
    rangeSelection.resetAnchor()
  }
)

function isRegistryItem(item: system.OrphanedFolderItem): boolean {
  return item.kind === 'registry' || item.kind === 'registry_value'
}

function orphanTargetKey(item: system.OrphanedFolderItem): string {
  return item.kind === 'registry_value' ? item.id : item.path
}

function orphanDisplayPath(item: system.OrphanedFolderItem): string {
  if (item.kind === 'registry_value' && item.valueName) {
    return `${item.path} [${item.valueName}]`
  }
  return item.path
}

const counts = computed(() => {
  let safe = 0
  let review = 0
  let registry = 0
  for (const item of orphans.value) {
    if (item.risk === 'safe') safe++
    else review++
    if (isRegistryItem(item)) registry++
  }
  return {
    all: orphans.value.length,
    safe,
    review,
    registry,
    ignored: ignoredOrphans.value.length,
  }
})

const isIgnoredFilteredEmpty = computed(
  () => filterPill.value === 'ignored' && ignoredOrphans.value.length > 0 && Boolean(searchQuery.value.trim())
)

const filteredList = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const source = filterPill.value === 'ignored' ? ignoredOrphans.value : orphans.value
  return source.filter((item) => {
    if (filterPill.value === 'safe' && item.risk !== 'safe') return false
    if (filterPill.value === 'review' && item.risk === 'safe') return false
    if (filterPill.value === 'registry' && !isRegistryItem(item)) return false
    if (!q) return true
    return (
      item.name.toLowerCase().includes(q) ||
      item.path.toLowerCase().includes(q) ||
      (item.valueName || '').toLowerCase().includes(q) ||
      item.rootLabel.toLowerCase().includes(q)
    )
  })
})

const filteredInspectFiles = computed(() => {
  const files = inspectData.value?.files || []
  const q = inspectQuery.value.trim().toLowerCase()
  if (!q) return files
  return files.filter(
    (f) =>
      f.relativePath.toLowerCase().includes(q) ||
      f.extension.toLowerCase().includes(q)
  )
})

const totalBytes = computed(() =>
  orphans.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

const selectedList = computed(() =>
  filterPill.value === 'ignored'
    ? []
    : filteredList.value.filter((item) => selectedPaths.value.has(orphanTargetKey(item)))
)

const selectedVisibleKeys = computed(() =>
  new Set(selectedList.value.map(orphanTargetKey))
)

const hasRegistrySelected = computed(() => selectedList.value.some(isRegistryItem))

const selectedBytes = computed(() =>
  selectedList.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

const cleanButtonLabel = computed(() => {
  const total = selectedList.value.length
  if (total === 0) {
    return `${t.value.orphaned.cleanSelectedItems} (0)`
  }
  const registryCount = selectedList.value.filter(isRegistryItem).length
  const folderCount = total - registryCount
  if (registryCount === 0) {
    return `${t.value.orphaned.cleanSelectedFolders} (${formatBytes(selectedBytes.value)})`
  }
  if (folderCount === 0) {
    return `${t.value.orphaned.cleanSelectedRegistry} (${registryCount})`
  }
  return `${t.value.orphaned.cleanSelectedItems} (${total} · ${formatBytes(selectedBytes.value)})`
})

function normalizeRootBucket(rootLabel: string): string {
  const lower = (rootLabel || '').toLowerCase()
  if (lower.includes('local')) return 'AppData\\Local'
  if (lower.includes('roaming')) return 'AppData\\Roaming'
  if (lower.includes('programdata')) return 'ProgramData'
  if (lower.includes('hkcu') || lower.includes('hklm') || lower.includes('muicache')) {
    return t.value.orphaned.rootRegistry
  }
  return 'Program Files'
}

const breakdownSegments = computed(() => {
  const total = totalBytes.value
  if (total <= 0) return []

  const buckets = new Map<
    string,
    { label: string; count: number; totalBytes: number; selectedBytes: number }
  >()
  for (const item of orphans.value) {
    const label = normalizeRootBucket(item.rootLabel)
    let bucket = buckets.get(label)
    if (!bucket) {
      bucket = { label, count: 0, totalBytes: 0, selectedBytes: 0 }
      buckets.set(label, bucket)
    }
    bucket.count++
    bucket.totalBytes += item.sizeBytes || 0
    if (selectedVisibleKeys.value.has(orphanTargetKey(item))) {
      bucket.selectedBytes += item.sizeBytes || 0
    }
  }

  return Array.from(buckets.values())
    .filter((b) => b.totalBytes > 0)
    .sort((a, b) => b.totalBytes - a.totalBytes)
    .map((b, idx) => ({
      ...b,
      colorClass: BREAKDOWN_PALETTE[idx % BREAKDOWN_PALETTE.length],
      pct: Math.max(2, (b.totalBytes / total) * 100),
      selectedFillPct: b.totalBytes > 0 ? Math.min(100, (b.selectedBytes / b.totalBytes) * 100) : 0,
    }))
})

const selectedSharePct = computed(() => {
  if (totalBytes.value <= 0) return 0
  return Math.round((selectedBytes.value / totalBytes.value) * 100)
})

function inspectBucket(seg: { label: string; count: number; totalBytes: number; selectedBytes: number }) {
  emit('inspect', {
    title: seg.label,
    badge: `${seg.count}`,
    tone: seg.selectedBytes > 0 ? 'safe' : 'review',
    summary: `${formatBytes(seg.selectedBytes)} / ${formatBytes(seg.totalBytes)}`,
    impact: `${seg.count} ${t.value.quickClean.filesLabel}`,
  })
}

function selectSafe() {
  if (filterPill.value === 'ignored') return
  const next = new Set(selectedPaths.value)
  for (const item of filteredList.value) {
    if (item.risk === 'safe') next.add(orphanTargetKey(item))
  }
  selectedPaths.value = next
  rangeSelection.resetAnchor()
}

function toggleItem(targetKey: string) {
  const next = new Set(selectedPaths.value)
  if (next.has(targetKey)) next.delete(targetKey)
  else next.add(targetKey)
  selectedPaths.value = next
}

function onCardClick(item: system.OrphanedFolderItem, event?: MouseEvent | KeyboardEvent) {
  if (event && isInteractiveEventTarget(event.target, event.currentTarget)) return
  inspectOrphan(item)
  if (filterPill.value === 'ignored') return
  if (window.getSelection()?.toString()) return
  const orderedIds = filteredList.value.map(orphanTargetKey)
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  selectedPaths.value = rangeSelection.toggle(
    selectedPaths.value,
    orderedIds,
    orphanTargetKey(item),
    shift
  )
}

function onCardKeyDown(item: system.OrphanedFolderItem, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  onCardClick(item, event)
}

function sizeClass(bytes?: number, normalClass = 'text-zinc-100'): string {
  const val = bytes || 0
  if (val >= HEAVY_BYTES) return 'text-amber-400 font-semibold'
  if (val === 0) return 'text-zinc-500/60'
  return normalClass
}

function formatModifiedDate(unix?: number): string {
  if (!unix || unix <= 0) return ''
  const d = new Date(unix * 1000)
  if (Number.isNaN(d.getTime())) return ''
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd}`
}

function formatShortOrphanPath(rawPath?: string): string {
  if (!rawPath) return '—'
  return rawPath
    .replace(/^HKEY_LOCAL_MACHINE\\/i, 'HKLM\\')
    .replace(/^HKEY_CURRENT_USER\\/i, 'HKCU\\')
    .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\AppData\\Local\\/i, '...\\Local\\')
    .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\AppData\\Roaming\\/i, '...\\Roaming\\')
    .replace(/^[a-zA-Z]:\\ProgramData\\/i, 'ProgramData\\')
    .replace(/^[a-zA-Z]:\\Program Files \(x86\)\\/i, 'Program Files (x86)\\')
    .replace(/^[a-zA-Z]:\\Program Files\\/i, 'Program Files\\')
}

function inspectOrphan(item: system.OrphanedFolderItem) {
  const modDate = formatModifiedDate(item.lastModifiedUnix)
  const impactParts = isRegistryItem(item)
    ? [`${item.fileCount} ${t.value.quickClean.filesLabel}`, item.rootLabel]
    : [`${item.fileCount} ${t.value.quickClean.filesLabel}`, formatBytes(item.sizeBytes)]
  if (modDate) impactParts.push(`${t.value.orphaned.modifiedPrefix} ${modDate}`)
  emit('inspect', {
    title: item.name,
    badge: item.risk === 'safe' ? t.value.badges.safe : t.value.badges.review,
    tone: item.risk === 'safe' ? 'safe' : 'review',
    summary: localizeReason(t.value, item.reason),
    impact: impactParts.join(' · '),
    detail: orphanDisplayPath(item),
  })
}

function needsAdminForOrphan(item: system.OrphanedFolderItem): boolean {
  const upper = (item.path || '').trim().toUpperCase()
  if (isRegistryItem(item)) {
    return upper.startsWith('HKLM\\') || upper.startsWith('HKEY_LOCAL_MACHINE\\')
  }
  return upper.includes('\\PROGRAM FILES') || upper.includes('\\PROGRAMDATA')
}

async function loadOrphans(force = false) {
  if (loading.value || busy.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('orphans')
    }
    const [activeRes, ignoredRes] = await Promise.all([
      ScanOrphanedFolders(),
      GetIgnoredOrphanedFolders(),
    ])
    orphans.value = activeRes || []
    ignoredOrphans.value = ignoredRes || []
    // Never auto-select orphaned items by default so SELECTED starts at 0 B.
    selectedPaths.value = new Set()
    const currentExpanded = expandedPath.value
    if (currentExpanded) {
      const fresh =
        orphans.value.find((o) => orphanTargetKey(o) === currentExpanded) ||
        ignoredOrphans.value.find((o) => orphanTargetKey(o) === currentExpanded)
      if (!fresh || fresh.fileCount <= 0) {
        collapseInspect()
      } else {
        await loadInspectFolder(currentExpanded)
      }
    }
    emit('orphansCount', orphans.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

async function loadInspectFolder(targetKey: string) {
  inspectError.value = ''
  inspectLoading.value = true
  try {
    const res = await InspectOrphanedFolder(targetKey)
    if (expandedPath.value === targetKey) {
      inspectData.value = res
    }
  } catch (err) {
    if (expandedPath.value === targetKey) {
      inspectError.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    if (expandedPath.value === targetKey) {
      inspectLoading.value = false
    }
  }
}

async function toggleInspect(item: system.OrphanedFolderItem) {
  if (item.fileCount <= 0) return
  inspectOrphan(item)
  const targetKey = orphanTargetKey(item)
  if (expandedPath.value === targetKey) {
    collapseInspect()
    return
  }
  expandedPath.value = targetKey
  inspectData.value = null
  inspectQuery.value = ''
  await loadInspectFolder(targetKey)
}

function collapseInspect() {
  expandedPath.value = null
  inspectData.value = null
  inspectError.value = ''
  inspectQuery.value = ''
}

async function revealItem(item: system.OrphanedFolderItem) {
  try {
    if (isRegistryItem(item)) {
      await OpenRegistryKey(item.path)
      return
    }
    await RevealInExplorer(item.path)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function showUndoToast(item: system.OrphanedFolderItem) {
  if (undoTimer) {
    clearTimeout(undoTimer)
    undoTimer = null
  }
  undoToastItem.value = item
  undoTimer = setTimeout(() => {
    undoToastItem.value = null
    undoTimer = null
  }, 6000)
}

function dismissUndoToast() {
  if (undoTimer) {
    clearTimeout(undoTimer)
    undoTimer = null
  }
  undoToastItem.value = null
}

async function ignoreFolder(item: system.OrphanedFolderItem) {
  if (busy.value) return
  errorMsg.value = ''
  const targetKey = orphanTargetKey(item)
  try {
    await IgnoreOrphanedFolder(targetKey)
    orphans.value = orphans.value.filter((entry) => orphanTargetKey(entry) !== targetKey)
    if (!ignoredOrphans.value.some((entry) => orphanTargetKey(entry) === targetKey)) {
      ignoredOrphans.value = [item, ...ignoredOrphans.value]
    }
    if (expandedPath.value === targetKey) {
      collapseInspect()
    }
    const next = new Set(selectedPaths.value)
    next.delete(targetKey)
    selectedPaths.value = next
    emit('orphansCount', orphans.value.length)
    showUndoToast(item)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function restoreFolder(item: system.OrphanedFolderItem) {
  if (busy.value) return
  errorMsg.value = ''
  const targetKey = orphanTargetKey(item)
  try {
    await RestoreOrphanedFolder(targetKey)
    ignoredOrphans.value = ignoredOrphans.value.filter((entry) => orphanTargetKey(entry) !== targetKey)
    if (!orphans.value.some((entry) => orphanTargetKey(entry) === targetKey)) {
      orphans.value = [item, ...orphans.value]
    }
    if (undoToastItem.value && orphanTargetKey(undoToastItem.value) === targetKey) {
      dismissUndoToast()
    }
    emit('orphansCount', orphans.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function undoLastIgnore() {
  const item = undoToastItem.value
  if (!item) return
  await restoreFolder(item)
}

function requestClean() {
  if (selectedList.value.length === 0 || busy.value) return
  if (!props.isElevated && selectedList.value.some(needsAdminForOrphan)) {
    emit('requireAdmin', t.value.spaceRadar.orphansAdminReason)
    return
  }
  confirmOpen.value = true
}

async function executeClean() {
  confirmOpen.value = false
  if (selectedList.value.length === 0 || busy.value) return
  const snapshot = selectedList.value.map((item) => ({
    id: orphanTargetKey(item),
    name: item.name,
    estimatedBytes: item.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const res = await CleanOrphanedFolders(snapshot.map((entry) => entry.id))
    progress.finish(res)
    emit('cleaned', res)
    await loadOrphans()
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

defineExpose({ reload: loadOrphans })

onMounted(() => {
  void loadOrphans()
})

onBeforeUnmount(() => {
  if (undoTimer) {
    clearTimeout(undoTimer)
  }
})
</script>

<template>
  <section ref="rootRef" class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.orphaned.title"
      :count="orphans.length"
      :subtitle="t.orphaned.subtitle"
      :meta="totalBytes > 0 ? `${formatBytes(totalBytes)} · ${formatBytes(selectedBytes)} ${t.dock.selected}` : undefined"
    >
      <template #actions>
        <button
          v-if="filterPill !== 'ignored'"
          type="button"
          :disabled="selectedList.length === 0 || loading || busy"
          @click="requestClean"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40 shrink-0"
        >
          <Loader2 v-if="busy" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>
            {{ busy ? (hasRegistrySelected ? t.spaceRadar.actions.cleaning : t.spaceRadar.actions.trashing) : cleanButtonLabel }}
          </span>
        </button>

        <button
          type="button"
          :disabled="loading || busy"
          @click="loadOrphans(true)"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors shrink-0"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ t.orphaned.scan }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <div data-kb-scroll-root class="flex-1 min-h-0 overflow-y-auto pr-1 pb-2 flex flex-col gap-4">
    <div ref="toolbarRef" class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="searchQuery"
          type="text"
          :placeholder="t.orphaned.searchPlaceholder"
          @keydown.escape="searchQuery ? (searchQuery = '') : searchInputRef?.blur()"
          class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
        />
        <button
          v-if="searchQuery"
          type="button"
          @click="searchQuery = ''; searchInputRef?.focus()"
          class="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
          :aria-label="t.common.clearSearch"
        >
          <X class="w-3.5 h-3.5" />
        </button>
        <kbd
          v-else
          class="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 px-1.5 py-0.5 rounded border border-border bg-canvas font-mono text-badge text-zinc-500 transition-opacity group-focus-within:opacity-0"
        >
          Ctrl K
        </kbd>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <FilterPillBar
          :model-value="filterPill"
          :options="[
            { id: 'all', label: t.orphaned.filters.all, count: counts.all },
            { id: 'safe', label: t.orphaned.filters.safe, count: counts.safe },
            { id: 'review', label: t.orphaned.filters.review, count: counts.review },
            { id: 'registry', label: t.orphaned.filters.registry, count: counts.registry },
            { id: 'ignored', label: t.orphaned.filters.ignored, count: counts.ignored },
          ]"
          :aria-label="t.orphaned.title"
          @update:model-value="filterPill = $event as OrphanFilter"
        />

        <button
          v-if="filterPill !== 'ignored'"
          type="button"
          :disabled="loading || busy"
          @click="selectSafe"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-200 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.selectSafe }}
        </button>

        <button
          v-if="filterPill !== 'ignored' && selectedList.length > 0"
          type="button"
          :disabled="loading || busy"
          @click="selectedPaths = new Set(); rangeSelection.resetAnchor()"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.clear }}
        </button>
      </div>
    </div>

    <div
      v-if="filterPill !== 'ignored' && totalBytes > 0"
      class="rounded-lg border border-border bg-surface px-4 py-3 flex flex-col gap-2.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-medium text-zinc-200">{{ t.quickClean.breakdownLabel }}</span>
        <span class="font-mono tabular-nums text-zinc-400">
          <span class="text-emerald-400 font-semibold">{{ formatBytes(selectedBytes) }}</span>
          <span class="mx-1">/</span>
          <span>{{ formatBytes(totalBytes) }}</span>
          <span class="text-zinc-500 ml-1.5">({{ selectedSharePct }}%)</span>
        </span>
      </div>

      <div class="h-2.5 rounded-full bg-canvas overflow-hidden flex gap-[1.5px]">
        <div
          v-for="seg in breakdownSegments"
          :key="seg.label"
          :style="{ width: `${seg.pct}%` }"
          :title="`${seg.label}: ${formatBytes(seg.selectedBytes)} / ${formatBytes(seg.totalBytes)}`"
          @mouseenter="inspectBucket(seg)"
          class="relative h-full bg-border/60 overflow-hidden first:rounded-l-full last:rounded-r-full"
        >
          <div class="absolute inset-0 opacity-25" :class="seg.colorClass" />
          <div
            class="relative h-full transition-[width] duration-200"
            :class="seg.colorClass"
            :style="{ width: `${seg.selectedFillPct}%` }"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-micro">
        <div
          v-for="seg in breakdownSegments"
          :key="`${seg.label}-legend`"
          @mouseenter="inspectBucket(seg)"
          class="inline-flex items-center gap-1.5 transition-opacity"
          :class="seg.selectedBytes > 0 ? 'opacity-100' : 'opacity-55'"
        >
          <span class="w-2 h-2 rounded-full shrink-0" :class="seg.colorClass" />
          <span class="text-zinc-300">{{ seg.label }}</span>
          <span class="font-mono tabular-nums" :class="sizeClass(seg.totalBytes, 'text-zinc-400')">
            {{ formatBytes(seg.totalBytes) }}
          </span>
        </div>
      </div>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="loadOrphans(true)"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="loading && orphans.length === 0 && ignoredOrphans.length === 0"
      aria-busy="true"
      :aria-label="t.orphaned.scanning"
      class="flex flex-col gap-3"
    >
      <div class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>

      <!-- Compact Space Breakdown Placeholder Card -->
      <div class="rounded-lg border border-border bg-surface p-3.5 flex flex-col gap-2.5">
        <div class="flex items-center justify-between gap-2">
          <div class="h-3.5 w-32 rounded sk-skeleton" />
          <div class="h-3 w-28 rounded sk-skeleton-subtle" />
        </div>
        <div class="h-2 w-full rounded-full bg-canvas overflow-hidden flex gap-0.5">
          <div class="h-full w-2/5 rounded-l-full sk-skeleton-accent" />
          <div class="h-full w-1/3 sk-skeleton" style="--sk-delay: 80ms" />
        </div>
        <div class="flex flex-wrap items-center gap-4">
          <div v-for="idx in 3" :key="idx" class="flex items-center gap-1.5">
            <div class="w-2 h-2 rounded-full sk-skeleton" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="h-2.5 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          </div>
        </div>
      </div>

      <!-- 2-Column Orphan Cards Skeleton -->
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
        <div
          v-for="idx in 6"
          :key="idx"
          class="min-w-0 rounded-lg border border-border bg-surface p-4 flex items-start gap-3"
        >
          <div class="w-4 h-4 rounded sk-skeleton mt-0.5 shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          <div class="w-4 h-4 rounded sk-skeleton-subtle mt-0.5 shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          <div class="flex-1 min-w-0 flex flex-col gap-2">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-1.5 min-w-0 flex-1">
                <div
                  class="h-4 rounded sk-skeleton"
                  :style="{ width: `${30 + ((idx * 13) % 24)}%`, '--sk-delay': `${idx * 60}ms` }"
                />
                <div class="h-4 w-16 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
                <div class="h-4 w-12 rounded-full sk-skeleton-accent shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              </div>
              <div class="h-3.5 w-14 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            </div>
            <div class="h-3 w-4/5 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="flex items-center justify-between gap-2 pt-0.5">
              <div class="h-2.5 w-1/2 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              <div class="h-6 w-16 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            </div>
          </div>
        </div>
      </div>
    </div>

    <div
      v-else-if="filteredList.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center"
    >
      <div class="text-sm font-medium text-zinc-200">
        {{
          isIgnoredFilteredEmpty
            ? t.orphaned.ignoredFilteredTitle.replace('{query}', searchQuery.trim())
            : filterPill === 'ignored'
              ? t.orphaned.ignoredEmptyTitle
              : t.orphaned.emptyTitle
        }}
      </div>
      <p class="text-xs text-zinc-400 mt-1">
        {{
          isIgnoredFilteredEmpty
            ? t.orphaned.ignoredFilteredHint.replace('{count}', String(ignoredOrphans.length))
            : filterPill === 'ignored'
              ? t.orphaned.ignoredEmptyHint
              : t.orphaned.emptyHint
        }}
      </p>
      <div v-if="isIgnoredFilteredEmpty || searchQuery.trim()" class="mt-4 flex justify-center">
        <button
          type="button"
          @click="searchQuery = ''"
          class="px-3.5 py-1.5 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover transition-colors"
        >
          {{
            isIgnoredFilteredEmpty
              ? t.orphaned.showAllIgnoredBtn.replace('{count}', String(ignoredOrphans.length))
              : t.orphaned.clearSearchBtn
          }}
        </button>
      </div>
    </div>

    <div v-else class="grid grid-cols-1 lg:grid-cols-2 gap-3 items-start">
      <div
        v-for="item in filteredList"
        :key="item.id"
        :role="filterPill !== 'ignored' ? 'checkbox' : undefined"
        :tabindex="filterPill !== 'ignored' ? 0 : undefined"
        :aria-checked="filterPill !== 'ignored' ? selectedPaths.has(orphanTargetKey(item)) : undefined"
        @mouseenter="inspectOrphan(item)"
        @click="onCardClick(item, $event)"
        @keydown.enter="onCardKeyDown(item, $event)"
        @keydown.space="onCardKeyDown(item, $event)"
        class="sk-virtual-card min-w-0 group rounded-lg border p-4 transition-colors flex flex-col focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
        :class="[
          filterPill !== 'ignored' ? 'cursor-pointer' : '',
          filterPill !== 'ignored' && selectedPaths.has(orphanTargetKey(item))
            ? 'border-accent/50 bg-accent/[0.06] hover:bg-accent/[0.09]'
            : expandedPath === orphanTargetKey(item)
              ? 'border-accent/40 bg-canvas'
              : 'border-border bg-surface hover:bg-surfaceHover',
          expandedPath === orphanTargetKey(item) ? 'ring-1 ring-accent/35' : '',
        ]"
      >
        <div class="flex items-start gap-3">
          <SakenCheckbox
            v-if="filterPill !== 'ignored'"
            :interactive="false"
            :checked="selectedPaths.has(orphanTargetKey(item))"
            class="mt-0.5 shrink-0"
          />
          <KeyRound v-if="isRegistryItem(item)" class="w-4 h-4 mt-0.5 text-amber-400 shrink-0" />
          <FolderSearch v-else class="w-4 h-4 mt-0.5 text-emerald-400 shrink-0" />

          <div class="flex-1 min-w-0">
            <div class="flex items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1">
                <span class="text-sm font-medium text-zinc-100 truncate">{{ item.name }}</span>
                <span class="text-badge font-mono px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-400 shrink-0">
                  {{ item.rootLabel }}
                </span>
                <span
                  class="text-micro px-2 py-0.2 rounded-full border shrink-0"
                  :class="
                    item.risk === 'safe'
                      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
                      : 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                  "
                >
                  {{ item.risk === 'safe' ? t.badges.safe : t.badges.review }}
                </span>
              </div>
              <span
                v-if="isRegistryItem(item)"
                class="font-mono text-badge px-1.5 py-0.2 rounded border border-amber-500/30 bg-amber-500/10 text-amber-300 shrink-0"
              >
                {{ t.orphaned.registryBadge }}
              </span>
              <span v-else class="font-mono text-xs tabular-nums shrink-0" :class="sizeClass(item.sizeBytes)">{{ formatBytes(item.sizeBytes) }}</span>
            </div>

            <p class="text-xs text-zinc-400 mt-1">{{ localizeReason(t, item.reason) }}</p>

            <div class="mt-2 flex items-center justify-between gap-3 text-micro font-mono text-zinc-500">
              <div
                class="min-w-0 flex-1 truncate select-text"
                :title="orphanDisplayPath(item)"
              >
                <span>{{ item.fileCount }} {{ t.quickClean.filesLabel }}</span>
                <template v-if="formatModifiedDate(item.lastModifiedUnix)">
                  <span> · {{ t.orphaned.modifiedPrefix }} {{ formatModifiedDate(item.lastModifiedUnix) }}</span>
                </template>
                <span> · </span>
                <span class="text-zinc-400">{{ formatShortOrphanPath(orphanDisplayPath(item)) }}</span>
              </div>

              <div
                class="flex items-center gap-1.5 shrink-0 font-sans transition-opacity"
                :class="
                  expandedPath === orphanTargetKey(item)
                    ? 'opacity-100'
                    : 'opacity-65 group-hover:opacity-100 focus-within:opacity-100'
                "
              >
                <button
                  v-if="item.fileCount > 0"
                  type="button"
                  @click.stop="toggleInspect(item)"
                  class="inline-flex items-center gap-1 px-2 py-0.5 rounded border text-micro shrink-0 transition-colors"
                  :class="
                    expandedPath === orphanTargetKey(item)
                      ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-400 font-medium'
                      : 'border-border bg-canvas text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover'
                  "
                >
                  <span>{{ t.orphaned.inspectBtn }}</span>
                  <ChevronUp v-if="expandedPath === orphanTargetKey(item)" class="w-3 h-3" />
                  <ChevronDown v-else class="w-3 h-3" />
                </button>

                <button
                  v-if="filterPill === 'ignored'"
                  type="button"
                  @click.stop="restoreFolder(item)"
                  class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-emerald-500/35 bg-emerald-500/10 text-micro font-medium text-emerald-300 hover:bg-emerald-500/20 shrink-0 transition-colors"
                >
                  <RotateCcw class="w-3 h-3" />
                  <span>{{ t.orphaned.restoreBtn }}</span>
                </button>
                <button
                  v-else
                  type="button"
                  :title="t.orphaned.ignoreTooltip"
                  @click.stop="ignoreFolder(item)"
                  class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-border bg-canvas text-micro text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover shrink-0 transition-colors"
                >
                  <EyeOff class="w-3 h-3" />
                  <span>{{ t.orphaned.ignoreBtn }}</span>
                </button>

                <button
                  type="button"
                  @click.stop="revealItem(item)"
                  class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-border bg-canvas text-micro text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover shrink-0 transition-colors"
                >
                  <ExternalLink class="w-3 h-3" />
                  <span>{{ isRegistryItem(item) ? t.orphaned.regeditBtn : t.spaceRadar.actions.reveal }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Inline Quick Inspection Accordion -->
        <div
          v-if="expandedPath === orphanTargetKey(item)"
          @click.stop
          @keydown.enter.stop
          @keydown.space.stop
          class="mt-3 pt-2.5 border-t border-border flex flex-col gap-2"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 text-micro">
            <span class="font-mono text-zinc-400">
              <template v-if="inspectLoading">{{ t.orphaned.inspectLoading }}</template>
              <template v-else-if="inspectData">
                <template v-if="inspectData.truncated">
                  {{ t.orphaned.inspectShowingTop }} {{ inspectData.files.length }} {{ t.orphaned.inspectOf }} {{ inspectData.totalFiles }}
                </template>
                <template v-else>
                  {{ inspectData.totalFiles }} {{ t.quickClean.filesLabel }}
                </template>
                · {{ formatBytes(inspectData.totalBytes) }}
              </template>
            </span>

            <div class="flex items-center gap-2">
              <input
                v-if="inspectData && inspectData.files.length > 6"
                v-model="inspectQuery"
                type="text"
                :placeholder="t.orphaned.inspectFilterPlaceholder"
                class="h-7 w-36 px-2 rounded border border-border bg-surface text-micro text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
              />
              <button
                type="button"
                @click.stop="collapseInspect"
                class="inline-flex items-center gap-0.5 text-micro text-zinc-400 hover:text-zinc-100"
              >
                <span>{{ t.orphaned.closeBtn }}</span>
                <ChevronUp class="w-3 h-3" />
              </button>
            </div>
          </div>

          <div v-if="inspectLoading" aria-busy="true" :aria-label="t.orphaned.inspectLoading" class="flex flex-col gap-1">
            <div
              v-for="idx in 4"
              :key="idx"
              class="h-7 px-2 rounded border border-border bg-surface/60 flex items-center justify-between gap-2 min-w-0"
            >
              <div
                class="h-2.5 rounded sk-skeleton"
                :style="{ width: `${42 + ((idx * 13) % 34)}%`, '--sk-delay': `${idx * 45}ms` }"
              />
              <div class="flex items-center gap-1.5 shrink-0">
                <div class="h-4 w-9 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 45}ms` }" />
                <div class="h-2.5 w-12 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 45}ms` }" />
              </div>
            </div>
          </div>

          <div
            v-else-if="inspectError"
            class="px-2.5 py-1.5 rounded border border-red-500/30 bg-red-500/10 text-micro font-mono text-red-300"
          >
            {{ inspectError }}
          </div>

          <div
            v-else-if="filteredInspectFiles.length === 0"
            class="py-3 text-center text-xs text-zinc-500"
          >
            {{ t.orphaned.inspectEmpty }}
          </div>

          <div
            v-else
            class="max-h-52 overflow-y-auto sk-table-scroll flex flex-col gap-1 pr-0.5"
          >
            <div
              v-for="f in filteredInspectFiles"
              :key="f.relativePath"
              :title="f.relativePath"
              class="h-7 px-2 rounded border border-border bg-surface/60 flex items-center gap-2 text-micro min-w-0"
            >
              <span class="font-mono text-zinc-300 truncate flex-1 min-w-0">{{ f.relativePath }}</span>
              <span
                v-if="f.extension"
                class="font-mono text-badge px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-400 shrink-0"
              >
                {{ f.extension }}
              </span>
              <span
                class="font-mono tabular-nums shrink-0 whitespace-nowrap"
                :class="sizeClass(f.sizeBytes, 'text-zinc-300')"
              >
                {{ formatBytes(f.sizeBytes) }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
    </div>

    <!-- Temporary Bottom-Right Undo Toast -->
    <div
      v-if="undoToastItem"
      class="fixed bottom-12 right-5 z-40 rounded-lg border border-border bg-surface shadow-2xl px-3.5 py-2.5 flex items-center gap-3 text-xs"
    >
      <EyeOff class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="text-zinc-200 max-w-[240px] truncate">
        {{ t.orphaned.undoToastPrefix }}: <strong class="text-zinc-100">{{ undoToastItem.name }}</strong>
      </span>
      <button
        type="button"
        @click="undoLastIgnore"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-emerald-500/40 bg-emerald-500/15 text-emerald-300 font-semibold hover:bg-emerald-500/25 shrink-0 transition-colors"
      >
        <RotateCcw class="w-3 h-3" />
        <span>{{ t.orphaned.undoBtn }}</span>
      </button>
      <button
        type="button"
        @click="dismissUndoToast"
        class="text-zinc-500 hover:text-zinc-200"
        :aria-label="t.app.windowControls.dismiss"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    </div>

    <!-- Orphaned Folders Recycle Bin Confirmation Modal -->
    <ConfirmModal
      :open="confirmOpen"
      :title="hasRegistrySelected ? t.orphaned.confirmTitle : t.spaceRadar.confirmTrash.title"
      :body="hasRegistrySelected ? t.orphaned.confirmBody : t.spaceRadar.confirmTrash.body"
      :cancel-label="t.spaceRadar.confirmTrash.cancel"
      :confirm-label="hasRegistrySelected ? t.orphaned.confirmBtn : t.spaceRadar.confirmTrash.confirm"
      tone="danger"
      icon="shield"
      max-width="lg"
      @cancel="confirmOpen = false"
      @confirm="executeClean"
    >
      <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-44 overflow-y-auto">
        <li
          v-for="item in selectedList"
          :key="item.id"
          class="flex items-center justify-between gap-2 text-xs font-mono text-zinc-200"
        >
          <span class="truncate">{{ item.name }}</span>
          <span class="shrink-0 text-amber-300">
            {{ isRegistryItem(item) ? t.orphaned.registryBadge : formatBytes(item.sizeBytes) }}
          </span>
        </li>
      </ul>
    </ConfirmModal>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="t.cleanupProgress.orphansTitleRunning"
      :subtitle="t.orphaned.title"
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
      @close="progress.close"
    />

    <FloatingActionDock
      :sentinel="toolbarRef"
      :enabled="filterPill !== 'ignored'"
      :selected-count="selectedList.length"
      :selected-label="t.dock.selected"
      :selected-bytes="selectedBytes"
      :primary-label="busy ? (hasRegistrySelected ? t.spaceRadar.actions.cleaning : t.spaceRadar.actions.trashing) : cleanButtonLabel"
      primary-tone="danger"
      :primary-disabled="selectedList.length === 0 || loading || busy"
      :busy="loading || busy"
      :secondary-label="t.spaceRadar.actions.selectSafe"
      :clear-label="t.spaceRadar.actions.clear"
      :rescan-label="t.orphaned.scan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestClean"
      @secondary="selectSafe"
      @clear="selectedPaths = new Set()"
      @rescan="loadOrphans(true)"
    />
  </section>
</template>
