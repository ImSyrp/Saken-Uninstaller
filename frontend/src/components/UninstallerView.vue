<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, triggerRef, watch } from 'vue'
import {
  AlertTriangle,
  Activity,
  ArrowDownAZ,
  ArrowDownUp,
  ArrowRightLeft,
  Building2,
  Calendar,
  ChevronDown,
  Download,
  HardDrive,
  LayoutGrid,
  List,
  ListFilter,
  Loader2,
  RefreshCw,
  Search,
  Table2,
  Wrench,
  X,
} from 'lucide-vue-next'
import {
  AbortActiveBatchUninstall,
  BackupAppRegistry,
  BatchUninstallApps,
  GetActiveInstallMonitor,
  GetInstalledAppsInstant,
  InvalidateCache,
  OpenExternalURL,
  OpenInstallLocation,
  OpenRegistryKey,
  PreviewUninstallCommand,
  ScanBatchLeftovers,
  ScanLeftoversWithLevel,
  TerminateActiveUninstall,
  UninstallApp,
  WarmLeftoverIndex,
} from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { system } from '../../wailsjs/go/models'
import { copyTextToClipboard } from '../composables/useClipboard'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useRestorePointSession } from '../composables/useRestorePointSession'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { useToast } from '../composables/useToast'
import { useViewMode } from '../composables/useViewMode'
import { getMessages, type Locale } from '../i18n'
import { formatBytes, formatHeavySizeLabel, formatInstallDate } from '../utils/format'
import { compileSearchMatcher } from '../utils/search'
import type { ExportFormat } from './ExportAppsModal.vue'
import type { BatchBarState, InspectorInfo } from './InspectorBar.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import ToastBanner from './ui/ToastBanner.vue'
import type { AppContextMenuState } from './uninstaller/UninstallerContextMenu.vue'
import type UninstallerContextMenuType from './uninstaller/UninstallerContextMenu.vue'
import UninstallerDetailsTable from './uninstaller/UninstallerDetailsTable.vue'
import UninstallerFiltersPopover from './uninstaller/UninstallerFiltersPopover.vue'
import UninstallerSkeleton from './uninstaller/UninstallerSkeleton.vue'
import type {
  BatchUninstallRow,
  FilterPill,
  PendingUninstallState,
  ResizableCol,
  ScanLevel,
  SearchField,
  SortDir,
  SortKey,
  UninstallFlowState,
} from './uninstaller/types'
import WorkspaceHeader from './WorkspaceHeader.vue'

const ExportAppsModal = defineAsyncComponent(() => import('./ExportAppsModal.vue'))
const InstallMonitorModal = defineAsyncComponent(() => import('./InstallMonitorModal.vue'))
const UninstallConfirmModal = defineAsyncComponent(() => import('./uninstaller/UninstallConfirmModal.vue'))
const UninstallerContextMenu = defineAsyncComponent(() => import('./uninstaller/UninstallerContextMenu.vue'))
const UninstallProgressModal = defineAsyncComponent(() => import('./uninstaller/UninstallProgressModal.vue'))
const PresetsModal = defineAsyncComponent(() => import('./uninstaller/PresetsModal.vue'))
const AppMoverModal = defineAsyncComponent(() => import('./uninstaller/AppMoverModal.vue'))
const UninstallerAltViews = defineAsyncComponent(() => import('./uninstaller/UninstallerAltViews.vue'))

const GAME_SOURCES = new Set(['steam', 'oculus', 'epic', 'gog', 'riot', 'ea', 'ubisoft', 'battlenet'])
const COL_STORAGE_KEY = 'saken.colWidths.v6'

const DEFAULT_COL_WIDTHS: Record<ResizableCol, number> = {
  app: 220,
  size: 80,
  version: 80,
  type: 64,
  installDate: 96,
  company: 124,
  actions: 204,
}

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
  isElevated: boolean
  initialApps?: system.InstalledApp[]
  initialRestoreTime?: string
  pendingPatches?: AppEnrichPatch[]
}>()

const emit = defineEmits<{
  appsCount: [count: number]
  appsBytes: [bytes: number]
  batchState: [state: BatchBarState]
  busyChange: [active: boolean]
  moverBusyChange: [active: boolean]
  openLeftovers: [payload: { subject: string; items: system.LeftoverItem[]; createBackup?: boolean }]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
  settingsUpdated: [settings: system.AppSettings]
}>()

const t = computed(() => getMessages(props.locale))

const heavyThresholdMB = computed(() => props.settings.heavyThresholdMB ?? 1024)
const heavyThresholdBytes = computed(() => (heavyThresholdMB.value > 0 ? heavyThresholdMB.value * 1024 * 1024 : 0))
const heavyPillLabel = computed(() =>
  formatHeavySizeLabel(
    heavyThresholdMB.value,
    t.value.uninstaller.filters.heavyPrefix,
    t.value.uninstaller.filters.heavy
  )
)

const apps = shallowRef<system.InstalledApp[]>([])
const loading = ref(false)
const busyText = ref('')
const errorMsg = ref('')
const searchQuery = ref('')
const debouncedSearchQuery = ref('')
const regexMode = ref(false)
const presetsModalOpen = ref(false)
const presetsModalMounted = ref(false)
const appMoverModalOpen = ref(false)
const appMoverModalMounted = ref(false)
const appMoverInitialApp = ref<system.InstalledApp | null>(null)
const monitorModalOpen = ref(false)
const monitorModalMounted = ref(false)
const monitorActive = ref(false)
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null

function openInstallMonitorModal() {
  toolsOpen.value = false
  monitorModalMounted.value = true
  monitorModalOpen.value = true
}

function openPresetsModal() {
  toolsOpen.value = false
  presetsModalMounted.value = true
  presetsModalOpen.value = true
}

function openAppMoverModal(initialApp: system.InstalledApp | null = null) {
  toolsOpen.value = false
  appMoverInitialApp.value = initialApp
  appMoverModalMounted.value = true
  appMoverModalOpen.value = true
}

function handlePresetSelectApps(ids: string[], label: string) {
  if (!ids.length) return
  filterPill.value = 'all'
  selectedAppIds.value = new Set(ids)
  showToast(
    t.value.uninstaller.presets.selectedToast
      .replace('{count}', String(ids.length))
      .replace('{name}', label)
  )
}

function handlePresetRunBatch(matchedApps: system.InstalledApp[]) {
  if (!matchedApps.length) return
  filterPill.value = 'all'
  selectedAppIds.value = new Set(matchedApps.map((a) => a.id))
  void handleBatchQuiet()
}

watch(searchQuery, (val) => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
  if (!val.trim()) {
    debouncedSearchQuery.value = ''
    return
  }
  searchDebounceTimer = setTimeout(() => {
    debouncedSearchQuery.value = val
    searchDebounceTimer = null
  }, 100)
})
const searchBy = ref<SearchField>('all')
const filterPill = ref<FilterPill>('all')
const sortBy = ref<SortKey>('name')
const sortDir = ref<SortDir>('asc')
const { viewMode, isDefaultViewMode } = useViewMode(() => props.settings.defaultViewMode)
const selectedAppIds = ref<Set<string>>(new Set())

const pendingUninstall = ref<PendingUninstallState | null>(null)
const wantRestorePoint = ref(false)
const wantRegistryBackup = ref(true)
const {
  sessionRestorePointCreated,
  sessionRestorePointTime,
  refreshSessionRestorePoint,
  createSessionRestorePoint,
} = useRestorePointSession()
const scanLevel = ref<ScanLevel>('advanced')
const uninstallFlow = ref<UninstallFlowState | null>(null)

watch(
  () => Boolean(uninstallFlow.value),
  (active) => emit('busyChange', active)
)

watch(heavyThresholdBytes, (bytes) => {
  if (bytes === 0 && filterPill.value === 'heavy') {
    filterPill.value = 'all'
  }
})
const colWidths = ref<Record<ResizableCol, number>>(loadColWidths())
const hasCustomColWidths = ref(hasStoredColWidths())
const detailsTableRef = ref<InstanceType<typeof UninstallerDetailsTable> | null>(null)
const filtersOpen = ref(false)
const filtersMenuRef = ref<InstanceType<typeof UninstallerFiltersPopover> | null>(null)
const toolsOpen = ref(false)
const toolsMenuRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)

const contextMenu = ref<AppContextMenuState | null>(null)
const contextMenuRef = ref<InstanceType<typeof UninstallerContextMenuType> | null>(null)
const exportModalOpen = ref(false)
const exportModalFormat = ref<ExportFormat>('html')
const { toastMessage, showToast } = useToast(2600)

function handleUpdateContextSubmenu(name: 'google' | 'export' | null) {
  if (contextMenu.value) {
    contextMenu.value.activeSubmenu = name
  }
}

function closeContextMenu() {
  contextMenuRef.value?.clearSubmenuTimer()
  contextMenu.value = null
}

async function openContextMenu(event: MouseEvent, app: system.InstalledApp) {
  filtersOpen.value = false
  toolsOpen.value = false
  inspectApp(app)

  const estWidth = 264
  const estHeight = 320
  const pad = 10
  const maxX = Math.max(pad, window.innerWidth - estWidth - pad)
  const maxY = Math.max(pad, window.innerHeight - estHeight - pad)
  const x = Math.max(pad, Math.min(event.clientX, maxX))
  const y = Math.max(pad, Math.min(event.clientY, maxY))
  const flipSubmenuLeft = x + estWidth + 220 > window.innerWidth - pad

  contextMenu.value = {
    app,
    x,
    y,
    flipSubmenuLeft,
    activeSubmenu: null,
  }

  await nextTick()
  const el = contextMenuRef.value?.el
  if (!el || !contextMenu.value) return
  const rect = el.getBoundingClientRect()
  const clampedX = Math.max(pad, Math.min(contextMenu.value.x, window.innerWidth - rect.width - pad))
  const clampedY = Math.max(pad, Math.min(contextMenu.value.y, window.innerHeight - rect.height - pad))
  contextMenu.value = {
    ...contextMenu.value,
    x: clampedX,
    y: clampedY,
    flipSubmenuLeft: clampedX + rect.width + 220 > window.innerWidth - pad,
  }
}

function appAboutUrl(app: system.InstalledApp): string {
  const candidates = [app.website, app.helpLink]
  for (const raw of candidates) {
    const trimmed = (raw || '').trim()
    const lower = trimmed.toLowerCase()
    if (lower.startsWith('https://') || lower.startsWith('http://')) {
      return trimmed
    }
  }
  return ''
}

const NON_SILENT_EXE_WRAPPERS = new Set([
  'msiexec.exe',
  'rundll32.exe',
  'cmd.exe',
  'powershell.exe',
  'pwsh.exe',
  'wscript.exe',
  'cscript.exe',
])

function parseLeadingExeName(cmdLine: string): string {
  const trimmed = (cmdLine || '').trim()
  if (!trimmed) return ''
  let exeToken = ''
  if (trimmed.startsWith('"')) {
    const end = trimmed.indexOf('"', 1)
    if (end > 1) {
      exeToken = trimmed.slice(1, end).trim()
    }
  } else {
    const match = trimmed.match(/^.+?\.exe(?=\s|$)/i)
    if (match) {
      exeToken = match[0].trim()
    }
  }
  if (!exeToken) return ''
  const parts = exeToken.split(/[/\\]+/)
  return (parts[parts.length - 1] || '').toLowerCase()
}

function canAttemptQuietUninstall(app: system.InstalledApp): boolean {
  if (app.hasQuietUninstall) return true
  if (app.source === 'portable') return false
  const raw = (app.uninstallString || '').trim()
  if (!raw) return false
  const lower = raw.toLowerCase()
  if (
    lower.startsWith('steam://') ||
    lower.startsWith('com.epicgames.launcher://') ||
    lower.startsWith('uplay://') ||
    lower.startsWith('ms-appx://')
  ) {
    return false
  }
  const exeName = parseLeadingExeName(raw)
  if (!exeName.endsWith('.exe')) return false
  return !NON_SILENT_EXE_WRAPPERS.has(exeName)
}

function appUninstallCmd(app: system.InstalledApp): string {
  return (app.uninstallString || app.quietUninstallString || '').trim()
}

async function ctxOpenInstallLocation() {
  const app = contextMenu.value?.app
  closeContextMenu()
  if (!app || !app.openLocation) return
  try {
    await OpenInstallLocation(app)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function ctxOpenRegistryKey() {
  const app = contextMenu.value?.app
  closeContextMenu()
  if (!app || !app.registryKey) return
  try {
    await OpenRegistryKey(app.registryKey)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function ctxCopyUninstallCommand() {
  const app = contextMenu.value?.app
  closeContextMenu()
  if (!app) return
  const cmd = appUninstallCmd(app)
  if (!cmd) return
  await copyTextToClipboard(cmd)
  showToast(t.value.uninstaller.contextMenu.copiedToast)
}

async function ctxSearchGoogle(query: string) {
  closeContextMenu()
  const clean = query.trim()
  if (!clean) return
  try {
    await OpenExternalURL(`https://www.google.com/search?q=${encodeURIComponent(clean)}`)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function ctxOpenAboutLink() {
  const app = contextMenu.value?.app
  closeContextMenu()
  if (!app) return
  const url = appAboutUrl(app)
  if (!url) return
  try {
    await OpenExternalURL(url)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function openExportModal(format: ExportFormat) {
  closeContextMenu()
  filtersOpen.value = false
  toolsOpen.value = false
  exportModalFormat.value = format
  exportModalOpen.value = true
}

function handleAppsExported(result: system.AppExportResult) {
  const msg = t.value.uninstaller.contextMenu.exportedToast
    .replace('{count}', String(result.appCount))
    .replace('{format}', (result.format || '').toUpperCase())
  showToast(msg)
}

function handleGlobalContextDismissMouseDown(event: MouseEvent) {
  const el = contextMenuRef.value?.el
  if (!contextMenu.value || !el) return
  if (!el.contains(event.target as Node)) {
    closeContextMenu()
  }
}

function handleGlobalContextEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (contextMenu.value) {
    event.preventDefault()
    closeContextMenu()
    return
  }
  if (toolsOpen.value) {
    event.preventDefault()
    toolsOpen.value = false
    return
  }
  if (filtersOpen.value) {
    event.preventDefault()
    filtersOpen.value = false
  }
}

function handleGlobalContextScroll() {
  if (contextMenu.value) {
    closeContextMenu()
  }
}

useSearchShortcut(searchInputRef)

const rootRef = ref<HTMLElement | null>(null)
const rangeSelection = useRangeSelection()

useEscapeClearSelection(
  rootRef,
  () => selectedAppIds.value.size > 0 && !contextMenu.value && !filtersOpen.value && !toolsOpen.value && !busyText.value,
  clearSelection
)

watch(
  [filterPill, searchQuery, searchBy, sortBy, sortDir, () => props.settings.showSystemComponents],
  () => {
    rangeSelection.resetAnchor()
  }
)

const hasActiveSecondaryFilters = computed(
  () =>
    filterPill.value === 'games' ||
    filterPill.value === 'packages' ||
    filterPill.value === 'signed' ||
    filterPill.value === 'unsigned' ||
    filterPill.value === 'bundleware' ||
    showHiddenSystem.value ||
    searchBy.value !== 'all'
)

function defaultSortDir(col: SortKey): SortDir {
  return col === 'size' || col === 'date' ? 'desc' : 'asc'
}

function toggleColumnSort(col: SortKey) {
  if (sortBy.value === col) {
    sortDir.value = sortDir.value === 'asc' ? 'desc' : 'asc'
    return
  }
  sortBy.value = col
  sortDir.value = defaultSortDir(col)
}

function handleDocClickFilters(event: MouseEvent) {
  const target = event.target as HTMLElement | null
  if (target?.closest('[data-saken-select-menu]')) return
  if (filtersOpen.value && filtersMenuRef.value?.el && !filtersMenuRef.value.el.contains(event.target as Node)) {
    filtersOpen.value = false
  }
  if (toolsOpen.value && toolsMenuRef.value && !toolsMenuRef.value.contains(event.target as Node)) {
    toolsOpen.value = false
  }
}

const sortOptions = computed<SakenSelectOption<SortKey>[]>(() => [
  { value: 'name', label: t.value.uninstaller.sort.name, icon: ArrowDownAZ },
  { value: 'company', label: t.value.uninstaller.sort.company, icon: Building2 },
  { value: 'size', label: t.value.uninstaller.sort.size, icon: HardDrive },
  { value: 'date', label: t.value.uninstaller.sort.date, icon: Calendar },
])

const searchByOptions = computed<SakenSelectOption<SearchField>[]>(() => [
  { value: 'all', label: t.value.uninstaller.searchBy.all },
  { value: 'name', label: t.value.uninstaller.searchBy.name },
  { value: 'company', label: t.value.uninstaller.searchBy.company },
])

let activeResize: {
  col: ResizableCol
  startX: number
  startWidth: number
  snapshot: Record<ResizableCol, number> | null
  moved: boolean
} | null = null

const customTableWidthPx = computed(() =>
  colWidths.value.app +
  colWidths.value.size +
  colWidths.value.version +
  colWidths.value.type +
  colWidths.value.installDate +
  colWidths.value.company +
  colWidths.value.actions +
  28
)

function hasStoredColWidths(): boolean {
  try {
    return Boolean(localStorage.getItem(COL_STORAGE_KEY))
  } catch {
    return false
  }
}

function loadColWidths(): Record<ResizableCol, number> {
  try {
    const raw = localStorage.getItem(COL_STORAGE_KEY)
    if (!raw) return { ...DEFAULT_COL_WIDTHS }
    const parsed = JSON.parse(raw) as Partial<Record<ResizableCol, number>>
    return {
      app: clampWidth('app', parsed.app),
      size: clampWidth('size', parsed.size),
      version: clampWidth('version', parsed.version),
      type: clampWidth('type', parsed.type),
      installDate: clampWidth('installDate', parsed.installDate),
      company: clampWidth('company', parsed.company),
      actions: clampWidth('actions', parsed.actions),
    }
  } catch {
    return { ...DEFAULT_COL_WIDTHS }
  }
}

function clampWidth(col: ResizableCol, width?: number): number {
  const fallback = DEFAULT_COL_WIDTHS[col]
  if (typeof width !== 'number' || Number.isNaN(width)) return fallback
  const minW = col === 'app' ? 180 : col === 'actions' ? 160 : col === 'type' ? 56 : 64
  const maxW = col === 'app' ? 1400 : col === 'company' ? 600 : col === 'actions' ? 520 : 400
  return Math.max(minW, Math.min(maxW, Math.round(width)))
}

function startResize(col: ResizableCol, event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()

  let snapshot: Record<ResizableCol, number> | null = null
  let startWidth = colWidths.value[col]

  const headerRowEl = detailsTableRef.value?.headerRowEl
  if (!hasCustomColWidths.value && headerRowEl) {
    const cells = headerRowEl.querySelectorAll<HTMLElement>('[data-col]')
    const measured: Record<ResizableCol, number> = { ...colWidths.value }
    let sum = 0
    cells.forEach((cell) => {
      const key = cell.dataset.col as ResizableCol | undefined
      if (key && key in measured) {
        const w = clampWidth(key, Math.floor(cell.getBoundingClientRect().width))
        measured[key] = w
        sum += w
      }
    })
    const maxAllowed = Math.max(0, headerRowEl.clientWidth - 28)
    if (sum > maxAllowed) {
      measured.app = clampWidth('app', measured.app - (sum - maxAllowed))
    }
    snapshot = measured
    startWidth = measured[col]
  }

  activeResize = {
    col,
    startX: event.clientX,
    startWidth,
    snapshot,
    moved: false,
  }
  document.body.style.cursor = 'col-resize'
  window.addEventListener('mousemove', onMouseMoveResize)
  window.addEventListener('mouseup', stopResize)
}

function onMouseMoveResize(event: MouseEvent) {
  if (!activeResize) return
  const delta = event.clientX - activeResize.startX
  if (!activeResize.moved) {
    if (Math.abs(delta) < 2) return
    activeResize.moved = true
    if (activeResize.snapshot) {
      colWidths.value = { ...activeResize.snapshot }
      hasCustomColWidths.value = true
    }
  }
  colWidths.value[activeResize.col] = clampWidth(activeResize.col, activeResize.startWidth + delta)
}

function stopResize() {
  if (!activeResize) return
  const didMove = activeResize.moved
  activeResize = null
  document.body.style.cursor = ''
  window.removeEventListener('mousemove', onMouseMoveResize)
  window.removeEventListener('mouseup', stopResize)
  if (didMove) {
    try {
      localStorage.setItem(COL_STORAGE_KEY, JSON.stringify(colWidths.value))
    } catch {
      // ignore storage failures
    }
  }
}

function resetColWidths() {
  colWidths.value = { ...DEFAULT_COL_WIDTHS }
  hasCustomColWidths.value = false
  try {
    localStorage.removeItem(COL_STORAGE_KEY)
  } catch {
    // ignore
  }
}

function colStyle(col: ResizableCol): Record<string, string> {
  if (!hasCustomColWidths.value) {
    if (col === 'app') return { flex: '2 1 180px', minWidth: '180px' }
    if (col === 'company') return { flex: '0.65 1 100px', minWidth: '100px' }
    const width = col === 'actions' && !showLabels.value ? 104 : DEFAULT_COL_WIDTHS[col]
    return { flex: `0 0 ${width}px`, width: `${width}px` }
  }
  return { flex: `0 0 ${colWidths.value[col]}px`, width: `${colWidths.value[col]}px` }
}

const showHiddenSystem = ref(Boolean(props.settings.showSystemComponents))

watch(
  () => props.settings.showSystemComponents,
  (val) => {
    showHiddenSystem.value = Boolean(val)
  }
)

const visibleApps = computed(() =>
  apps.value.filter((app) => showHiddenSystem.value || !app.isSystemComponent)
)

watch(
  () => visibleApps.value.length,
  (count) => emit('appsCount', count)
)

const counts = computed(() => {
  let heavy = 0
  let quiet = 0
  let games = 0
  let packages = 0
  let signed = 0
  let unsigned = 0
  let bundleware = 0
  const heavyMin = heavyThresholdBytes.value
  for (const app of visibleApps.value) {
    if (heavyMin > 0 && app.sizeBytes >= heavyMin) heavy++
    if (app.hasQuietUninstall) quiet++
    if (GAME_SOURCES.has(app.source)) games++
    if (app.source === 'chocolatey' || app.source === 'scoop' || app.source === 'portable') packages++
    if (app.signatureStatus === 'signed') signed++
    else if (app.signatureStatus === 'unsigned' || app.signatureStatus === 'invalid') unsigned++
    if (app.bundleFlag) bundleware++
  }
  return {
    all: visibleApps.value.length,
    heavy,
    quiet,
    games,
    packages,
    signed,
    unsigned,
    bundleware,
  }
})

const primaryPills = computed<Array<{ id: FilterPill; label: string; count: number }>>(() => {
  const list: Array<{ id: FilterPill; label: string; count: number }> = [
    { id: 'all', label: t.value.uninstaller.filters.all, count: counts.value.all },
  ]
  if (heavyThresholdBytes.value > 0) {
    list.push({ id: 'heavy', label: heavyPillLabel.value, count: counts.value.heavy })
  }
  list.push(
    { id: 'quiet', label: t.value.uninstaller.filters.quiet, count: counts.value.quiet }
  )
  return list
})

const searchMatcher = computed(() =>
  compileSearchMatcher(debouncedSearchQuery.value, regexMode.value)
)

const filteredApps = computed(() => {
  const q = debouncedSearchQuery.value.trim()
  const matcher = searchMatcher.value
  const heavyMin = heavyThresholdBytes.value
  const list = visibleApps.value.filter((app) => {
    if (filterPill.value === 'heavy' && (heavyMin === 0 || app.sizeBytes < heavyMin)) return false
    if (filterPill.value === 'quiet' && !app.hasQuietUninstall) return false
    if (filterPill.value === 'games' && !GAME_SOURCES.has(app.source)) return false
    if (
      filterPill.value === 'packages' &&
      app.source !== 'chocolatey' &&
      app.source !== 'scoop' &&
      app.source !== 'portable'
    ) {
      return false
    }
    if (filterPill.value === 'signed' && app.signatureStatus !== 'signed') return false
    if (filterPill.value === 'unsigned' && app.signatureStatus !== 'unsigned' && app.signatureStatus !== 'invalid') return false
    if (filterPill.value === 'bundleware' && !app.bundleFlag) return false
    if (!q) return true
    if (matcher.error) return false

    if (searchBy.value === 'name') {
      return matcher.match(app.name)
    }
    if (searchBy.value === 'company') {
      return matcher.match(app.publisher)
    }
    return (
      matcher.match(app.name) ||
      matcher.match(app.publisher) ||
      matcher.match(app.installLocation)
    )
  })

  const dir = sortDir.value === 'asc' ? 1 : -1

  return [...list].sort((a, b) => {
    switch (sortBy.value) {
      case 'company': {
        const hasA = Boolean(a.publisher?.trim())
        const hasB = Boolean(b.publisher?.trim())
        if (hasA !== hasB) return hasA ? -1 : 1
        const cmp = (a.publisher || '').toLowerCase().localeCompare((b.publisher || '').toLowerCase())
        return cmp !== 0 ? cmp * dir : a.name.localeCompare(b.name)
      }
      case 'size': {
        const sa = a.sizeBytes || 0
        const sb = b.sizeBytes || 0
        if ((sa > 0) !== (sb > 0)) return sa > 0 ? -1 : 1
        return (sa - sb) * dir || a.name.localeCompare(b.name)
      }
      case 'date': {
        const da = a.installDate || ''
        const db = b.installDate || ''
        if (Boolean(da) !== Boolean(db)) return da ? -1 : 1
        return da.localeCompare(db) * dir || a.name.localeCompare(b.name)
      }
      default:
        return a.name.localeCompare(b.name) * dir
    }
  })
})

const totalIndexedBytes = computed(() =>
  visibleApps.value.reduce((acc, app) => acc + (app.sizeBytes > 0 ? app.sizeBytes : 0), 0)
)

watch(
  totalIndexedBytes,
  (bytes) => emit('appsBytes', bytes),
  { immediate: true }
)

const selectedApps = computed(() =>
  filteredApps.value.filter((app) => selectedAppIds.value.has(app.id))
)

const selectedQuietApps = computed(() =>
  selectedApps.value.filter((app) => app.hasQuietUninstall)
)

const selectedOrphanedApps = computed(() =>
  selectedApps.value.filter((app) => app.isOrphaned)
)

const selectedTotalBytes = computed(() =>
  selectedApps.value.reduce((acc, app) => acc + (app.sizeBytes > 0 ? app.sizeBytes : 0), 0)
)

watch(
  [
    () => selectedApps.value.length,
    selectedTotalBytes,
    () => selectedQuietApps.value.length,
    () => selectedOrphanedApps.value.length,
    busyText,
  ],
  ([count, totalBytes, quietCount, orphanedCount, busy]) => {
    emit('batchState', {
      count,
      totalBytes,
      quietCount,
      orphanedCount,
      busy: Boolean(busy),
    })
  },
  { immediate: true }
)

const showLabels = computed(() => props.settings.showButtonLabels !== false)

interface AppEnrichPatch {
  id: string
  sizeBytes: number
  openLocation?: string
  installDate?: string
  iconDataUri?: string
  isOrphaned: boolean
  signatureStatus?: string
  signatureSigner?: string
  bundleFlag?: boolean
  bundleReason?: string
}

let stopAppsPatchListener: (() => void) | null = null

function applyAppsPatchBatch(patches: AppEnrichPatch[]) {
  if (!Array.isArray(patches) || patches.length === 0 || apps.value.length === 0) return
  const patchById = new Map<string, AppEnrichPatch>()
  for (const p of patches) {
    if (p?.id) patchById.set(p.id, p)
  }
  if (patchById.size === 0) return

  let touched = false
  for (const app of apps.value) {
    const p = patchById.get(app.id)
    if (!p) continue
    if (p.sizeBytes > 0 && app.sizeBytes !== p.sizeBytes) {
      app.sizeBytes = p.sizeBytes
      touched = true
    }
    if (p.openLocation && app.openLocation !== p.openLocation) {
      app.openLocation = p.openLocation
      touched = true
    }
    if (p.installDate && app.installDate !== p.installDate) {
      app.installDate = p.installDate
      touched = true
    }
    if (p.iconDataUri && app.iconDataUri !== p.iconDataUri) {
      app.iconDataUri = p.iconDataUri
      touched = true
    }
    if (app.isOrphaned !== p.isOrphaned) {
      app.isOrphaned = p.isOrphaned
      touched = true
    }
    if (p.signatureStatus && app.signatureStatus !== p.signatureStatus) {
      app.signatureStatus = p.signatureStatus
      touched = true
    }
    if (p.signatureSigner && app.signatureSigner !== p.signatureSigner) {
      app.signatureSigner = p.signatureSigner
      touched = true
    }
    if (p.bundleFlag !== undefined && Boolean(app.bundleFlag) !== Boolean(p.bundleFlag)) {
      app.bundleFlag = p.bundleFlag
      touched = true
    }
    if (p.bundleReason && app.bundleReason !== p.bundleReason) {
      app.bundleReason = p.bundleReason
      touched = true
    }
  }
  if (touched) {
    triggerRef(apps)
    emit('appsCount', visibleApps.value.length)
  }
}

function clearAppIcon(app: system.InstalledApp) {
  if (!app.iconDataUri) return
  app.iconDataUri = ''
  triggerRef(apps)
}

async function loadApps(force = false) {
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('apps')
    }
    const result = await GetInstalledAppsInstant()
    apps.value = result || []
    emit('appsCount', visibleApps.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

function toggleSelect(id: string, shiftKey = false) {
  selectedAppIds.value = rangeSelection.toggle(
    selectedAppIds.value,
    filteredApps.value.map((a) => a.id),
    id,
    shiftKey
  )
}

function clearSelection() {
  selectedAppIds.value = new Set()
  rangeSelection.resetAnchor()
}

const allFilteredSelected = computed(
  () => filteredApps.value.length > 0 && filteredApps.value.every((a) => selectedAppIds.value.has(a.id))
)

const someFilteredSelected = computed(
  () => filteredApps.value.some((a) => selectedAppIds.value.has(a.id))
)

function toggleSelectAllFiltered() {
  const next = new Set(selectedAppIds.value)
  if (allFilteredSelected.value) {
    for (const app of filteredApps.value) {
      next.delete(app.id)
    }
  } else {
    for (const app of filteredApps.value) {
      next.add(app.id)
    }
  }
  selectedAppIds.value = next
  rangeSelection.resetAnchor()
}

function clearAllFilters() {
  searchQuery.value = ''
  searchBy.value = 'all'
  filterPill.value = 'all'
}

function handleRowKeydown(event: KeyboardEvent, app: system.InstalledApp) {
  if (
    event.key === 'ArrowDown' ||
    event.key === 'ArrowUp' ||
    event.key === 'ArrowRight' ||
    event.key === 'ArrowLeft'
  ) {
    event.preventDefault()
    const rows = Array.from(rootRef.value?.querySelectorAll<HTMLElement>('[data-app-row]') ?? [])
    const idx = rows.indexOf(event.currentTarget as HTMLElement)
    if (idx === -1) return
    const delta = event.key === 'ArrowDown' || event.key === 'ArrowRight' ? 1 : -1
    const nextIdx = Math.max(0, Math.min(rows.length - 1, idx + delta))
    rows[nextIdx]?.focus()
    return
  }
  if (event.key === ' ' && event.target === event.currentTarget) {
    event.preventDefault()
    toggleSelect(app.id, event.shiftKey)
    return
  }
  if (event.key === 'Enter' && event.target === event.currentTarget) {
    event.preventDefault()
    if (app.isOrphaned) {
      void handleForceClean(app)
    } else {
      void handleUninstall(app, false)
    }
  }
}

function inspectApp(app: system.InstalledApp) {
  let tone: InspectorInfo['tone'] = 'neutral'
  let badge = app.arch
  let impact = t.value.inspector.uninstallerStates.standardOnly

  if (app.isOrphaned) {
    tone = 'review'
    badge = t.value.badges.orphaned
    impact = t.value.inspector.uninstallerStates.orphaned
  } else if (app.hasQuietUninstall) {
    tone = 'safe'
    badge = t.value.badges.quiet
    impact = t.value.inspector.uninstallerStates.quietAvailable
  }

  const company = app.publisher || t.value.uninstaller.meta.unknownPublisher
  const sizeLabel = app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : t.value.uninstaller.meta.unknownSize
  let trustSummary = ''
  if (app.bundleFlag) {
    trustSummary = app.bundleReason || t.value.signature.bundleware
    if (tone === 'neutral') tone = 'review'
  } else if (app.signatureStatus === 'signed') {
    trustSummary = app.signatureSigner
      ? t.value.signature.signedBy.replace('{signer}', app.signatureSigner)
      : t.value.signature.signed
  } else if (app.signatureStatus === 'invalid') {
    trustSummary = t.value.signature.invalid
    if (tone === 'neutral') tone = 'review'
  }
  emit('inspect', {
    title: app.name,
    badge,
    tone,
    summary: [company, sizeLabel, `${t.value.uninstaller.columns.installDate}: ${formatInstallDate(app.installDate)}`, trustSummary]
      .filter(Boolean)
      .join(' · '),
    impact,
    detail: app.installLocation || app.registryKey,
  })
}

async function handleForceClean(app: system.InstalledApp) {
  if (busyText.value || uninstallFlow.value) return
  errorMsg.value = ''
  busyText.value = t.value.uninstaller.progress.scanningLeftovers
  try {
    const leftovers = await ScanLeftoversWithLevel(app, 'advanced')
    emit('openLeftovers', {
      subject: app.name,
      items: leftovers || [],
      createBackup: Boolean(props.settings.createRegistryBackup),
    })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyText.value = ''
  }
}

function needsAdminToUninstall(app: system.InstalledApp): boolean {
  const regUpper = (app.registryKey || '').trim().toUpperCase()
  const isUserHive = regUpper.startsWith('HKCU\\') || regUpper.startsWith('HKEY_CURRENT_USER\\')
  return !isUserHive && app.arch !== 'user' && app.source !== 'steam' && app.source !== 'scoop' && app.source !== 'portable'
}

function hasRecordedUninstaller(app: system.InstalledApp): boolean {
  return app.source !== 'portable' && Boolean(app.uninstallString || app.quietUninstallString)
}

function startUninstallFlow(
  pending: PendingUninstallState,
  doRestore: boolean,
  doBackup: boolean,
  chosenLevel: ScanLevel
): boolean {
  if (doRestore && !props.isElevated) {
    emit('requireAdmin', t.value.elevation.restorePointReason)
    return false
  }

  pendingUninstall.value = null
  const flow: UninstallFlowState =
    pending.mode === 'single'
      ? {
          subject: pending.app.name,
          mode: 'single',
          app: pending.app,
          quiet: pending.quiet,
          scanLevel: chosenLevel,
          wantRestorePoint: doRestore,
          wantRegistryBackup: doBackup,
          phase: doRestore ? 'restore' : doBackup ? 'backup' : 'uninstall',
          restoreDone: false,
          backupName: '',
          errorMessage: '',
          timeoutSeconds: props.settings.uninstallTimeoutSec ?? 120,
        }
      : {
          subject: `${pending.apps.length} ${t.value.uninstaller.actions.selectedCount}`,
          mode: 'batch',
          apps: pending.apps,
          quiet: true,
          scanLevel: chosenLevel,
          wantRestorePoint: doRestore,
          wantRegistryBackup: doBackup,
          phase: doRestore ? 'restore' : doBackup ? 'backup' : 'uninstall',
          restoreDone: false,
          backupName: '',
          errorMessage: '',
          timeoutSeconds: props.settings.uninstallTimeoutSec ?? 120,
          maxConcurrency: props.settings.batchMaxConcurrency || 2,
          batchRows: pending.apps.map((app) => ({
            appId: app.id,
            appName: app.name,
            stage: 'queued',
            isMsi: (app.quietUninstallString || app.uninstallString || '').toLowerCase().includes('msiexec'),
            elapsedSec: 0,
            timeoutSec: props.settings.uninstallTimeoutSec ?? 120,
          })),
        }
  uninstallFlow.value = flow
  void runUninstallFlow()
  return true
}

async function openUninstallModal(app: system.InstalledApp, quiet = false) {
  if (busyText.value || uninstallFlow.value) return
  if (!props.isElevated && needsAdminToUninstall(app)) {
    emit('requireAdmin', t.value.elevation.uninstallAppReason)
    return
  }
  const doRestore = Boolean(props.settings.createRestorePoint) && !sessionRestorePointCreated.value
  const doBackup = Boolean(props.settings.createRegistryBackup)

  if (!quiet && props.settings.askBackupOnUninstall === false) {
    startUninstallFlow(
      {
        mode: 'single',
        app,
        quiet,
        preview: null,
        loadingPreview: false,
      },
      doRestore,
      doBackup,
      'advanced'
    )
    return
  }

  wantRestorePoint.value = doRestore
  wantRegistryBackup.value = doBackup
  scanLevel.value = 'advanced'
  void WarmLeftoverIndex()

  const hasCmd = hasRecordedUninstaller(app)
  pendingUninstall.value = {
    mode: 'single',
    app,
    quiet,
    preview: null,
    loadingPreview: hasCmd,
  }
  if (!hasCmd) {
    return
  }
  try {
    const preview = await PreviewUninstallCommand(app, quiet)
    if (pendingUninstall.value?.mode === 'single' && pendingUninstall.value.app.id === app.id) {
      pendingUninstall.value = {
        ...pendingUninstall.value,
        preview,
        loadingPreview: false,
      }
    }
  } catch {
    if (pendingUninstall.value?.mode === 'single' && pendingUninstall.value.app.id === app.id) {
      pendingUninstall.value = {
        ...pendingUninstall.value,
        loadingPreview: false,
      }
    }
  }
}

async function handleUninstall(app: system.InstalledApp, quiet: boolean) {
  await openUninstallModal(app, quiet)
}

async function handleBatchQuiet() {
  if (busyText.value || uninstallFlow.value || selectedQuietApps.value.length === 0) return
  if (!props.isElevated && selectedQuietApps.value.some(needsAdminToUninstall)) {
    emit('requireAdmin', t.value.elevation.uninstallAppReason)
    return
  }
  const doRestore = Boolean(props.settings.createRestorePoint) && !sessionRestorePointCreated.value
  const doBackup = Boolean(props.settings.createRegistryBackup)

  wantRestorePoint.value = doRestore
  wantRegistryBackup.value = doBackup
  scanLevel.value = 'advanced'
  void WarmLeftoverIndex()
  const quietApps = [...selectedQuietApps.value]
  pendingUninstall.value = {
    mode: 'batch',
    apps: quietApps,
    skippedCount: Math.max(0, selectedApps.value.length - quietApps.length),
    totalBytes: quietApps.reduce((acc, a) => acc + (a.sizeBytes > 0 ? a.sizeBytes : 0), 0),
    quiet: true,
    preview: null,
    loadingPreview: false,
  }
}

function requestAbortBatch() {
  if (uninstallFlow.value && uninstallFlow.value.mode === 'batch') {
    uninstallFlow.value = { ...uninstallFlow.value, abortRequested: true }
    void AbortActiveBatchUninstall()
  }
}

async function handleForceStopUninstall(appId: string) {
  if (!appId) return
  try {
    await TerminateActiveUninstall(appId)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

const quietDefaultsSummary = computed(() => {
  const um = t.value.uninstaller.uninstallModal
  const parts = [
    um.quietDefaultAdvanced,
    wantRegistryBackup.value ? um.quietDefaultBackupOn : um.quietDefaultBackupOff,
  ]
  if (sessionRestorePointCreated.value && sessionRestorePointTime.value) {
    parts.push(um.quietDefaultRestoreSession.replace('{time}', sessionRestorePointTime.value))
  } else if (wantRestorePoint.value) {
    parts.push(um.quietDefaultRestoreOn)
  }
  return parts.join(' · ')
})

function beginUninstallFromModal() {
  const pending = pendingUninstall.value
  if (!pending) return
  startUninstallFlow(pending, wantRestorePoint.value, wantRegistryBackup.value, scanLevel.value)
}

async function jumpToLeftoversFromPreview() {
  const pending = pendingUninstall.value
  if (!pending || pending.mode !== 'single') return
  const app = pending.app
  const chosenLevel = scanLevel.value
  pendingUninstall.value = null
  busyText.value = t.value.uninstaller.progress.scanningLeftovers
  try {
    const leftovers = await ScanLeftoversWithLevel(app, chosenLevel)
    emit('openLeftovers', { subject: app.name, items: leftovers || [] })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyText.value = ''
  }
}

async function continueAfterRestoreFailure() {
  const flow = uninstallFlow.value
  if (!flow) return
  uninstallFlow.value = {
    ...flow,
    wantRestorePoint: false,
    errorMessage: '',
    phase: flow.wantRegistryBackup ? 'backup' : 'uninstall',
  }
  await runUninstallFlow()
}

async function recoverWithLeftoverScan() {
  const flow = uninstallFlow.value
  if (!flow || !flow.app) {
    uninstallFlow.value = null
    return
  }
  const app = flow.app
  uninstallFlow.value = { ...flow, phase: 'scan', errorMessage: '' }
  errorMsg.value = ''
  try {
    const leftovers = await ScanLeftoversWithLevel(app, flow.scanLevel)
    await loadApps()
    uninstallFlow.value = null
    emit('openLeftovers', {
      subject: app.name,
      items: leftovers || [],
      createBackup: flow.wantRegistryBackup,
    })
  } catch (err) {
    uninstallFlow.value = null
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function runUninstallFlow() {
  const flow = uninstallFlow.value
  if (!flow) return
  errorMsg.value = ''

  if (flow.wantRestorePoint && !flow.restoreDone) {
    uninstallFlow.value = { ...flow, phase: 'restore', errorMessage: '' }
    try {
      await createSessionRestorePoint(`Saken Uninstaller: Before uninstalling ${flow.subject}`)
      if (!uninstallFlow.value) return
      uninstallFlow.value = { ...uninstallFlow.value, restoreDone: true }
    } catch (err) {
      if (!uninstallFlow.value) return
      uninstallFlow.value = {
        ...uninstallFlow.value,
        phase: 'restore_error',
        errorMessage: err instanceof Error ? err.message : String(err),
      }
      return
    }
  }

  const active = uninstallFlow.value
  if (!active) return

  if (active.mode === 'single' && active.app) {
    const app = active.app
    if (active.wantRegistryBackup && !active.backupName) {
      uninstallFlow.value = { ...active, phase: 'backup' }
      try {
        const regPath = await BackupAppRegistry(app)
        if (uninstallFlow.value && regPath) {
          const base = regPath.split(/[/\\]/).pop() || regPath
          uninstallFlow.value = { ...uninstallFlow.value, backupName: base }
        }
      } catch (err) {
        console.error('Registry backup warning:', err)
      }
    }

    if (!uninstallFlow.value) return
    if (hasRecordedUninstaller(app)) {
      uninstallFlow.value = { ...uninstallFlow.value, phase: 'uninstall' }
      try {
        await UninstallApp(app, active.quiet, false)
      } catch (err) {
        if (!uninstallFlow.value) return
        uninstallFlow.value = {
          ...uninstallFlow.value,
          phase: 'uninstall_error',
          errorMessage: err instanceof Error ? err.message : String(err),
        }
        return
      }
    }

    if (!uninstallFlow.value) return
    uninstallFlow.value = { ...uninstallFlow.value, phase: 'scan' }
    try {
      const leftovers = await ScanLeftoversWithLevel(app, active.scanLevel)
      await loadApps()
      uninstallFlow.value = null
      emit('openLeftovers', {
        subject: app.name,
        items: leftovers || [],
        createBackup: active.wantRegistryBackup,
      })
    } catch (err) {
      uninstallFlow.value = null
      errorMsg.value = err instanceof Error ? err.message : String(err)
    }
    return
  }

  const queue = [...(active.apps || [])]
  const combinedLeftovers: system.LeftoverItem[] = []
  const seenIds = new Set<string>()
  const failures: string[] = []

  if (active.wantRegistryBackup) {
    uninstallFlow.value = { ...active, phase: 'backup' }
    for (const app of queue) {
      try {
        const regPath = await BackupAppRegistry(app)
        if (uninstallFlow.value && regPath && !uninstallFlow.value.backupName) {
          uninstallFlow.value = {
            ...uninstallFlow.value,
            backupName: regPath.split(/[/\\]/).pop() || regPath,
          }
        }
      } catch {
        // continue batch backups
      }
    }
  }

  let completedCount = 0
  let stoppedEarly = false
  const completedApps: system.InstalledApp[] = []
  const byAppId = new Map(queue.map((a) => [a.id, a]))

  if (uninstallFlow.value) {
    uninstallFlow.value = {
      ...uninstallFlow.value,
      phase: 'uninstall',
      subject: t.value.uninstaller.uninstallModal.batchSubject.replace('{count}', String(queue.length)),
    }
  }

  let offBatchProgress: (() => void) | null = null
  try {
    offBatchProgress = EventsOn(
      'saken:batch-uninstall-progress',
      (ev: {
        appId: string
        appName: string
        stage: string
        isMsi: boolean
        elapsedSec: number
        timeoutSec: number
        error?: string
      }) => {
        const flow = uninstallFlow.value
        if (!flow || flow.mode !== 'batch' || !flow.batchRows) return
        const nextRows: BatchUninstallRow[] = flow.batchRows.map((row) =>
          row.appId === ev.appId
            ? {
                ...row,
                stage: (ev.stage as BatchUninstallRow['stage']) || row.stage,
                isMsi: Boolean(ev.isMsi),
                elapsedSec: ev.elapsedSec ?? row.elapsedSec,
                timeoutSec: ev.timeoutSec ?? row.timeoutSec,
                error: ev.error || row.error,
              }
            : row
        )
        uninstallFlow.value = { ...flow, batchRows: nextRows }
      }
    )

    const batchRes = await BatchUninstallApps(
      system.BatchUninstallRequest.createFrom({
        apps: queue,
        quiet: true,
        createBackup: false,
        maxConcurrency: active.maxConcurrency || props.settings.batchMaxConcurrency || 2,
        timeoutSeconds: active.timeoutSeconds ?? props.settings.uninstallTimeoutSec ?? 120,
        runHooks: Boolean(props.settings.preUninstallHook || props.settings.postUninstallHook),
      })
    )

    stoppedEarly = Boolean(batchRes.cancelled || uninstallFlow.value?.abortRequested)
    const handledIds = new Set([...(batchRes.completedAppIds || []), ...(batchRes.terminatedAppIds || [])])
    for (const id of handledIds) {
      const matched = byAppId.get(id)
      if (matched) {
        completedApps.push(matched)
      }
    }
    completedCount = completedApps.length
    if (batchRes.failedErrors?.length) {
      failures.push(...batchRes.failedErrors)
    }
  } catch (err) {
    failures.push(err instanceof Error ? err.message : String(err))
  } finally {
    if (offBatchProgress) {
      offBatchProgress()
    }
  }

  if (completedApps.length > 0 && uninstallFlow.value) {
    uninstallFlow.value = {
      ...uninstallFlow.value,
      phase: 'scan',
      subject: t.value.uninstaller.uninstallModal.batchSubject.replace('{count}', String(completedApps.length)),
    }
    try {
      const leftovers = await ScanBatchLeftovers(completedApps, active.scanLevel)
      for (const item of leftovers || []) {
        if (!seenIds.has(item.id)) {
          seenIds.add(item.id)
          combinedLeftovers.push(item)
        }
      }
    } catch (err) {
      failures.push(err instanceof Error ? err.message : String(err))
    }
  }

  clearSelection()
  await loadApps()
  uninstallFlow.value = null
  if (failures.length > 0) {
    errorMsg.value = failures.join(' | ')
  }
  if (combinedLeftovers.length > 0) {
    emit('openLeftovers', {
      subject: t.value.uninstaller.uninstallModal.batchSubject.replace('{count}', String(completedCount || queue.length)),
      items: combinedLeftovers,
      createBackup: active.wantRegistryBackup,
    })
  } else if (failures.length === 0) {
    const um = t.value.uninstaller.uninstallModal
    showToast(
      stoppedEarly
        ? um.batchStoppedToast.replace('{done}', String(completedCount)).replace('{total}', String(queue.length))
        : um.batchCompletedToast.replace('{count}', String(completedCount))
    )
  }
}

async function handleBatchScanLeftovers() {
  if (busyText.value || selectedOrphanedApps.value.length === 0) return
  errorMsg.value = ''
  const queue = [...selectedOrphanedApps.value]
  const combinedLeftovers: system.LeftoverItem[] = []
  const seenIds = new Set<string>()
  const failures: string[] = []

  try {
    busyText.value = `${t.value.uninstaller.progress.batchScanningLeftovers} (${queue.length})`
    try {
      const leftovers = await ScanBatchLeftovers(queue, 'advanced')
      for (const item of leftovers || []) {
        if (!seenIds.has(item.id)) {
          seenIds.add(item.id)
          combinedLeftovers.push(item)
        }
      }
    } catch (err) {
      failures.push(err instanceof Error ? err.message : String(err))
    }

    if (failures.length > 0) {
      errorMsg.value = failures.join(' | ')
    }
    emit('openLeftovers', {
      subject: `${queue.length} ${t.value.uninstaller.actions.selectedCount}`,
      items: combinedLeftovers,
      createBackup: Boolean(props.settings.createRegistryBackup),
    })
  } finally {
    busyText.value = ''
  }
}

defineExpose({
  reload: loadApps,
  openUninstallModal,
  runBatchQuiet: handleBatchQuiet,
  runBatchScanLeftovers: handleBatchScanLeftovers,
  clearSelection,
  applyAppsPatchBatch,
})

onMounted(() => {
  document.addEventListener('click', handleDocClickFilters)
  document.addEventListener('mousedown', handleGlobalContextDismissMouseDown)
  document.addEventListener('keydown', handleGlobalContextEscape)
  window.addEventListener('scroll', handleGlobalContextScroll, true)
  window.addEventListener('resize', closeContextMenu)
  stopAppsPatchListener = EventsOn('saken:apps-patch', (batch: AppEnrichPatch[]) => {
    applyAppsPatchBatch(batch)
  })
  void GetActiveInstallMonitor()
    .then((summary) => {
      monitorActive.value = Boolean(summary?.sessionId)
    })
    .catch(() => {})
  if (props.initialRestoreTime) {
    sessionRestorePointCreated.value = true
    sessionRestorePointTime.value = props.initialRestoreTime
  } else {
    void refreshSessionRestorePoint()
  }
  if (Array.isArray(props.initialApps) && props.initialApps.length > 0) {
    apps.value = props.initialApps
    if (Array.isArray(props.pendingPatches) && props.pendingPatches.length > 0) {
      applyAppsPatchBatch(props.pendingPatches.splice(0, props.pendingPatches.length))
    }
    emit('appsCount', visibleApps.value.length)
  } else {
    void loadApps()
  }
})

onBeforeUnmount(() => {
  stopAppsPatchListener?.()
  stopAppsPatchListener = null
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
  document.body.style.cursor = ''
  document.removeEventListener('click', handleDocClickFilters)
  document.removeEventListener('mousedown', handleGlobalContextDismissMouseDown)
  document.removeEventListener('keydown', handleGlobalContextEscape)
  window.removeEventListener('scroll', handleGlobalContextScroll, true)
  window.removeEventListener('resize', closeContextMenu)
  window.removeEventListener('mousemove', onMouseMoveResize)
  window.removeEventListener('mouseup', stopResize)
})
</script>

<template>
  <div ref="rootRef" class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.uninstaller.title"
      :count="visibleApps.length"
      :subtitle="t.uninstaller.subtitle"
    >
      <template #actions>
        <div
          role="group"
          :aria-label="t.uninstaller.view.label"
          class="inline-flex items-center h-9 p-0.5 rounded-lg border border-border bg-surface"
        >
          <button
            v-for="mode in [
              { id: 'details', label: t.uninstaller.view.details, icon: Table2 },
              { id: 'list', label: t.uninstaller.view.list, icon: List },
              { id: 'icons', label: t.uninstaller.view.icons, icon: LayoutGrid },
            ] as const"
            :key="mode.id"
            type="button"
            :title="mode.label"
            :aria-label="mode.label"
            :aria-pressed="viewMode === mode.id"
            @click="viewMode = mode.id"
            class="inline-flex items-center justify-center w-8 h-7 rounded-md transition-colors"
            :class="
              viewMode === mode.id
                ? 'bg-zinc-100 text-zinc-950 font-medium'
                : 'text-zinc-400 hover:text-zinc-200'
            "
          >
            <component :is="mode.icon" class="w-3.5 h-3.5" />
          </button>
        </div>

        <div ref="toolsMenuRef" class="relative">
          <button
            type="button"
            :aria-expanded="toolsOpen"
            @click="toolsOpen = !toolsOpen; if (toolsOpen) filtersOpen = false"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border text-xs font-medium transition-colors"
            :class="
              monitorActive
                ? 'border-accent/45 bg-accent/10 text-accent-text hover:bg-accent/20'
                : 'border-border bg-surface text-zinc-200 hover:bg-surfaceHover'
            "
          >
            <span v-if="monitorActive" class="w-2 h-2 rounded-full bg-accent animate-pulse shrink-0" />
            <Wrench v-else class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
            <span>{{ t.uninstaller.actions.toolsBtn }}</span>
            <ChevronDown class="w-3.5 h-3.5 text-zinc-500 transition-transform" :class="{ 'rotate-180': toolsOpen }" />
          </button>

          <Transition name="sk-popover">
            <div
              v-if="toolsOpen"
              class="absolute right-0 mt-1.5 w-72 rounded-lg border border-border bg-surface shadow-xl p-1.5 z-40 flex flex-col gap-0.5"
            >
              <button
                type="button"
                @click="openInstallMonitorModal"
                class="w-full text-left flex items-start gap-2.5 px-2.5 py-2 rounded-md hover:bg-surfaceHover transition-colors"
              >
                <span v-if="monitorActive" class="mt-1.5 w-2 h-2 rounded-full bg-accent animate-pulse shrink-0" />
                <Activity v-else class="w-4 h-4 text-accent-text mt-0.5 shrink-0" />
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.actions.installMonitorBtn }}</div>
                  <div class="text-micro text-zinc-400 line-clamp-1">{{ t.installMonitor.subtitle }}</div>
                </div>
              </button>

              <button
                type="button"
                @click="openPresetsModal"
                class="w-full text-left flex items-start gap-2.5 px-2.5 py-2 rounded-md hover:bg-surfaceHover transition-colors"
              >
                <ListFilter class="w-4 h-4 text-accent-text mt-0.5 shrink-0" />
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.actions.presetsBtn }}</div>
                  <div class="text-micro text-zinc-400 line-clamp-1">{{ t.uninstaller.presets.subtitle }}</div>
                </div>
              </button>

              <button
                type="button"
                @click="openAppMoverModal(null)"
                class="w-full text-left flex items-start gap-2.5 px-2.5 py-2 rounded-md hover:bg-surfaceHover transition-colors"
              >
                <ArrowRightLeft class="w-4 h-4 text-accent-text mt-0.5 shrink-0" />
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.actions.appMoverBtn }}</div>
                  <div class="text-micro text-zinc-400 line-clamp-1">{{ t.uninstaller.appMover.subtitle }}</div>
                </div>
              </button>

              <div class="my-1 border-t border-border/60" />

              <button
                type="button"
                @click="openExportModal('html')"
                class="w-full text-left flex items-start gap-2.5 px-2.5 py-2 rounded-md hover:bg-surfaceHover transition-colors"
              >
                <Download class="w-4 h-4 text-accent-text mt-0.5 shrink-0" />
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.actions.exportBtn }}</div>
                  <div class="text-micro text-zinc-400 line-clamp-1">{{ t.uninstaller.contextMenu.exportList }}</div>
                </div>
              </button>
            </div>
          </Transition>
        </div>
      </template>
    </WorkspaceHeader>

    <!-- Single-Row Toolbar: Search (Ctrl+K) + Segmented Filter Pills + Sort + Filters + Refresh -->
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="searchQuery"
          type="text"
          :placeholder="t.uninstaller.searchPlaceholder"
          :title="searchMatcher.error ? `${t.uninstaller.regexInvalid}: ${searchMatcher.error}` : undefined"
          @keydown.escape="searchQuery ? (searchQuery = '') : searchInputRef?.blur()"
          class="w-full h-9 pl-9 pr-24 rounded-md border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none"
          :class="searchMatcher.error ? 'border-danger/60 focus:border-danger' : 'border-border focus:border-zinc-500'"
        />
        <div class="absolute right-2 top-1/2 -translate-y-1/2 flex items-center gap-1">
          <button
            v-if="searchQuery"
            type="button"
            @click="searchQuery = ''; searchInputRef?.focus()"
            class="p-1 rounded text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
            :aria-label="t.common.clearSearch"
          >
            <X class="w-3.5 h-3.5" />
          </button>
          <kbd
            v-else
            class="pointer-events-none px-1.5 py-0.5 rounded border border-border bg-canvas font-mono text-badge text-zinc-500 transition-opacity group-focus-within:opacity-0"
          >
            Ctrl K
          </kbd>
          <button
            type="button"
            :aria-pressed="regexMode"
            :title="t.uninstaller.regexToggle"
            @click="regexMode = !regexMode"
            class="px-1.5 py-0.5 rounded border font-mono text-badge transition-colors"
            :class="
              regexMode
                ? searchMatcher.error
                  ? 'border-danger/60 bg-danger/15 text-danger-text font-semibold'
                  : 'border-accent/45 bg-accent/15 text-accent-text font-semibold'
                : 'border-border bg-canvas text-zinc-500 hover:text-zinc-200'
            "
          >
            .*
          </button>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <FilterPillBar
          :model-value="filterPill"
          :options="primaryPills"
          :aria-label="t.uninstaller.title"
          @update:model-value="filterPill = $event as FilterPill"
        />

        <!-- Direct Sort Controls for List & Icons Views -->
        <div v-if="viewMode !== 'details'" class="inline-flex items-center gap-1">
          <SakenSelect
            v-model="sortBy"
            :options="sortOptions"
            size="md"
            surface="surface"
            :aria-label="t.uninstaller.sort.name.split(':')[0]"
            @change="sortDir = defaultSortDir(sortBy)"
            class="w-44"
          />
          <button
            type="button"
            :title="t.uninstaller.sortDirToggle"
            :aria-label="t.uninstaller.sortDirToggle"
            @click="sortDir = sortDir === 'asc' ? 'desc' : 'asc'"
            class="w-9 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center transition-colors"
          >
            <ArrowDownUp class="w-3.5 h-3.5" />
          </button>
        </div>

        <!-- Progressive Disclosure Popover for Sources, Search Scope & System Components -->
        <UninstallerFiltersPopover
          ref="filtersMenuRef"
          :open="filtersOpen"
          :locale="locale"
          :filter-pill="filterPill"
          :search-by="searchBy"
          :search-by-options="searchByOptions"
          :show-hidden-system="showHiddenSystem"
          :has-custom-col-widths="hasCustomColWidths"
          :has-active-secondary-filters="hasActiveSecondaryFilters"
          :counts="counts"
          @update:open="filtersOpen = $event; if ($event) toolsOpen = false"
          @update:filter-pill="filterPill = $event"
          @update:search-by="searchBy = $event"
          @update:show-hidden-system="showHiddenSystem = $event"
          @reset-col-widths="resetColWidths"
        />

        <button
          type="button"
          :disabled="loading || !!busyText"
          @click="loadApps(true)"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ t.uninstaller.refresh }}</span>
        </button>
      </div>
    </div>

    <!-- Busy / Error Status -->
    <div
      v-if="busyText"
      class="shrink-0 px-4 py-2.5 rounded-md border border-border bg-surface text-xs font-mono text-emerald-400 flex items-center gap-2"
    >
      <Loader2 class="w-4 h-4 animate-spin shrink-0" />
      <span>{{ busyText }}</span>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="loadApps(true)"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <!-- Background Re-Scan Progress Strip (when refreshing populated list) -->
    <div
      v-if="loading && apps.length > 0"
      aria-busy="true"
      :aria-label="t.uninstaller.scanningApps"
      class="shrink-0 h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none"
    >
      <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
    </div>

    <!-- Initial Loading Skeleton (ViewMode-Aware) -->
    <UninstallerSkeleton
      v-if="loading && apps.length === 0"
      :view-mode="viewMode"
      :locale="locale"
      :show-small-icons="Boolean(settings.showSmallIcons)"
      :has-custom-col-widths="hasCustomColWidths"
      :col-style="colStyle"
    />

    <!-- Empty State -->
    <div
      v-else-if="filteredApps.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center flex flex-col items-center gap-2"
    >
      <div class="text-sm font-medium text-zinc-200">{{ t.uninstaller.emptyTitle }}</div>
      <p class="text-xs text-zinc-400">{{ t.uninstaller.emptyHint }}</p>
      <button
        v-if="searchQuery || filterPill !== 'all' || searchBy !== 'all'"
        type="button"
        @click="clearAllFilters"
        class="mt-2 inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover transition-colors"
      >
        <X class="w-3.5 h-3.5 text-zinc-400" />
        <span>{{ t.uninstaller.actions.resetFilters }}</span>
      </button>
    </div>

    <!-- DETAILS VIEW WITH RESPONSIVE DEFAULTS & VIEWPORT-PINNED SCROLLBAR -->
    <UninstallerDetailsTable
      v-else-if="viewMode === 'details'"
      ref="detailsTableRef"
      :apps="filteredApps"
      :selected-ids="selectedAppIds"
      :all-filtered-selected="allFilteredSelected"
      :some-filtered-selected="someFilteredSelected"
      :sort-by="sortBy"
      :sort-dir="sortDir"
      :has-custom-col-widths="hasCustomColWidths"
      :custom-table-width-px="customTableWidthPx"
      :col-style="colStyle"
      :locale="locale"
      :show-small-icons="Boolean(settings.showSmallIcons)"
      :show-labels="showLabels"
      :heavy-threshold-bytes="heavyThresholdBytes"
      :busy="Boolean(busyText)"
      @toggle-select-all="toggleSelectAllFiltered"
      @toggle-select="toggleSelect"
      @sort="toggleColumnSort"
      @start-resize="startResize"
      @reset-col-widths="resetColWidths"
      @inspect="inspectApp"
      @keydown-row="handleRowKeydown"
      @context-menu="openContextMenu"
      @clear-icon="clearAppIcon"
      @force-clean="handleForceClean"
      @uninstall="handleUninstall"
    />

    <!-- COMPACT LIST / ICONS GRID VIEWS (lazy chunk) -->
    <UninstallerAltViews
      v-else
      :mode="viewMode"
      :apps="filteredApps"
      :selected-ids="selectedAppIds"
      :locale="locale"
      :show-small-icons="Boolean(settings.showSmallIcons)"
      :show-labels="showLabels"
      :heavy-threshold-bytes="heavyThresholdBytes"
      :busy="Boolean(busyText)"
      @inspect="inspectApp"
      @keydown-row="handleRowKeydown"
      @context-menu="openContextMenu"
      @toggle-select="toggleSelect"
      @clear-icon="clearAppIcon"
      @force-clean="handleForceClean"
      @uninstall="handleUninstall"
    />

    <UninstallConfirmModal
      :pending="pendingUninstall"
      :locale="locale"
      v-model:want-restore-point="wantRestorePoint"
      v-model:want-registry-backup="wantRegistryBackup"
      v-model:scan-level="scanLevel"
      :session-restore-point-created="sessionRestorePointCreated"
      :session-restore-point-time="sessionRestorePointTime"
      :quiet-defaults-summary="quietDefaultsSummary"
      :has-recorded-uninstaller="hasRecordedUninstaller"
      @close="pendingUninstall = null"
      @confirm="beginUninstallFromModal()"
      @jump-to-leftovers="jumpToLeftoversFromPreview"
    />

    <UninstallProgressModal
      :flow="uninstallFlow"
      :locale="locale"
      @close="uninstallFlow = null"
      @continue-after-restore-failure="continueAfterRestoreFailure"
      @recover-with-leftover-scan="recoverWithLeftoverScan"
      @request-abort="requestAbortBatch"
      @force-stop="handleForceStopUninstall"
    />

    <!-- Right-Click Context Menu -->
    <UninstallerContextMenu
      ref="contextMenuRef"
      :menu="contextMenu"
      :locale="locale"
      :can-quiet-uninstall="contextMenu ? canAttemptQuietUninstall(contextMenu.app) : false"
      :has-uninstall-cmd="contextMenu ? Boolean(appUninstallCmd(contextMenu.app)) : false"
      :has-about-url="contextMenu ? Boolean(appAboutUrl(contextMenu.app)) : false"
      @update-submenu="handleUpdateContextSubmenu"
      @force-clean="(app) => { closeContextMenu(); handleForceClean(app) }"
      @uninstall="(app, quiet) => { closeContextMenu(); handleUninstall(app, quiet) }"
      @move-app="(app) => { closeContextMenu(); openAppMoverModal(app) }"
      @open-install-location="ctxOpenInstallLocation"
      @open-registry-key="ctxOpenRegistryKey"
      @copy-uninstall-command="ctxCopyUninstallCommand"
      @search-google="ctxSearchGoogle"
      @open-about-link="ctxOpenAboutLink"
      @open-export="openExportModal"
    />

    <ExportAppsModal
      :open="exportModalOpen"
      :format="exportModalFormat"
      :apps="visibleApps"
      :locale="locale"
      @close="exportModalOpen = false"
      @exported="handleAppsExported"
    />

    <InstallMonitorModal
      v-if="monitorModalMounted"
      :open="monitorModalOpen"
      :locale="locale"
      @close="monitorModalOpen = false"
      @active-change="monitorActive = $event"
      @open-leftovers="emit('openLeftovers', $event)"
    />

    <PresetsModal
      v-if="presetsModalMounted"
      :open="presetsModalOpen"
      :locale="locale"
      :selected-apps="selectedApps"
      @close="presetsModalOpen = false"
      @select-apps="handlePresetSelectApps"
      @run-batch="handlePresetRunBatch"
      @notice="showToast"
    />

    <AppMoverModal
      v-if="appMoverModalMounted"
      :open="appMoverModalOpen"
      :locale="locale"
      :apps="apps"
      :initial-app="appMoverInitialApp"
      :is-elevated="isElevated"
      @close="appMoverModalOpen = false"
      @moved="() => { void loadApps(true) }"
      @restored="() => { void loadApps(true) }"
      @require-admin="emit('requireAdmin', $event)"
      @busy-change="emit('moverBusyChange', $event)"
      @notice="showToast"
    />

    <ToastBanner :message="toastMessage" />
  </div>
</template>
