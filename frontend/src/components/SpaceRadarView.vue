<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ChevronRight,
  Clock,
  Copy,
  Cpu,
  ExternalLink,
  FileArchive,
  FolderOpen,
  Gamepad2,
  HardDrive,
  Loader2,
  Radar,
  RefreshCw,
  Trash2,
  X,
  Zap,
} from 'lucide-vue-next'
import {
  BrowseTargetFolder,
  CleanDevGamingCaches,
  InvalidateCache,
  RevealInExplorer,
  ScanDevGamingCaches,
  ScanDuplicateFiles,
  ScanSpaceRadar,
  TrashFiles,
} from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { getMessages, type Locale } from '../i18n'
import { localizeCacheGroup, localizeJunkCategory } from '../i18n/catalog'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import SpaceRadarDuplicatesPanel from './radar/SpaceRadarDuplicatesPanel.vue'
import SpaceRadarTreemap from './radar/SpaceRadarTreemap.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import CleanupRulesPopover from './ui/CleanupRulesPopover.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'
import SubTabBar from './ui/SubTabBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

type RadarSubTab = 'caches' | 'folders' | 'files' | 'downloads' | 'duplicates'

const HEAVY_RADAR_BYTES = 1024 * 1024 * 1024
const BREAKDOWN_PALETTE = [
  'bg-amber-400',
  'bg-emerald-500',
  'bg-sky-400',
  'bg-violet-400',
  'bg-rose-400',
  'bg-zinc-500',
]

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
  isElevated: boolean
}>()

const emit = defineEmits<{
  radarCount: [count: number]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
  settingsUpdated: [settings: system.AppSettings]
}>()

const t = computed(() => getMessages(props.locale))
const subTab = ref<RadarSubTab>('caches')
const rootPath = ref('')
const minFileMB = ref(100)
const report = ref<system.SpaceRadarReport | null>(null)
const cachesLoading = ref(false)
const treeScanning = ref(false)
const scanning = computed(() => cachesLoading.value || treeScanning.value)
const isNavigatingFolder = ref(false)
const activeCleanOp = ref<'devCaches' | 'trashFiles'>('devCaches')
const progress = useCleanupProgress(() => activeCleanOp.value, (active) => emit('busyChange', active))
const busy = computed(() => progress.running.value)
const errorMsg = ref('')
const rootRef = ref<HTMLElement | null>(null)
const toolbarRef = ref<HTMLElement | null>(null)
const cacheRange = useRangeSelection()
const fileRange = useRangeSelection()
const dupRange = useRangeSelection()

const dupMinMB = ref(1)
const dupLoading = ref(false)
const dupReport = ref<system.DuplicateScanReport | null>(null)
const dupScannedRoot = ref('')
const selectedDupPaths = ref<Set<string>>(new Set())
let scanSeq = 0
let pendingScanRoot: string | null = null
let dupScanSeq = 0
let pendingDupScan = false

useEscapeClearSelection(
  rootRef,
  () => {
    if (scanning.value || dupLoading.value || busy.value) return false
    if (subTab.value === 'caches') return selectedCacheIds.value.size > 0
    if (subTab.value === 'duplicates') return selectedDupPaths.value.size > 0
    if (subTab.value === 'files' || subTab.value === 'downloads') {
      return activeFileSelectionSet.value.size > 0
    }
    return false
  },
  handleDockClear
)

const selectedCacheIds = ref<Set<string>>(new Set())
const selectedLargeFilePaths = ref<Set<string>>(new Set())
const selectedDownloadPaths = ref<Set<string>>(new Set())
const confirmTrashOpen = ref(false)

const caches = computed(() => report.value?.devGamingCaches || [])
const heavyFolders = computed(() => report.value?.heavyFolders || [])
const largeFiles = computed(() => report.value?.largeFiles || [])
const oldDownloads = computed(() => report.value?.oldDownloads || [])
const activeScanEngine = computed(() =>
  subTab.value === 'duplicates' ? dupReport.value?.scanEngine : report.value?.scanEngine
)

const activeFileSelectionSet = computed(() =>
  subTab.value === 'downloads' ? selectedDownloadPaths.value : selectedLargeFilePaths.value
)

const totalCachesBytes = computed(() =>
  caches.value.reduce((sum, cat) => sum + (cat.sizeBytes || 0), 0)
)

const selectedCachesBytes = computed(() =>
  caches.value
    .filter((cat) => selectedCacheIds.value.has(cat.id))
    .reduce((sum, cat) => sum + (cat.sizeBytes || 0), 0)
)

const selectedFilesList = computed(() => {
  if (subTab.value === 'files') {
    return largeFiles.value.filter((item) => selectedLargeFilePaths.value.has(item.path))
  }
  if (subTab.value === 'downloads') {
    return oldDownloads.value.filter((item) => selectedDownloadPaths.value.has(item.path))
  }
  return []
})

const selectedFilesBytes = computed(() =>
  selectedFilesList.value.reduce((sum, f) => sum + (f.sizeBytes || 0), 0)
)

const dupGroups = computed(() => dupReport.value?.groups || [])
const allDupFiles = computed(() => dupGroups.value.flatMap((g) => g.files))
const selectedDupList = computed(() =>
  allDupFiles.value.filter((f) => selectedDupPaths.value.has(f.path))
)
const selectedDupBytes = computed(() =>
  selectedDupList.value.reduce((sum, f) => sum + (f.sizeBytes || 0), 0)
)

const trashCandidateList = computed(() =>
  subTab.value === 'duplicates' ? selectedDupList.value : selectedFilesList.value
)
const trashCandidateBytes = computed(() =>
  subTab.value === 'duplicates' ? selectedDupBytes.value : selectedFilesBytes.value
)
const fullySelectedDupGroups = computed(() =>
  dupGroups.value.filter(
    (g) => g.files.length > 0 && g.files.every((f) => selectedDupPaths.value.has(f.path))
  )
)

function keepNewestInFullySelectedGroups() {
  if (fullySelectedDupGroups.value.length === 0) return
  const next = new Set(selectedDupPaths.value)
  for (const grp of fullySelectedDupGroups.value) {
    if (grp.files[0]) {
      next.delete(grp.files[0].path)
    }
  }
  selectedDupPaths.value = next
  dupRange.resetAnchor()
}

const selectedCachesList = computed(() =>
  caches.value.filter((cat) => selectedCacheIds.value.has(cat.id))
)
const hasReviewCachesSelected = computed(() =>
  selectedCachesList.value.some((cat) => cat.risk !== 'safe')
)
const confirmCachesOpen = ref(false)

const maxFolderBytes = computed(() => {
  let max = 0
  for (const folder of heavyFolders.value) {
    if (folder.sizeBytes > max) max = folder.sizeBytes
  }
  return max || 1
})

const breadcrumbs = computed(() => {
  const raw = rootPath.value.trim()
  if (!raw) return [] as Array<{ label: string; path: string }>
  const parts = raw.replace(/[\\/]+$/, '').split(/[\\/]+/).filter(Boolean)
  if (parts.length === 0) return []

  const crumbs: Array<{ label: string; path: string }> = []
  let acc = ''
  parts.forEach((part, idx) => {
    if (idx === 0 && /^[a-zA-Z]:$/.test(part)) {
      acc = `${part}\\`
      crumbs.push({ label: acc, path: acc })
    } else if (idx === 0) {
      acc = part
      crumbs.push({ label: part, path: acc })
    } else {
      acc = acc.endsWith('\\') ? `${acc}${part}` : `${acc}\\${part}`
      crumbs.push({ label: part, path: acc })
    }
  })
  return crumbs
})

const cacheBreakdownSegments = computed(() => {
  const total = totalCachesBytes.value
  if (total <= 0) return []
  return caches.value
    .filter((cat) => (cat.sizeBytes || 0) > 0)
    .sort((a, b) => (b.sizeBytes || 0) - (a.sizeBytes || 0))
    .map((cat, idx) => ({
      cat,
      colorClass: BREAKDOWN_PALETTE[idx % BREAKDOWN_PALETTE.length],
      pct: Math.max(1.5, ((cat.sizeBytes || 0) / total) * 100),
      selected: selectedCacheIds.value.has(cat.id),
    }))
})

const selectedCachesSharePct = computed(() => {
  if (totalCachesBytes.value <= 0) return 0
  return Math.round((selectedCachesBytes.value / totalCachesBytes.value) * 100)
})

const activeTabHeadline = computed(() => {
  if (subTab.value === 'duplicates') {
    return {
      label: t.value.spaceRadar.duplicates.reclaimableLabel,
      bytes: dupReport.value?.reclaimableBytes || 0,
    }
  }
  if (subTab.value === 'folders') {
    return {
      label: t.value.spaceRadar.tabs.folders,
      bytes: heavyFolders.value.reduce((acc, f) => acc + (f.sizeBytes || 0), 0),
    }
  }
  if (subTab.value === 'files') {
    return {
      label: t.value.spaceRadar.tabs.files,
      bytes: largeFiles.value.reduce((acc, f) => acc + (f.sizeBytes || 0), 0),
    }
  }
  if (subTab.value === 'downloads') {
    return {
      label: t.value.spaceRadar.tabs.downloads,
      bytes: oldDownloads.value.reduce((acc, f) => acc + (f.sizeBytes || 0), 0),
    }
  }
  return {
    label: t.value.spaceRadar.stats.cacheTotal,
    bytes: totalCachesBytes.value,
  }
})

function sizeToneClass(bytes: number): string {
  if (bytes >= HEAVY_RADAR_BYTES) return 'text-amber-400 font-semibold'
  if (bytes > 0) return 'text-zinc-100'
  return 'text-zinc-500/60'
}

watch(subTab, (tab) => {
  fileRange.resetAnchor()
  const summary =
    tab === 'duplicates'
      ? t.value.spaceRadar.tabHints.duplicates
      : t.value.spaceRadar.tabHints[tab]
  emit('inspect', {
    title: t.value.spaceRadar.tabs[tab],
    tone: 'neutral',
    summary,
  })
  if (tab === 'duplicates' && (!dupReport.value || dupScannedRoot.value !== rootPath.value)) {
    void scanDuplicates()
  }
})

function selectSafeCaches() {
  const next = new Set<string>()
  for (const cat of caches.value) {
    if (cat.risk === 'safe' && (cat.sizeBytes > 0 || cat.fileCount > 0)) {
      next.add(cat.id)
    }
  }
  selectedCacheIds.value = next
  cacheRange.resetAnchor()
}

function formatDate(unixSec: number): string {
  if (!unixSec) return '—'
  return new Date(unixSec * 1000).toLocaleDateString()
}

function inspectCache(cat: system.JunkCategory) {
  const copy = localizeJunkCategory(t.value, cat)
  emit('inspect', {
    title: copy.name,
    badge: cat.risk === 'safe' ? t.value.badges.safe : t.value.badges.review,
    tone: cat.risk === 'safe' ? 'safe' : 'review',
    summary: copy.description,
    impact: `${cat.fileCount} ${t.value.quickClean.filesLabel} · ${formatBytes(cat.sizeBytes)}`,
    detail: cat.paths[0],
  })
}

function inspectFolder(folder: system.HeavyFolderItem) {
  emit('inspect', {
    title: folder.name,
    badge: formatBytes(folder.sizeBytes),
    tone: folder.sizeBytes >= HEAVY_RADAR_BYTES ? 'review' : 'neutral',
    summary: `${folder.fileCount.toLocaleString()} ${t.value.quickClean.filesLabel} · ${folder.path}`,
    detail: folder.path,
  })
}

function inspectFile(file: system.LargeFileItem) {
  emit('inspect', {
    title: file.name,
    badge: formatBytes(file.sizeBytes),
    tone: file.sizeBytes >= HEAVY_RADAR_BYTES ? 'review' : 'neutral',
    summary: `${formatDate(file.modifiedUnix)} · ${file.path}`,
    impact: file.isOldDownload ? t.value.spaceRadar.stats.oldDownloadsAge : undefined,
    detail: file.path,
  })
}

function onCacheCardClick(cat: system.JunkCategory, event?: MouseEvent | KeyboardEvent) {
  inspectCache(cat)
  const orderedIds = caches.value.map((c) => c.id)
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  selectedCacheIds.value = cacheRange.toggle(selectedCacheIds.value, orderedIds, cat.id, shift)
}

function onFileRowClick(file: system.LargeFileItem, event?: MouseEvent | KeyboardEvent) {
  inspectFile(file)
  if (window.getSelection()?.toString()) return
  const isDownloads = subTab.value === 'downloads'
  const list = isDownloads ? oldDownloads.value : largeFiles.value
  const orderedPaths = list.map((f) => f.path)
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  const targetRef = isDownloads ? selectedDownloadPaths : selectedLargeFilePaths
  targetRef.value = fileRange.toggle(
    targetRef.value,
    orderedPaths,
    file.path,
    shift
  )
}

function onFileRowKeyDown(file: system.LargeFileItem, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  onFileRowClick(file, event)
}

function inspectDuplicate(file: system.DuplicateFileItem, group: system.DuplicateGroup) {
  emit('inspect', {
    title: file.name,
    badge: formatBytes(file.sizeBytes),
    tone: 'review',
    summary: `${t.value.spaceRadar.duplicates.copiesTag.replace('{count}', String(group.files.length))} · ${formatDate(file.modifiedUnix)}`,
    detail: file.path,
  })
}

function onDupRowClick(
  file: system.DuplicateFileItem,
  group: system.DuplicateGroup,
  event?: MouseEvent | KeyboardEvent
) {
  inspectDuplicate(file, group)
  if (window.getSelection()?.toString()) return
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  selectedDupPaths.value = dupRange.toggle(
    selectedDupPaths.value,
    allDupFiles.value.map((f) => f.path),
    file.path,
    shift
  )
}

function selectDuplicateExtras(keepMode: 'newest' | 'oldest') {
  const next = new Set<string>()
  for (const grp of dupGroups.value) {
    if (grp.files.length < 2) continue
    const keepIdx = keepMode === 'newest' ? 0 : grp.files.length - 1
    grp.files.forEach((f, idx) => {
      if (idx !== keepIdx) {
        next.add(f.path)
      }
    })
  }
  selectedDupPaths.value = next
  dupRange.resetAnchor()
}

async function scanDuplicates() {
  if (busy.value) return
  if (dupLoading.value) {
    pendingDupScan = true
    return
  }
  const seq = ++dupScanSeq
  dupLoading.value = true
  errorMsg.value = ''
  selectedDupPaths.value = new Set()
  dupRange.resetAnchor()
  try {
    const res = await ScanDuplicateFiles(rootPath.value, dupMinMB.value)
    if (seq === dupScanSeq) {
      dupReport.value = res
      dupScannedRoot.value = res.rootPath || rootPath.value
    }
  } catch (err) {
    if (seq === dupScanSeq) {
      errorMsg.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    dupLoading.value = false
    if (pendingDupScan && !busy.value) {
      pendingDupScan = false
      void scanDuplicates()
    }
  }
}

function handleDockPrimary() {
  if (subTab.value === 'caches') {
    requestCleanCaches()
  } else {
    confirmTrashOpen.value = true
  }
}

function handleDockClear() {
  if (subTab.value === 'caches') {
    selectedCacheIds.value = new Set()
    cacheRange.resetAnchor()
  } else if (subTab.value === 'duplicates') {
    selectedDupPaths.value = new Set()
    dupRange.resetAnchor()
  } else if (subTab.value === 'downloads') {
    selectedDownloadPaths.value = new Set()
    fileRange.resetAnchor()
  } else {
    selectedLargeFilePaths.value = new Set()
    fileRange.resetAnchor()
  }
}

async function handleHeaderOrDockRescan() {
  if (subTab.value === 'duplicates') {
    void scanDuplicates()
  } else {
    await Promise.all([InvalidateCache('radar'), InvalidateCache('devCaches')]).catch(() => {})
    void loadDevCachesFast()
    void scan()
  }
}

async function loadDevCachesFast() {
  if (cachesLoading.value || busy.value) return
  cachesLoading.value = true
  try {
    const res = await ScanDevGamingCaches()
    if (!report.value) {
      report.value = system.SpaceRadarReport.createFrom({
        rootPath: rootPath.value,
        minFileBytes: minFileMB.value * 1024 * 1024,
        devGamingCaches: res || [],
        heavyFolders: [],
        largeFiles: [],
        oldDownloads: [],
        scannedFiles: 0,
        scanEngine: '',
      })
    } else {
      report.value = {
        ...report.value,
        devGamingCaches: res || [],
      }
    }
    selectSafeCaches()
    emit('radarCount', (report.value.devGamingCaches?.length || 0) + (report.value.largeFiles?.length || 0))
  } catch {
    // Full scan() surfaces error state if needed.
  } finally {
    cachesLoading.value = false
  }
}

async function scan(overrideRoot?: string) {
  if (busy.value) return
  if (treeScanning.value) {
    pendingScanRoot = typeof overrideRoot === 'string' ? overrideRoot : rootPath.value
    return
  }
  const previousRoot = rootPath.value.trim().toLowerCase()
  const isNewRoot =
    typeof overrideRoot === 'string' && overrideRoot.trim().toLowerCase() !== previousRoot
  if (typeof overrideRoot === 'string') {
    rootPath.value = overrideRoot
  }
  const seq = ++scanSeq
  treeScanning.value = true
  isNavigatingFolder.value = isNewRoot
  errorMsg.value = ''
  selectedLargeFilePaths.value = new Set()
  selectedDownloadPaths.value = new Set()
  fileRange.resetAnchor()
  try {
    const res = await ScanSpaceRadar(rootPath.value, minFileMB.value)
    if (seq !== scanSeq) return
    report.value = res
    if (res.rootPath) {
      rootPath.value = res.rootPath
    }
    selectSafeCaches()
    emit('radarCount', (res.devGamingCaches?.length || 0) + (res.largeFiles?.length || 0))
    if (subTab.value === 'duplicates') {
      void scanDuplicates()
    }
  } catch (err) {
    if (seq === scanSeq) {
      errorMsg.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    if (seq === scanSeq) {
      treeScanning.value = false
      isNavigatingFolder.value = false
    }
    if (pendingScanRoot !== null && !busy.value) {
      const nextRoot = pendingScanRoot
      pendingScanRoot = null
      void scan(nextRoot)
    }
  }
}

async function pickFolder() {
  errorMsg.value = ''
  try {
    const picked = await BrowseTargetFolder()
    if (picked) {
      await scan(picked)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function requestCleanCaches() {
  if (selectedCacheIds.value.size === 0 || busy.value) return
  confirmCachesOpen.value = true
}

async function executeCleanCaches() {
  confirmCachesOpen.value = false
  if (selectedCacheIds.value.size === 0 || busy.value) return
  const snapshot = caches.value
    .filter((cat) => selectedCacheIds.value.has(cat.id))
    .map((cat) => ({
      id: cat.id,
      name: localizeJunkCategory(t.value, cat).name,
      estimatedBytes: cat.sizeBytes || 0,
      status: 'pending' as const,
      freedBytes: 0,
      removedCount: 0,
      skippedCount: 0,
    }))
  if (snapshot.length === 0) return

  activeCleanOp.value = 'devCaches'
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const result = await CleanDevGamingCaches(snapshot.map((item) => item.id))
    progress.finish(result)
    emit('cleaned', result)
    await scan()
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

async function executeTrashFiles() {
  const fromDuplicates = subTab.value === 'duplicates'
  const targets = trashCandidateList.value
  confirmTrashOpen.value = false
  if (targets.length === 0 || busy.value) return
  const snapshot = targets.map((f) => ({
    id: f.path,
    name: f.name,
    estimatedBytes: f.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))

  activeCleanOp.value = 'trashFiles'
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const result = await TrashFiles(snapshot.map((item) => item.id))
    progress.finish(result)
    emit('cleaned', result)
    if (fromDuplicates) {
      await scanDuplicates()
    } else {
      await scan()
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

async function revealPath(target: string) {
  try {
    await RevealInExplorer(target)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

defineExpose({ reload: scan })

const fileSizeThresholdOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 100, label: '100 MB' },
  { value: 250, label: '250 MB' },
  { value: 500, label: '500 MB' },
  { value: 1024, label: '1 GB' },
])

const duplicateSizeOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 1, label: '1 MB' },
  { value: 10, label: '10 MB' },
  { value: 50, label: '50 MB' },
  { value: 100, label: '100 MB' },
])

onMounted(() => {
  void loadDevCachesFast()
  void scan()
})
</script>

<template>
  <div ref="rootRef" class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.spaceRadar.title"
      :subtitle="t.spaceRadar.subtitle"
      :meta="`${formatBytes(activeTabHeadline.bytes)}${(subTab === 'duplicates' ? dupReport : report) ? ` · ${((subTab === 'duplicates' ? dupReport?.scannedFiles : report?.scannedFiles) || 0).toLocaleString()} ${t.spaceRadar.stats.filesScanned}` : ''}`"
    >
      <template #actions>
        <span
          v-if="activeScanEngine === 'ntfs-mft'"
          :title="t.spaceRadar.stats.turboNtfsTooltip"
          class="inline-flex items-center gap-1.5 h-9 px-3 rounded-md border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 font-mono text-xs shrink-0"
        >
          <Zap class="w-3.5 h-3.5" />
          <span>{{ t.spaceRadar.stats.turboNtfsLabel }}</span>
        </span>

        <button
          type="button"
          :disabled="scanning || dupLoading || busy"
          @click="handleHeaderOrDockRescan()"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors shrink-0"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': scanning || dupLoading }" />
          <span>{{ subTab === 'duplicates' ? t.spaceRadar.duplicates.scanBtn : t.spaceRadar.rescan }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <div data-kb-scroll-root class="flex-1 min-h-0 overflow-y-auto pr-1 pb-2 flex flex-col gap-4">
    <!-- Sub-Tabs (Segmented Control) + Contextual Action Bar matching Quick Clean -->
    <div ref="toolbarRef" class="flex flex-wrap items-center justify-between gap-2.5">
      <SubTabBar
        :model-value="subTab"
        :tabs="[
          { id: 'caches', label: t.spaceRadar.tabs.caches, count: caches.length, icon: Gamepad2 },
          { id: 'folders', label: t.spaceRadar.tabs.folders, count: heavyFolders.length, icon: HardDrive },
          { id: 'files', label: t.spaceRadar.tabs.files, count: largeFiles.length, icon: FileArchive },
          { id: 'downloads', label: t.spaceRadar.tabs.downloads, count: oldDownloads.length, icon: Clock },
          { id: 'duplicates', label: t.spaceRadar.tabs.duplicates, count: dupReport ? dupGroups.length : null, icon: Copy },
        ]"
        :aria-label="t.spaceRadar.title"
        @update:model-value="subTab = $event as RadarSubTab"
      />

      <div v-if="subTab === 'caches'" class="flex flex-wrap items-center gap-2 text-xs">
        <CleanupRulesPopover
          :locale="locale"
          :settings="settings"
          :disabled="cachesLoading || busy"
          @settings-updated="emit('settingsUpdated', $event)"
          @hours-changed="loadDevCachesFast(); scan()"
          @error="errorMsg = $event"
        />
        <button
          type="button"
          :disabled="cachesLoading || busy"
          @click="selectSafeCaches"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.selectSafe }}
        </button>
        <button
          type="button"
          :disabled="cachesLoading || busy"
          @click="selectedCacheIds = new Set()"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.clear }}
        </button>
        <button
          type="button"
          :disabled="selectedCacheIds.size === 0 || selectedCachesBytes === 0 || cachesLoading || busy"
          @click="requestCleanCaches"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
        >
          <Loader2 v-if="busy" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>
            {{ busy ? t.spaceRadar.actions.cleaning : `${t.spaceRadar.actions.cleanCaches} (${formatBytes(selectedCachesBytes)})` }}
          </span>
        </button>
      </div>

      <div v-else-if="(subTab === 'files' || subTab === 'downloads') && selectedFilesList.length > 0" class="flex flex-wrap items-center gap-2 text-xs">
        <button
          type="button"
          :disabled="activeFileSelectionSet.size === 0 || busy"
          @click="handleDockClear()"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.clear }}
        </button>
        <button
          type="button"
          :disabled="selectedFilesList.length === 0 || scanning || busy"
          @click="confirmTrashOpen = true"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md border border-red-500/40 bg-red-500/15 text-red-300 text-ui font-semibold hover:bg-red-500/25 disabled:opacity-40"
        >
          <Loader2 v-if="busy" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>
            {{ busy ? t.spaceRadar.actions.trashing : `${t.spaceRadar.actions.trashSelected} (${formatBytes(selectedFilesBytes)})` }}
          </span>
        </button>
      </div>

      <div v-else-if="subTab === 'duplicates' && dupGroups.length > 0" class="flex flex-wrap items-center gap-2 text-xs">
        <button
          type="button"
          :disabled="dupLoading || busy"
          @click="selectDuplicateExtras('newest')"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.duplicates.keepNewestBtn }}
        </button>
        <button
          type="button"
          :disabled="dupLoading || busy"
          @click="selectDuplicateExtras('oldest')"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.duplicates.keepOldestBtn }}
        </button>
        <button
          v-if="selectedDupList.length > 0"
          type="button"
          :disabled="busy"
          @click="handleDockClear()"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.spaceRadar.actions.clear }}
        </button>
        <button
          type="button"
          :disabled="selectedDupList.length === 0 || dupLoading || busy"
          @click="confirmTrashOpen = true"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md border border-red-500/40 bg-red-500/15 text-red-300 text-ui font-semibold hover:bg-red-500/25 disabled:opacity-40"
        >
          <Loader2 v-if="busy" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>
            {{ busy ? t.spaceRadar.actions.trashing : `${t.spaceRadar.duplicates.trashDuplicates} (${formatBytes(selectedDupBytes)})` }}
          </span>
        </button>
      </div>
    </div>

    <!-- Root Path Breadcrumbs + Contextual Size Controls (hidden on global Dev & Gaming Caches) -->
    <div v-if="subTab !== 'caches'" class="flex flex-wrap items-center gap-2">
      <div class="relative flex-1 min-w-0 h-9 flex items-center gap-1.5 px-3 rounded-md border border-border bg-surface text-xs font-mono overflow-hidden">
        <FolderOpen class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
        <span class="text-zinc-500 shrink-0 mr-1">{{ t.spaceRadar.folderLabel }}:</span>
        <span v-if="breadcrumbs.length === 0" class="text-zinc-400">...</span>
        <template v-else>
          <template v-for="(crumb, idx) in breadcrumbs" :key="crumb.path">
            <ChevronRight v-if="idx > 0" class="w-3 h-3 text-zinc-500 shrink-0" />
            <button
              v-if="idx < breadcrumbs.length - 1"
              type="button"
              :disabled="scanning || busy"
              @click="scan(crumb.path)"
              class="text-zinc-400 hover:text-zinc-100 hover:underline underline-offset-2 shrink-0 disabled:opacity-50"
            >
              {{ crumb.label }}
            </button>
            <span v-else class="text-zinc-100 font-medium truncate select-text">{{ crumb.label }}</span>
          </template>
        </template>

        <div
          v-if="scanning || dupLoading"
          class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none"
        >
          <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
        </div>
      </div>

      <button
        type="button"
        :disabled="scanning || busy"
        @click="pickFolder"
        class="px-3 h-9 rounded-md border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
      >
        {{ t.spaceRadar.browseFolder }}
      </button>

      <button
        type="button"
        :disabled="scanning || busy"
        @click="scan('')"
        class="px-3 h-9 rounded-md border border-border bg-surface text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-40"
      >
        {{ t.spaceRadar.resetHome }}
      </button>

      <SakenSelect
        v-if="subTab === 'files'"
        v-model="minFileMB"
        :options="fileSizeThresholdOptions"
        size="md"
        surface="surface"
        :prefix="`${t.spaceRadar.thresholdLabel}:`"
        :icon="HardDrive"
        mono
        :min-menu-width="180"
        :disabled="busy"
        :title="t.spaceRadar.thresholdLabel"
        @change="scan()"
        class="w-auto min-w-[152px]"
      />

      <SakenSelect
        v-else-if="subTab === 'duplicates'"
        v-model="dupMinMB"
        :options="duplicateSizeOptions"
        size="md"
        surface="surface"
        :prefix="`${t.spaceRadar.duplicates.minSizeLabel}:`"
        :icon="Copy"
        mono
        :min-menu-width="180"
        :disabled="busy"
        :title="t.spaceRadar.duplicates.minSizeLabel"
        @change="scanDuplicates()"
        class="w-auto min-w-[152px]"
      />

      <span
        v-else-if="subTab === 'downloads'"
        class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-mono text-zinc-400"
      >
        <Clock class="w-3.5 h-3.5 shrink-0" />
        <span>{{ t.spaceRadar.stats.oldDownloadsAge }}</span>
      </span>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="handleHeaderOrDockRescan"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <!-- Indeterminate Progress Bar on Dev & Gaming Caches (matches Target Folder bar) -->
    <div
      v-if="subTab === 'caches' && cachesLoading"
      class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none"
    >
      <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
    </div>

    <!-- Loading / Folder Drill-Down Skeleton -->
    <div
      v-if="subTab === 'caches' ? (cachesLoading && caches.length === 0) : (treeScanning && (!report || isNavigatingFolder || !report.rootPath))"
      aria-busy="true"
      :aria-label="t.spaceRadar.scanning"
      class="flex flex-col gap-3"
    >
      <template v-if="subTab === 'caches'">
        <!-- Space Breakdown Placeholder Card -->
        <div class="rounded-lg border border-border bg-surface p-3.5 flex flex-col gap-2.5">
          <div class="flex items-center justify-between gap-3">
            <div class="h-3.5 w-32 rounded sk-skeleton" />
            <div class="h-3 w-28 rounded sk-skeleton-subtle" />
          </div>
          <div class="h-2 w-full rounded-full bg-canvas overflow-hidden flex gap-0.5">
            <div class="h-full w-2/5 rounded-l-full sk-skeleton-accent" />
            <div class="h-full w-1/4 sk-skeleton" style="--sk-delay: 80ms" />
            <div class="h-full w-1/6 sk-skeleton-subtle" style="--sk-delay: 140ms" />
          </div>
          <div class="flex flex-wrap items-center gap-4">
            <div v-for="idx in 4" :key="idx" class="flex items-center gap-1.5">
              <div class="w-2 h-2 rounded-full sk-skeleton" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              <div class="h-2.5 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
          <div
            v-for="idx in 6"
            :key="idx"
            class="rounded-lg border border-border bg-surface p-4 flex items-start gap-3"
          >
            <div class="w-4 h-4 rounded sk-skeleton mt-0.5 shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
            <div class="w-4 h-4 rounded sk-skeleton-subtle mt-0.5 shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
            <div class="flex-1 min-w-0 flex flex-col gap-2">
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-2 min-w-0 flex-1">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${32 + ((idx * 11) % 24)}%`, '--sk-delay': `${idx * 70}ms` }"
                  />
                  <div
                    v-if="idx % 2 === 1"
                    class="h-4 w-12 rounded-full sk-skeleton-subtle shrink-0"
                    :style="{ '--sk-delay': `${idx * 70}ms` }"
                  />
                </div>
                <div class="h-3.5 w-14 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
              </div>
              <div class="h-3 w-3/4 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 70}ms` }" />
              <div class="h-2.5 w-1/2 rounded sk-skeleton-subtle mt-0.5" :style="{ '--sk-delay': `${idx * 70}ms` }" />
            </div>
          </div>
        </div>
      </template>

      <template v-else-if="subTab === 'folders'">
        <div class="rounded-lg border border-border bg-surface p-3.5 flex flex-col gap-2.5">
          <div class="flex items-center justify-between gap-2">
            <div class="h-3.5 w-32 rounded sk-skeleton" />
            <div class="h-2.5 w-36 rounded sk-skeleton-subtle" />
          </div>
          <div class="flex flex-wrap gap-1.5">
            <div
              v-for="(tile, tIdx) in [
                { flex: 'flex-[3] min-w-[140px]', nameW: 'w-24', sizeW: 'w-14', accent: true },
                { flex: 'flex-[2] min-w-[140px]', nameW: 'w-20', sizeW: 'w-12', accent: false },
                { flex: 'flex-[1.5] min-w-[120px]', nameW: 'w-16', sizeW: 'w-12', accent: false },
                { flex: 'flex-1 min-w-[110px]', nameW: 'w-14', sizeW: 'w-10', accent: false },
              ]"
              :key="tIdx"
              class="h-16 rounded-md border border-border bg-canvas/70 px-3 py-2 flex flex-col justify-between"
              :class="tile.flex"
            >
              <div class="flex items-center justify-between gap-2">
                <div
                  class="h-3 rounded"
                  :class="[tile.nameW, tile.accent ? 'sk-skeleton-accent' : 'sk-skeleton']"
                  :style="{ '--sk-delay': `${tIdx * 80}ms` }"
                />
                <div
                  class="h-2.5 w-7 rounded sk-skeleton-subtle"
                  :style="{ '--sk-delay': `${tIdx * 80}ms` }"
                />
              </div>
              <div
                class="h-3 rounded"
                :class="[tile.sizeW, tile.accent ? 'sk-skeleton-accent' : 'sk-skeleton-subtle']"
                :style="{ '--sk-delay': `${tIdx * 80}ms` }"
              />
            </div>
          </div>
        </div>

        <div class="rounded-lg border border-border bg-surface divide-y divide-border">
          <div
            v-for="idx in 5"
            :key="idx"
            class="px-4 py-3 flex flex-col gap-2"
          >
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-3 min-w-0 flex-1">
                <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
                <div class="flex-1 min-w-0 flex flex-col gap-1.5">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${26 + ((idx * 13) % 24)}%`, '--sk-delay': `${idx * 70}ms` }"
                  />
                  <div
                    class="h-2.5 rounded sk-skeleton-subtle"
                    :style="{ width: `${42 + ((idx * 17) % 28)}%`, '--sk-delay': `${idx * 70}ms` }"
                  />
                </div>
              </div>
              <div class="flex items-center gap-2 shrink-0">
                <div class="h-3 w-14 rounded sk-skeleton-subtle hidden sm:block" :style="{ '--sk-delay': `${idx * 70}ms` }" />
                <div class="h-3.5 w-16 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 70}ms` }" />
                <div class="h-7 w-16 rounded-md sk-skeleton-subtle hidden md:block" :style="{ '--sk-delay': `${idx * 70}ms` }" />
                <div class="h-7 w-20 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 70}ms` }" />
              </div>
            </div>
            <div class="h-1 w-full rounded-full bg-canvas overflow-hidden">
              <div
                class="h-full rounded-full"
                :class="idx === 1 ? 'sk-skeleton-accent' : 'sk-skeleton-subtle'"
                :style="{ width: `${Math.max(12, 84 - idx * 14)}%`, '--sk-delay': `${idx * 70}ms` }"
              />
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="rounded-lg border border-border bg-surface divide-y divide-border">
          <div
            v-for="idx in 6"
            :key="idx"
            class="px-4 py-3 flex items-center justify-between gap-4"
          >
            <div class="flex items-center gap-3 min-w-0 flex-1">
              <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 65}ms` }" />
              <div class="w-4 h-4 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 65}ms` }" />
              <div class="flex-1 min-w-0 flex flex-col gap-1.5">
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${30 + ((idx * 13) % 28)}%`, '--sk-delay': `${idx * 65}ms` }"
                />
                <div
                  class="h-2.5 rounded sk-skeleton-subtle"
                  :style="{ width: `${46 + ((idx * 15) % 30)}%`, '--sk-delay': `${idx * 65}ms` }"
                />
              </div>
            </div>
            <div class="flex items-center gap-3 shrink-0">
              <div class="h-3 w-16 rounded sk-skeleton-subtle hidden sm:block" :style="{ '--sk-delay': `${idx * 65}ms` }" />
              <div class="h-3.5 w-16 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 65}ms` }" />
            </div>
          </div>
        </div>
      </template>
    </div>

    <!-- DEV & GAMING CACHES -->
    <template v-else-if="subTab === 'caches'">
      <div
        v-if="caches.length === 0"
        class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
      >
        {{ t.spaceRadar.empty.caches }}
      </div>
      <div v-else class="flex flex-col gap-3" :class="{ 'opacity-55 pointer-events-none transition-opacity': cachesLoading }">
        <!-- Segmented Space Breakdown Bar exclusively for Dev & Gaming Caches -->
        <div
          v-if="totalCachesBytes > 0"
          class="rounded-lg border border-border bg-surface px-4 py-3 flex flex-col gap-2.5"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span class="font-medium text-zinc-200">{{ t.quickClean.breakdownLabel }}</span>
            <span class="font-mono tabular-nums text-zinc-400">
              <span class="text-emerald-400 font-semibold">{{ formatBytes(selectedCachesBytes) }}</span>
              <span class="mx-1">/</span>
              <span>{{ formatBytes(totalCachesBytes) }}</span>
              <span class="text-zinc-500 ml-1.5">({{ selectedCachesSharePct }}%)</span>
            </span>
          </div>

          <div class="h-2.5 rounded-full bg-canvas overflow-hidden flex gap-[1.5px]">
            <div
              v-for="seg in cacheBreakdownSegments"
              :key="seg.cat.id"
              :style="{ width: `${seg.pct}%` }"
              :title="`${localizeJunkCategory(t, seg.cat).name}: ${formatBytes(seg.cat.sizeBytes)}`"
              @mouseenter="inspectCache(seg.cat)"
              class="h-full transition-opacity duration-200 first:rounded-l-full last:rounded-r-full"
              :class="[seg.colorClass, seg.selected ? 'opacity-100' : 'opacity-25']"
            />
          </div>

          <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-micro">
            <div
              v-for="seg in cacheBreakdownSegments"
              :key="`${seg.cat.id}-legend`"
              @mouseenter="inspectCache(seg.cat)"
              class="inline-flex items-center gap-1.5 transition-opacity"
              :class="seg.selected ? 'opacity-100' : 'opacity-50'"
            >
              <span class="w-2 h-2 rounded-full shrink-0" :class="seg.colorClass" />
              <span class="text-zinc-300 truncate max-w-[160px]">{{ localizeJunkCategory(t, seg.cat).name }}</span>
              <span class="font-mono tabular-nums text-zinc-400">{{ formatBytes(seg.cat.sizeBytes) }}</span>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
          <div
            v-for="cat in caches"
            :key="cat.id"
            role="checkbox"
            tabindex="0"
            :aria-checked="selectedCacheIds.has(cat.id)"
            @mouseenter="inspectCache(cat)"
            @click="onCacheCardClick(cat, $event)"
            @keydown.enter.prevent="onCacheCardClick(cat, $event)"
            @keydown.space.prevent="onCacheCardClick(cat, $event)"
            class="min-w-0 group rounded-lg border p-4 cursor-pointer transition-colors flex items-start gap-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
            :class="
              selectedCacheIds.has(cat.id)
                ? 'border-accent/50 bg-accent/[0.06] hover:bg-accent/[0.09]'
                : 'border-border bg-surface hover:bg-surfaceHover'
            "
          >
            <SakenCheckbox
              :interactive="false"
              :checked="selectedCacheIds.has(cat.id)"
              class="mt-0.5 shrink-0"
            />
            <Cpu v-if="cat.group === 'dev'" class="w-4 h-4 mt-0.5 text-emerald-400 shrink-0" />
            <Gamepad2 v-else class="w-4 h-4 mt-0.5 text-emerald-400 shrink-0" />

            <div class="flex-1 min-w-0">
              <div class="flex items-center justify-between gap-2">
                <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1">
                  <span class="text-sm font-medium text-zinc-100 truncate">{{ localizeJunkCategory(t, cat).name }}</span>
                  <span
                    v-if="cat.risk !== 'safe'"
                    class="text-badge px-1.5 py-0.2 rounded-full border border-amber-500/35 bg-amber-500/10 text-warning-text shrink-0"
                  >
                    {{ t.badges.review }}
                  </span>
                </div>
                <span class="font-mono text-xs tabular-nums shrink-0" :class="sizeToneClass(cat.sizeBytes)">{{ formatBytes(cat.sizeBytes) }}</span>
              </div>
              <p class="text-xs text-zinc-400 mt-1">{{ localizeJunkCategory(t, cat).description }}</p>
              <div class="mt-2 flex items-center justify-between gap-3 text-micro font-mono text-zinc-500">
                <div class="min-w-0 flex-1 truncate" :title="cat.paths[0] || ''">
                  <span class="text-zinc-400">{{ localizeCacheGroup(t, cat.group) }}</span>
                  <span> · {{ cat.fileCount }} {{ t.quickClean.filesLabel }} · </span>
                  <span class="text-zinc-400">{{ cat.paths[0] || '—' }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>

    <!-- HEAVY FOLDERS -->
    <template v-else-if="subTab === 'folders'">
      <div
        v-if="heavyFolders.length === 0"
        class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
      >
        {{ t.spaceRadar.empty.folders }}
      </div>
      <div v-else class="flex flex-col gap-3" :class="{ 'opacity-55 pointer-events-none transition-opacity': treeScanning }">
        <SpaceRadarTreemap
          :folders="heavyFolders"
          :locale="locale"
          :disabled="scanning || busy"
          @inspect="inspectFolder"
          @drill-down="scan($event)"
        />

        <div class="rounded-lg border border-border bg-surface divide-y divide-border">
        <article
          v-for="folder in heavyFolders"
          :key="folder.path"
          @mouseenter="inspectFolder(folder)"
          @click="inspectFolder(folder)"
          class="group px-4 py-3 hover:bg-surfaceHover sk-row-hover flex flex-col gap-2 transition-[background-color,box-shadow]"
        >
          <div class="flex items-center justify-between gap-3">
            <div class="flex items-center gap-2.5 min-w-0 flex-1">
              <FolderOpen class="w-4 h-4 text-emerald-400 shrink-0" />
              <div class="min-w-0 flex-1">
                <div class="text-row font-medium text-zinc-100 truncate">{{ folder.name }}</div>
                <div class="text-micro font-mono text-zinc-500 truncate select-text" :title="folder.path">{{ folder.path }}</div>
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <span class="font-mono text-xs tabular-nums text-zinc-400 whitespace-nowrap">{{ folder.fileCount.toLocaleString() }} {{ t.quickClean.filesLabel }}</span>
              <span class="font-mono text-ui tabular-nums font-semibold w-24 text-right" :class="sizeToneClass(folder.sizeBytes)">
                {{ formatBytes(folder.sizeBytes) }}
              </span>
              <button
                type="button"
                @click.stop="revealPath(folder.path)"
                class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 opacity-80 group-hover:opacity-100 shrink-0 transition-opacity"
              >
                <ExternalLink class="w-3 h-3" />
                <span>{{ t.spaceRadar.actions.reveal }}</span>
              </button>
              <button
                v-if="folder.fileCount > 0"
                type="button"
                :disabled="scanning || busy"
                @click.stop="scan(folder.path)"
                class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-accent/40 hover:bg-accent/10 hover:text-accent-text opacity-80 group-hover:opacity-100 disabled:opacity-40 shrink-0 transition-colors"
              >
                <Radar class="w-3 h-3" />
                <span>{{ t.spaceRadar.actions.inspectFolder }}</span>
              </button>
            </div>
          </div>

          <div class="h-1 w-full rounded-full bg-canvas overflow-hidden">
            <div
              class="h-full rounded-full"
              :class="folder.sizeBytes >= HEAVY_RADAR_BYTES ? 'bg-amber-400/80' : 'bg-emerald-500/80'"
              :style="{ width: `${Math.max(3, Math.round((folder.sizeBytes / maxFolderBytes) * 100))}%` }"
            />
          </div>
        </article>
        </div>
      </div>
    </template>

    <!-- DUPLICATE FILES -->
    <template v-else-if="subTab === 'duplicates'">
      <SpaceRadarDuplicatesPanel
        :groups="dupGroups"
        :loading="dupLoading"
        :selected-paths="selectedDupPaths"
        :locale="locale"
        @inspect="inspectDuplicate"
        @row-click="onDupRowClick"
        @reveal="revealPath"
      />
    </template>

    <!-- LARGE FILES OR FORGOTTEN DOWNLOADS -->
    <template v-else>
      <div
        v-if="(subTab === 'files' ? largeFiles : oldDownloads).length === 0"
        class="rounded-lg border border-border bg-surface py-14 px-6 flex flex-col items-center justify-center text-center text-xs font-mono text-zinc-500 gap-2"
      >
        <Clock v-if="subTab === 'downloads'" class="w-5 h-5 text-zinc-500/70" />
        <FileArchive v-else class="w-5 h-5 text-zinc-500/70" />
        <span>{{ subTab === 'files' ? t.spaceRadar.empty.files : t.spaceRadar.empty.downloads }}</span>
      </div>
      <div v-else class="rounded-lg border border-border bg-surface divide-y divide-border" :class="{ 'opacity-55 pointer-events-none transition-opacity': scanning }">
        <div
          v-for="file in subTab === 'files' ? largeFiles : oldDownloads"
          :key="file.path"
          role="checkbox"
          tabindex="0"
          :aria-checked="activeFileSelectionSet.has(file.path)"
          @mouseenter="inspectFile(file)"
          @click="onFileRowClick(file, $event)"
          @keydown.enter="onFileRowKeyDown(file, $event)"
          @keydown.space="onFileRowKeyDown(file, $event)"
          class="px-4 py-2.5 group cursor-pointer hover:bg-surfaceHover sk-row-hover flex items-center justify-between gap-3 transition-[background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/40"
          :class="{ 'sk-row-selected': activeFileSelectionSet.has(file.path) }"
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <SakenCheckbox
              size="sm"
              :interactive="false"
              :checked="activeFileSelectionSet.has(file.path)"
              class="shrink-0"
            />
            <FileArchive class="w-4 h-4 text-zinc-400 shrink-0" />
            <div class="min-w-0 flex-1">
              <div class="text-row font-medium text-zinc-100 truncate">{{ file.name }}</div>
              <div class="text-micro font-mono text-zinc-500 truncate select-text" :title="file.folder">
                {{ file.folder }}
              </div>
            </div>
          </div>

          <div class="flex items-center gap-3 shrink-0">
            <span class="font-mono text-xs tabular-nums text-zinc-400 hidden sm:inline">
              {{ formatDate(file.modifiedUnix) }}
            </span>
            <span class="font-mono text-ui tabular-nums font-semibold w-24 text-right" :class="sizeToneClass(file.sizeBytes)">
              {{ formatBytes(file.sizeBytes) }}
            </span>
            <button
              type="button"
              @click.stop="revealPath(file.path)"
              class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 opacity-80 group-hover:opacity-100 transition-opacity"
            >
              <ExternalLink class="w-3 h-3" />
              <span>{{ t.spaceRadar.actions.reveal }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
    </div>

    <!-- Recycle Bin Confirmation Modal -->
    <ConfirmModal
      :open="confirmTrashOpen"
      :title="t.spaceRadar.confirmTrash.title"
      :body="t.spaceRadar.confirmTrash.body"
      :cancel-label="t.spaceRadar.confirmTrash.cancel"
      :confirm-label="`${t.spaceRadar.confirmTrash.confirm} (${formatBytes(trashCandidateBytes)})`"
      :confirm-disabled="subTab === 'duplicates' && fullySelectedDupGroups.length > 0"
      tone="danger"
      icon="alert"
      max-width="lg"
      @cancel="confirmTrashOpen = false"
      @confirm="executeTrashFiles"
    >
      <div class="flex flex-col gap-2.5">
        <div
          v-if="subTab === 'duplicates' && fullySelectedDupGroups.length > 0"
          role="alert"
          class="rounded-md border border-red-500/40 bg-red-500/10 p-3 flex flex-col gap-2 text-xs text-danger-text"
        >
          <p class="leading-relaxed">
            {{ t.spaceRadar.duplicates.allCopiesBlockedMsg.replace('{count}', String(fullySelectedDupGroups.length)) }}
          </p>
          <div>
            <button
              type="button"
              @click="keepNewestInFullySelectedGroups"
              class="px-2.5 h-7 rounded border border-border bg-surface text-xs font-medium text-zinc-100 hover:bg-surfaceHover transition-colors"
            >
              {{ t.spaceRadar.duplicates.keepOnePerGroupBtn }}
            </button>
          </div>
        </div>

        <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-44 overflow-y-auto">
          <li
            v-for="item in trashCandidateList"
            :key="item.path"
            class="flex items-start justify-between gap-2 text-xs font-mono text-zinc-200"
          >
            <div class="min-w-0 flex-1">
              <div class="truncate">{{ item.name }}</div>
              <div class="text-micro text-zinc-500 truncate">{{ item.folder }}</div>
            </div>
            <span class="shrink-0 text-amber-300">{{ formatBytes(item.sizeBytes) }}</span>
          </li>
        </ul>
      </div>
    </ConfirmModal>

    <!-- Dev & Gaming Caches Confirmation Modal -->
    <ConfirmModal
      :open="confirmCachesOpen"
      :title="t.spaceRadar.confirmCaches.title"
      :body="
        settings.junkDeleteToBin
          ? t.spaceRadar.confirmCaches.bodyRecycle
          : t.spaceRadar.confirmCaches.bodyPermanent
      "
      :cancel-label="t.spaceRadar.confirmCaches.cancel"
      :confirm-label="`${t.spaceRadar.confirmCaches.confirm} (${formatBytes(selectedCachesBytes)})`"
      :tone="hasReviewCachesSelected ? 'warning' : 'accent'"
      :icon="hasReviewCachesSelected ? 'alert' : 'shield'"
      max-width="lg"
      @cancel="confirmCachesOpen = false"
      @confirm="executeCleanCaches"
    >
      <div class="flex flex-col gap-2">
        <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-44 overflow-y-auto">
          <li
            v-for="item in selectedCachesList"
            :key="item.id"
            class="flex items-center justify-between gap-2 text-xs font-mono"
            :class="item.risk === 'safe' ? 'text-zinc-200' : 'text-amber-300'"
          >
            <span class="truncate">{{ localizeJunkCategory(t, item).name }}</span>
            <span class="shrink-0">{{ formatBytes(item.sizeBytes) }}</span>
          </li>
        </ul>
        <p v-if="hasReviewCachesSelected" class="text-micro text-amber-300 leading-relaxed">
          {{ t.spaceRadar.confirmCaches.reviewNote }}
        </p>
      </div>
    </ConfirmModal>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="
        activeCleanOp === 'trashFiles'
          ? t.cleanupProgress.trashTitleRunning
          : t.cleanupProgress.devCachesTitleRunning
      "
      :subtitle="
        activeCleanOp === 'trashFiles'
          ? t.quickClean.rules.recycleOption
          : `${t.spaceRadar.tabs.caches} · ${settings.junkDeleteToBin ? t.quickClean.rules.recycleOption : t.quickClean.rules.permanentOption}`
      "
      :items="progress.rows.value"
      :completed-count="progress.completedCount.value"
      :total-count="progress.totalCount.value"
      :freed-bytes="progress.freedBytes.value"
      :removed-count="progress.removedCount.value"
      :skipped-count="progress.skippedCount.value"
      :elapsed-ms="progress.elapsedMs.value"
      :eta-seconds="progress.etaSeconds.value"
      :errors="progress.errors.value"
      @cancel="progress.cancel"
      @close="progress.close"
    />

    <FloatingActionDock
      :sentinel="toolbarRef"
      :enabled="
        subTab === 'caches' ||
        (subTab === 'files' && largeFiles.length > 0) ||
        (subTab === 'downloads' && oldDownloads.length > 0) ||
        (subTab === 'duplicates' && dupGroups.length > 0)
      "
      :selected-count="
        subTab === 'caches'
          ? selectedCacheIds.size
          : subTab === 'duplicates'
            ? selectedDupList.length
            : selectedFilesList.length
      "
      :selected-label="t.dock.selected"
      :selected-bytes="
        subTab === 'caches'
          ? selectedCachesBytes
          : subTab === 'duplicates'
            ? selectedDupBytes
            : selectedFilesBytes
      "
      :primary-label="
        subTab === 'caches'
          ? busy
            ? t.spaceRadar.actions.cleaning
            : t.spaceRadar.actions.cleanCaches
          : busy
            ? t.spaceRadar.actions.trashing
            : subTab === 'duplicates'
              ? t.spaceRadar.duplicates.trashDuplicates
              : t.spaceRadar.actions.trashSelected
      "
      :primary-tone="subTab === 'caches' ? 'accent' : 'danger'"
      :primary-disabled="
        subTab === 'caches'
          ? selectedCacheIds.size === 0 || selectedCachesBytes === 0 || cachesLoading || busy
          : subTab === 'duplicates'
            ? selectedDupList.length === 0 || dupLoading || busy
            : selectedFilesList.length === 0 || treeScanning || busy
      "
      :busy="(subTab === 'caches' ? cachesLoading : subTab === 'duplicates' ? dupLoading : treeScanning) || busy"
      :secondary-label="
        subTab === 'caches'
          ? t.spaceRadar.actions.selectSafe
          : subTab === 'duplicates'
            ? t.spaceRadar.duplicates.keepNewestBtn
            : undefined
      "
      :clear-label="t.spaceRadar.actions.clear"
      :rescan-label="subTab === 'duplicates' ? t.spaceRadar.duplicates.scanBtn : t.spaceRadar.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="handleDockPrimary"
      @secondary="subTab === 'duplicates' ? selectDuplicateExtras('newest') : selectSafeCaches()"
      @clear="handleDockClear"
      @rescan="handleHeaderOrDockRescan()"
    />
  </div>
</template>
