<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, triggerRef, watch } from 'vue'
import {
  AlertTriangle,
  AppWindow,
  ArrowDown,
  ArrowDownAZ,
  ArrowDownUp,
  ArrowUp,
  Building2,
  Copy,
  Cpu,
  Download,
  ExternalLink,
  HardDrive,
  LayoutGrid,
  List,
  Lock,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Table2,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  DisableWindowsFeature,
  GetWindowsAppsInstant,
  GetWindowsFeatures,
  GetWindowsUpdates,
  InvalidateCache,
  OpenExternalURL,
  PrefetchTab,
  RemoveWindowsApp,
  RemoveWindowsApps,
  ScanBatchWindowsAppLeftovers,
  ScanWindowsAppLeftovers,
  UninstallWindowsUpdate,
} from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { copyTextToClipboard } from '../composables/useClipboard'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useRestorePointSession } from '../composables/useRestorePointSession'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { useToast } from '../composables/useToast'
import { useViewMode } from '../composables/useViewMode'
import { getMessages, type Locale } from '../i18n'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes, formatHeavySizeLabel } from '../utils/format'
import { hasOpenModals } from '../utils/modalStack'
import type { InspectorInfo } from './InspectorBar.vue'
import BatchSelectionBar from './ui/BatchSelectionBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import SubTabBar from './ui/SubTabBar.vue'
import ToastBanner from './ui/ToastBanner.vue'
import WindowsFeaturesTab from './windows/WindowsFeaturesTab.vue'
import WindowsRemovalModal from './windows/WindowsRemovalModal.vue'
import WindowsUpdatesTab from './windows/WindowsUpdatesTab.vue'
import type { PendingWindowsRemoval, WindowsRemovalFlowState } from './windows/types'
import WorkspaceHeader from './WorkspaceHeader.vue'

type WindowsSubTab = 'store' | 'features' | 'updates'
type UWPFilter = 'all' | 'safe' | 'caution' | 'heavy'
type UWPSort = 'name' | 'size' | 'company'
type SortDir = 'asc' | 'desc'

interface WindowsContextMenuState {
  target: PendingWindowsRemoval
  x: number
  y: number
}

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
  isElevated: boolean
}>()

const emit = defineEmits<{
  windowsAppsCount: [count: number]
  removed: [app: system.WindowsApp]
  busyChange: [active: boolean]
  openLeftovers: [payload: { subject: string; items: system.LeftoverItem[]; createBackup?: boolean }]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
  openQuickClean: []
}>()

const t = computed(() => getMessages(props.locale))
const showLabels = computed(() => props.settings.showButtonLabels !== false)

const heavyThresholdMB = computed(() => props.settings.windowsAppsHeavyThresholdMB ?? 100)
const heavyThresholdBytes = computed(() => (heavyThresholdMB.value > 0 ? heavyThresholdMB.value * 1024 * 1024 : 0))
const heavyPillLabel = computed(() =>
  formatHeavySizeLabel(
    heavyThresholdMB.value,
    t.value.windowsApps.filters.heavyPrefix,
    t.value.windowsApps.filters.heavy
  )
)

const subTab = ref<WindowsSubTab>('store')
const apps = shallowRef<system.WindowsApp[]>([])
const features = ref<system.WindowsFeature[]>([])
const updates = ref<system.WindowsUpdateItem[]>([])
const featuresLoaded = ref(false)
const updatesLoaded = ref(false)
const loading = ref(false)
const loadingFeatures = ref(false)
const loadingUpdates = ref(false)
const statusMsg = ref('')
const errorMsg = ref('')
const searchQuery = ref('')
const filterPill = ref<UWPFilter>('all')
const sortBy = ref<UWPSort>('name')
const sortDir = ref<SortDir>('asc')
const { viewMode, isDefaultViewMode } = useViewMode(() => props.settings.defaultViewMode)
const filtersOpen = ref(false)
const filtersMenuRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)
const selectedIds = ref<Set<string>>(new Set())
const rangeSelection = useRangeSelection()
const batchConfirmOpen = ref(false)
const batchWantRestorePoint = ref(false)
const batchWantLeftoverScan = ref(true)
const batchRestoreRunning = ref(false)
const pendingRemoval = ref<PendingWindowsRemoval | null>(null)
const wantRestorePoint = ref(false)
const wantLeftoverScan = ref(true)
const {
  sessionRestorePointCreated,
  sessionRestorePointTime,
  refreshSessionRestorePoint,
  createSessionRestorePoint,
} = useRestorePointSession()
const removalFlow = ref<WindowsRemovalFlowState | null>(null)
const contextMenu = ref<WindowsContextMenuState | null>(null)
const contextMenuRef = ref<HTMLElement | null>(null)
const { toastMessage, showToast } = useToast(2400)

const batchProgress = useCleanupProgress('windowsAppsBatch', () => {
  emit('busyChange', Boolean(removalFlow.value) || batchProgress.running.value || batchRestoreRunning.value)
})

const isBusy = computed(() =>
  Boolean(removalFlow.value) || batchProgress.running.value || batchRestoreRunning.value
)

watch(isBusy, (active) => emit('busyChange', active))

useSearchShortcut(searchInputRef)

watch([filterPill, searchQuery, sortBy, sortDir], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => subTab.value === 'store' && selectedIds.value.size > 0 && !isBusy.value && !filtersOpen.value && !batchConfirmOpen.value,
  clearSelection
)

const hasActiveSecondaryFilters = computed(
  () => sortBy.value !== 'name' || sortDir.value !== 'asc' || !isDefaultViewMode.value
)

function defaultSortDir(col: UWPSort): SortDir {
  return col === 'size' ? 'desc' : 'asc'
}

function toggleColumnSort(col: UWPSort) {
  if (sortBy.value === col) {
    sortDir.value = sortDir.value === 'asc' ? 'desc' : 'asc'
    return
  }
  sortBy.value = col
  sortDir.value = defaultSortDir(col)
}

function handleDocClickFilters(event: MouseEvent) {
  if (!filtersOpen.value || !filtersMenuRef.value) return
  const target = event.target as HTMLElement | null
  if (target?.closest('[data-saken-select-menu]')) return
  if (!filtersMenuRef.value.contains(event.target as Node)) {
    filtersOpen.value = false
  }
}

const uwpSortOptions = computed<SakenSelectOption<UWPSort>[]>(() => [
  { value: 'name', label: t.value.windowsApps.sort.name, icon: ArrowDownAZ },
  { value: 'size', label: t.value.windowsApps.sort.size, icon: HardDrive },
  { value: 'company', label: t.value.windowsApps.sort.company, icon: Building2 },
])

const activeSearchPlaceholder = computed(() => {
  if (subTab.value === 'features') return t.value.windowsApps.searchPlaceholderFeatures
  if (subTab.value === 'updates') return t.value.windowsApps.searchPlaceholderUpdates
  return t.value.windowsApps.searchPlaceholder
})

watch(subTab, (tab) => {
  if (tab === 'features') {
    emit('inspect', {
      title: t.value.windowsApps.subTabs.features,
      tone: 'neutral',
      summary: t.value.windowsApps.features.subtitle,
    })
    if (!featuresLoaded.value) {
      void loadFeatures()
    }
    return
  }
  if (tab === 'updates') {
    emit('inspect', {
      title: t.value.windowsApps.subTabs.updates,
      tone: 'neutral',
      summary: t.value.windowsApps.updates.subtitle,
    })
    if (!updatesLoaded.value) {
      void loadUpdates()
    }
    return
  }
  emit('inspect', {
    title: t.value.inspector.tabs.windowsApps.title,
    tone: 'neutral',
    summary: t.value.inspector.tabs.windowsApps.summary,
    impact: t.value.inspector.tabs.windowsApps.impact,
  })
})

watch(heavyThresholdBytes, (bytes) => {
  if (bytes === 0 && filterPill.value === 'heavy') {
    filterPill.value = 'all'
  }
})

const counts = computed(() => {
  let safe = 0
  let caution = 0
  let heavy = 0
  const heavyMin = heavyThresholdBytes.value
  for (const app of apps.value) {
    if (app.safety === 'safe') safe++
    else if (app.safety === 'caution') caution++
    if (heavyMin > 0 && (app.sizeBytes || 0) >= heavyMin) heavy++
  }
  return {
    all: apps.value.length,
    safe,
    caution,
    heavy,
  }
})

const filterPills = computed<Array<{ id: UWPFilter; label: string; count: number }>>(() => {
  const list: Array<{ id: UWPFilter; label: string; count: number }> = [
    { id: 'all', label: t.value.windowsApps.filters.all, count: counts.value.all },
    { id: 'safe', label: t.value.windowsApps.filters.safe, count: counts.value.safe },
    { id: 'caution', label: t.value.windowsApps.filters.caution, count: counts.value.caution },
  ]
  if (heavyThresholdBytes.value > 0) {
    list.push({ id: 'heavy', label: heavyPillLabel.value, count: counts.value.heavy })
  }
  return list
})

const filteredApps = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const heavyMin = heavyThresholdBytes.value
  const list = apps.value.filter((app) => {
    if (filterPill.value === 'safe' && app.safety !== 'safe') return false
    if (filterPill.value === 'caution' && app.safety !== 'caution') return false
    if (filterPill.value === 'heavy' && (heavyMin === 0 || (app.sizeBytes || 0) < heavyMin)) return false
    if (!q) return true
    return (
      app.name.toLowerCase().includes(q) ||
      app.packageName.toLowerCase().includes(q) ||
      app.publisher.toLowerCase().includes(q)
    )
  })

  const dir = sortDir.value === 'asc' ? 1 : -1

  return [...list].sort((a, b) => {
    if (sortBy.value === 'size') {
      const sa = a.sizeBytes || 0
      const sb = b.sizeBytes || 0
      if ((sa > 0) !== (sb > 0)) return sa > 0 ? -1 : 1
      return (sa - sb) * dir || a.name.localeCompare(b.name)
    }
    if (sortBy.value === 'company') {
      const hasA = Boolean(a.publisher?.trim())
      const hasB = Boolean(b.publisher?.trim())
      if (hasA !== hasB) return hasA ? -1 : 1
      const cmp = (a.publisher || '').toLowerCase().localeCompare((b.publisher || '').toLowerCase())
      return cmp !== 0 ? cmp * dir : a.name.localeCompare(b.name)
    }
    return a.name.localeCompare(b.name) * dir
  })
})

function appInitial(name: string): string {
  const clean = (name || '?').trim()
  return clean ? clean[0].toUpperCase() : '?'
}

function inspectApp(app: system.WindowsApp) {
  let tone: InspectorInfo['tone'] = 'safe'
  let badge = t.value.badges.safe
  if (app.safety === 'protected') {
    tone = 'danger'
    badge = t.value.badges.protected
  } else if (app.safety === 'caution') {
    tone = 'review'
    badge = t.value.badges.caution
  }

  emit('inspect', {
    title: app.name,
    badge: `${badge} · v${app.version}`,
    tone,
    summary: `${app.publisher || 'Microsoft'} · ${app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : t.value.uninstaller.meta.unknownSize}`,
    impact: app.safetyReason,
    detail: app.packageFullName,
  })
}

function inspectFeature(feat: system.WindowsFeature) {
  let tone: InspectorInfo['tone'] = 'safe'
  let safetyLabel = t.value.badges.safe
  if (feat.safety === 'protected') {
    tone = 'danger'
    safetyLabel = t.value.badges.protected
  } else if (feat.safety === 'caution') {
    tone = 'review'
    safetyLabel = t.value.badges.caution
  }

  emit('inspect', {
    title: feat.displayName,
    badge: safetyLabel,
    tone,
    summary: `${feat.name} · ${safetyLabel}`,
    impact: feat.safetyReason,
    detail: feat.state,
  })
}

function inspectUpdate(upd: system.WindowsUpdateItem) {
  const kind = upd.description || t.value.windowsApps.updates.defaultKind
  emit('inspect', {
    title: upd.hotFixId,
    badge: kind,
    tone: 'neutral',
    summary: `${kind} · ${upd.installedOn || '—'}`,
    impact: t.value.windowsApps.updates.subtitle,
    detail: upd.caption,
  })
}

interface WindowsAppSizePatch {
  id: string
  sizeBytes: number
}

let stopUWPPatchListener: (() => void) | null = null

function applyUWPPatchBatch(patches: WindowsAppSizePatch[]) {
  if (!Array.isArray(patches) || patches.length === 0 || apps.value.length === 0) return
  const byId = new Map<string, number>()
  for (const p of patches) {
    if (p?.id) byId.set(p.id, p.sizeBytes)
  }
  if (byId.size === 0) return
  let touched = false
  for (const app of apps.value) {
    const nextSize = byId.get(app.id)
    if (nextSize !== undefined && app.sizeBytes !== nextSize) {
      app.sizeBytes = nextSize
      touched = true
    }
  }
  if (touched) {
    triggerRef(apps)
  }
}

function clearAppIcon(app: system.WindowsApp) {
  if (!app.iconDataUri) return
  app.iconDataUri = ''
  triggerRef(apps)
}

const removableFilteredApps = computed(() =>
  filteredApps.value.filter((app) => app.safety !== 'protected')
)

const selectedStoreApps = computed(() =>
  apps.value.filter((app) => selectedIds.value.has(app.id) && app.safety !== 'protected')
)

const selectedTotalBytes = computed(() =>
  selectedStoreApps.value.reduce((sum, app) => sum + (app.sizeBytes > 0 ? app.sizeBytes : 0), 0)
)

const selectedCautionCount = computed(() =>
  selectedStoreApps.value.filter((app) => app.safety === 'caution').length
)

const allFilteredSelected = computed(
  () =>
    removableFilteredApps.value.length > 0 &&
    removableFilteredApps.value.every((app) => selectedIds.value.has(app.id))
)

function clearSelection() {
  selectedIds.value = new Set()
  rangeSelection.resetAnchor()
}

function toggleSelectAllFiltered() {
  const next = new Set(selectedIds.value)
  if (allFilteredSelected.value) {
    for (const app of removableFilteredApps.value) {
      next.delete(app.id)
    }
  } else {
    for (const app of removableFilteredApps.value) {
      next.add(app.id)
    }
  }
  selectedIds.value = next
}

function onStoreRowClick(app: system.WindowsApp, event?: MouseEvent | KeyboardEvent) {
  inspectApp(app)
  if (event && isInteractiveEventTarget(event.target, event.currentTarget)) return
  if (app.safety === 'protected' || isBusy.value) return
  if (window.getSelection()?.toString()) return
  const orderedIds = removableFilteredApps.value.map((item) => item.id)
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  selectedIds.value = rangeSelection.toggle(selectedIds.value, orderedIds, app.id, shift)
}

async function loadApps(force = false) {
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('windowsApps')
    }
    const res = await GetWindowsAppsInstant()
    apps.value = res || []
    const validIds = new Set(apps.value.filter((a) => a.safety !== 'protected').map((a) => a.id))
    if (selectedIds.value.size > 0) {
      const next = new Set<string>()
      for (const id of selectedIds.value) {
        if (validIds.has(id)) next.add(id)
      }
      selectedIds.value = next
    }
    emit('windowsAppsCount', apps.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

const filteredFeatures = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return features.value
  return features.value.filter(
    (f) => f.displayName.toLowerCase().includes(q) || f.name.toLowerCase().includes(q)
  )
})

const filteredUpdates = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return updates.value
  return updates.value.filter(
    (u) => u.hotFixId.toLowerCase().includes(q) || u.description.toLowerCase().includes(q)
  )
})

async function loadFeatures(force = false) {
  loadingFeatures.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('windowsFeatures')
    }
    features.value = (await GetWindowsFeatures()) || []
    featuresLoaded.value = true
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingFeatures.value = false
  }
}

async function loadUpdates(force = false) {
  loadingUpdates.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('windowsUpdates')
    }
    updates.value = (await GetWindowsUpdates()) || []
    updatesLoaded.value = true
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingUpdates.value = false
  }
}

async function openExternalSupportUrl(url: string) {
  if (!url) return
  try {
    await OpenExternalURL(url)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function targetDisplayName(target: PendingWindowsRemoval): string {
  if (target.kind === 'store') return target.app.name
  if (target.kind === 'feature') return target.feature.displayName
  return target.update.hotFixId
}

function targetIdentifier(target: PendingWindowsRemoval): string {
  if (target.kind === 'store') return target.app.packageFullName
  if (target.kind === 'feature') return target.feature.name
  return target.update.hotFixId
}

function isTargetProtected(target: PendingWindowsRemoval): boolean {
  if (target.kind === 'store') return target.app.safety === 'protected'
  if (target.kind === 'feature') return target.feature.safety === 'protected'
  return false
}

function needsCautionWarning(target: PendingWindowsRemoval): boolean {
  if (target.kind === 'feature' || target.kind === 'update') return true
  return target.app.safety === 'caution'
}

const pendingMeta = computed(() => {
  const target = pendingRemoval.value
  const m = t.value.windowsApps.modal
  if (!target) return null
  if (target.kind === 'store') {
    const app = target.app
    return {
      title: targetDisplayName(target),
      badge: m.storeBadge,
      idLabel: m.pkgIdLabel,
      idValue: targetIdentifier(target),
      commandPreview: `PowerShell: Remove-AppxPackage -Package '${app.packageFullName}'`,
      subtitleParts: [
        app.version ? `v${app.version}` : '',
        app.publisher || 'Microsoft',
        app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : t.value.uninstaller.meta.unknownSize,
      ].filter(Boolean),
      warningTitle: app.safety === 'caution' ? m.cautionBannerTitle : '',
      warningBody: app.safety === 'caution' ? `${m.cautionStoreWarning}${app.safetyReason ? ` (${app.safetyReason})` : ''}` : '',
      confirmLabel: m.confirmStoreBtn,
      isCaution: app.safety === 'caution',
    }
  }
  if (target.kind === 'feature') {
    const feat = target.feature
    return {
      title: targetDisplayName(target),
      badge: m.featureBadge,
      idLabel: m.featureIdLabel,
      idValue: targetIdentifier(target),
      commandPreview: `DISM /Online /Disable-Feature /FeatureName:${feat.name} /NoRestart`,
      subtitleParts: ['Windows DISM', feat.state].filter(Boolean),
      warningTitle: m.cautionBannerTitle,
      warningBody: feat.safety === 'caution' && feat.safetyReason ? `${m.cautionFeatureWarning} (${feat.safetyReason})` : m.cautionFeatureWarning,
      confirmLabel: m.confirmFeatureBtn,
      isCaution: true,
    }
  }
  const upd = target.update
  return {
    title: upd.hotFixId,
    badge: m.updateBadge,
    idLabel: m.kbIdLabel,
    idValue: upd.caption || upd.hotFixId,
    commandPreview: `wusa.exe /uninstall /kb:${upd.hotFixId.replace(/^KB/i, '')}`,
    subtitleParts: [upd.description || t.value.windowsApps.updates.defaultKind, upd.installedOn].filter(Boolean),
    warningTitle: m.cautionBannerTitle,
    warningBody: m.cautionUpdateWarning,
    confirmLabel: m.confirmUpdateBtn,
    isCaution: true,
  }
})

async function openContextMenu(event: MouseEvent, target: PendingWindowsRemoval) {
  filtersOpen.value = false
  if (target.kind === 'store') inspectApp(target.app)
  else if (target.kind === 'feature') inspectFeature(target.feature)
  else inspectUpdate(target.update)

  const pad = 10
  const estWidth = 240
  const estHeight = 110
  const x = Math.max(pad, Math.min(event.clientX, window.innerWidth - estWidth - pad))
  const y = Math.max(pad, Math.min(event.clientY, window.innerHeight - estHeight - pad))
  contextMenu.value = { target, x, y }

  await nextTick()
  const el = contextMenuRef.value
  if (!el || !contextMenu.value) return
  const rect = el.getBoundingClientRect()
  contextMenu.value = {
    ...contextMenu.value,
    x: Math.max(pad, Math.min(contextMenu.value.x, window.innerWidth - rect.width - pad)),
    y: Math.max(pad, Math.min(contextMenu.value.y, window.innerHeight - rect.height - pad)),
  }
}

function closeContextMenu() {
  contextMenu.value = null
}

async function copyContextTargetId() {
  const menu = contextMenu.value
  closeContextMenu()
  if (!menu) return
  const idText = targetIdentifier(menu.target)
  if (!idText) return
  await copyTextToClipboard(idText)
  showToast(t.value.windowsApps.contextMenu.copiedToast)
}

async function openRemovalModal(target: PendingWindowsRemoval) {
  if (isTargetProtected(target) || isBusy.value) return
  closeContextMenu()

  await refreshSessionRestorePoint()

  wantRestorePoint.value = Boolean(props.settings.createRestorePoint) && !sessionRestorePointCreated.value
  wantLeftoverScan.value = true
  pendingRemoval.value = target
}

function requestRemove(app: system.WindowsApp) {
  void openRemovalModal({ kind: 'store', app })
}

async function openBatchRemovalModal() {
  if (selectedStoreApps.value.length === 0 || isBusy.value) return
  closeContextMenu()
  await refreshSessionRestorePoint()
  batchWantRestorePoint.value = Boolean(props.settings.createRestorePoint) && !sessionRestorePointCreated.value
  batchWantLeftoverScan.value = true
  batchConfirmOpen.value = true
}

async function executeBatchRemoval() {
  const targets = [...selectedStoreApps.value]
  if (targets.length === 0 || isBusy.value) return
  if (batchWantRestorePoint.value && !props.isElevated) {
    emit('requireAdmin', t.value.elevation.restorePointReason)
    return
  }

  batchConfirmOpen.value = false
  errorMsg.value = ''
  statusMsg.value = ''

  if (batchWantRestorePoint.value) {
    batchRestoreRunning.value = true
    try {
      await createSessionRestorePoint(`Saken Uninstaller: Before removing ${targets.length} Windows Apps`)
    } catch (err) {
      errorMsg.value = err instanceof Error ? err.message : String(err)
      batchRestoreRunning.value = false
      return
    }
    batchRestoreRunning.value = false
  }

  const snapshot = targets.map((app) => ({
    id: app.id,
    name: app.name,
    estimatedBytes: app.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))

  batchProgress.start(snapshot)
  let result: system.CleanResult | null = null
  try {
    result = await RemoveWindowsApps(targets)
    batchProgress.finish(result)
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    batchProgress.fail(msg)
    return
  }

  const preIds = new Set(apps.value.map((a) => a.id))
  await loadApps(false)
  const postIds = new Set(apps.value.map((a) => a.id))
  const removedTargets = targets.filter((app) => preIds.has(app.id) && !postIds.has(app.id))
  clearSelection()

  if (batchWantLeftoverScan.value && result.removedCount > 0) {
    const scanTargets = removedTargets.length > 0 ? removedTargets : targets
    try {
      const leftovers = (await ScanBatchWindowsAppLeftovers(scanTargets)) || []
      if (leftovers.length > 0) {
        emit('openLeftovers', {
          subject: `${scanTargets.length} ${t.value.windowsApps.subTabs.store}`,
          items: leftovers,
          createBackup: Boolean(props.settings.createRegistryBackup),
        })
        return
      }
    } catch (scanErr) {
      console.error('Batch UWP leftover scan warning:', scanErr)
    }
  }

  if (result.removedCount > 0) {
    statusMsg.value = t.value.windowsApps.batch.doneBanner
      .replace('{count}', String(result.removedCount))
      .replace('{size}', formatBytes(result.freedBytes))
  }
}

function requestDisableFeature(feature: system.WindowsFeature) {
  void openRemovalModal({ kind: 'feature', feature })
}

function requestUninstallUpdate(update: system.WindowsUpdateItem) {
  void openRemovalModal({ kind: 'update', update })
}

function openRemovalForApp(app: system.WindowsApp) {
  subTab.value = 'store'
  errorMsg.value = ''
  inspectApp(app)
  void openRemovalModal({ kind: 'store', app })
}

defineExpose({
  openRemovalForApp,
})

function beginRemovalFromModal() {
  const target = pendingRemoval.value
  if (!target || isBusy.value) return

  if (wantRestorePoint.value && !props.isElevated) {
    emit('requireAdmin', t.value.elevation.restorePointReason)
    return
  }
  if (target.kind === 'feature' && !props.isElevated) {
    emit('requireAdmin', t.value.windowsApps.features.adminReason)
    return
  }
  if (target.kind === 'update' && !props.isElevated) {
    emit('requireAdmin', t.value.windowsApps.updates.adminReason)
    return
  }

  const doRestore = wantRestorePoint.value
  const doScan = target.kind === 'store' && wantLeftoverScan.value
  pendingRemoval.value = null
  removalFlow.value = {
    target,
    subject: targetDisplayName(target),
    wantRestorePoint: doRestore,
    wantLeftoverScan: doScan,
    phase: doRestore ? 'restore' : 'remove',
    restoreDone: false,
    errorMessage: '',
  }
  void runRemovalFlow()
}

async function continueAfterRestoreFailure() {
  const flow = removalFlow.value
  if (!flow) return
  removalFlow.value = {
    ...flow,
    wantRestorePoint: false,
    errorMessage: '',
    phase: 'remove',
  }
  await runRemovalFlow()
}

async function runRemovalFlow() {
  const flow = removalFlow.value
  if (!flow) return
  errorMsg.value = ''
  statusMsg.value = ''

  if (flow.wantRestorePoint && !flow.restoreDone) {
    removalFlow.value = { ...flow, phase: 'restore', errorMessage: '' }
    try {
      await createSessionRestorePoint(`Saken Uninstaller: Before removing ${flow.subject}`)
      if (!removalFlow.value) return
      removalFlow.value = { ...removalFlow.value, restoreDone: true }
    } catch (err) {
      if (!removalFlow.value) return
      removalFlow.value = {
        ...removalFlow.value,
        phase: 'restore_error',
        errorMessage: err instanceof Error ? err.message : String(err),
      }
      return
    }
  }

  const active = removalFlow.value
  if (!active) return
  removalFlow.value = { ...active, phase: 'remove', errorMessage: '' }

  try {
    if (active.target.kind === 'store') {
      await RemoveWindowsApp(active.target.app.packageFullName)
    } else if (active.target.kind === 'feature') {
      await DisableWindowsFeature(active.target.feature.name)
    } else {
      await UninstallWindowsUpdate(active.target.update.hotFixId)
    }
  } catch (err) {
    if (!removalFlow.value) return
    removalFlow.value = {
      ...removalFlow.value,
      phase: 'remove_error',
      errorMessage: err instanceof Error ? err.message : String(err),
    }
    return
  }

  if (active.target.kind === 'store') {
    const removedApp = active.target.app
    let leftovers: system.LeftoverItem[] = []
    if (active.wantLeftoverScan && removalFlow.value) {
      removalFlow.value = { ...removalFlow.value, phase: 'scan' }
      try {
        leftovers = (await ScanWindowsAppLeftovers(removedApp)) || []
      } catch (scanErr) {
        console.error('UWP leftover scan warning:', scanErr)
      }
    }

    emit('removed', removedApp)
    await loadApps()
    removalFlow.value = null

    if (leftovers.length > 0) {
      emit('openLeftovers', {
        subject: removedApp.name,
        items: leftovers,
        createBackup: Boolean(props.settings.createRegistryBackup),
      })
      return
    }

    const sizeLabel = removedApp.sizeBytes > 0 ? formatBytes(removedApp.sizeBytes) : t.value.uninstaller.meta.unknownSize
    statusMsg.value = t.value.windowsApps.modal.cleanSuccessMsg
      .replace('{name}', removedApp.name)
      .replace('{size}', sizeLabel)
    return
  }

  if (active.target.kind === 'feature') {
    statusMsg.value = `${t.value.windowsApps.features.disabledMsg} ${active.target.feature.displayName}`
    await loadFeatures()
    removalFlow.value = null
    return
  }

  statusMsg.value = `${t.value.windowsApps.updates.launchedMsg} ${active.target.update.hotFixId}`
  removalFlow.value = null
}

function handleGlobalContextDismissMouseDown(event: MouseEvent) {
  if (!contextMenu.value || !contextMenuRef.value) return
  if (!contextMenuRef.value.contains(event.target as Node)) {
    closeContextMenu()
  }
}

function handleGlobalEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape' || hasOpenModals()) return
  if (contextMenu.value) {
    event.preventDefault()
    closeContextMenu()
  }
}

function handleGlobalScroll() {
  if (contextMenu.value) {
    closeContextMenu()
  }
}

onMounted(() => {
  document.addEventListener('click', handleDocClickFilters)
  document.addEventListener('mousedown', handleGlobalContextDismissMouseDown)
  document.addEventListener('keydown', handleGlobalEscape)
  window.addEventListener('scroll', handleGlobalScroll, true)
  stopUWPPatchListener = EventsOn('saken:uwp-patch', (batch: WindowsAppSizePatch[]) => {
    applyUWPPatchBatch(batch)
  })
  void loadApps()
  void PrefetchTab('windowsFeatures')
  void PrefetchTab('windowsUpdates')
})

onBeforeUnmount(() => {
  stopUWPPatchListener?.()
  stopUWPPatchListener = null
  document.removeEventListener('click', handleDocClickFilters)
  document.removeEventListener('mousedown', handleGlobalContextDismissMouseDown)
  document.removeEventListener('keydown', handleGlobalEscape)
  window.removeEventListener('scroll', handleGlobalScroll, true)
})
</script>

<template>
  <div ref="rootRef" class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.windowsApps.title"
      :count="subTab === 'features' ? features.length : subTab === 'updates' ? updates.length : apps.length"
      :subtitle="t.windowsApps.subtitle"
    >
      <template #actions>
        <SubTabBar
          :model-value="subTab"
          :tabs="[
            { id: 'store', label: t.windowsApps.subTabs.store, count: apps.length, icon: AppWindow },
            { id: 'features', label: t.windowsApps.subTabs.features, count: featuresLoaded ? features.length : null, icon: Cpu },
            { id: 'updates', label: t.windowsApps.subTabs.updates, count: updatesLoaded ? updates.length : null, icon: Download },
          ]"
          @update:model-value="subTab = $event as WindowsSubTab"
          @prefetch="$event !== 'store' && PrefetchTab($event === 'features' ? 'windowsFeatures' : 'windowsUpdates')"
        />
      </template>
    </WorkspaceHeader>

    <!-- Single-Row Toolbar: Search (Ctrl+K) + Filter Pills + Filters & View + Refresh -->
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="searchQuery"
          type="text"
          :placeholder="activeSearchPlaceholder"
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

      <div class="flex flex-wrap items-center gap-2">
        <FilterPillBar
          v-if="subTab === 'store'"
          :model-value="filterPill"
          :options="filterPills"
          :aria-label="t.windowsApps.subTabs.store"
          @update:model-value="filterPill = $event as UWPFilter"
        />

        <div v-if="subTab === 'store'" ref="filtersMenuRef" class="relative">
          <button
            type="button"
            @click="filtersOpen = !filtersOpen"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
          >
            <SlidersHorizontal class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ t.uninstaller.filtersBtn }}</span>
            <span v-if="hasActiveSecondaryFilters" class="w-1.5 h-1.5 rounded-full bg-emerald-400" />
          </button>

          <Transition name="sk-popover">
            <div
              v-if="filtersOpen"
              class="absolute right-0 mt-1.5 w-72 rounded-lg border border-border bg-surface shadow-xl p-4 z-40 flex flex-col gap-3.5"
            >
              <div class="flex items-center justify-between">
                <span class="text-xs font-semibold text-zinc-100">{{ t.uninstaller.filtersBtn }}</span>
                <button type="button" @click="filtersOpen = false" class="text-zinc-500 hover:text-zinc-200">
                  <X class="w-3.5 h-3.5" />
                </button>
              </div>

              <div class="flex flex-col gap-1.5">
                <span class="text-micro text-zinc-500">{{ t.uninstaller.view.label }}</span>
                <div
                  role="group"
                  :aria-label="t.uninstaller.view.label"
                  class="grid grid-cols-3 gap-1 p-0.5 rounded-md border border-border bg-canvas"
                >
                  <button
                    v-for="mode in [
                      { id: 'details', label: t.uninstaller.view.details, icon: Table2 },
                      { id: 'list', label: t.uninstaller.view.list, icon: List },
                      { id: 'icons', label: t.uninstaller.view.icons, icon: LayoutGrid },
                    ] as const"
                    :key="mode.id"
                    type="button"
                    :aria-pressed="viewMode === mode.id"
                    @click="viewMode = mode.id"
                    class="inline-flex items-center justify-center gap-1.5 h-7 px-2 rounded text-xs transition-colors"
                    :class="
                      viewMode === mode.id
                        ? 'bg-zinc-100 text-zinc-950 font-medium'
                        : 'text-zinc-400 hover:text-zinc-200'
                    "
                  >
                    <component :is="mode.icon" class="w-3.5 h-3.5 shrink-0" />
                    <span class="truncate">{{ mode.label }}</span>
                  </button>
                </div>
              </div>

              <div class="flex flex-col gap-1">
                <span class="text-micro text-zinc-500">{{ t.updates.sort.label }}</span>
                <div class="flex items-center gap-1.5">
                  <SakenSelect
                    v-model="sortBy"
                    :options="uwpSortOptions"
                    size="sm"
                    surface="canvas"
                    :aria-label="t.updates.sort.label"
                    @change="sortDir = defaultSortDir(sortBy)"
                    class="flex-1 min-w-0"
                  />
                  <button
                    type="button"
                    :title="t.uninstaller.sortDirToggle"
                    :aria-label="t.uninstaller.sortDirToggle"
                    @click="sortDir = sortDir === 'asc' ? 'desc' : 'asc'"
                    class="w-8 h-8 rounded-md border border-border bg-canvas text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center shrink-0 transition-colors"
                  >
                    <ArrowDownUp class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </Transition>
        </div>

        <button
          type="button"
          :disabled="loading || loadingFeatures || loadingUpdates || isBusy"
          @click="subTab === 'store' ? loadApps(true) : subTab === 'features' ? loadFeatures(true) : loadUpdates(true)"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading || loadingFeatures || loadingUpdates }" />
          <span>{{ t.windowsApps.refresh }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="statusMsg"
      class="shrink-0 px-4 py-2.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-xs font-mono text-emerald-300 flex items-center justify-between gap-2"
    >
      <span class="truncate">{{ statusMsg }}</span>
      <button
        type="button"
        :aria-label="t.app.windowControls.dismiss"
        @click="statusMsg = ''"
        class="shrink-0 p-1 rounded hover:bg-emerald-500/20 transition-colors"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="subTab === 'store' ? loadApps(true) : subTab === 'features' ? loadFeatures(true) : loadUpdates(true)"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <!-- STORE APPS SUB-TAB -->
    <template v-if="subTab === 'store'">
      <BatchSelectionBar
        :selected-count="selectedStoreApps.length"
        :selected-bytes="selectedTotalBytes"
        :selected-label="t.dock.selected"
        :primary-label="t.windowsApps.batch.uninstallBtn.replace('{count}', String(selectedStoreApps.length))"
        :select-all-label="removableFilteredApps.length > 0 && !allFilteredSelected ? t.browsers.panel.selectAll : undefined"
        :clear-label="t.browsers.clear"
        :busy="isBusy"
        @select-all="toggleSelectAllFiltered"
        @clear="clearSelection"
        @primary="openBatchRemovalModal"
      />

      <div
        v-if="loading && apps.length === 0"
        aria-busy="true"
        :aria-label="t.windowsApps.loading"
        class="flex-1 min-h-0 flex flex-col gap-3"
      >
        <div
          v-if="viewMode === 'details'"
          class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden"
        >
          <div class="relative shrink-0 grid grid-cols-[minmax(0,2fr)_95px_120px_160px_130px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
            <div class="truncate">{{ t.windowsApps.columns.application }}</div>
            <div class="text-right truncate">{{ t.windowsApps.columns.size }}</div>
            <div class="truncate">{{ t.windowsApps.columns.version }}</div>
            <div class="truncate">{{ t.windowsApps.columns.publisher }}</div>
            <div class="text-right pr-1 truncate">{{ t.windowsApps.columns.actions }}</div>
            <div class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none">
              <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
            </div>
          </div>

          <div class="flex-1 min-h-0 divide-y divide-border overflow-hidden">
            <div
              v-for="idx in 14"
              :key="idx"
              class="grid grid-cols-[minmax(0,2fr)_95px_120px_160px_130px] gap-2 px-3.5 py-3 items-center"
            >
              <div class="flex items-center gap-3 min-w-0 pr-2">
                <div
                  class="rounded-md border border-border sk-skeleton shrink-0"
                  :class="settings.showSmallIcons ? 'w-7 h-7' : 'w-8 h-8'"
                  :style="{ '--sk-delay': `${idx * 55}ms` }"
                />
                <div class="min-w-0 flex-1 flex flex-col gap-1.5">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${38 + ((idx * 13) % 34)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                  <div
                    class="h-2.5 rounded sk-skeleton-subtle"
                    :style="{ width: `${46 + ((idx * 11) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                </div>
              </div>
              <div class="flex justify-end">
                <div class="h-3.5 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
              <div class="h-3 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              <div
                class="h-3 rounded sk-skeleton-subtle"
                :style="{ width: `${52 + ((idx * 9) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
              />
              <div class="flex justify-end pr-1">
                <div class="h-7 w-20 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
            </div>
          </div>
        </div>

        <template v-else-if="viewMode === 'list'">
          <div class="shrink-0 h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
            <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
          </div>
          <div class="flex-1 min-h-0 rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
            <div
              v-for="idx in 16"
              :key="idx"
              class="px-4 py-2.5 flex items-center justify-between gap-3"
            >
              <div class="flex items-center gap-3 min-w-0 flex-1">
                <div
                  class="rounded sk-skeleton shrink-0"
                  :class="settings.showSmallIcons ? 'w-6 h-6' : 'w-7 h-7'"
                  :style="{ '--sk-delay': `${idx * 45}ms` }"
                />
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${26 + ((idx * 11) % 24)}%`, '--sk-delay': `${idx * 45}ms` }"
                />
                <div
                  class="h-3 rounded sk-skeleton-subtle hidden md:block"
                  :style="{ width: `${14 + ((idx * 7) % 16)}%`, '--sk-delay': `${idx * 45}ms` }"
                />
              </div>
              <div class="flex items-center gap-3 shrink-0">
                <div class="h-3.5 w-16 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 45}ms` }" />
                <div class="h-7 w-7 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 45}ms` }" />
              </div>
            </div>
          </div>
        </template>

        <template v-else>
          <div class="shrink-0 h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
            <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
          </div>
          <div class="flex-1 min-h-0 grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6 gap-3 content-start overflow-hidden">
            <div
              v-for="idx in 12"
              :key="idx"
              class="min-w-0 rounded-lg border border-border bg-surface p-4 flex flex-col justify-between gap-3"
            >
              <div>
                <div class="flex items-center justify-between gap-2 mb-3">
                  <div class="h-3 w-14 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                  <div class="h-4 w-12 rounded-full sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                </div>
                <div class="w-11 h-11 rounded-lg border border-border sk-skeleton mb-3" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div
                  class="h-3.5 rounded sk-skeleton mb-1.5"
                  :style="{ width: `${55 + ((idx * 9) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
                />
                <div
                  class="h-3 rounded sk-skeleton-subtle"
                  :style="{ width: `${40 + ((idx * 7) % 25)}%`, '--sk-delay': `${idx * 55}ms` }"
                />
              </div>
              <div class="pt-2 border-t border-border flex items-center justify-between gap-2">
                <div class="h-3 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-7 w-16 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
            </div>
          </div>
        </template>
      </div>

      <div
        v-else-if="filteredApps.length === 0"
        class="rounded-lg border border-border bg-surface p-10 text-center"
      >
        <div class="text-sm font-medium text-zinc-200">{{ t.windowsApps.emptyTitle }}</div>
        <p class="text-xs text-zinc-400 mt-1">{{ t.windowsApps.emptyHint }}</p>
      </div>

      <!-- DETAILS VIEW matching UninstallerView -->
      <div v-else-if="viewMode === 'details'" class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface">
        <div class="w-full min-w-0">
          <div class="sticky top-0 z-10 grid grid-cols-[28px_minmax(0,2fr)_95px_120px_160px_130px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
            <div class="flex items-center justify-center">
              <SakenCheckbox
                size="sm"
                :disabled="removableFilteredApps.length === 0 || isBusy"
                :checked="allFilteredSelected"
                @toggle="toggleSelectAllFiltered"
              />
            </div>
            <div>
              <button
                type="button"
                @click="toggleColumnSort('name')"
                class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'name' ? 'text-zinc-200 font-semibold' : ''"
              >
                <span>{{ t.windowsApps.columns.application }}</span>
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'name'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
              </button>
            </div>
            <div class="text-right">
              <button
                type="button"
                @click="toggleColumnSort('size')"
                class="inline-flex items-center justify-end gap-1 w-full uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'size' ? 'text-zinc-200 font-semibold' : ''"
              >
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'size'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
                <span>{{ t.windowsApps.columns.size }}</span>
              </button>
            </div>
            <div>{{ t.windowsApps.columns.version }}</div>
            <div>
              <button
                type="button"
                @click="toggleColumnSort('company')"
                class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'company' ? 'text-zinc-200 font-semibold' : ''"
              >
                <span>{{ t.windowsApps.columns.publisher }}</span>
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'company'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
              </button>
            </div>
            <div class="text-right pr-1">{{ t.windowsApps.columns.actions }}</div>
          </div>

          <div class="divide-y divide-border">
            <article
              v-for="app in filteredApps"
              :key="app.id"
              @mouseenter="inspectApp(app)"
              @click="onStoreRowClick(app, $event)"
              @contextmenu.prevent="openContextMenu($event, { kind: 'store', app })"
              class="sk-virtual-row group grid grid-cols-[28px_minmax(0,2fr)_95px_120px_160px_130px] gap-2 px-3.5 py-3 items-center hover:bg-surfaceHover transition-[background-color,box-shadow]"
              :class="[
                app.safety !== 'protected' ? 'cursor-pointer' : '',
                app.safety !== 'protected' && selectedIds.has(app.id) ? 'sk-row-selected' : 'sk-row-hover',
              ]"
            >
              <div class="flex items-center justify-center">
                <SakenCheckbox
                  size="sm"
                  :aria-label="app.name"
                  :disabled="app.safety === 'protected'"
                  :checked="app.safety !== 'protected' && selectedIds.has(app.id)"
                  @toggle="onStoreRowClick(app, $event)"
                />
              </div>

              <div class="flex items-center gap-3 min-w-0 pr-2">
                <div
                  class="rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden"
                  :class="settings.showSmallIcons ? 'w-7 h-7' : 'w-8 h-8'"
                >
                  <img
                    v-if="app.iconDataUri"
                    :src="app.iconDataUri"
                    :alt="app.name"
                    loading="lazy"
                    @error="clearAppIcon(app)"
                    class="w-full h-full object-contain p-0.5"
                  />
                  <AppWindow v-else class="w-4 h-4 text-zinc-400" />
                </div>

                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <h3 class="text-row font-medium text-zinc-100 truncate">{{ app.name }}</h3>
                    <span
                      v-if="app.safety === 'protected'"
                      class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-red-500/30 bg-red-500/10 text-red-300 shrink-0"
                    >
                      <Lock class="w-2.5 h-2.5" />
                      <span>{{ t.badges.protected }}</span>
                    </span>
                    <span
                      v-else-if="app.safety === 'caution'"
                      class="text-badge px-1.5 py-0.2 rounded-full border border-amber-500/30 bg-amber-500/10 text-amber-300 shrink-0"
                    >
                      {{ t.badges.caution }}
                    </span>
                  </div>
                  <div class="mt-0.5 text-xs font-mono text-zinc-500 truncate select-text">
                    {{ app.packageName }}
                  </div>
                </div>
              </div>

              <div
                :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
                class="text-right font-mono tabular-nums text-ui truncate"
                :class="
                  heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
                    ? 'text-amber-400 font-medium'
                    : app.sizeBytes > 0
                      ? 'text-zinc-200'
                      : 'text-zinc-500/50'
                "
              >
                {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
              </div>

              <div class="font-mono tabular-nums text-xs text-zinc-400 truncate">
                {{ app.version || '—' }}
              </div>

              <div class="text-xs text-zinc-400 truncate">
                {{ app.publisher || 'Microsoft' }}
              </div>

              <div class="flex items-center justify-end pr-1" @click.stop>
                <span
                  v-if="app.safety === 'protected'"
                  class="inline-flex items-center gap-1 text-xs font-mono text-zinc-500"
                >
                  <Lock class="w-3.5 h-3.5 text-zinc-500" />
                  <span>{{ t.windowsApps.protectedLocked }}</span>
                </span>
                <button
                  v-else
                  type="button"
                  :disabled="isBusy"
                  @click="requestRemove(app)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 disabled:opacity-40 opacity-75 group-hover:opacity-100 transition-[opacity,background-color,border-color,color]"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                  <span v-if="showLabels">{{ t.windowsApps.uninstall }}</span>
                </button>
              </div>
            </article>
          </div>
        </div>
      </div>

      <!-- COMPACT LIST VIEW -->
      <div v-else-if="viewMode === 'list'" class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface divide-y divide-border">
        <div
          v-for="app in filteredApps"
          :key="app.id"
          @mouseenter="inspectApp(app)"
          @click="onStoreRowClick(app, $event)"
          @contextmenu.prevent="openContextMenu($event, { kind: 'store', app })"
          class="sk-virtual-row px-4 py-2.5 hover:bg-surfaceHover flex items-center justify-between gap-3 transition-[background-color,box-shadow]"
          :class="[
            app.safety !== 'protected' ? 'cursor-pointer' : '',
            app.safety !== 'protected' && selectedIds.has(app.id) ? 'sk-row-selected' : 'sk-row-hover',
          ]"
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <SakenCheckbox
              size="sm"
              :interactive="false"
              :disabled="app.safety === 'protected'"
              :checked="app.safety !== 'protected' && selectedIds.has(app.id)"
              class="shrink-0"
            />
            <div
              class="rounded border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden"
              :class="settings.showSmallIcons ? 'w-6 h-6' : 'w-7 h-7'"
            >
              <img
                v-if="app.iconDataUri"
                :src="app.iconDataUri"
                :alt="app.name"
                loading="lazy"
                @error="clearAppIcon(app)"
                class="w-full h-full object-contain p-0.5"
              />
              <AppWindow v-else class="w-3.5 h-3.5 text-zinc-400" />
            </div>
            <span class="text-ui font-medium text-zinc-100 truncate">{{ app.name }}</span>
            <span class="text-xs text-zinc-400 truncate hidden md:inline">· {{ app.publisher || 'Microsoft' }}</span>
          </div>

          <div class="flex items-center gap-3 shrink-0" @click.stop>
            <span
              :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
              class="font-mono text-ui tabular-nums w-24 text-right"
              :class="
                heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
                  ? 'text-amber-400 font-medium'
                  : app.sizeBytes > 0
                    ? 'text-zinc-200'
                    : 'text-zinc-500/50'
              "
            >
              {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
            </span>
            <span v-if="app.safety === 'protected'" class="p-1.5 text-zinc-500" :title="t.windowsApps.protectedLocked">
              <Lock class="w-3.5 h-3.5" />
            </span>
            <button
              v-else
              type="button"
              :disabled="isBusy"
              @click="requestRemove(app)"
              class="p-1.5 rounded border border-border bg-canvas text-zinc-300 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300"
              :title="t.windowsApps.uninstall"
            >
              <Trash2 class="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </div>

      <!-- ICONS GRID VIEW -->
      <div v-else class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain pr-0.5">
        <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6 gap-3">
          <article
            v-for="app in filteredApps"
            :key="app.id"
            @mouseenter="inspectApp(app)"
            @click="onStoreRowClick(app, $event)"
            @contextmenu.prevent="openContextMenu($event, { kind: 'store', app })"
            class="sk-virtual-card min-w-0 rounded-lg border p-4 flex flex-col justify-between gap-3 transition-colors"
            :class="[
              app.safety !== 'protected' ? 'cursor-pointer' : '',
              app.safety !== 'protected' && selectedIds.has(app.id)
                ? 'border-accent/50 bg-accent/[0.06] hover:bg-accent/[0.09]'
                : 'border-border bg-surface hover:bg-surfaceHover',
            ]"
          >
            <div>
              <div class="flex items-center justify-between gap-2 mb-3">
                <div class="flex items-center gap-2 min-w-0">
                  <SakenCheckbox
                    size="sm"
                    :interactive="false"
                    :disabled="app.safety === 'protected'"
                    :checked="app.safety !== 'protected' && selectedIds.has(app.id)"
                  />
                  <span class="font-mono text-micro text-zinc-500 truncate">v{{ app.version }}</span>
                </div>
                <span
                  :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
                  class="font-mono text-xs tabular-nums"
                  :class="
                    heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
                      ? 'text-amber-400 font-medium'
                      : app.sizeBytes > 0
                        ? 'text-zinc-300'
                        : 'text-zinc-500/50'
                  "
                >
                  {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
                </span>
              </div>

              <div class="flex flex-col items-center text-center gap-2">
                <div class="w-12 h-12 rounded-lg border border-border bg-canvas flex items-center justify-center overflow-hidden">
                  <img
                    v-if="app.iconDataUri"
                    :src="app.iconDataUri"
                    :alt="app.name"
                    loading="lazy"
                    @error="clearAppIcon(app)"
                    class="w-full h-full object-contain p-1.5"
                  />
                  <span v-else class="font-mono text-base font-semibold text-zinc-400">
                    {{ appInitial(app.name) }}
                  </span>
                </div>
                <h3 class="text-ui font-semibold text-zinc-100 line-clamp-2">{{ app.name }}</h3>
                <div class="text-xs text-zinc-400 truncate max-w-full">{{ app.publisher || 'Microsoft' }}</div>
              </div>
            </div>

            <div class="pt-2 border-t border-border flex justify-center" @click.stop>
              <span
                v-if="app.safety === 'protected'"
                class="inline-flex items-center gap-1 text-xs font-mono text-zinc-500 py-1"
              >
                <Lock class="w-3.5 h-3.5" />
                <span>{{ t.windowsApps.protectedLocked }}</span>
              </span>
              <button
                v-else
                type="button"
                :disabled="isBusy"
                @click="requestRemove(app)"
                class="w-full inline-flex items-center justify-center gap-1.5 px-2.5 py-1.5 rounded border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300"
              >
                <Trash2 class="w-3.5 h-3.5" />
                <span v-if="showLabels">{{ t.windowsApps.uninstall }}</span>
              </button>
            </div>
          </article>
        </div>
      </div>
    </template>

    <!-- WINDOWS FEATURES SUB-TAB -->
    <template v-else-if="subTab === 'features'">
      <WindowsFeaturesTab
        :features="filteredFeatures"
        :loading="loadingFeatures"
        :busy="isBusy"
        :locale="locale"
        @inspect="inspectFeature"
        @context-menu="(ev, feat) => openContextMenu(ev, { kind: 'feature', feature: feat })"
        @disable="requestDisableFeature"
      />
    </template>

    <!-- WINDOWS UPDATES (KB) SUB-TAB -->
    <template v-else>
      <WindowsUpdatesTab
        :updates="filteredUpdates"
        :loading="loadingUpdates"
        :busy="isBusy"
        :locale="locale"
        @open-quick-clean="emit('openQuickClean')"
        @inspect="inspectUpdate"
        @context-menu="(ev, upd) => openContextMenu(ev, { kind: 'update', update: upd })"
        @open-support="openExternalSupportUrl"
        @uninstall="requestUninstallUpdate"
      />
    </template>

    <WindowsRemovalModal
      :pending="pendingRemoval"
      :meta="pendingMeta"
      :flow="removalFlow"
      :locale="locale"
      v-model:want-restore-point="wantRestorePoint"
      v-model:want-leftover-scan="wantLeftoverScan"
      :session-restore-point-created="sessionRestorePointCreated"
      :session-restore-point-time="sessionRestorePointTime"
      :needs-caution="pendingRemoval ? needsCautionWarning(pendingRemoval) : false"
      @close-pending="pendingRemoval = null"
      @confirm-removal="beginRemovalFromModal"
      @close-flow="removalFlow = null"
      @continue-after-restore-failure="continueAfterRestoreFailure"
    />

    <ConfirmModal
      :open="batchConfirmOpen"
      :title="t.windowsApps.batch.confirmTitle.replace('{count}', String(selectedStoreApps.length))"
      :body="t.windowsApps.batch.confirmBody"
      :confirm-label="t.windowsApps.batch.confirmBtn.replace('{count}', String(selectedStoreApps.length))"
      :cancel-label="t.windowsApps.modal.cancelBtn"
      tone="danger"
      max-width="lg"
      @cancel="batchConfirmOpen = false"
      @confirm="executeBatchRemoval"
    >
      <ul class="max-h-44 overflow-y-auto rounded-md border border-border bg-canvas divide-y divide-border text-xs">
        <li
          v-for="app in selectedStoreApps"
          :key="app.id"
          class="px-3 py-2 flex items-center justify-between gap-2 font-mono text-zinc-200"
        >
          <span class="truncate">{{ app.name }}</span>
          <span class="shrink-0 text-zinc-400 tabular-nums">{{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}</span>
        </li>
      </ul>

      <div
        v-if="selectedCautionCount > 0"
        class="mt-2.5 rounded-md border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-micro text-warning-text"
      >
        {{ t.windowsApps.modal.cautionStoreWarning }}
      </div>

      <div class="mt-3 flex flex-col gap-2">
        <button
          type="button"
          role="checkbox"
          :aria-checked="batchWantRestorePoint"
          @click="batchWantRestorePoint = !batchWantRestorePoint"
          class="w-full text-left flex items-start gap-2.5 rounded-md border border-border bg-canvas hover:bg-surfaceHover p-2.5 transition-colors cursor-pointer"
        >
          <SakenCheckbox size="sm" :interactive="false" :checked="batchWantRestorePoint" class="mt-0.5 shrink-0" />
          <div class="min-w-0 flex-1">
            <div class="text-xs font-medium text-zinc-100">{{ t.windowsApps.modal.restorePointLabel }}</div>
            <p class="text-micro text-zinc-400 mt-0.5">{{ t.windowsApps.modal.restorePointHint }}</p>
          </div>
        </button>

        <button
          type="button"
          role="checkbox"
          :aria-checked="batchWantLeftoverScan"
          @click="batchWantLeftoverScan = !batchWantLeftoverScan"
          class="w-full text-left flex items-start gap-2.5 rounded-md border border-border bg-canvas hover:bg-surfaceHover p-2.5 transition-colors cursor-pointer"
        >
          <SakenCheckbox size="sm" :interactive="false" :checked="batchWantLeftoverScan" class="mt-0.5 shrink-0" />
          <div class="min-w-0 flex-1">
            <div class="text-xs font-medium text-zinc-100">{{ t.windowsApps.modal.leftoverScanLabel }}</div>
            <p class="text-micro text-zinc-400 mt-0.5">{{ t.windowsApps.modal.leftoverScanHint }}</p>
          </div>
        </button>
      </div>
    </ConfirmModal>

    <CleanupProgressModal
      :open="batchProgress.open.value"
      :locale="locale"
      :running="batchProgress.running.value"
      :cancelling="batchProgress.cancelling.value"
      :cancelled="batchProgress.cancelled.value"
      :title-running="t.windowsApps.batch.progressTitle"
      :subtitle="t.windowsApps.subTabs.store"
      :items="batchProgress.rows.value"
      :completed-count="batchProgress.completedCount.value"
      :total-count="batchProgress.totalCount.value"
      :freed-bytes="batchProgress.freedBytes.value"
      :removed-count="batchProgress.removedCount.value"
      :skipped-count="batchProgress.skippedCount.value"
      :elapsed-ms="batchProgress.elapsedMs.value"
      :eta-seconds="batchProgress.etaSeconds.value"
      :errors="batchProgress.errors.value"
      @cancel="batchProgress.cancel"
      @close="batchProgress.close"
    />

    <!-- Right-Click Context Menu -->
    <div
      v-if="contextMenu"
      ref="contextMenuRef"
      :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
      class="fixed z-50 w-56 py-1.5 bg-surface border border-border shadow-2xl rounded-lg text-xs text-zinc-200 select-none"
      @click.stop
    >
      <button
        type="button"
        :disabled="isTargetProtected(contextMenu.target) || isBusy"
        @click="openRemovalModal(contextMenu.target)"
        class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover hover:text-danger-text disabled:opacity-40 disabled:pointer-events-none transition-colors"
      >
        <Trash2 class="w-3.5 h-3.5 text-danger-text shrink-0" />
        <span class="truncate">
          {{
            contextMenu.target.kind === 'feature'
              ? t.windowsApps.features.disableBtn
              : contextMenu.target.kind === 'update'
                ? t.windowsApps.updates.uninstallBtn
                : t.windowsApps.uninstall
          }}
        </span>
      </button>

      <div class="my-1 border-t border-border" />

      <button
        type="button"
        @click="copyContextTargetId"
        class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover transition-colors"
      >
        <Copy class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
        <span class="truncate">{{ t.windowsApps.contextMenu.copyId }}</span>
      </button>
    </div>

    <ToastBanner :message="toastMessage" />
  </div>
</template>
