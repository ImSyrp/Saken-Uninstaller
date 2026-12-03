<script lang="ts" setup>
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  BellOff,
  ChevronDown,
  ChevronUp,
  FolderOpen,
  Globe,
  HardDrive,
  Loader2,
  Puzzle,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  CleanBrowserCategories,
  CloseBrowserProcess,
  InspectBrowserCategory,
  InvalidateCache,
  PrefetchTab,
  ScanBrowserJunk,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { getMessages, type Locale } from '../i18n'
import { localizeJunkCategory } from '../i18n/catalog'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes } from '../utils/format'
import type BrowserExtensionsPanelType from './BrowserExtensionsPanel.vue'
import type BrowserNotificationsPanelType from './BrowserNotificationsPanel.vue'
import BrowserInspectPanel from './BrowserInspectPanel.vue'
import type { InspectorInfo } from './InspectorBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import SubTabBar from './ui/SubTabBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

const BrowserExtensionsPanel = defineAsyncComponent(() => import('./BrowserExtensionsPanel.vue'))
const BrowserNotificationsPanel = defineAsyncComponent(() => import('./BrowserNotificationsPanel.vue'))

interface BrowserGroup {
  name: string
  exeName: string
  iconDataUri: string
  running: boolean
  orphaned: boolean
  items: system.JunkCategory[]
  totalBytes: number
}

const HEAVY_BYTES = 1024 * 1024 * 1024
const EXCLUDE_ALL_SENTINEL = '__saken_exclude_all__'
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
}>()

const emit = defineEmits<{
  browserCount: [count: number]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const categories = ref<system.JunkCategory[]>([])
const subTab = ref<'cleaner' | 'extensions' | 'notifications'>('cleaner')
const extensionsVisited = ref(false)
const notificationsVisited = ref(false)
const extensionsRef = ref<InstanceType<typeof BrowserExtensionsPanelType> | null>(null)
const notificationsRef = ref<InstanceType<typeof BrowserNotificationsPanelType> | null>(null)
const extensionsBusy = ref(false)
const notificationsBusy = ref(false)
const extensionStats = ref({ totalCount: 0, selectedCount: 0, selectedBytes: 0, loading: false })
const notificationStats = ref({ totalCount: 0, suspiciousCount: 0, selectedCount: 0, loading: false })
const extensionsCount = ref<number | null>(null)
const notificationsCount = ref<number | null>(null)

function selectBrowserSubTab(nextTab: string) {
  const id = nextTab === 'extensions' ? 'extensions' : nextTab === 'notifications' ? 'notifications' : 'cleaner'
  subTab.value = id
  if (id === 'extensions') {
    extensionsVisited.value = true
  } else if (id === 'notifications') {
    notificationsVisited.value = true
  }
}

function handleSubTabPrefetch(id: string) {
  if (id === 'extensions') {
    void import('./BrowserExtensionsPanel.vue')
    void PrefetchTab('browserExtensions')
  } else if (id === 'notifications') {
    void import('./BrowserNotificationsPanel.vue')
    void PrefetchTab('browserNotifications')
  }
}

function handleExtensionsStats(stats: { totalCount: number; selectedCount: number; selectedBytes: number; loading: boolean }) {
  extensionStats.value = stats
  extensionsCount.value = stats.totalCount
}

function handleNotificationsStats(stats: { totalCount: number; suspiciousCount: number; selectedCount: number; loading: boolean }) {
  notificationStats.value = stats
  notificationsCount.value = stats.totalCount
}

function handleRescanActiveTab() {
  if (subTab.value === 'extensions') {
    void extensionsRef.value?.reload(true)
  } else if (subTab.value === 'notifications') {
    void notificationsRef.value?.reload(true)
  } else {
    void scan(true)
  }
}
const selectedIds = ref<Set<string>>(new Set())
const excludedMap = ref<Record<string, Set<string>>>({})
const excludedBytesMap = ref<Record<string, Record<string, number>>>({})

const scanning = ref(false)
const progress = useCleanupProgress('browsers', (active) => emit('busyChange', active))
const cleaning = computed(() => progress.running.value)
const closingExe = ref<string | null>(null)
const confirmOpen = ref(false)
const closeRunningBeforeClean = ref(false)
const errorMsg = ref('')
const toolbarRef = ref<HTMLElement | null>(null)
const highlightedBrowser = ref('')
const browserSectionRefs = new Map<string, HTMLElement>()
let highlightTimer: ReturnType<typeof setTimeout> | null = null

function setBrowserSectionRef(name: string, el: unknown) {
  if (el instanceof HTMLElement) {
    browserSectionRefs.set(name, el)
  } else {
    browserSectionRefs.delete(name)
  }
}

function jumpToBrowser(name: string) {
  const el = browserSectionRefs.get(name)
  if (!el) return
  el.scrollIntoView({ behavior: 'smooth', block: 'start' })
  highlightedBrowser.value = name
  if (highlightTimer) clearTimeout(highlightTimer)
  highlightTimer = setTimeout(() => {
    highlightedBrowser.value = ''
    highlightTimer = null
  }, 1200)
}

onBeforeUnmount(() => {
  if (highlightTimer) {
    clearTimeout(highlightTimer)
    highlightTimer = null
  }
})

const expandedCategory = ref<system.JunkCategory | null>(null)
const inspectLoading = ref(false)
const inspectError = ref('')
const inspectData = ref<system.BrowserCategoryInspection | null>(null)

const browserGroups = computed<BrowserGroup[]>(() => {
  const map = new Map<string, BrowserGroup>()
  for (const cat of categories.value) {
    const key = cat.browserName || cat.name
    let grp = map.get(key)
    if (!grp) {
      grp = {
        name: key,
        exeName: cat.browserExe || '',
        iconDataUri: cat.browserIcon || '',
        running: Boolean(cat.browserRunning),
        orphaned: cat.orphaned,
        items: [],
        totalBytes: 0,
      }
      map.set(key, grp)
    }
    if (!grp.exeName && cat.browserExe) grp.exeName = cat.browserExe
    if (!grp.iconDataUri && cat.browserIcon) grp.iconDataUri = cat.browserIcon
    if (cat.browserRunning) grp.running = true
    if (cat.orphaned) grp.orphaned = true
    grp.items.push(cat)
    grp.totalBytes += cat.sizeBytes || 0
  }
  return Array.from(map.values()).sort((a, b) => b.totalBytes - a.totalBytes)
})

const totalFoundBytes = computed(() =>
  categories.value.reduce((sum, cat) => sum + (cat.sizeBytes || 0), 0)
)

const selectedItems = computed(() =>
  categories.value.filter((cat) => selectedIds.value.has(cat.id))
)

function effectiveCategoryBytes(cat: system.JunkCategory): number {
  const excluded = excludedMap.value[cat.id]
  if (!excluded || excluded.size === 0) return cat.sizeBytes || 0
  const sizesByEntry = excludedBytesMap.value[cat.id]
  if (!sizesByEntry) return cat.sizeBytes || 0
  let subtracted = 0
  for (const id of excluded) {
    subtracted += sizesByEntry[id] || 0
  }
  return Math.max(0, (cat.sizeBytes || 0) - subtracted)
}

const selectedBytes = computed(() =>
  selectedItems.value.reduce((sum, cat) => sum + effectiveCategoryBytes(cat), 0)
)

const selectedFiles = computed(() =>
  selectedItems.value.reduce((sum, cat) => sum + (cat.fileCount || 0), 0)
)

const selectedReviewItems = computed(() =>
  selectedItems.value.filter((cat) => cat.risk !== 'safe')
)

const selectedRunningBrowsers = computed(() =>
  browserGroups.value.filter(
    (g) => g.running && Boolean(g.exeName) && g.items.some((cat) => selectedIds.value.has(cat.id))
  )
)

const breakdownSegments = computed(() => {
  const total = totalFoundBytes.value
  if (total <= 0) return []
  return browserGroups.value
    .filter((group) => group.totalBytes > 0)
    .map((group, idx) => ({
      group,
      colorClass: BREAKDOWN_PALETTE[idx % BREAKDOWN_PALETTE.length],
      pct: Math.max(1.5, (group.totalBytes / total) * 100),
      selected: group.items.some((cat) => selectedIds.value.has(cat.id)),
    }))
})

const selectedSharePct = computed(() => {
  if (totalFoundBytes.value <= 0) return 0
  return Math.round((selectedBytes.value / totalFoundBytes.value) * 100)
})

const activeExpandedExcludedSet = computed<Set<string>>(() => {
  const id = expandedCategory.value?.id
  if (!id) return new Set<string>()
  return excludedMap.value[id] || new Set<string>()
})

function isExpanded(categoryId: string): boolean {
  return expandedCategory.value?.id === categoryId
}

function excludedCountFor(categoryId: string): number {
  const set = excludedMap.value[categoryId]
  if (!set || set.size === 0) return 0
  let count = 0
  for (const id of set) {
    if (id !== EXCLUDE_ALL_SENTINEL) count++
  }
  return count
}

function sizeClass(bytes: number | undefined, normalClass: string): string {
  const val = bytes || 0
  if (val >= HEAVY_BYTES) return 'text-amber-400 font-semibold'
  if (val === 0) return 'text-zinc-500/60'
  return normalClass
}

function shortenUserPath(raw?: string): string {
  if (!raw) return '—'
  return raw
    .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\AppData\\Local\\/i, '%LocalAppData%\\')
    .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\AppData\\Roaming\\/i, '%AppData%\\')
    .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\/i, '%UserProfile%\\')
}

function isGroupAnySelected(group: BrowserGroup): boolean {
  return group.items.some((cat) => selectedIds.value.has(cat.id))
}

function toggleGroupSelection(group: BrowserGroup) {
  const next = new Set(selectedIds.value)
  if (isGroupAnySelected(group)) {
    for (const cat of group.items) {
      next.delete(cat.id)
    }
  } else {
    for (const cat of group.items) {
      if ((cat.sizeBytes || 0) > 0 || (cat.fileCount || 0) > 0) {
        next.add(cat.id)
      }
    }
    if (!group.items.some((cat) => next.has(cat.id))) {
      for (const cat of group.items) {
        next.add(cat.id)
      }
    }
  }
  selectedIds.value = next
}

async function handleCloseBrowser(group: BrowserGroup) {
  if (!group.exeName || closingExe.value) return
  closingExe.value = group.exeName
  errorMsg.value = ''
  try {
    await CloseBrowserProcess(group.exeName)
    await scan()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    closingExe.value = null
  }
}

async function handleCloseFromAccordion(exeName: string) {
  if (!exeName || closingExe.value) return
  closingExe.value = exeName
  inspectError.value = ''
  try {
    await CloseBrowserProcess(exeName)
    await scan()
  } catch (err) {
    inspectError.value = err instanceof Error ? err.message : String(err)
  } finally {
    closingExe.value = null
  }
}

async function loadCategoryInspection(categoryId: string) {
  inspectLoading.value = true
  inspectError.value = ''
  try {
    const result = await InspectBrowserCategory(categoryId)
    if (expandedCategory.value?.id !== categoryId) return
    inspectData.value = result
    const entries = result?.entries || []
    const sizeRecord: Record<string, number> = {}
    const validIds = new Set<string>()
    for (const entry of entries) {
      sizeRecord[entry.id] = entry.sizeBytes || 0
      validIds.add(entry.id)
    }
    excludedBytesMap.value = {
      ...excludedBytesMap.value,
      [categoryId]: sizeRecord,
    }
    const existingExcluded = excludedMap.value[categoryId]
    if (existingExcluded) {
      const pruned = new Set(Array.from(existingExcluded).filter((id) => validIds.has(id) || id === EXCLUDE_ALL_SENTINEL))
      if (pruned.size !== existingExcluded.size) {
        excludedMap.value = {
          ...excludedMap.value,
          [categoryId]: pruned,
        }
      }
    }
  } catch (err) {
    if (expandedCategory.value?.id !== categoryId) return
    inspectError.value = err instanceof Error ? err.message : String(err)
  } finally {
    if (expandedCategory.value?.id === categoryId) {
      inspectLoading.value = false
    }
  }
}

function toggleInspect(cat: system.JunkCategory) {
  inspectBrowserItem(cat)
  if ((cat.fileCount || 0) <= 0 && (cat.sizeBytes || 0) <= 0) return
  if (expandedCategory.value?.id === cat.id) {
    collapseInspect()
    return
  }
  expandedCategory.value = cat
  inspectData.value = null
  void loadCategoryInspection(cat.id)
}

function collapseInspect() {
  expandedCategory.value = null
  inspectData.value = null
  inspectError.value = ''
}

function toggleInspectEntry(entryId: string) {
  const catId = expandedCategory.value?.id
  if (!catId) return
  const current = new Set(excludedMap.value[catId] || [])
  if (current.has(entryId)) {
    current.delete(entryId)
    current.delete(EXCLUDE_ALL_SENTINEL)
  } else {
    current.add(entryId)
  }
  excludedMap.value = {
    ...excludedMap.value,
    [catId]: current,
  }
}

function setInspectExcludedAll(ids: string[]) {
  const catId = expandedCategory.value?.id
  if (!catId) return
  excludedMap.value = {
    ...excludedMap.value,
    [catId]: new Set(ids),
  }
}

function clearInspectExcluded() {
  const catId = expandedCategory.value?.id
  if (!catId) return
  excludedMap.value = {
    ...excludedMap.value,
    [catId]: new Set<string>(),
  }
}

function selectRecommended() {
  const next = new Set<string>()
  for (const cat of categories.value) {
    if (cat.id.endsWith('_cache') && (cat.sizeBytes > 0 || cat.fileCount > 0)) {
      next.add(cat.id)
    }
  }
  selectedIds.value = next
}

async function scan(force = false) {
  if (scanning.value || cleaning.value) return
  scanning.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('junk')
    }
    const all = await ScanBrowserJunk()
    categories.value = (all || []).filter((c) => c.group === 'browser')

    const activeIds = new Set(
      categories.value
        .filter((c) => (c.sizeBytes || 0) > 0 || (c.fileCount || 0) > 0)
        .map((c) => c.id),
    )
    const nextExcluded: Record<string, Set<string>> = {}
    for (const [catId, ids] of Object.entries(excludedMap.value)) {
      if (activeIds.has(catId)) {
        nextExcluded[catId] = ids
      }
    }
    excludedMap.value = nextExcluded

    const nextExcludedBytes: Record<string, Record<string, number>> = {}
    for (const [catId, record] of Object.entries(excludedBytesMap.value)) {
      if (activeIds.has(catId)) {
        nextExcludedBytes[catId] = record
      }
    }
    excludedBytesMap.value = nextExcludedBytes

    if (expandedCategory.value) {
      const fresh = categories.value.find((c) => c.id === expandedCategory.value?.id)
      if (!fresh || ((fresh.sizeBytes || 0) <= 0 && (fresh.fileCount || 0) <= 0)) {
        collapseInspect()
      } else {
        expandedCategory.value = fresh
        await loadCategoryInspection(fresh.id)
      }
    }

    selectRecommended()
    emit('browserCount', browserGroups.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    scanning.value = false
  }
}

function toggleCategory(id: string) {
  const next = new Set(selectedIds.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  selectedIds.value = next
}

function clearSelection() {
  selectedIds.value = new Set()
}

function onCategoryCardKeyDown(cat: system.JunkCategory, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  toggleCategory(cat.id)
  inspectBrowserItem(cat)
}

function inspectBrowserGroup(group: BrowserGroup) {
  emit('inspect', {
    title: group.name,
    badge: group.running
      ? t.value.browsers.runningBadge
      : group.orphaned
        ? t.value.browsers.orphanedBadge
        : t.value.browsers.installedBadge,
    tone: group.orphaned || group.running ? 'review' : 'safe',
    summary: `${formatBytes(group.totalBytes)} · ${group.items.length} ${t.value.quickClean.filesLabel}`,
    impact: group.running ? t.value.browsers.closeBtn : undefined,
  })
}

function inspectBrowserItem(cat: system.JunkCategory) {
  let kindKey: 'cache' | 'history' | 'cookies' | 'forms' | 'orphaned' = 'cache'
  if (cat.id.endsWith('_orphaned')) kindKey = 'orphaned'
  else if (cat.id.endsWith('_history')) kindKey = 'history'
  else if (cat.id.endsWith('_cookies')) kindKey = 'cookies'
  else if (cat.id.endsWith('_forms')) kindKey = 'forms'

  const entry = t.value.inspector.browsers[kindKey]
  const displayPath = shortenUserPath(cat.paths[0])
  const copy = localizeJunkCategory(t.value, cat)
  emit('inspect', {
    title: `${cat.browserName || ''} · ${copy.name}`,
    badge: cat.orphaned ? t.value.browsers.orphanedBadge : cat.risk === 'safe' ? t.value.badges.safe : t.value.badges.review,
    tone: cat.risk === 'safe' && !cat.orphaned ? 'safe' : 'review',
    summary: entry.what,
    impact: entry.impact,
    detail: cat.paths[0] ? `${cat.fileCount} ${t.value.quickClean.filesLabel} · ${displayPath}` : undefined,
  })
}

function requestClean() {
  if (selectedIds.value.size === 0 || cleaning.value) return
  closeRunningBeforeClean.value = false
  confirmOpen.value = true
}

async function executeClean() {
  const runningExesToClose = closeRunningBeforeClean.value
    ? selectedRunningBrowsers.value.map((g) => g.exeName)
    : []
  confirmOpen.value = false
  if (selectedItems.value.length === 0 || cleaning.value) return
  const snapshot = selectedItems.value.map((cat) => {
    const localizedName = localizeJunkCategory(t.value, cat).name
    return {
      id: cat.id,
      name: cat.browserName ? `${cat.browserName} · ${localizedName}` : localizedName,
      estimatedBytes: effectiveCategoryBytes(cat),
      status: 'pending' as const,
      freedBytes: 0,
      removedCount: 0,
      skippedCount: 0,
    }
  })
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    for (const exe of runningExesToClose) {
      try {
        await CloseBrowserProcess(exe)
      } catch {
        // Continue cleaning unlocked items even if one browser process refused termination.
      }
    }
    const targets: system.BrowserCleanTarget[] = snapshot.map((item) => ({
      categoryId: item.id,
      excludedIds: Array.from(excludedMap.value[item.id] || []),
    }))
    const result = await CleanBrowserCategories(targets)
    progress.finish(result)
    emit('cleaned', result)
    await scan()
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

defineExpose({ reload: scan })

onMounted(() => {
  void scan()
  void PrefetchTab('browserExtensions')
})
</script>

<template>
  <div class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.browsers.title"
      :subtitle="t.browsers.subtitle"
      :meta="
        subTab === 'cleaner'
          ? `${formatBytes(totalFoundBytes)} · ${formatBytes(selectedBytes)} ${t.dock.selected}`
          : subTab === 'extensions'
            ? `${extensionStats.totalCount} · ${formatBytes(extensionStats.selectedBytes)}`
            : `${notificationStats.totalCount}${notificationStats.suspiciousCount > 0 ? ` · ${notificationStats.suspiciousCount} ${t.browsers.notifications.filters.suspicious}` : ''}`
      "
    >
      <template #actions>
        <SubTabBar
          :model-value="subTab"
          :tabs="[
            { id: 'cleaner', label: t.browsers.subTabs.cleaner, count: categories.length, icon: HardDrive },
            { id: 'extensions', label: t.browsers.subTabs.extensions, count: extensionsCount, icon: Puzzle },
            { id: 'notifications', label: t.browsers.subTabs.notifications, count: notificationsCount, icon: BellOff },
          ]"
          @update:model-value="selectBrowserSubTab"
          @prefetch="handleSubTabPrefetch"
        />

        <button
          type="button"
          :disabled="subTab === 'cleaner' ? (scanning || cleaning) : subTab === 'extensions' ? (extensionStats.loading || extensionsBusy) : (notificationStats.loading || notificationsBusy)"
          @click="handleRescanActiveTab"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': subTab === 'cleaner' ? scanning : subTab === 'extensions' ? extensionStats.loading : notificationStats.loading }" />
          <span>{{ t.browsers.rescan }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <div data-kb-scroll-root class="flex-1 min-h-0 overflow-y-auto pr-1 pb-2 flex flex-col gap-4">
    <BrowserExtensionsPanel
      v-if="extensionsVisited"
      v-show="subTab === 'extensions'"
      ref="extensionsRef"
      :locale="locale"
      :active="subTab === 'extensions'"
      @extensions-count="extensionsCount = $event"
      @stats-change="handleExtensionsStats"
      @cleaned="emit('cleaned', $event)"
      @busy-change="extensionsBusy = $event; emit('busyChange', $event)"
      @inspect="emit('inspect', $event)"
    />

    <BrowserNotificationsPanel
      v-if="notificationsVisited"
      v-show="subTab === 'notifications'"
      ref="notificationsRef"
      :locale="locale"
      :active="subTab === 'notifications'"
      @notifications-count="notificationsCount = $event"
      @stats-change="handleNotificationsStats"
      @cleaned="emit('cleaned', $event)"
      @busy-change="notificationsBusy = $event; emit('busyChange', $event)"
      @inspect="emit('inspect', $event)"
    />

    <div v-show="subTab === 'cleaner'" class="min-w-0 flex flex-col gap-4">

    <div ref="toolbarRef" class="flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex items-center gap-2 text-xs text-warning-text">
        <ShieldAlert class="w-3.5 h-3.5 text-warning-text shrink-0" />
        <span>{{ t.browsers.sessionWarning }}</span>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <button
          type="button"
          :disabled="scanning || cleaning"
          @click="selectRecommended"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ t.browsers.selectRecommended }}
        </button>
        <button
          type="button"
          :disabled="scanning || cleaning"
          @click="clearSelection"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.browsers.clear }}
        </button>
        <button
          type="button"
          :disabled="selectedIds.size === 0 || (selectedBytes === 0 && selectedFiles === 0) || scanning || cleaning"
          @click="requestClean"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
        >
          <Loader2 v-if="cleaning" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>{{ cleaning ? t.browsers.cleaning : t.browsers.cleanSelected }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="totalFoundBytes > 0"
      class="rounded-lg border border-border bg-surface px-4 py-3 flex flex-col gap-2.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-medium text-zinc-200">{{ t.browsers.breakdownLabel }}</span>
        <span class="font-mono tabular-nums text-zinc-400">
          <span class="text-emerald-400 font-semibold">{{ formatBytes(selectedBytes) }}</span>
          <span class="mx-1">/</span>
          <span>{{ formatBytes(totalFoundBytes) }}</span>
          <span class="text-zinc-500 ml-1.5">({{ selectedSharePct }}%)</span>
        </span>
      </div>

      <div class="h-2.5 rounded-full bg-canvas overflow-hidden flex gap-[1.5px]">
        <div
          v-for="seg in breakdownSegments"
          :key="seg.group.name"
          :style="{ width: `${seg.pct}%` }"
          :title="`${seg.group.name}: ${formatBytes(seg.group.totalBytes)}`"
          @mouseenter="inspectBrowserGroup(seg.group)"
          class="h-full transition-opacity duration-200 first:rounded-l-full last:rounded-r-full"
          :class="[seg.colorClass, seg.selected ? 'opacity-100' : 'opacity-25']"
        />
      </div>

      <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-micro">
        <button
          v-for="seg in breakdownSegments"
          :key="`${seg.group.name}-legend`"
          type="button"
          :title="`${t.dock.jumpToBrowser}: ${seg.group.name}`"
          @mouseenter="inspectBrowserGroup(seg.group)"
          @click="jumpToBrowser(seg.group.name)"
          class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border border-transparent hover:border-border hover:bg-canvas transition-all cursor-pointer"
          :class="seg.selected ? 'opacity-100' : 'opacity-60 hover:opacity-100'"
        >
          <span class="w-2 h-2 rounded-full shrink-0" :class="seg.colorClass" />
          <span class="text-zinc-300 truncate max-w-[160px]">{{ seg.group.name }}</span>
          <span
            class="font-mono tabular-nums"
            :class="sizeClass(seg.group.totalBytes, 'text-zinc-400')"
          >
            {{ formatBytes(seg.group.totalBytes) }}
          </span>
        </button>
      </div>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="scan(true)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="scanning && categories.length === 0"
      aria-busy="true"
      :aria-label="t.browsers.scanning"
      class="flex flex-col gap-3"
    >
      <div class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>

      <!-- Space Breakdown Placeholder Card -->
      <div class="rounded-lg border border-border bg-surface p-3.5 flex flex-col gap-2.5">
        <div class="flex items-center justify-between gap-2">
          <div class="h-3.5 w-32 rounded sk-skeleton" />
          <div class="h-3 w-28 rounded sk-skeleton-subtle" />
        </div>
        <div class="h-2 w-full rounded-full bg-canvas overflow-hidden flex gap-0.5">
          <div class="h-full w-3/5 rounded-l-full sk-skeleton-accent" />
          <div class="h-full w-1/4 sk-skeleton" style="--sk-delay: 80ms" />
        </div>
        <div class="flex flex-wrap items-center gap-4">
          <div v-for="idx in 3" :key="idx" class="flex items-center gap-1.5">
            <div class="w-2 h-2 rounded-full sk-skeleton" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="h-2.5 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          </div>
        </div>
      </div>

      <!-- 2 Browser Group Sections -->
      <section
        v-for="gIdx in 2"
        :key="gIdx"
        class="rounded-lg border border-border bg-surface p-4 flex flex-col gap-3"
      >
        <div class="flex items-center justify-between gap-2 pb-2 border-b border-border">
          <div class="flex items-center gap-2">
            <div class="w-5 h-5 rounded-full sk-skeleton shrink-0" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
            <div class="h-4 w-28 rounded sk-skeleton" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
            <div class="h-4 w-16 rounded-full sk-skeleton-accent" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
          </div>
          <div class="flex items-center gap-3">
            <div class="h-3 w-16 rounded sk-skeleton-subtle hidden sm:block" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
            <div class="h-3.5 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
          </div>
        </div>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-2.5">
          <div
            v-for="cIdx in 4"
            :key="cIdx"
            class="min-w-0 rounded-md border border-border bg-canvas/50 p-3 flex items-start gap-3"
          >
            <div class="w-4 h-4 rounded sk-skeleton mt-0.5 shrink-0" :style="{ '--sk-delay': `${(gIdx * 4 + cIdx) * 45}ms` }" />
            <div class="flex-1 min-w-0 flex flex-col gap-1.5">
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-1.5 min-w-0 flex-1">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${36 + ((cIdx * 13) % 28)}%`, '--sk-delay': `${(gIdx * 4 + cIdx) * 45}ms` }"
                  />
                  <div class="h-4 w-12 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${(gIdx * 4 + cIdx) * 45}ms` }" />
                </div>
                <div class="h-3 w-12 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${(gIdx * 4 + cIdx) * 45}ms` }" />
              </div>
              <div class="h-2.5 w-3/4 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${(gIdx * 4 + cIdx) * 45}ms` }" />
            </div>
          </div>
        </div>
      </section>
    </div>

    <div
      v-else-if="browserGroups.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
    >
      {{ t.browsers.empty }}
    </div>

    <div v-else class="flex flex-col gap-3">
      <section
        v-for="group in browserGroups"
        :key="group.name"
        :ref="(el) => setBrowserSectionRef(group.name, el)"
        class="rounded-lg border bg-surface p-4 flex flex-col gap-3 transition-[border-color,box-shadow] duration-300 scroll-mt-4"
        :class="
          highlightedBrowser === group.name
            ? 'border-accent/60 ring-2 ring-accent/25'
            : 'border-border'
        "
      >
        <div class="flex flex-wrap items-center justify-between gap-2 pb-2 border-b border-border">
          <div class="flex flex-wrap items-center gap-2">
            <img
              v-if="group.iconDataUri"
              :src="group.iconDataUri"
              :alt="group.name"
              loading="lazy"
              @error="group.iconDataUri = ''"
              class="w-5 h-5 rounded-sm object-contain shrink-0"
            />
            <Globe v-else class="w-4 h-4 text-zinc-400 shrink-0" />
            <h3 class="text-sm font-semibold text-zinc-100">{{ group.name }}</h3>
            <span
              class="text-micro px-2 py-0.5 rounded-full border"
              :class="
                group.orphaned
                  ? 'border-red-500/30 bg-red-500/10 text-red-300'
                  : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
              "
            >
              {{ group.orphaned ? t.browsers.orphanedBadge : t.browsers.installedBadge }}
            </span>
            <span
              v-if="group.running"
              class="inline-flex items-center gap-1.5 text-micro px-2 py-0.5 rounded-full border border-amber-500/35 bg-amber-500/10 text-amber-300"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-amber-400" />
              <span>{{ t.browsers.runningBadge }}</span>
            </span>
            <button
              v-if="group.running && group.exeName"
              type="button"
              :disabled="closingExe === group.exeName || scanning || cleaning"
              @click="handleCloseBrowser(group)"
              class="inline-flex items-center gap-1 h-7 px-2.5 rounded-md border border-amber-500/35 bg-amber-500/10 text-micro font-medium text-warning-text hover:bg-amber-500/20 disabled:opacity-40 transition-colors"
            >
              <Loader2 v-if="closingExe === group.exeName" class="w-3 h-3 animate-spin" />
              <X v-else class="w-3 h-3" />
              <span>{{ closingExe === group.exeName ? t.browsers.closingBtn : t.browsers.closeBtn }}</span>
            </button>
          </div>

          <div class="flex items-center gap-3">
            <button
              type="button"
              :disabled="scanning || cleaning"
              @click="toggleGroupSelection(group)"
              class="px-2 py-0.5 rounded text-micro font-medium text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
            >
              {{ isGroupAnySelected(group) ? t.browsers.clearBrowser : t.browsers.selectBrowser }}
            </button>
            <span
              class="font-mono text-xs tabular-nums"
              :class="sizeClass(group.totalBytes, 'text-zinc-300')"
            >
              {{ formatBytes(group.totalBytes) }}
            </span>
          </div>
        </div>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-2.5">
          <div
            v-for="cat in group.items"
            :key="cat.id"
            role="checkbox"
            tabindex="0"
            :aria-checked="selectedIds.has(cat.id)"
            @mouseenter="inspectBrowserItem(cat)"
            @click="toggleCategory(cat.id); inspectBrowserItem(cat)"
            @keydown.enter="onCategoryCardKeyDown(cat, $event)"
            @keydown.space="onCategoryCardKeyDown(cat, $event)"
            class="min-w-0 group rounded-md border p-3 cursor-pointer transition-colors flex items-start gap-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
            :class="[
              selectedIds.has(cat.id)
                ? 'border-accent/50 bg-accent/[0.06] hover:bg-accent/[0.09]'
                : isExpanded(cat.id)
                  ? 'border-accent/40 bg-canvas'
                  : 'border-border bg-canvas/50 hover:bg-surfaceHover',
              isExpanded(cat.id) ? 'ring-1 ring-accent/35' : '',
            ]"
          >
            <SakenCheckbox
              :interactive="false"
              :checked="selectedIds.has(cat.id)"
              class="mt-0.5 shrink-0"
            />

            <div class="flex-1 min-w-0">
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="text-xs font-medium text-zinc-100 truncate">{{ localizeJunkCategory(t, cat).name }}</span>
                  <span
                    class="text-badge px-2 py-0.2 rounded-full border shrink-0"
                    :class="
                      cat.risk === 'safe'
                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
                        : 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                    "
                  >
                    {{ cat.risk === 'safe' ? t.badges.safe : t.badges.review }}
                  </span>
                  <span
                    v-if="excludedCountFor(cat.id) > 0"
                    class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 shrink-0"
                  >
                    <ShieldCheck class="w-2.5 h-2.5" />
                    <span>
                      {{ excludedCountFor(cat.id) }}
                      {{
                        cat.id.endsWith('_cache') || cat.id.endsWith('_orphaned')
                          ? t.browsers.excludedBadge
                          : t.browsers.protectedBadge
                      }}
                    </span>
                  </span>
                </div>

                <span
                  class="font-mono text-xs tabular-nums shrink-0"
                  :class="sizeClass(effectiveCategoryBytes(cat), 'text-zinc-100')"
                >
                  {{ formatBytes(effectiveCategoryBytes(cat)) }}
                </span>
              </div>

              <p class="text-micro text-zinc-400 mt-1">{{ localizeJunkCategory(t, cat).description }}</p>

              <div class="mt-1.5 flex items-center justify-between gap-3 text-micro font-mono text-zinc-500">
                <div class="flex items-center gap-1.5 min-w-0 flex-1 overflow-hidden" :title="cat.paths[0] || ''">
                  <span class="shrink-0 whitespace-nowrap">{{ cat.fileCount }} {{ t.quickClean.filesLabel }}</span>
                  <span class="shrink-0">·</span>
                  <FolderOpen class="w-3 h-3 shrink-0" />
                  <span class="min-w-0 flex-1 truncate text-zinc-400">{{ shortenUserPath(cat.paths[0]) }}</span>
                  <span v-if="cat.paths.length > 1" class="shrink-0 text-badge text-zinc-500">
                    (+{{ cat.paths.length - 1 }})
                  </span>
                </div>

                <div
                  v-if="cat.fileCount > 0 || cat.sizeBytes > 0"
                  class="flex items-center gap-1.5 shrink-0 font-sans"
                >
                  <button
                    type="button"
                    @click.stop="toggleInspect(cat)"
                    class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-micro shrink-0 transition-colors"
                    :class="
                      isExpanded(cat.id)
                        ? 'text-emerald-400 font-medium bg-emerald-500/10'
                        : 'text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover'
                    "
                  >
                    <span>{{ t.browsers.inspectBtn }}</span>
                    <ChevronUp v-if="isExpanded(cat.id)" class="w-3.5 h-3.5" />
                    <ChevronDown v-else class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <BrowserInspectPanel
          v-if="expandedCategory && group.items.some((c) => c.id === expandedCategory?.id)"
          :locale="locale"
          :loading="inspectLoading"
          :closing="Boolean(inspectData?.browserExe && closingExe === inspectData.browserExe)"
          :error="inspectError"
          :inspection="inspectData"
          :category-name="localizeJunkCategory(t, expandedCategory).name"
          :excluded-ids="activeExpandedExcludedSet"
          @close="collapseInspect"
          @toggle-entry="toggleInspectEntry"
          @set-excluded-all="setInspectExcludedAll"
          @clear-excluded="clearInspectExcluded"
          @close-browser-and-reload="handleCloseFromAccordion"
        />
      </section>
    </div>

    <!-- Explicit confirmation before cleaning selected browser caches or sensitive data -->
    <ConfirmModal
      :open="confirmOpen"
      :title="selectedReviewItems.length > 0 ? t.browsers.confirmTitle : t.browsers.confirmSafeTitle"
      :body="selectedReviewItems.length > 0 ? t.browsers.confirmBody : t.browsers.confirmSafeBody"
      :cancel-label="t.browsers.confirmCancel"
      :confirm-label="`${t.browsers.confirmProceed} (${formatBytes(selectedBytes)})`"
      :tone="selectedReviewItems.length > 0 ? 'danger' : 'accent'"
      :icon="selectedReviewItems.length > 0 ? 'alert' : 'shield'"
      max-width="lg"
      @cancel="confirmOpen = false"
      @confirm="executeClean"
    >
      <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-40 overflow-y-auto">
        <li
          v-for="item in selectedItems"
          :key="item.id"
          class="flex items-center justify-between gap-2 text-xs font-mono"
          :class="item.risk === 'safe' ? 'text-zinc-200' : 'text-amber-300'"
        >
          <span class="truncate">
            {{ item.browserName }} · {{ localizeJunkCategory(t, item).name }}
            <span v-if="excludedCountFor(item.id) > 0" class="text-emerald-400">
              ({{ excludedCountFor(item.id) }} {{ t.browsers.protectedBadge }})
            </span>
          </span>
          <span class="shrink-0">{{ formatBytes(effectiveCategoryBytes(item)) }}</span>
        </li>
      </ul>

      <button
        v-if="selectedRunningBrowsers.length > 0"
        type="button"
        role="checkbox"
        :aria-checked="closeRunningBeforeClean"
        @click="closeRunningBeforeClean = !closeRunningBeforeClean"
        class="mt-2.5 w-full text-left group flex items-start gap-2.5 rounded-md border p-3 transition-colors cursor-pointer select-none"
        :class="
          closeRunningBeforeClean
            ? 'border-amber-500/45 bg-amber-500/10 hover:bg-amber-500/15'
            : 'border-border bg-canvas hover:bg-surfaceHover'
        "
      >
        <SakenCheckbox
          size="sm"
          :interactive="false"
          :checked="closeRunningBeforeClean"
          class="mt-0.5 shrink-0"
        />
        <div class="min-w-0 flex-1">
          <div class="text-xs font-medium text-zinc-100">
            {{
              t.browsers.closeRunningBeforeClean.replace(
                '{browsers}',
                selectedRunningBrowsers.map((g) => g.name).join(', ')
              )
            }}
          </div>
          <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">
            {{ t.browsers.closeRunningHint }}
          </p>
        </div>
      </button>
    </ConfirmModal>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="t.cleanupProgress.browsersTitleRunning"
      :subtitle="t.browsers.title"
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
      :enabled="subTab === 'cleaner'"
      :selected-count="selectedIds.size"
      :selected-label="t.dock.selected"
      :selected-bytes="selectedBytes"
      :primary-label="cleaning ? t.browsers.cleaning : t.browsers.cleanSelected"
      :primary-disabled="selectedIds.size === 0 || (selectedBytes === 0 && selectedFiles === 0) || scanning || cleaning"
      :busy="scanning || cleaning"
      :secondary-label="t.browsers.selectRecommended"
      :clear-label="t.browsers.clear"
      :rescan-label="t.browsers.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestClean"
      @secondary="selectRecommended"
      @clear="clearSelection"
      @rescan="scan(true)"
    />
    </div>
    </div>
  </div>
</template>
