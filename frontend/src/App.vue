<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onErrorCaptured, onMounted, ref, watch, type Component } from 'vue'
import {
  Activity,
  AppWindow,
  ArrowUpCircle,
  BookOpen,
  Check,
  CheckCircle2,
  Copy,
  Cpu,
  Crosshair,
  ExternalLink,
  FolderArchive,
  FolderSearch,
  Globe,
  Heart,
  HelpCircle,
  Info,
  Layers,
  Minus,
  PanelLeftClose,
  PanelLeftOpen,
  Power,
  Radar,
  RefreshCw,
  RotateCcw,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Square,
  Wrench,
  X,
} from 'lucide-vue-next'
import {
  ConfirmForceQuit,
  GetBootstrapState,
  OpenExternalURL,
  PrefetchTab,
  RelaunchAsAdmin,
  SaveSettings,
  StartHunterMode,
  StopHunterMode,
} from '../wailsjs/go/main/App'
import {
  EventsOn,
  OnFileDrop,
  OnFileDropOff,
  Quit,
  WindowIsMaximised,
  WindowMinimise,
  WindowToggleMaximise,
} from '../wailsjs/runtime/runtime'
import { system } from '../wailsjs/go/models'
import { useToast } from './composables/useToast'
import type BrowserCleanerViewType from './components/BrowserCleanerView.vue'
import type DiagnosticsViewType from './components/DiagnosticsView.vue'
import InspectorBar, { type BatchBarState, type InspectorInfo } from './components/InspectorBar.vue'
import SakenLogo from './components/SakenLogo.vue'
import type QuickCleanViewType from './components/QuickCleanView.vue'
import ConfirmModal from './components/ui/ConfirmModal.vue'
import ToastBanner from './components/ui/ToastBanner.vue'
import UninstallerView from './components/UninstallerView.vue'
import type WindowsAppsViewType from './components/WindowsAppsView.vue'
import { ensureLocaleLoaded, getMessages, localeHtmlLang, normalizeLocale, type Locale } from './i18n'
import {
  buildSanitizedDiagnosticReport,
  loadWithRetry,
  normalizeGlobalUIError,
  subscribeGlobalUIErrors,
  type GlobalUIError,
} from './utils/diagnostics'
import { hasOpenModals } from './utils/modalStack'

const tabLoaders = {
  diagnostics: () => import('./components/DiagnosticsView.vue'),
  uninstaller: () => import('./components/UninstallerView.vue'),
  updates: () => import('./components/AppUpdatesView.vue'),
  windowsApps: () => import('./components/WindowsAppsView.vue'),
  spaceRadar: () => import('./components/SpaceRadarView.vue'),
  quickClean: () => import('./components/QuickCleanView.vue'),
  browsers: () => import('./components/BrowserCleanerView.vue'),
  orphaned: () => import('./components/OrphanedCleanerView.vue'),
  startup: () => import('./components/StartupView.vue'),
  forcedUninstall: () => import('./components/ForcedUninstallView.vue'),
} as const

const prefetchedTabs = new Set<string>(['uninstaller'])
const lastDataPrefetchAt = new Map<string, number>()
function prefetchTab(tabId: TabId) {
  if (!prefetchedTabs.has(tabId)) {
    prefetchedTabs.add(tabId)
    void tabLoaders[tabId]()
  }
  const now = Date.now()
  const prev = lastDataPrefetchAt.get(tabId) ?? 0
  if (now - prev >= 15000) {
    lastDataPrefetchAt.set(tabId, now)
    void PrefetchTab(tabId)
  }
}

const AboutModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/AboutModal.vue')))
const ActivityBackupModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/ActivityBackupModal.vue')))
const AppUpdatesView = defineAsyncComponent(() => loadWithRetry(tabLoaders.updates))
const BrowserCleanerView = defineAsyncComponent(() => loadWithRetry(tabLoaders.browsers))
const DiagnosticsView = defineAsyncComponent(() => loadWithRetry(tabLoaders.diagnostics))
const ForcedUninstallView = defineAsyncComponent(() => loadWithRetry(tabLoaders.forcedUninstall))
const GuideModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/GuideModal.vue')))
const HunterGuideModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/HunterGuideModal.vue')))
const LeftoverModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/LeftoverModal.vue')))
const OptionsModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/OptionsModal.vue')))
const OrphanedCleanerView = defineAsyncComponent(() => loadWithRetry(tabLoaders.orphaned))
const PermissionsModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/PermissionsModal.vue')))
const QuickCleanView = defineAsyncComponent(() => loadWithRetry(tabLoaders.quickClean))
const SpaceRadarView = defineAsyncComponent(() => loadWithRetry(tabLoaders.spaceRadar))
const StartupView = defineAsyncComponent(() => loadWithRetry(tabLoaders.startup))
const WindowsAppsView = defineAsyncComponent(() => loadWithRetry(tabLoaders.windowsApps))
const WindowsToolsModal = defineAsyncComponent(() => loadWithRetry(() => import('./components/WindowsToolsModal.vue')))
import { formatBytes } from './utils/format'

type TabId =
  | 'diagnostics'
  | 'uninstaller'
  | 'updates'
  | 'windowsApps'
  | 'spaceRadar'
  | 'quickClean'
  | 'browsers'
  | 'orphaned'
  | 'startup'
  | 'forcedUninstall'

type SectionId = 'software' | 'cleanup' | 'system'

interface SubTabItem {
  id: TabId
  label: string
  icon: Component
  count: number | null
  badgeHighlight: boolean
  badgeTone?: 'emerald' | 'amber'
  hint: string
}

interface TopSectionItem {
  id: SectionId
  label: string
  hasAlert: boolean
  alertTone: 'emerald' | 'amber'
  subTabs: SubTabItem[]
}

const GITHUB_URL = 'https://github.com/ImSyrp/Saken-Uninstaller'
const DONATIONS_URL = 'https://ko-fi.com/imsyrp'

const activeTab = ref<TabId>('uninstaller')
const visitedTabs = ref<Set<TabId>>(new Set())
const bootstrapped = ref(false)
const bootstrapApps = ref<system.InstalledApp[]>([])
const bootstrapRestoreTime = ref('')
type AppPatchPayload = {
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
const pendingAppPatches: AppPatchPayload[] = []
const appVersion = ref('1.0.0')
const platform = ref<system.PlatformInfo | null>(null)
const isElevated = computed(() => Boolean(platform.value?.isElevated))
const pendingDropPath = ref('')
const pendingDropNonce = ref(0)
const pendingInspection = ref<system.TargetInspection | null>(null)
const pendingHunterAction = ref<{ action: string; nonce: number } | null>(null)
const hunterActive = ref(false)
const hunterOriginTab = ref<TabId>('uninstaller')
const hunterGuideOpen = ref(false)
let stopHunterListener: (() => void) | null = null
let stopCloseBlockedListener: (() => void) | null = null
let stopBootstrapAppsPatchListener: (() => void) | null = null
const settings = ref<system.AppSettings>(
  system.AppSettings.createFrom({
    language: 'en',
    theme: 'system',
    alwaysRunAsAdmin: false,
    showSystemComponents: false,
    createRestorePoint: false,
    checkAllLeftovers: false,
    scanAllUserAccounts: false,
    stopRunningProcesses: true,
    deleteLeftoversToBin: true,
    createRegistryBackup: true,
    askBackupOnUninstall: true,
    heavyThresholdMB: 1024,
    windowsAppsHeavyThresholdMB: 100,
    excludedRegistryKeys: [],
    excludedFolders: [],
    junkIgnoreRecent24h: true,
    junkIgnoreRecentHours: 24,
    junkDeleteToBin: false,
    junkExcludedFolders: [],
    junkIncludedFolders: [],
    defaultViewMode: 'details',
    showSmallIcons: false,
    showButtonLabels: true,
    hunterHasPos: false,
    hunterPosX: 0,
    hunterPosY: 0,
    hunterAlwaysOnTop: true,
    hunterOpacity: 100,
    hunterMinimizeWindow: true,
    hunterShowTooltip: true,
    hunterAllowPortableCleanup: true,
    hunterClickAction: 'menu',
    customTools: [],
  })
)

const diagnosticsCount = ref(0)
const appsCount = ref(0)
const totalIndexedBytes = ref(0)
const uninstallerBatch = ref<BatchBarState | null>(null)
const updatesCount = ref(0)
const windowsAppsCount = ref(0)
const radarCount = ref(0)
const junkCount = ref(0)
const browsersCount = ref(0)
const orphanedCount = ref(0)
const startupCount = ref(0)
const sessionFreedBytes = ref(0)
const lastCleanBanner = ref('')

const diagnosticsRef = ref<InstanceType<typeof DiagnosticsViewType> | null>(null)
const uninstallerRef = ref<InstanceType<typeof UninstallerView> | null>(null)
const windowsAppsRef = ref<InstanceType<typeof WindowsAppsViewType> | null>(null)
const quickCleanRef = ref<InstanceType<typeof QuickCleanViewType> | null>(null)
const browserRef = ref<InstanceType<typeof BrowserCleanerViewType> | null>(null)

function handleDiagnosticsNavigate(tab: TabId, subTab?: string) {
  activeTab.value = tab
  if (tab === 'quickClean' && subTab === 'installers') {
    void nextTick(() => {
      quickCleanRef.value?.openSubTab('installers')
    })
  }
}
const modalOpen = ref(false)
const modalSubject = ref('')
const modalItems = ref<system.LeftoverItem[]>([])
const modalCreateBackup = ref(true)
const guideOpen = ref(false)
const aboutOpen = ref(false)
const activityModalOpen = ref(false)
const activityModalTab = ref<'activity' | 'backups'>('activity')
const optionsOpen = ref(false)
const toolsOpen = ref(false)
const permissionsOpen = ref(false)
const pendingWindowsAppRemoval = ref<system.WindowsApp | null>(null)
const mountedModals = ref({
  leftover: false,
  guide: false,
  hunterGuide: false,
  about: false,
  activity: false,
  options: false,
  tools: false,
  permissions: false,
})

watch(
  [modalOpen, guideOpen, hunterGuideOpen, aboutOpen, activityModalOpen, optionsOpen, toolsOpen, permissionsOpen],
  ([leftover, guide, hunterGuide, about, activity, options, tools, permissions]) => {
    if (leftover) mountedModals.value.leftover = true
    if (guide) mountedModals.value.guide = true
    if (hunterGuide) mountedModals.value.hunterGuide = true
    if (about) mountedModals.value.about = true
    if (activity) mountedModals.value.activity = true
    if (options) mountedModals.value.options = true
    if (tools) mountedModals.value.tools = true
    if (permissions) mountedModals.value.permissions = true
  },
  { flush: 'sync' }
)

watch(
  windowsAppsRef,
  (inst) => {
    if (!inst || !pendingWindowsAppRemoval.value) return
    const target = pendingWindowsAppRemoval.value
    pendingWindowsAppRemoval.value = null
    inst.openRemovalForApp(target)
  },
  { immediate: true }
)
const helpMenuOpen = ref(false)
const helpMenuRef = ref<HTMLElement | null>(null)
const helpButtonRef = ref<HTMLButtonElement | null>(null)
const activeInspector = ref<InspectorInfo | null>(null)
const adminPromptReason = ref('')
const elevating = ref(false)
const elevationError = ref('')
const activeOpGroups = ref<Set<string>>(new Set())
const backendBlockedOps = ref<string[]>([])
const closeConfirmOpen = ref(false)
const quittingDuringClean = ref(false)
const { toastMessage, showToast } = useToast(3200)

const OP_TAB_MAP: Record<string, TabId> = {
  quickClean: 'quickClean',
  browsers: 'browsers',
  spaceRadar: 'spaceRadar',
  orphaned: 'orphaned',
  leftovers: 'uninstaller',
  uninstaller: 'uninstaller',
  appMover: 'uninstaller',
  windowsApps: 'windowsApps',
  updates: 'updates',
  forcedUninstall: 'forcedUninstall',
  startup: 'startup',
  diagnostics: 'diagnostics',
  smartSweep: 'diagnostics',
}

function setOpActive(group: string, active: boolean) {
  const next = new Set(activeOpGroups.value)
  if (active) {
    next.add(group)
  } else {
    next.delete(group)
  }
  activeOpGroups.value = next
}

const activeOperations = computed(() => {
  const ops = t.value.closeGuard.ops as Record<string, string>
  return Array.from(activeOpGroups.value).map((group) => ({
    group,
    label: ops[group] || group,
    tab: OP_TAB_MAP[group] || 'uninstaller',
  }))
})

const closeModalOperations = computed(() => {
  const ops = t.value.closeGuard.ops as Record<string, string>
  const merged = new Set<string>(activeOpGroups.value)
  for (const group of backendBlockedOps.value) {
    if (group) merged.add(group)
  }
  return Array.from(merged).map((group) => ({
    group,
    label: ops[group] || group,
    tab: OP_TAB_MAP[group] || 'uninstaller',
  }))
})

const hasInstallerRiskOp = computed(() =>
  closeModalOperations.value.some(
    (op) =>
      op.group === 'uninstaller' ||
      op.group === 'appMover' ||
      op.group === 'windowsApps' ||
      op.group === 'updates' ||
      op.group === 'diagnostics'
  )
)

const locale = computed<Locale>(() => normalizeLocale(settings.value.language))
const t = computed(() => getMessages(locale.value))

function sectionForTab(tab: TabId): SectionId {
  switch (tab) {
    case 'uninstaller':
    case 'updates':
    case 'windowsApps':
    case 'forcedUninstall':
      return 'software'
    case 'quickClean':
    case 'spaceRadar':
    case 'browsers':
    case 'orphaned':
      return 'cleanup'
    case 'startup':
    case 'diagnostics':
    default:
      return 'system'
  }
}

const lastTabBySection = ref<Record<SectionId, TabId>>({
  software: 'uninstaller',
  cleanup: 'quickClean',
  system: 'diagnostics',
})

watch(activeTab, (tab) => {
  activeInspector.value = null
  lastTabBySection.value[sectionForTab(tab)] = tab
  if (!visitedTabs.value.has(tab)) {
    const next = new Set(visitedTabs.value)
    next.add(tab)
    visitedTabs.value = next
  }
})

const displayedInspector = computed<InspectorInfo>(() => {
  if (activeInspector.value) {
    return activeInspector.value
  }
  const tabDesc = t.value.inspector.tabs[activeTab.value]
  return {
    title: tabDesc.title,
    tone: 'neutral',
    summary: tabDesc.summary,
    impact: tabDesc.impact,
  }
})

const mediaQuery = typeof window !== 'undefined' ? window.matchMedia('(prefers-color-scheme: dark)') : null

function applyDocumentTheme(mode: string) {
  const isDark = mode === 'dark' || (mode !== 'light' && (mediaQuery ? mediaQuery.matches : true))
  document.documentElement.classList.toggle('dark', isDark)
}

function onSystemThemeChange() {
  if (settings.value.theme === 'system' || !settings.value.theme) {
    applyDocumentTheme('system')
  }
}

watch(
  () => settings.value.theme,
  (mode) => applyDocumentTheme(mode),
  { immediate: true }
)

watch(
  locale,
  (lang) => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = localeHtmlLang(lang)
    }
  },
  { immediate: true }
)

const topSections = computed<TopSectionItem[]>(() => [
  {
    id: 'software' as const,
    label: t.value.sidebar.groups.software,
    hasAlert: visitedTabs.value.has('updates') && updatesCount.value > 0,
    alertTone: 'emerald' as const,
    subTabs: [
      {
        id: 'uninstaller' as const,
        label: t.value.tabs.uninstaller,
        icon: Layers,
        count: appsCount.value > 0 ? appsCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.uninstaller,
      },
      {
        id: 'windowsApps' as const,
        label: t.value.tabs.windowsApps,
        icon: AppWindow,
        count: visitedTabs.value.has('windowsApps') && windowsAppsCount.value > 0 ? windowsAppsCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.windowsApps,
      },
      {
        id: 'forcedUninstall' as const,
        label: t.value.tabs.forcedUninstall,
        icon: Crosshair,
        count: null,
        badgeHighlight: false,
        hint: t.value.navMeta.forcedUninstall,
      },
      {
        id: 'updates' as const,
        label: t.value.tabs.updates,
        icon: ArrowUpCircle,
        count: visitedTabs.value.has('updates') && updatesCount.value > 0 ? updatesCount.value : null,
        badgeHighlight: true,
        badgeTone: 'emerald' as const,
        hint: t.value.navMeta.updates,
      },
    ],
  },
  {
    id: 'cleanup' as const,
    label: t.value.sidebar.groups.cleanup,
    hasAlert: false,
    alertTone: 'emerald' as const,
    subTabs: [
      {
        id: 'quickClean' as const,
        label: t.value.tabs.quickClean,
        icon: Sparkles,
        count: visitedTabs.value.has('quickClean') && junkCount.value > 0 ? junkCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.quickClean,
      },
      {
        id: 'spaceRadar' as const,
        label: t.value.tabs.spaceRadar,
        icon: Radar,
        count: visitedTabs.value.has('spaceRadar') && radarCount.value > 0 ? radarCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.spaceRadar,
      },
      {
        id: 'browsers' as const,
        label: t.value.tabs.browsers,
        icon: Globe,
        count: visitedTabs.value.has('browsers') && browsersCount.value > 0 ? browsersCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.browsers,
      },
      {
        id: 'orphaned' as const,
        label: t.value.tabs.orphaned,
        icon: FolderSearch,
        count: visitedTabs.value.has('orphaned') && orphanedCount.value > 0 ? orphanedCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.orphaned,
      },
    ],
  },
  {
    id: 'system' as const,
    label: t.value.sidebar.groups.system,
    hasAlert: diagnosticsCount.value > 0,
    alertTone: 'amber' as const,
    subTabs: [
      {
        id: 'diagnostics' as const,
        label: t.value.tabs.diagnostics,
        icon: Activity,
        count: diagnosticsCount.value > 0 ? diagnosticsCount.value : null,
        badgeHighlight: true,
        badgeTone: 'amber' as const,
        hint: t.value.navMeta.diagnostics,
      },
      {
        id: 'startup' as const,
        label: t.value.tabs.startup,
        icon: Power,
        count: visitedTabs.value.has('startup') && startupCount.value > 0 ? startupCount.value : null,
        badgeHighlight: false,
        hint: t.value.navMeta.startup,
      },
    ],
  },
])

const activeSection = computed<SectionId>(() => sectionForTab(activeTab.value))

const currentSectionSubTabs = computed(
  () => topSections.value.find((sec) => sec.id === activeSection.value)?.subTabs || []
)

const isMaximised = ref(false)
const activityExpanded = ref(false)

async function syncMaximisedState() {
  try {
    isMaximised.value = await WindowIsMaximised()
  } catch {
    // ignore outside Wails runtime
  }
}

function minimizeWindow() {
  WindowMinimise()
}

async function toggleMaximize() {
  WindowToggleMaximise()
  setTimeout(() => {
    void syncMaximisedState()
  }, 60)
}

function closeWindow() {
  if (activeOperations.value.length > 0) {
    backendBlockedOps.value = []
    closeConfirmOpen.value = true
    return
  }
  Quit()
}

async function confirmQuitNow() {
  if (quittingDuringClean.value) return
  quittingDuringClean.value = true
  try {
    await ConfirmForceQuit()
  } catch {
    Quit()
  }
}

function selectSection(sectionId: SectionId) {
  activeTab.value = lastTabBySection.value[sectionId]
}

function openLeftoverModal(payload: { subject: string; items: system.LeftoverItem[]; createBackup?: boolean }) {
  modalSubject.value = payload.subject
  modalItems.value = payload.items
  modalCreateBackup.value = payload.createBackup ?? Boolean(settings.value.createRegistryBackup)
  modalOpen.value = true
}

function handleLeftoversCleaned(result: system.CleanResult) {
  modalOpen.value = false
  recordCleanResult(result)
  uninstallerRef.value?.reload()
  if (visitedTabs.value.has('diagnostics')) {
    diagnosticsRef.value?.reload()
  }
}

function handleWindowsAppRemoved(app: system.WindowsApp) {
  sessionFreedBytes.value += app.sizeBytes || 0
  lastCleanBanner.value = t.value.app.banner.removedApp
    .replace('{name}', app.name)
    .replace('{size}', formatBytes(app.sizeBytes))
}

function recordCleanResult(result: system.CleanResult) {
  sessionFreedBytes.value += result.freedBytes || 0
  const parts = [
    `${result.removedCount} ${t.value.app.banner.removed}`,
    `${formatBytes(result.freedBytes)} ${t.value.app.banner.freed}`,
  ]
  if (result.skippedCount && result.skippedCount > 0) {
    parts.push(`${result.skippedCount} ${t.value.app.banner.skipped}`)
  }
  const prefix = result.cancelled ? t.value.app.banner.cancelledPrefix : ''
  const backupNote = result.backupPath ? `${t.value.app.banner.backupPrefix}${result.backupPath}` : ''
  lastCleanBanner.value = `${prefix}${parts.join(' · ')}${backupNote}`
}

function applySavedSettingsState(updated: system.AppSettings) {
  const prev = settings.value
  void ensureLocaleLoaded(updated.language)
  settings.value = updated

  if (prev.showSystemComponents !== updated.showSystemComponents) {
    uninstallerRef.value?.reload()
  }
  if (prev.heavyThresholdMB !== updated.heavyThresholdMB) {
    diagnosticsRef.value?.reload()
  }
  const junkChanged =
    prev.junkIgnoreRecent24h !== updated.junkIgnoreRecent24h ||
    prev.junkIgnoreRecentHours !== updated.junkIgnoreRecentHours ||
    JSON.stringify(prev.junkExcludedFolders) !== JSON.stringify(updated.junkExcludedFolders) ||
    JSON.stringify(prev.junkIncludedFolders) !== JSON.stringify(updated.junkIncludedFolders)
  if (junkChanged) {
    quickCleanRef.value?.reload()
    browserRef.value?.reload()
    if (visitedTabs.value.has('diagnostics')) {
      diagnosticsRef.value?.reload()
    }
  }
}

function handleOptionsSaved(updated: system.AppSettings) {
  applySavedSettingsState(updated)
  optionsOpen.value = false
}

function openActivityModal(tab: 'activity' | 'backups') {
  activityModalTab.value = tab
  activityModalOpen.value = true
}

async function openLink(url: string) {
  helpMenuOpen.value = false
  try {
    await OpenExternalURL(url)
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err))
  }
}

function handleDocClick(event: MouseEvent) {
  if (!helpMenuOpen.value || !helpMenuRef.value) return
  if (!helpMenuRef.value.contains(event.target as Node)) {
    helpMenuOpen.value = false
  }
}

function handleDocKeyDown(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key === ',' && !hasOpenModals()) {
    event.preventDefault()
    helpMenuOpen.value = false
    optionsOpen.value = true
    return
  }
  if (!helpMenuOpen.value || event.key !== 'Escape') return
  event.preventDefault()
  helpMenuOpen.value = false
  helpButtonRef.value?.focus({ preventScroll: true })
}

function openElevationPrompt(reason = '') {
  elevationError.value = ''
  adminPromptReason.value = reason
  permissionsOpen.value = true
}

function closePermissionsModal() {
  if (elevating.value) return
  permissionsOpen.value = false
  adminPromptReason.value = ''
}

async function toggleAlwaysAdminPreference(nextVal: boolean) {
  elevationError.value = ''
  const nextSettings = system.AppSettings.createFrom({
    ...settings.value,
    alwaysRunAsAdmin: nextVal,
  })
  try {
    await SaveSettings(nextSettings)
    settings.value = nextSettings
  } catch (err) {
    elevationError.value = err instanceof Error ? err.message : String(err)
  }
}

async function confirmElevation() {
  if (elevating.value) return
  elevating.value = true
  elevationError.value = ''
  try {
    await RelaunchAsAdmin(activeTab.value)
  } catch (err) {
    elevationError.value = err instanceof Error ? err.message : String(err)
  } finally {
    elevating.value = false
  }
}

async function launchHunterMode() {
  if (hunterActive.value) {
    hunterActive.value = false
    try {
      await StopHunterMode()
    } catch (err) {
      console.error('Failed to stop Target Lock:', err)
    }
    return
  }
  hunterOriginTab.value = activeTab.value
  hunterActive.value = true
  try {
    await StartHunterMode()
  } catch (err) {
    hunterActive.value = false
    showToast(err instanceof Error ? err.message : String(err))
  }
}

function openTargetLockUninstall(inspection: system.TargetInspection) {
  if (inspection.isUwpApp && (inspection.matchedWindowsApp || inspection.packageFullName)) {
    const pkgFull = inspection.packageFullName || inspection.matchedWindowsApp?.packageFullName || ''
    const winApp =
      inspection.matchedWindowsApp ||
      system.WindowsApp.createFrom({
        id: pkgFull || inspection.name,
        name: inspection.name,
        packageName: pkgFull.split('_')[0] || inspection.name,
        packageFamilyName: inspection.packageFamilyName || '',
        packageFullName: pkgFull,
        publisher: '',
        version: '',
        installLocation: inspection.installFolder || '',
        iconDataUri: inspection.iconDataUri || '',
        sizeBytes: inspection.fileSizeBytes || 0,
        safety: inspection.safety || 'safe',
        safetyReason: inspection.safetyReason || '',
      })
    if (!visitedTabs.value.has('windowsApps')) {
      const next = new Set(visitedTabs.value)
      next.add('windowsApps')
      visitedTabs.value = next
    }
    activeTab.value = 'windowsApps'
    if (windowsAppsRef.value) {
      windowsAppsRef.value.openRemovalForApp(winApp)
    } else {
      pendingWindowsAppRemoval.value = winApp
    }
    return
  }

  if (!inspection.matchedApp && !inspection.isUwpApp && settings.value.hunterAllowPortableCleanup === false) {
    pendingInspection.value = inspection
    activeTab.value = 'forcedUninstall'
    return
  }
  const app = inspection.matchedApp
    ? inspection.matchedApp
    : system.InstalledApp.createFrom({
        id: `targetlock|${inspection.exePath || inspection.installFolder}`,
        name: inspection.name,
        publisher: '',
        installLocation: inspection.installFolder || '',
        openLocation: inspection.installFolder || '',
        displayIcon: inspection.exePath || '',
        iconDataUri: inspection.iconDataUri || '',
        sizeBytes: inspection.fileSizeBytes || 0,
        source: 'portable',
        arch: 'user',
      })
  activeTab.value = 'uninstaller'
  void nextTick(() => {
    void uninstallerRef.value?.openUninstallModal(app, false)
  })
}

function handleWindowDragOver(event: DragEvent) {
  event.preventDefault()
}

function extractDroppedLauncherURI(dataTransfer: DataTransfer | null): string {
  if (!dataTransfer) return ''
  const raw = dataTransfer.getData('text/uri-list') || dataTransfer.getData('text/plain') || ''
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    if (/^(?:steam:\/\/rungameid\/[0-9]+|com\.epicgames\.launcher:\/\/apps\/[^\s]+|uplay:\/\/launch\/[0-9]+)/i.test(trimmed)) {
      return trimmed
    }
  }
  return ''
}

function handleWindowDrop(event: DragEvent) {
  event.preventDefault()
  const types = event.dataTransfer?.types ? Array.from(event.dataTransfer.types) : []
  const fileCount = event.dataTransfer?.files?.length ?? 0
  if (!types.includes('Files') || fileCount === 0) {
    const launcherURI = extractDroppedLauncherURI(event.dataTransfer)
    if (launcherURI) {
      activeTab.value = 'forcedUninstall'
      pendingDropPath.value = launcherURI
      pendingDropNonce.value += 1
    }
  }
}

onMounted(async () => {
  stopGlobalErrorListener = subscribeGlobalUIErrors((uiErr) => {
    if (!fatalUIError.value) {
      fatalUIError.value = uiErr
    }
  })
  mediaQuery?.addEventListener('change', onSystemThemeChange)
  document.addEventListener('click', handleDocClick)
  document.addEventListener('keydown', handleDocKeyDown)
  window.addEventListener('resize', syncMaximisedState)
  window.addEventListener('dragover', handleWindowDragOver)
  window.addEventListener('drop', handleWindowDrop)
  void syncMaximisedState()
  const wailsRuntime = (window as unknown as { runtime?: { OnFileDrop?: unknown } }).runtime
  if (typeof wailsRuntime?.OnFileDrop === 'function') {
    OnFileDrop((_x: number, _y: number, paths: string[]) => {
      if (!Array.isArray(paths) || paths.length === 0) return
      const dropped = (paths[0] || '').trim()
      if (!dropped) return
      activeTab.value = 'forcedUninstall'
      pendingDropPath.value = dropped
      pendingDropNonce.value += 1
    }, false)
  }
  stopCloseBlockedListener = EventsOn('saken:close-blocked', (payload: { operations?: string[] } | null) => {
    backendBlockedOps.value = Array.isArray(payload?.operations)
      ? payload.operations.filter((group): group is string => Boolean(group))
      : []
    closeConfirmOpen.value = true
  })
  stopHunterListener = EventsOn('saken:hunter-action', (payload: {
    action?: string
    inspection?: unknown
    prefs?: { hasPos?: boolean; posX?: number; posY?: number; alwaysOnTop?: boolean; opacity?: number }
  } | null) => {
    if (!payload) return
    if (payload.action === 'prefs' && payload.prefs) {
      const p = payload.prefs
      settings.value = system.AppSettings.createFrom({
        ...settings.value,
        hunterHasPos: Boolean(p.hasPos),
        hunterPosX: Number(p.posX || 0),
        hunterPosY: Number(p.posY || 0),
        hunterAlwaysOnTop: p.alwaysOnTop !== undefined ? Boolean(p.alwaysOnTop) : settings.value.hunterAlwaysOnTop,
        hunterOpacity: Number(p.opacity || 100),
      })
      return
    }
    if (payload.action === 'help') {
      activeTab.value = 'forcedUninstall'
      hunterGuideOpen.value = true
      return
    }
    hunterActive.value = false
    if (payload.action === 'uninstall' && payload.inspection) {
      openTargetLockUninstall(system.TargetInspection.createFrom(payload.inspection))
      return
    }
    activeTab.value = hunterOriginTab.value
  })
  stopBootstrapAppsPatchListener = EventsOn('saken:apps-patch', (batch: AppPatchPayload[]) => {
    if (!Array.isArray(batch) || batch.length === 0) return
    if (!uninstallerRef.value && pendingAppPatches.length < 4000) {
      pendingAppPatches.push(...batch)
    }
  })
  try {
    const state = await GetBootstrapState()
    if (state?.version) appVersion.value = state.version
    if (state?.platform) platform.value = state.platform
    if (Array.isArray(state?.initialApps) && state.initialApps.length > 0) {
      bootstrapApps.value = state.initialApps
    }
    if (state?.sessionRestoreTime) {
      bootstrapRestoreTime.value = state.sessionRestoreTime
    }
    if (state?.settings) {
      await ensureLocaleLoaded(state.settings.language)
      settings.value = state.settings
    }
    const initialTab = state?.initialTab
    const resolvedTab: TabId =
      initialTab === 'diagnostics' ||
      initialTab === 'uninstaller' ||
      initialTab === 'updates' ||
      initialTab === 'windowsApps' ||
      initialTab === 'spaceRadar' ||
      initialTab === 'quickClean' ||
      initialTab === 'browsers' ||
      initialTab === 'orphaned' ||
      initialTab === 'startup' ||
      initialTab === 'forcedUninstall'
        ? initialTab
        : 'uninstaller'
    activeTab.value = resolvedTab
    visitedTabs.value = new Set([resolvedTab])
  } catch (err) {
    console.error('Failed to initialize app metadata:', err)
    visitedTabs.value = new Set([activeTab.value])
  } finally {
    bootstrapped.value = true
  }
})

const fatalUIError = ref<GlobalUIError | null>(null)
const fatalDiagnosticsCopied = ref(false)
const viewRecoveryKey = ref(0)
let stopGlobalErrorListener: (() => void) | null = null
let fatalCopiedTimer: number | null = null

onErrorCaptured((err, _instance, info) => {
  console.error('[Saken ErrorCaptured]', info, err)
  const normalized = normalizeGlobalUIError(err, info || 'component-render')
  if (normalized && !fatalUIError.value) {
    fatalUIError.value = normalized
  }
  return false
})

function recoverFromFatalError() {
  fatalUIError.value = null
  fatalDiagnosticsCopied.value = false
  activeTab.value = 'uninstaller'
  visitedTabs.value = new Set(['uninstaller'])
  viewRecoveryKey.value += 1
}

async function copyFatalDiagnostics() {
  if (!fatalUIError.value) return
  const report = buildSanitizedDiagnosticReport({
    version: appVersion.value,
    os: platform.value?.os,
    arch: platform.value?.arch,
    isElevated: isElevated.value,
    locale: locale.value,
    activeTab: activeTab.value,
    error: fatalUIError.value,
  })
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(report)
    }
    fatalDiagnosticsCopied.value = true
    if (fatalCopiedTimer !== null) {
      window.clearTimeout(fatalCopiedTimer)
    }
    fatalCopiedTimer = window.setTimeout(() => {
      fatalDiagnosticsCopied.value = false
      fatalCopiedTimer = null
    }, 2000)
  } catch (copyErr) {
    console.error('Failed to copy crash diagnostics:', copyErr)
  }
}

function reloadInterface() {
  window.location.reload()
}

onBeforeUnmount(() => {
  if (fatalCopiedTimer !== null) {
    window.clearTimeout(fatalCopiedTimer)
    fatalCopiedTimer = null
  }
  stopGlobalErrorListener?.()
  stopGlobalErrorListener = null
  mediaQuery?.removeEventListener('change', onSystemThemeChange)
  document.removeEventListener('click', handleDocClick)
  document.removeEventListener('keydown', handleDocKeyDown)
  window.removeEventListener('resize', syncMaximisedState)
  window.removeEventListener('dragover', handleWindowDragOver)
  window.removeEventListener('drop', handleWindowDrop)
  const wailsRuntime = (window as unknown as { runtime?: { OnFileDropOff?: unknown } }).runtime
  if (typeof wailsRuntime?.OnFileDropOff === 'function') {
    OnFileDropOff()
  }
  stopHunterListener?.()
  stopCloseBlockedListener?.()
  stopBootstrapAppsPatchListener?.()
  stopBootstrapAppsPatchListener = null
})
</script>

<template>
  <div
    class="w-screen h-screen min-w-0 overflow-hidden overflow-x-hidden overscroll-none bg-canvas text-zinc-100 flex flex-col"
    :class="{ 'border border-border/70': !isMaximised }"
  >
    <!-- VS Code-Style Merged Frameless Titlebar (40px) -->
    <header
      style="--wails-draggable: drag"
      @dblclick="toggleMaximize"
      class="shrink-0 h-10 border-b border-border bg-surface flex items-center justify-between select-none"
    >
      <div class="flex items-center h-full min-w-0">
        <!-- Logo aligned directly over the 48px Activity Bar -->
        <div class="w-12 h-full flex items-center justify-center shrink-0">
          <SakenLogo class="w-5 h-5" />
        </div>

        <!-- Primary Top-Bar Section Menu -->
        <nav style="--wails-draggable: no-drag" :aria-label="t.app.primarySectionsAria" class="flex items-center gap-0.5 ml-1">
          <button
            v-for="sec in topSections"
            :key="sec.id"
            type="button"
            @mouseenter="prefetchTab(lastTabBySection[sec.id])"
            @focus="prefetchTab(lastTabBySection[sec.id])"
            @click="selectSection(sec.id)"
            :aria-current="activeSection === sec.id ? 'true' : undefined"
            class="h-7 px-3 rounded-md inline-flex items-center gap-1.5 text-xs transition-colors whitespace-nowrap border"
            :class="
              activeSection === sec.id
                ? 'bg-canvas border-border/80 text-zinc-100 font-semibold'
                : 'border-transparent text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover/80'
            "
          >
            <span>{{ sec.label }}</span>
            <span
              v-if="sec.hasAlert"
              class="w-1.5 h-1.5 rounded-full shrink-0"
              :class="sec.alertTone === 'emerald' ? 'bg-emerald-400' : 'bg-amber-400'"
            >
              <span class="sr-only">{{ t.sidebar.alertPending }}</span>
            </span>
          </button>
        </nav>
      </div>

      <!-- Right Utility Actions + Native-Style Window Controls -->
      <div style="--wails-draggable: no-drag" class="flex items-center h-full shrink-0">
        <button
          v-if="activeOperations.length > 0"
          type="button"
          @click="activeTab = activeOperations[0].tab"
          :title="`${t.closeGuard.activeLabel}: ${activeOperations.map((op) => op.label).join(', ')}`"
          class="hidden md:inline-flex items-center gap-1.5 h-6 px-2.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-micro font-medium text-emerald-300 hover:bg-emerald-500/20 transition-colors mr-2"
        >
          <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse shrink-0" />
          <span class="truncate max-w-[140px]">{{ activeOperations[0].label }}</span>
          <span v-if="activeOperations.length > 1" class="font-mono text-badge opacity-80">
            {{ t.closeGuard.morePrefix }}{{ activeOperations.length - 1 }}
          </span>
        </button>

        <button
          v-if="sessionFreedBytes > 0"
          type="button"
          @click="openActivityModal('activity')"
          :title="t.activityModal.title"
          class="hidden md:inline-flex items-center gap-1 h-6 px-2 rounded-full border border-emerald-500/30 bg-emerald-500/10 font-mono text-micro tabular-nums text-emerald-400 hover:bg-emerald-500/20 transition-colors mr-2"
        >
          <span>+{{ formatBytes(sessionFreedBytes) }}</span>
        </button>

        <template v-if="platform">
          <button
            v-if="isElevated"
            type="button"
            @click="openElevationPrompt('')"
            :title="t.badges.adminHint"
            :aria-label="t.badges.adminHint"
            class="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-accent/30 bg-accent/10 text-micro font-medium text-accent-text hover:bg-accent/20 transition-colors mr-1.5"
          >
            <ShieldCheck class="w-3.5 h-3.5 shrink-0" />
            <span class="hidden lg:inline">{{ t.badges.admin }}</span>
          </button>
          <button
            v-else
            type="button"
            @click="openElevationPrompt('')"
            :title="t.badges.standardHint"
            :aria-label="t.badges.standardHint"
            class="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-amber-500/35 bg-amber-500/10 text-micro font-medium text-amber-300 hover:bg-amber-500/20 transition-colors mr-1.5"
          >
            <ShieldAlert class="w-3.5 h-3.5 shrink-0" />
            <span class="hidden lg:inline">{{ t.badges.standard }}</span>
          </button>
        </template>

        <button
          type="button"
          @click="launchHunterMode"
          :title="t.forced.hunterModeBtn"
          :aria-label="t.forced.hunterModeBtn"
          :aria-pressed="hunterActive"
          class="inline-flex items-center gap-1.5 h-7 px-2 rounded-md border text-micro font-medium transition-colors mr-1.5"
          :class="
            hunterActive
              ? 'border-accent/50 bg-accent/15 text-accent-text'
              : 'border-border bg-surface text-zinc-300 hover:border-accent/45 hover:bg-accent/10 hover:text-accent-text'
          "
        >
          <span
            v-if="hunterActive"
            class="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse shrink-0"
          />
          <Crosshair v-else class="w-3.5 h-3.5 text-accent-text shrink-0" />
          <span class="hidden md:inline">{{ hunterActive ? t.forced.hunterModeActiveBtn : t.forced.hunterModeShortBtn }}</span>
        </button>

        <div class="flex items-center gap-0.5">
          <button
            type="button"
            @click="optionsOpen = true"
            :title="t.app.optionsButton"
            :aria-label="t.app.optionsButton"
            class="w-8 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center transition-colors"
          >
            <Settings2 class="w-3.5 h-3.5" />
          </button>

          <button
            type="button"
            @click="toolsOpen = true"
            :title="t.app.toolsButton"
            :aria-label="t.app.toolsButton"
            class="w-8 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center transition-colors"
          >
            <Wrench class="w-3.5 h-3.5" />
          </button>

          <button
            type="button"
            @click="openActivityModal('backups')"
            :title="t.app.backupsButton"
            :aria-label="t.app.backupsButton"
            class="w-8 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center transition-colors"
          >
            <FolderArchive class="w-3.5 h-3.5" />
          </button>

          <div ref="helpMenuRef" class="relative">
            <button
              ref="helpButtonRef"
              type="button"
              @click="helpMenuOpen = !helpMenuOpen"
              :title="t.app.helpButton"
              :aria-label="t.app.helpButton"
              :aria-expanded="helpMenuOpen"
              aria-haspopup="menu"
              class="w-8 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center transition-colors"
            >
              <HelpCircle class="w-3.5 h-3.5" />
            </button>

            <Transition name="sk-popover">
              <div
                v-if="helpMenuOpen"
                role="menu"
                :aria-label="t.app.helpButton"
                class="absolute top-full right-0 mt-1.5 min-w-[15.5rem] w-max max-w-[20rem] rounded-lg border border-border bg-surface shadow-xl py-1.5 z-50"
              >
                <button
                  type="button"
                  role="menuitem"
                  @click="helpMenuOpen = false; guideOpen = true"
                  class="w-full px-3 py-2 text-left text-xs text-zinc-200 hover:bg-surfaceHover flex items-center gap-2"
                >
                  <BookOpen class="w-3.5 h-3.5 text-emerald-400" />
                  <span>{{ t.helpMenu.guide }}</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  @click="helpMenuOpen = false; hunterGuideOpen = true"
                  class="w-full px-3 py-2 text-left text-xs text-zinc-200 hover:bg-surfaceHover flex items-center gap-2"
                >
                  <Crosshair class="w-3.5 h-3.5 text-emerald-400" />
                  <span>{{ t.helpMenu.hunterGuide }}</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  @click="openLink(GITHUB_URL)"
                  class="w-full px-3 py-2 text-left text-xs text-zinc-200 hover:bg-surfaceHover flex items-center gap-2"
                >
                  <ExternalLink class="w-3.5 h-3.5 text-zinc-400" />
                  <span>{{ t.helpMenu.homepage }}</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  @click="openLink(DONATIONS_URL)"
                  class="w-full px-3 py-2 text-left text-xs text-zinc-200 hover:bg-surfaceHover flex items-center gap-2"
                >
                  <Heart class="w-3.5 h-3.5 text-red-400" />
                  <span>{{ t.helpMenu.donations }}</span>
                </button>
                <div class="my-1 border-t border-border" />
                <button
                  type="button"
                  role="menuitem"
                  @click="helpMenuOpen = false; aboutOpen = true"
                  class="w-full px-3 py-2 text-left text-xs text-zinc-200 hover:bg-surfaceHover flex items-center gap-2"
                >
                  <Info class="w-3.5 h-3.5 text-zinc-400" />
                  <span>{{ t.helpMenu.about }}</span>
                </button>
                <div
                  v-if="platform"
                  :title="`${platform.osName} (${platform.arch})`"
                  class="mt-1 px-3 pt-1.5 pb-1 border-t border-border flex items-start gap-1.5 text-micro font-mono text-zinc-500"
                >
                  <Cpu class="w-3 h-3 shrink-0 mt-0.5" />
                  <span class="leading-snug break-words">{{ platform.osName }} ({{ platform.arch }})</span>
                </div>
              </div>
            </Transition>
          </div>
        </div>

        <div class="w-px h-4 bg-border mx-1.5" />

        <!-- Windows 11 Caption Controls -->
        <div class="flex items-stretch h-full">
          <button
            type="button"
            @click="minimizeWindow"
            class="w-11 h-full flex items-center justify-center text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
            :aria-label="t.app.windowControls.minimize"
          >
            <Minus class="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            @click="toggleMaximize"
            class="w-11 h-full flex items-center justify-center text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
            :aria-label="t.app.windowControls.maximize"
          >
            <Copy v-if="isMaximised" class="w-3 h-3" />
            <Square v-else class="w-3 h-3" />
          </button>
          <button
            type="button"
            @click="closeWindow"
            class="w-11 h-full flex items-center justify-center text-zinc-400 hover:text-white hover:bg-red-500 transition-colors"
            :aria-label="t.app.windowControls.close"
          >
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
    </header>

    <!-- VS Code Body: Left Slim Activity Bar + Full Main Workspace -->
    <div class="flex-1 min-h-0 min-w-0 flex overflow-hidden overflow-x-hidden">
      <aside
        :aria-label="t.app.sectionNavAria"
        class="shrink-0 border-r border-border bg-surface flex flex-col justify-between py-2 select-none transition-[width] duration-150 z-40"
        :class="activityExpanded ? 'w-48 px-2' : 'w-12 items-center'"
      >
        <div class="flex flex-col gap-1 w-full" :class="{ 'items-center': !activityExpanded }">
          <button
            v-for="sub in currentSectionSubTabs"
            :key="sub.id"
            type="button"
            @mouseenter="prefetchTab(sub.id)"
            @focus="prefetchTab(sub.id)"
            @click="activeTab = sub.id"
            :aria-label="sub.count !== null ? `${sub.label} (${sub.count})` : sub.label"
            :aria-current="activeTab === sub.id ? 'page' : undefined"
            class="group relative flex items-center rounded-md transition-colors"
            :class="[
              activityExpanded ? 'w-full justify-between gap-2.5 px-2.5 h-9' : 'w-10 h-10 justify-center',
              activeTab === sub.id
                ? 'bg-canvas/80 text-zinc-100'
                : 'text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover/60',
            ]"
          >
            <span
              v-if="activeTab === sub.id"
              class="absolute left-0 top-1.5 bottom-1.5 w-[2.5px] rounded-r bg-emerald-500"
            />

            <span class="flex items-center gap-2.5 min-w-0">
              <component
                :is="sub.icon"
                class="w-[18px] h-[18px] shrink-0"
                :class="activeTab === sub.id ? 'text-emerald-400' : 'text-zinc-400 group-hover:text-zinc-200'"
              />
              <span v-if="activityExpanded" class="text-ui truncate" :class="{ 'font-medium': activeTab === sub.id }">
                {{ sub.label }}
              </span>
            </span>

            <span
              v-if="activityExpanded && sub.count !== null"
              class="font-mono text-micro tabular-nums shrink-0"
              :class="
                sub.badgeHighlight
                  ? sub.badgeTone === 'amber'
                    ? 'px-1.5 rounded-full bg-amber-500/15 text-amber-400'
                    : 'px-1.5 rounded-full bg-emerald-500/15 text-emerald-400'
                  : 'text-zinc-500'
              "
            >
              {{ sub.count }}
            </span>

            <!-- VS Code-style corner pill badge on icon rail when actionable -->
            <span
              v-if="!activityExpanded && sub.count !== null && sub.badgeHighlight"
              class="absolute -bottom-0.5 -right-0.5 min-w-[16px] h-4 px-1 rounded-full text-zinc-950 font-mono text-badge font-bold tabular-nums flex items-center justify-center leading-none shadow"
              :class="sub.badgeTone === 'amber' ? 'bg-amber-500' : 'bg-emerald-500'"
            >
              {{ sub.count }}
            </span>

            <!-- VS Code-style Hover Tooltip when collapsed -->
            <div
              v-if="!activityExpanded"
              class="pointer-events-none opacity-0 -translate-x-1 group-hover:opacity-100 group-hover:translate-x-0 group-focus-visible:opacity-100 group-focus-visible:translate-x-0 transition-[opacity,transform] duration-150 absolute left-full top-1/2 -translate-y-1/2 ml-2.5 px-3 py-1.5 rounded-md border border-border bg-surface shadow-xl whitespace-nowrap z-50"
            >
              <span class="absolute -left-1 top-1/2 -translate-y-1/2 w-2 h-2 rotate-45 border-l border-b border-border bg-surface" />
              <div class="flex items-center gap-1.5 text-xs font-medium text-zinc-100">
                <span>{{ sub.label }}</span>
                <span
                  v-if="sub.count !== null"
                  class="font-mono text-micro tabular-nums"
                  :class="sub.badgeTone === 'amber' ? 'text-amber-400' : 'text-emerald-400'"
                >
                  ({{ sub.count }})
                </span>
              </div>
              <div v-if="sub.hint" class="text-micro text-zinc-400 mt-0.5">{{ sub.hint }}</div>
            </div>
          </button>
        </div>

        <button
          type="button"
          :aria-expanded="activityExpanded"
          :aria-label="activityExpanded ? t.inspector.collapse : t.inspector.expand"
          @click="activityExpanded = !activityExpanded"
          class="flex items-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-surfaceHover transition-colors"
          :class="activityExpanded ? 'w-full gap-2 px-2.5 h-8 text-xs' : 'w-9 h-9 justify-center'"
        >
          <PanelLeftClose v-if="activityExpanded" class="w-4 h-4 shrink-0" />
          <PanelLeftOpen v-else class="w-4 h-4 shrink-0" />
          <span v-if="activityExpanded" class="truncate">{{ t.inspector.collapse }}</span>
        </button>
      </aside>

      <!-- Main Full-Width Workspace -->
      <main
        :key="viewRecoveryKey"
        class="flex-1 min-w-0 overflow-x-hidden overflow-y-hidden px-7 pt-5 pb-4 flex flex-col gap-4"
      >
      <Transition name="sk-banner">
        <div
          v-if="lastCleanBanner"
          role="status"
          aria-live="polite"
          class="shrink-0 px-4 py-2.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-emerald-300 text-xs font-mono flex items-center justify-between gap-2"
        >
          <div class="flex items-center gap-2 min-w-0">
            <CheckCircle2 class="w-4 h-4 shrink-0" />
            <span class="truncate">{{ lastCleanBanner }}</span>
          </div>
          <button
            type="button"
            :aria-label="t.app.windowControls.dismiss"
            @click="lastCleanBanner = ''"
            class="text-accent-text hover:text-ink-primary shrink-0 p-1 rounded hover:bg-accent/15 transition-colors"
          >
            <X class="w-3.5 h-3.5" />
          </button>
        </div>
      </Transition>

        <DiagnosticsView
          v-if="bootstrapped && visitedTabs.has('diagnostics')"
          v-show="activeTab === 'diagnostics'"
          ref="diagnosticsRef"
          :locale="locale"
          :settings="settings"
          @insights-count="diagnosticsCount = $event"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('diagnostics', $event)"
          @navigate="handleDiagnosticsNavigate"
          @inspect="activeInspector = $event"
          @open-leftovers="openLeftoverModal"
        />

        <UninstallerView
          v-if="bootstrapped && visitedTabs.has('uninstaller')"
          v-show="activeTab === 'uninstaller'"
          ref="uninstallerRef"
          :locale="locale"
          :settings="settings"
          :is-elevated="isElevated"
          :initial-apps="bootstrapApps"
          :initial-restore-time="bootstrapRestoreTime"
          :pending-patches="pendingAppPatches"
          @apps-count="appsCount = $event"
          @apps-bytes="totalIndexedBytes = $event"
          @batch-state="uninstallerBatch = $event"
          @busy-change="setOpActive('uninstaller', $event)"
          @mover-busy-change="setOpActive('appMover', $event)"
          @open-leftovers="openLeftoverModal"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
          @settings-updated="settings = $event"
        />

        <AppUpdatesView
          v-if="visitedTabs.has('updates')"
          v-show="activeTab === 'updates'"
          :locale="locale"
          :settings="settings"
          @updates-count="updatesCount = $event"
          @busy-change="setOpActive('updates', $event)"
          @exported="lastCleanBanner = $event"
          @inspect="activeInspector = $event"
        />

        <WindowsAppsView
          v-if="visitedTabs.has('windowsApps')"
          v-show="activeTab === 'windowsApps'"
          ref="windowsAppsRef"
          :locale="locale"
          :settings="settings"
          :is-elevated="isElevated"
          @windows-apps-count="windowsAppsCount = $event"
          @removed="handleWindowsAppRemoved"
          @busy-change="setOpActive('windowsApps', $event)"
          @open-leftovers="openLeftoverModal"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
          @open-quick-clean="activeTab = 'quickClean'"
        />

        <SpaceRadarView
          v-if="visitedTabs.has('spaceRadar')"
          v-show="activeTab === 'spaceRadar'"
          :locale="locale"
          :settings="settings"
          :is-elevated="isElevated"
          @radar-count="radarCount = $event"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('spaceRadar', $event)"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
          @settings-updated="settings = $event"
        />

        <QuickCleanView
          v-if="visitedTabs.has('quickClean')"
          v-show="activeTab === 'quickClean'"
          ref="quickCleanRef"
          :locale="locale"
          :settings="settings"
          :is-elevated="isElevated"
          @cleanable-count="junkCount = $event"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('quickClean', $event)"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
          @settings-updated="settings = $event"
        />

        <BrowserCleanerView
          v-if="visitedTabs.has('browsers')"
          v-show="activeTab === 'browsers'"
          ref="browserRef"
          :locale="locale"
          @browser-count="browsersCount = $event"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('browsers', $event)"
          @inspect="activeInspector = $event"
        />

        <OrphanedCleanerView
          v-if="visitedTabs.has('orphaned')"
          v-show="activeTab === 'orphaned'"
          :locale="locale"
          :is-elevated="isElevated"
          @orphans-count="orphanedCount = $event"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('orphaned', $event)"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
        />

        <StartupView
          v-if="visitedTabs.has('startup')"
          v-show="activeTab === 'startup'"
          :locale="locale"
          :is-elevated="isElevated"
          @startup-count="startupCount = $event"
          @busy-change="setOpActive('startup', $event)"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
        />

        <ForcedUninstallView
          v-if="visitedTabs.has('forcedUninstall')"
          v-show="activeTab === 'forcedUninstall'"
          :locale="locale"
          :settings="settings"
          :is-elevated="isElevated"
          :hunter-active="hunterActive"
          :external-target-path="pendingDropPath"
          :external-drop-nonce="pendingDropNonce"
          :external-inspection="pendingInspection"
          :external-action="pendingHunterAction"
          @open-leftovers="openLeftoverModal"
          @cleaned="recordCleanResult"
          @busy-change="setOpActive('forcedUninstall', $event)"
          @inspect="activeInspector = $event"
          @require-admin="openElevationPrompt"
          @start-hunter="launchHunterMode"
          @request-deep-uninstall="openTargetLockUninstall"
        />
      </main>
    </div>

    <InspectorBar
      :info="displayedInspector"
      :locale="locale"
      :total-indexed-bytes="totalIndexedBytes"
      :batch="activeTab === 'uninstaller' ? uninstallerBatch : null"
      @batch-quiet="uninstallerRef?.runBatchQuiet()"
      @batch-scan-leftovers="uninstallerRef?.runBatchScanLeftovers()"
      @clear-selection="uninstallerRef?.clearSelection()"
    />

    <LeftoverModal
      v-if="mountedModals.leftover"
      :open="modalOpen"
      :subject="modalSubject"
      :items="modalItems"
      :locale="locale"
      :check-all-by-default="settings.checkAllLeftovers"
      :default-backup="modalCreateBackup"
      :delete-to-bin="settings.deleteLeftoversToBin"
      :is-elevated="isElevated"
      @close="modalOpen = false"
      @cleaned="handleLeftoversCleaned"
      @busy-change="setOpActive('leftovers', $event)"
      @require-admin="openElevationPrompt"
    />

    <GuideModal
      v-if="mountedModals.guide"
      :open="guideOpen"
      :locale="locale"
      @close="guideOpen = false"
    />

    <HunterGuideModal
      v-if="mountedModals.hunterGuide"
      :open="hunterGuideOpen"
      :locale="locale"
      @close="hunterGuideOpen = false"
    />

    <AboutModal
      v-if="mountedModals.about"
      :open="aboutOpen"
      :locale="locale"
      :version="appVersion"
      :arch="platform?.arch"
      :os="platform?.os"
      :is-elevated="isElevated"
      @close="aboutOpen = false"
    />

    <ActivityBackupModal
      v-if="mountedModals.activity"
      :open="activityModalOpen"
      :locale="locale"
      :initial-tab="activityModalTab"
      @close="activityModalOpen = false"
    />

    <OptionsModal
      v-if="mountedModals.options"
      :open="optionsOpen"
      :settings="settings"
      :is-elevated="isElevated"
      @close="optionsOpen = false"
      @saved="handleOptionsSaved"
      @applied="applySavedSettingsState"
    />

    <WindowsToolsModal
      v-if="mountedModals.tools"
      :open="toolsOpen"
      :locale="locale"
      @close="toolsOpen = false"
    />

    <PermissionsModal
      v-if="mountedModals.permissions"
      :open="permissionsOpen"
      :locale="locale"
      :is-elevated="isElevated"
      :reason="adminPromptReason"
      :always-run-as-admin="Boolean(settings.alwaysRunAsAdmin)"
      :elevating="elevating"
      :elevation-error="elevationError"
      @close="closePermissionsModal"
      @elevate="confirmElevation"
      @toggle-always-admin="toggleAlwaysAdminPreference"
    />

    <ConfirmModal
      :open="closeConfirmOpen"
      :title="t.closeGuard.title"
      :body="t.closeGuard.body"
      :confirm-label="t.closeGuard.confirmBtn"
      :cancel-label="t.closeGuard.cancelBtn"
      :busy="quittingDuringClean"
      tone="warning"
      @cancel="closeConfirmOpen = false; backendBlockedOps = []"
      @confirm="confirmQuitNow"
    >
      <div v-if="closeModalOperations.length > 0" class="flex flex-col gap-2">
        <div class="rounded-md border border-border bg-canvas p-3 flex flex-wrap items-center gap-1.5">
          <span class="text-micro font-mono uppercase tracking-wider text-zinc-500 mr-1">
            {{ t.closeGuard.activeLabel }}:
          </span>
          <span
            v-for="op in closeModalOperations"
            :key="op.group"
            class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-micro font-medium text-emerald-300"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse" />
            <span>{{ op.label }}</span>
          </span>
        </div>
        <p v-if="hasInstallerRiskOp" class="text-micro text-amber-300 leading-relaxed">
          {{ t.closeGuard.installerWarning }}
        </p>
      </div>
    </ConfirmModal>

    <div
      v-if="fatalUIError"
      role="alertdialog"
      aria-modal="true"
      class="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-6"
    >
      <div class="w-full max-w-lg rounded-lg border border-border bg-surface shadow-2xl p-6 flex flex-col gap-4">
        <div class="flex items-start gap-3">
          <div class="h-10 w-10 rounded-md border border-amber-500/35 bg-amber-500/10 flex items-center justify-center shrink-0">
            <ShieldAlert class="w-5 h-5 text-amber-400" />
          </div>
          <div class="min-w-0 flex-1">
            <h2 class="text-sm font-semibold text-zinc-100">{{ t.errorBoundary.title }}</h2>
            <p class="text-xs text-zinc-300 leading-relaxed mt-1">{{ t.errorBoundary.subtitle }}</p>
          </div>
        </div>

        <details class="rounded-md border border-border bg-canvas p-3">
          <summary class="cursor-pointer select-none text-xs font-medium text-zinc-300">
            {{ t.errorBoundary.detailsToggle }} · {{ fatalUIError.title }}
          </summary>
          <pre class="mt-2.5 text-micro font-mono text-zinc-400 whitespace-pre-wrap break-words max-h-40 overflow-y-auto">[{{ fatalUIError.source }}] {{ fatalUIError.message }}<template v-if="fatalUIError.stack">
{{ fatalUIError.stack }}</template></pre>
        </details>

        <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="copyFatalDiagnostics"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
          >
            <Check v-if="fatalDiagnosticsCopied" class="w-3.5 h-3.5 text-emerald-400" />
            <Copy v-else class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ fatalDiagnosticsCopied ? t.errorBoundary.copiedBtn : t.errorBoundary.copyBtn }}</span>
          </button>

          <button
            type="button"
            @click="reloadInterface"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
          >
            <RefreshCw class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ t.errorBoundary.reloadBtn }}</span>
          </button>

          <button
            type="button"
            @click="recoverFromFatalError"
            class="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-md border border-emerald-500/40 bg-emerald-500/15 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/25"
          >
            <RotateCcw class="w-3.5 h-3.5" />
            <span>{{ t.errorBoundary.recoverBtn }}</span>
          </button>
        </div>
      </div>
    </div>

    <ToastBanner :message="toastMessage" />
  </div>
</template>
