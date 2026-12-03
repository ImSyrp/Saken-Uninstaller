<script lang="ts" setup>
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  CalendarClock,
  EyeOff,
  Folder,
  KeyRound,
  Loader2,
  Lock,
  MousePointerClick,
  RefreshCw,
  Rocket,
  RotateCcw,
  Search,
  Server,
  ShieldAlert,
  SlidersHorizontal,
  Square,
  X,
} from 'lucide-vue-next'
import {
  GetStartupItems,
  GetWhitelistedStartupIDs,
  InvalidateCache,
  RestoreStartupItem,
  SetStartupEnabled,
  StopStartupItem,
  WhitelistStartupItem,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { getMessages, type Locale } from '../i18n'
import { formatBytes } from '../utils/format'
import { hasOpenModals } from '../utils/modalStack'
import type { InspectorInfo } from './InspectorBar.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import SubTabBar, { type SubTabOption } from './ui/SubTabBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

const ScheduledTasksPanel = defineAsyncComponent(() => import('./startup/ScheduledTasksPanel.vue'))
const ContextMenuPanel = defineAsyncComponent(() => import('./startup/ContextMenuPanel.vue'))

type StartupSubTab = 'startup' | 'tasks' | 'contextMenu'

type PrimaryTab = 'all' | 'safeOnly' | 'running' | 'whitelisted'
type SourceFilter = 'all' | 'registry' | 'folder' | 'service'
type StateFilter = 'all' | 'enabled' | 'disabled'
type SortColumn = 'name' | 'source' | 'status' | 'ram' | 'actions'
type SortDir = 'asc' | 'desc'

interface PendingCautionAction {
  type: 'stop' | 'disable'
  item: system.StartupItem
}

const HIGH_RAM_FILTER_BYTES = 50 * 1024 * 1024
const AMBER_RAM_BYTES = 150 * 1024 * 1024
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
  startupCount: [count: number]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
}>()

const t = computed(() => getMessages(props.locale))
const subTab = ref<StartupSubTab>('startup')
const visitedSubTabs = ref<Set<StartupSubTab>>(new Set(['startup']))
const subTabBusy = ref(false)
const subTabs = computed<SubTabOption[]>(() => [
  { id: 'startup', label: t.value.startup.subTabs.startup, icon: Rocket },
  { id: 'tasks', label: t.value.startup.subTabs.tasks, icon: CalendarClock },
  { id: 'contextMenu', label: t.value.startup.subTabs.contextMenu, icon: MousePointerClick },
])

watch(subTab, (next) => {
  if (!visitedSubTabs.value.has(next)) {
    visitedSubTabs.value = new Set(visitedSubTabs.value).add(next)
  }
})

const items = ref<system.StartupItem[]>([])
const whitelistedIds = ref<Set<string>>(new Set())
const loading = ref(false)
const togglingId = ref('')
const stoppingId = ref('')
const errorMsg = ref('')

watch(
  () => Boolean(togglingId.value || stoppingId.value || subTabBusy.value),
  (active) => emit('busyChange', active)
)

const searchQuery = ref('')
const primaryTab = ref<PrimaryTab>('all')
const sourceFilter = ref<SourceFilter>('all')
const stateFilter = ref<StateFilter>('all')
const highRamOnly = ref(false)

const sortBy = ref<SortColumn>('name')
const sortDir = ref<SortDir>('asc')

const filtersOpen = ref(false)
const filtersPopoverRef = ref<HTMLElement | null>(null)
const pendingCaution = ref<PendingCautionAction | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)

const undoToastItem = ref<system.StartupItem | null>(null)
let undoTimer: ReturnType<typeof setTimeout> | null = null

useSearchShortcut(searchInputRef)

function handleEscapeKey(event: KeyboardEvent) {
  if (event.key === 'Escape' && filtersOpen.value && !hasOpenModals()) {
    filtersOpen.value = false
  }
}

function handleDocumentClick(event: MouseEvent) {
  if (!filtersOpen.value || !filtersPopoverRef.value) return
  if (!filtersPopoverRef.value.contains(event.target as Node)) {
    filtersOpen.value = false
  }
}

function itemKind(item: system.StartupItem): 'registry' | 'folder' | 'service' {
  if (item.kind === 'service' || item.source === 'Services') return 'service'
  if (item.kind === 'folder' || item.source.toLowerCase().includes('startup')) return 'folder'
  return 'registry'
}

function isWhitelisted(item: system.StartupItem): boolean {
  return whitelistedIds.value.has(item.id.toLowerCase())
}

const activeItems = computed(() =>
  items.value.filter((item) => !isWhitelisted(item))
)

const whitelistedItems = computed(() =>
  items.value.filter((item) => isWhitelisted(item))
)

const totalActiveRamBytes = computed(() =>
  activeItems.value.reduce((sum, item) => sum + (item.running ? item.memoryBytes || 0 : 0), 0)
)

const counts = computed(() => {
  let safeOnly = 0
  let running = 0
  let heavyRam = 0
  let enabled = 0
  let disabled = 0
  let registry = 0
  let folder = 0
  let service = 0
  for (const item of activeItems.value) {
    if (item.safety === 'safe') safeOnly++
    if (item.running) running++
    if (item.running && (item.memoryBytes || 0) >= HIGH_RAM_FILTER_BYTES) heavyRam++
    if (item.enabled) enabled++
    else disabled++
    const k = itemKind(item)
    if (k === 'service') service++
    else if (k === 'folder') folder++
    else registry++
  }
  return {
    all: activeItems.value.length,
    safeOnly,
    running,
    whitelisted: whitelistedItems.value.length,
    heavyRam,
    enabled,
    disabled,
    registry,
    folder,
    service,
  }
})

const activeSecondaryCount = computed(() => {
  let n = 0
  if (sourceFilter.value !== 'all') n++
  if (stateFilter.value !== 'all') n++
  if (highRamOnly.value) n++
  return n
})

function resetSecondaryFilters() {
  sourceFilter.value = 'all'
  stateFilter.value = 'all'
  highRamOnly.value = false
}

const isWhitelistedFilteredEmpty = computed(
  () =>
    primaryTab.value === 'whitelisted' &&
    whitelistedItems.value.length > 0 &&
    (Boolean(searchQuery.value.trim()) || activeSecondaryCount.value > 0)
)

function clearSearchAndSecondaryFilters() {
  searchQuery.value = ''
  resetSecondaryFilters()
}

const breakdownSegments = computed(() => {
  const total = totalActiveRamBytes.value
  if (total <= 0) return []

  const runningConsumers = activeItems.value
    .filter((item) => item.running && (item.memoryBytes || 0) > 0)
    .sort((a, b) => (b.memoryBytes || 0) - (a.memoryBytes || 0))

  const top = runningConsumers.slice(0, 4)
  const topSum = top.reduce((sum, item) => sum + (item.memoryBytes || 0), 0)
  const otherBytes = Math.max(0, total - topSum)

  const segments: Array<{
    key: string
    label: string
    bytes: number
    pct: number
    colorClass: string
    item?: system.StartupItem
  }> = top.map((item, idx) => ({
    key: item.id,
    label: item.name,
    bytes: item.memoryBytes || 0,
    pct: Math.max(2, ((item.memoryBytes || 0) / total) * 100),
    colorClass: BREAKDOWN_PALETTE[idx % BREAKDOWN_PALETTE.length],
    item,
  }))

  if (otherBytes > 0) {
    segments.push({
      key: '__other__',
      label: t.value.startup.otherActiveServices,
      bytes: otherBytes,
      pct: Math.max(2, (otherBytes / total) * 100),
      colorClass: 'bg-zinc-500',
    })
  }
  return segments
})

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const base = primaryTab.value === 'whitelisted' ? whitelistedItems.value : activeItems.value

  const filtered = base.filter((item) => {
    if (primaryTab.value === 'safeOnly' && item.safety !== 'safe') return false
    if (primaryTab.value === 'running' && !item.running) return false

    const k = itemKind(item)
    if (sourceFilter.value !== 'all' && k !== sourceFilter.value) return false
    if (stateFilter.value === 'enabled' && !item.enabled) return false
    if (stateFilter.value === 'disabled' && item.enabled) return false
    if (highRamOnly.value && (!item.running || (item.memoryBytes || 0) < HIGH_RAM_FILTER_BYTES)) {
      return false
    }

    if (!q) return true
    return (
      item.name.toLowerCase().includes(q) ||
      item.command.toLowerCase().includes(q) ||
      item.location.toLowerCase().includes(q) ||
      item.source.toLowerCase().includes(q)
    )
  })

  const dir = sortDir.value === 'asc' ? 1 : -1

  return [...filtered].sort((a, b) => {
    switch (sortBy.value) {
      case 'ram': {
        const ra = a.running ? a.memoryBytes || 0 : -1
        const rb = b.running ? b.memoryBytes || 0 : -1
        if (ra !== rb) return (ra - rb) * dir
        return a.name.localeCompare(b.name)
      }
      case 'source': {
        const cmp = a.source.toLowerCase().localeCompare(b.source.toLowerCase())
        return cmp !== 0 ? cmp * dir : a.name.localeCompare(b.name)
      }
      case 'status': {
        const sa = (a.running ? 2 : 0) + (a.enabled ? 1 : 0)
        const sb = (b.running ? 2 : 0) + (b.enabled ? 1 : 0)
        if (sa !== sb) return (sa - sb) * dir
        return a.name.localeCompare(b.name)
      }
      case 'actions': {
        const ea = a.enabled ? 1 : 0
        const eb = b.enabled ? 1 : 0
        if (ea !== eb) return (ea - eb) * dir
        return a.name.localeCompare(b.name)
      }
      default:
        return a.name.localeCompare(b.name) * dir
    }
  })
})

function defaultSortDir(col: SortColumn): SortDir {
  return col === 'ram' || col === 'status' || col === 'actions' ? 'desc' : 'asc'
}

function toggleColumnSort(col: SortColumn) {
  if (sortBy.value === col) {
    sortDir.value = sortDir.value === 'asc' ? 'desc' : 'asc'
  } else {
    sortBy.value = col
    sortDir.value = defaultSortDir(col)
  }
}

function kindIcon(item: system.StartupItem) {
  const k = itemKind(item)
  if (k === 'service') return Server
  if (k === 'folder') return Folder
  return KeyRound
}

function shortenStartupPath(item: system.StartupItem): { badge: 'REG' | 'EXE'; label: string } {
  const raw = (item.location || item.command || '').trim()
  if (itemKind(item) === 'folder') {
    const shortFolder = raw
      .replace(/^[a-zA-Z]:\\Users\\[^\\]+\\AppData\\Roaming\\Microsoft\\Windows\\Start Menu\\Programs\\Startup\\/i, 'User\\...\\Startup\\')
      .replace(/^[a-zA-Z]:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Startup\\/i, 'All Users\\...\\Startup\\')
    return { badge: 'EXE', label: shortFolder || item.name }
  }

  const shortened = raw
    .replace(/^(HKLM)\\SYSTEM\\CurrentControlSet\\Services\\/i, '$1\\...\\Services\\')
    .replace(/^(HKLM|HKCU)\\SOFTWARE\\(?:WOW6432Node\\)?Microsoft\\Windows\\CurrentVersion\\Run\\/i, '$1\\...\\Run\\')
  if (shortened !== raw) {
    return { badge: 'REG', label: shortened }
  }

  const parts = raw.split('\\')
  if (parts.length > 4) {
    return {
      badge: 'REG',
      label: `${parts[0]}\\...\\${parts[parts.length - 2]}\\${parts[parts.length - 1]}`,
    }
  }
  return { badge: 'REG', label: raw }
}

function inspectStartupItem(item: system.StartupItem) {
  let tone: InspectorInfo['tone'] = 'safe'
  let badge = item.source
  let impact = t.value.inspector.startupTiers.safe

  if (item.safety === 'protected') {
    tone = 'danger'
    badge = t.value.badges.protected
    impact = t.value.inspector.startupTiers.protected
  } else if (item.safety === 'caution') {
    tone = 'review'
    badge = t.value.badges.caution
    impact = t.value.inspector.startupTiers.caution
  }

  const ramNote = item.running && item.memoryBytes > 0 ? ` · ${formatBytes(item.memoryBytes)} RAM` : ''
  emit('inspect', {
    title: item.name,
    badge: `${badge}${ramNote}`,
    tone,
    summary: item.safetyReason || item.location,
    impact,
    detail: item.command || item.location,
  })
}

async function loadStartupItems(force = false) {
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('startup')
    }
    const [result, savedWhitelist] = await Promise.all([
      GetStartupItems(),
      GetWhitelistedStartupIDs(),
    ])
    items.value = result || []
    whitelistedIds.value = new Set((savedWhitelist || []).map((id) => id.toLowerCase()))
    emit('startupCount', activeItems.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

function needsAdminForStartup(item: system.StartupItem): boolean {
  return (
    item.kind === 'service' ||
    item.source === 'Services' ||
    item.source.startsWith('HKLM') ||
    item.source === 'All Users Startup'
  )
}

function requestToggle(item: system.StartupItem) {
  if (item.safety === 'protected' || togglingId.value || stoppingId.value) return
  if (!props.isElevated && needsAdminForStartup(item)) {
    emit('requireAdmin', t.value.elevation.startupReason)
    return
  }
  if (item.enabled && item.safety === 'caution') {
    pendingCaution.value = { type: 'disable', item }
    return
  }
  void executeToggle(item)
}

async function executeToggle(item: system.StartupItem) {
  togglingId.value = item.id
  errorMsg.value = ''
  const nextState = !item.enabled
  try {
    await SetStartupEnabled(item, nextState)
    item.enabled = nextState
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    togglingId.value = ''
  }
}

function requestStop(item: system.StartupItem) {
  if (item.safety === 'protected' || stoppingId.value || togglingId.value) return
  if (!props.isElevated && needsAdminForStartup(item)) {
    emit('requireAdmin', t.value.elevation.startupReason)
    return
  }
  if (item.safety === 'caution') {
    pendingCaution.value = { type: 'stop', item }
    return
  }
  void executeStop(item)
}

async function executeStop(item: system.StartupItem) {
  stoppingId.value = item.id
  errorMsg.value = ''
  try {
    await StopStartupItem(item)
    item.running = false
    item.memoryBytes = 0
    item.processCount = 0
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    stoppingId.value = ''
  }
}

function showUndoToast(item: system.StartupItem) {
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

async function whitelistItem(item: system.StartupItem) {
  errorMsg.value = ''
  try {
    await WhitelistStartupItem(item.id)
    const next = new Set(whitelistedIds.value)
    next.add(item.id.toLowerCase())
    whitelistedIds.value = next
    emit('startupCount', activeItems.value.length)
    showUndoToast(item)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function restoreItem(item: system.StartupItem) {
  errorMsg.value = ''
  try {
    await RestoreStartupItem(item.id)
    const next = new Set(whitelistedIds.value)
    next.delete(item.id.toLowerCase())
    whitelistedIds.value = next
    if (undoToastItem.value?.id.toLowerCase() === item.id.toLowerCase()) {
      dismissUndoToast()
    }
    emit('startupCount', activeItems.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function undoWhitelist() {
  const item = undoToastItem.value
  if (!item) return
  await restoreItem(item)
}

function confirmCautionAction() {
  const action = pendingCaution.value
  pendingCaution.value = null
  if (!action) return
  if (action.type === 'stop') {
    void executeStop(action.item)
  } else {
    void executeToggle(action.item)
  }
}

onMounted(() => {
  document.addEventListener('keydown', handleEscapeKey)
  document.addEventListener('click', handleDocumentClick)
  void loadStartupItems()
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', handleEscapeKey)
  document.removeEventListener('click', handleDocumentClick)
  if (undoTimer) {
    clearTimeout(undoTimer)
  }
})
</script>

<template>
  <div class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.startup.title"
      :count="counts.all"
      :subtitle="t.startup.subtitle"
      :meta="totalActiveRamBytes > 0 ? `${formatBytes(totalActiveRamBytes)} · ${counts.running} ${t.startup.activeProcessesLabel}` : undefined"
    >
      <template #actions>
        <SubTabBar v-model="subTab" :tabs="subTabs" />
      </template>
    </WorkspaceHeader>

    <ScheduledTasksPanel
      v-if="visitedSubTabs.has('tasks')"
      v-show="subTab === 'tasks'"
      :locale="locale"
      :is-elevated="isElevated"
      @require-admin="emit('requireAdmin', $event)"
      @busy-change="subTabBusy = $event"
      @inspect="emit('inspect', $event)"
    />

    <ContextMenuPanel
      v-if="visitedSubTabs.has('contextMenu')"
      v-show="subTab === 'contextMenu'"
      :locale="locale"
      :is-elevated="isElevated"
      @require-admin="emit('requireAdmin', $event)"
      @busy-change="subTabBusy = $event"
      @inspect="emit('inspect', $event)"
    />

    <div v-show="subTab === 'startup'" class="flex flex-col gap-4 flex-1 min-h-0">
    <!-- Single-Row Toolbar: Search (Ctrl+K) + Filter Pills + Filters & View + Refresh -->
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="searchQuery"
          type="text"
          :placeholder="t.startup.searchPlaceholder"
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
          :model-value="primaryTab"
          :options="[
            { id: 'all', label: t.startup.filters.all, count: counts.all },
            { id: 'safeOnly', label: t.startup.filters.safeOnly, count: counts.safeOnly },
            { id: 'running', label: t.startup.filters.running, count: counts.running },
            { id: 'whitelisted', label: t.startup.filters.whitelisted, count: counts.whitelisted },
          ]"
          :aria-label="t.startup.subTabs.startup"
          @update:model-value="primaryTab = $event as PrimaryTab"
        />

        <!-- Filters & View Popover -->
        <div ref="filtersPopoverRef" class="relative">
          <button
            type="button"
            @click="filtersOpen = !filtersOpen"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border text-xs font-medium transition-colors"
            :class="
              filtersOpen || activeSecondaryCount > 0
                ? 'border-zinc-500 bg-surfaceHover text-zinc-100'
                : 'border-border bg-surface text-zinc-200 hover:bg-surfaceHover'
            "
          >
            <SlidersHorizontal class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ t.startup.filtersViewBtn }}</span>
            <span
              v-if="activeSecondaryCount > 0"
              class="px-1.5 py-0.2 rounded-full bg-emerald-500/20 text-emerald-400 font-mono text-badge"
            >
              {{ activeSecondaryCount }}
            </span>
          </button>

          <Transition name="sk-popover">
            <div
              v-if="filtersOpen"
              class="absolute right-0 mt-1.5 w-72 rounded-lg border border-border bg-surface shadow-xl p-3.5 z-30 flex flex-col gap-3"
            >
              <div class="flex items-center justify-between">
                <span class="text-xs font-semibold text-zinc-100">{{ t.startup.filtersTitle }}</span>
                <button
                  type="button"
                  @click="filtersOpen = false"
                  class="text-zinc-500 hover:text-zinc-200"
                >
                  <X class="w-3.5 h-3.5" />
                </button>
              </div>

              <!-- Source Chips -->
              <div class="flex flex-col gap-1.5">
                <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.startup.sourceGroup }}</span>
                <div class="flex flex-wrap gap-1.5">
                  <button
                    v-for="chip in [
                      { id: 'registry', label: t.startup.filters.registry, count: counts.registry },
                      { id: 'folder', label: t.startup.filters.folder, count: counts.folder },
                      { id: 'service', label: t.startup.filters.service, count: counts.service },
                    ] as const"
                    :key="chip.id"
                    type="button"
                    @click="sourceFilter = sourceFilter === chip.id ? 'all' : chip.id"
                    class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs border transition-colors"
                    :class="
                      sourceFilter === chip.id
                        ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40 font-medium'
                        : 'bg-canvas text-zinc-300 border-border hover:bg-surfaceHover'
                    "
                  >
                    <span>{{ chip.label }}</span>
                    <span class="font-mono text-micro text-zinc-500 tabular-nums">{{ chip.count }}</span>
                  </button>
                </div>
              </div>

              <!-- State Chips -->
              <div class="flex flex-col gap-1.5">
                <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.startup.stateGroup }}</span>
                <div class="flex flex-wrap gap-1.5">
                  <button
                    v-for="chip in [
                      { id: 'enabled', label: t.startup.filters.enabled, count: counts.enabled },
                      { id: 'disabled', label: t.startup.filters.disabled, count: counts.disabled },
                    ] as const"
                    :key="chip.id"
                    type="button"
                    @click="stateFilter = stateFilter === chip.id ? 'all' : chip.id"
                    class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs border transition-colors"
                    :class="
                      stateFilter === chip.id
                        ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40 font-medium'
                        : 'bg-canvas text-zinc-300 border-border hover:bg-surfaceHover'
                    "
                  >
                    <span>{{ chip.label }}</span>
                    <span class="font-mono text-micro text-zinc-500 tabular-nums">{{ chip.count }}</span>
                  </button>
                </div>
              </div>

              <!-- High RAM Filter -->
              <div class="flex flex-col gap-1.5">
                <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.startup.ramGroup }}</span>
                <button
                  type="button"
                  @click="highRamOnly = !highRamOnly"
                  class="w-full inline-flex items-center justify-between px-2.5 py-1.5 rounded-md text-xs border transition-colors"
                  :class="
                    highRamOnly
                      ? 'bg-amber-500/15 text-amber-300 border-amber-500/40 font-medium'
                      : 'bg-canvas text-zinc-300 border-border hover:bg-surfaceHover'
                  "
                >
                  <span>{{ t.startup.filters.heavyRam }}</span>
                  <span class="font-mono text-micro text-zinc-500 tabular-nums">{{ counts.heavyRam }}</span>
                </button>
              </div>

              <div v-if="activeSecondaryCount > 0" class="pt-2 border-t border-border flex justify-end">
                <button
                  type="button"
                  @click="resetSecondaryFilters"
                  class="text-xs text-zinc-400 hover:text-zinc-100"
                >
                  {{ t.startup.resetFilters }}
                </button>
              </div>
            </div>
          </Transition>
        </div>

        <button
          type="button"
          :disabled="loading"
          @click="loadStartupItems(true)"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ t.startup.refresh }}</span>
        </button>
      </div>
    </div>

    <!-- RAM Breakdown Bar -->
    <div
      v-if="primaryTab !== 'whitelisted' && totalActiveRamBytes > 0"
      class="shrink-0 rounded-lg border border-border bg-surface px-4 py-3 flex flex-col gap-2.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-medium text-zinc-200">{{ t.startup.ramBreakdownLabel }}</span>
        <span class="font-mono tabular-nums text-zinc-400">
          <span class="text-emerald-400 font-semibold">{{ formatBytes(totalActiveRamBytes) }}</span>
          <span class="text-zinc-500 ml-1.5">· {{ counts.running }} {{ t.startup.activeProcessesLabel }}</span>
        </span>
      </div>

      <div class="h-2.5 rounded-full bg-canvas overflow-hidden flex gap-[1.5px]">
        <div
          v-for="seg in breakdownSegments"
          :key="seg.key"
          :style="{ width: `${seg.pct}%` }"
          :title="`${seg.label}: ${formatBytes(seg.bytes)}`"
          @mouseenter="seg.item && inspectStartupItem(seg.item)"
          class="h-full transition-opacity duration-200 first:rounded-l-full last:rounded-r-full"
          :class="seg.colorClass"
        />
      </div>

      <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-micro">
        <div
          v-for="seg in breakdownSegments"
          :key="`${seg.key}-legend`"
          @mouseenter="seg.item && inspectStartupItem(seg.item)"
          class="inline-flex items-center gap-1.5"
        >
          <span class="w-2 h-2 rounded-full shrink-0" :class="seg.colorClass" />
          <span class="text-zinc-300 truncate max-w-[160px]">{{ seg.label }}</span>
          <span
            class="font-mono tabular-nums"
            :class="seg.bytes >= AMBER_RAM_BYTES ? 'text-amber-400 font-semibold' : 'text-zinc-400'"
          >
            {{ formatBytes(seg.bytes) }}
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
      @retry="loadStartupItems(true)"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="loading && items.length === 0"
      aria-busy="true"
      :aria-label="t.startup.loading"
      class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden"
    >
      <div class="relative shrink-0 flex items-center px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500">
        <div class="flex-1 min-w-[180px] pr-3 truncate">{{ t.startup.columns.serviceApp }}</div>
        <div class="hidden lg:block w-[112px] xl:w-[130px] shrink-0 px-2 truncate">{{ t.startup.columns.source }}</div>
        <div class="w-[132px] xl:w-[152px] shrink-0 px-2 truncate">{{ t.startup.columns.status }}</div>
        <div class="w-[96px] xl:w-[116px] shrink-0 px-2 text-right truncate">{{ t.startup.columns.ramImpact }}</div>
        <div class="w-[184px] xl:w-[210px] shrink-0 pl-2 pr-1 text-right truncate">{{ t.startup.columns.actions }}</div>
        <div class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none">
          <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
        </div>
      </div>

      <div class="flex-1 min-h-0 divide-y divide-border overflow-hidden">
        <div
          v-for="idx in 14"
          :key="idx"
          class="flex items-center px-3.5 py-3"
        >
          <div class="flex-1 min-w-[180px] pr-3 flex items-center gap-3">
            <div class="w-8 h-8 rounded-md border border-border sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            <div class="min-w-0 flex-1 flex flex-col gap-1.5">
              <div
                class="h-3.5 rounded sk-skeleton"
                :style="{ width: `${34 + ((idx * 13) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
              />
              <div
                class="h-2.5 rounded sk-skeleton-subtle"
                :style="{ width: `${48 + ((idx * 17) % 32)}%`, '--sk-delay': `${idx * 55}ms` }"
              />
            </div>
          </div>

          <div class="hidden lg:flex w-[112px] xl:w-[130px] shrink-0 px-2">
            <div class="h-5 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
          </div>

          <div class="w-[132px] xl:w-[152px] shrink-0 px-2 flex items-center gap-1.5">
            <div
              class="w-2 h-2 rounded-full shrink-0"
              :class="idx % 2 === 1 ? 'sk-skeleton-accent' : 'sk-skeleton'"
              :style="{ '--sk-delay': `${idx * 55}ms` }"
            />
            <div
              class="h-5 w-20 rounded-full"
              :class="idx % 2 === 1 ? 'sk-skeleton-accent' : 'sk-skeleton-subtle'"
              :style="{ '--sk-delay': `${idx * 55}ms` }"
            />
          </div>

          <div class="w-[96px] xl:w-[116px] shrink-0 px-2 flex justify-end">
            <div class="h-3.5 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 55}ms` }" />
          </div>

          <div class="w-[184px] xl:w-[210px] shrink-0 pl-2 pr-1 flex items-center justify-end gap-1.5">
            <div class="h-7 w-20 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            <div class="h-7 w-7 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
          </div>
        </div>
      </div>
    </div>

    <div
      v-else-if="filteredItems.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center"
    >
      <div class="text-sm font-medium text-zinc-200">
        {{
          isWhitelistedFilteredEmpty
            ? t.startup.whitelistedFilteredTitle
            : primaryTab === 'whitelisted'
              ? t.startup.whitelistedEmptyTitle
              : t.startup.emptyTitle
        }}
      </div>
      <p class="text-xs text-zinc-400 mt-1">
        {{
          isWhitelistedFilteredEmpty
            ? t.startup.whitelistedFilteredHint.replace('{count}', String(whitelistedItems.length))
            : primaryTab === 'whitelisted'
              ? t.startup.whitelistedEmptyHint
              : t.startup.emptyHint
        }}
      </p>
      <div
        v-if="isWhitelistedFilteredEmpty || searchQuery.trim() || activeSecondaryCount > 0"
        class="mt-4 flex justify-center"
      >
        <button
          type="button"
          @click="clearSearchAndSecondaryFilters"
          class="px-3.5 py-1.5 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover transition-colors"
        >
          {{ t.startup.clearFiltersBtn }}
        </button>
      </div>
    </div>

    <!-- Compact Sortable Table -->
    <div v-else class="flex-1 min-h-0 flex flex-col">
      <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface">
        <div class="w-full min-w-0 flex flex-col">
          <!-- Sticky Header -->
          <div class="sticky top-0 z-10 flex items-center px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500">
            <div class="flex-1 min-w-[180px] pr-3 truncate">
              <button
                type="button"
                @click="toggleColumnSort('name')"
                class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'name' ? 'text-zinc-200 font-semibold' : ''"
              >
                <span>{{ t.startup.columns.serviceApp }}</span>
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'name'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
              </button>
            </div>

            <div class="hidden lg:block w-[112px] xl:w-[130px] shrink-0 px-2 truncate">
              <button
                type="button"
                @click="toggleColumnSort('source')"
                class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'source' ? 'text-zinc-200 font-semibold' : ''"
              >
                <span>{{ t.startup.columns.source }}</span>
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'source'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
              </button>
            </div>

            <div class="w-[132px] xl:w-[152px] shrink-0 px-2 truncate">
              <button
                type="button"
                @click="toggleColumnSort('status')"
                class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'status' ? 'text-zinc-200 font-semibold' : ''"
              >
                <span>{{ t.startup.columns.status }}</span>
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'status'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
              </button>
            </div>

            <div class="w-[96px] xl:w-[116px] shrink-0 px-2 text-right truncate">
              <button
                type="button"
                @click="toggleColumnSort('ram')"
                class="inline-flex items-center justify-end gap-1 w-full uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'ram' ? 'text-zinc-200 font-semibold' : ''"
              >
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'ram'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
                <span>{{ t.startup.columns.ramImpact }}</span>
              </button>
            </div>

            <div class="w-[184px] xl:w-[210px] shrink-0 pl-2 pr-1 text-right truncate">
              <button
                type="button"
                @click="toggleColumnSort('actions')"
                class="inline-flex items-center justify-end gap-1 w-full uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                :class="sortBy === 'actions' ? 'text-zinc-200 font-semibold' : ''"
              >
                <component
                  :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                  v-if="sortBy === 'actions'"
                  class="w-3 h-3 text-accent-text shrink-0"
                />
                <span>{{ t.startup.columns.actions }}</span>
              </button>
            </div>
          </div>

          <!-- Table Rows -->
          <div class="divide-y divide-border">
            <article
              v-for="item in filteredItems"
              :key="item.id"
              @mouseenter="inspectStartupItem(item)"
              @click="inspectStartupItem(item)"
              class="sk-virtual-row group px-3.5 py-2.5 bg-surface hover:bg-surfaceHover sk-row-hover transition-[background-color,box-shadow] flex items-center"
            >
              <!-- SERVICE / APP -->
              <div class="flex-1 min-w-[180px] pr-3 flex items-center gap-3 overflow-hidden">
                <div class="w-8 h-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
                  <img
                    v-if="item.iconDataUri"
                    :src="item.iconDataUri"
                    :alt="item.name"
                    loading="lazy"
                    @error="item.iconDataUri = ''"
                    class="w-full h-full object-contain p-0.5"
                  />
                  <component v-else :is="kindIcon(item)" class="w-4 h-4 text-zinc-400" />
                </div>

                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <h3 class="text-row font-medium text-zinc-100 truncate">{{ item.name }}</h3>
                    <span
                      v-if="item.safety === 'protected'"
                      :title="item.safetyReason"
                      class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-red-500/40 bg-red-500/10 text-red-300 shrink-0 cursor-help"
                    >
                      <Lock class="w-2.5 h-2.5" />
                      <span>{{ t.badges.protected }}</span>
                    </span>
                    <span
                      v-else-if="item.safety === 'caution'"
                      :title="item.safetyReason"
                      class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-amber-500/40 bg-amber-500/10 text-amber-300 shrink-0 cursor-help"
                    >
                      <ShieldAlert class="w-2.5 h-2.5" />
                      <span>{{ t.badges.caution }}</span>
                    </span>
                    <span
                      v-else
                      :title="item.safetyReason"
                      class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 shrink-0"
                    >
                      <span>{{ t.badges.safe }}</span>
                    </span>
                  </div>

                  <div
                    class="mt-0.5 flex items-center gap-1.5 min-w-0"
                    :title="item.command || item.location"
                  >
                    <span
                      class="px-1 py-[1px] rounded font-mono text-badge font-semibold tracking-wide leading-tight border shrink-0"
                      :class="
                        shortenStartupPath(item).badge === 'REG'
                          ? 'border-amber-500/30 bg-amber-500/10 text-amber-400'
                          : 'border-border bg-canvas text-zinc-400'
                      "
                    >
                      {{ shortenStartupPath(item).badge }}
                    </span>
                    <span class="text-xs font-mono text-zinc-500 truncate select-text">
                      {{ shortenStartupPath(item).label }}
                    </span>
                  </div>
                </div>
              </div>

              <!-- SOURCE -->
              <div class="hidden lg:block w-[112px] xl:w-[130px] shrink-0 px-2 truncate">
                <span class="font-mono text-micro px-1.5 py-0.5 rounded border border-border bg-canvas text-zinc-300">
                  {{ item.source }}
                </span>
              </div>

              <!-- STATUS -->
              <div class="w-[132px] xl:w-[152px] shrink-0 px-2 flex items-center gap-1.5">
                <span
                  class="inline-flex items-center gap-1 font-mono text-badge px-1.5 py-0.5 rounded-full border shrink-0"
                  :class="
                    item.running
                      ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                      : 'border-border bg-canvas text-zinc-500'
                  "
                >
                  <span
                    class="w-1.5 h-1.5 rounded-full"
                    :class="item.running ? 'bg-emerald-400' : 'bg-zinc-600'"
                  />
                  <span>{{ item.running ? t.badges.running : t.badges.notRunning }}</span>
                </span>
                <span
                  class="text-badge px-1.5 py-0.5 rounded-full border shrink-0"
                  :class="
                    item.enabled
                      ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-400'
                      : 'border-border bg-canvas text-zinc-500'
                  "
                >
                  {{ item.enabled ? t.badges.enabled : t.badges.disabled }}
                </span>
              </div>

              <!-- RAM IMPACT -->
              <div class="w-[96px] xl:w-[116px] shrink-0 px-2 text-right font-mono tabular-nums text-ui truncate">
                <template v-if="item.running && item.memoryBytes > 0">
                  <span :class="item.memoryBytes >= AMBER_RAM_BYTES ? 'text-amber-400 font-semibold' : 'text-zinc-100'">
                    {{ formatBytes(item.memoryBytes) }}
                  </span>
                  <span v-if="item.processCount > 1" class="text-badge text-zinc-500 ml-1">
                    ×{{ item.processCount }}
                  </span>
                </template>
                <span v-else class="text-zinc-500/60">-</span>
              </div>

              <!-- ACTIONS -->
              <div class="w-[184px] xl:w-[210px] shrink-0 pl-2 pr-1 flex items-center justify-end gap-1.5">
                <template v-if="primaryTab === 'whitelisted'">
                  <button
                    type="button"
                    @click.stop="restoreItem(item)"
                    class="inline-flex items-center gap-1 px-2.5 h-7 rounded border border-emerald-500/35 bg-emerald-500/10 text-xs font-medium text-emerald-300 hover:bg-emerald-500/20 transition-colors"
                  >
                    <RotateCcw class="w-3 h-3" />
                    <span>{{ t.startup.restoreBtn }}</span>
                  </button>
                </template>

                <template v-else>
                  <button
                    type="button"
                    :title="t.startup.whitelistTooltip"
                    @click.stop="whitelistItem(item)"
                    class="inline-flex items-center gap-1 px-2 h-7 rounded border border-border bg-canvas text-micro text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover opacity-65 group-hover:opacity-100 focus-within:opacity-100 transition-[opacity,background-color,color]"
                  >
                    <EyeOff class="w-3 h-3" />
                    <span>{{ t.startup.whitelistBtn }}</span>
                  </button>

                  <div
                    v-if="item.safety === 'protected'"
                    :title="item.safetyReason"
                    class="inline-flex items-center gap-1 px-2 h-7 rounded border border-border bg-canvas text-micro font-mono text-zinc-500 shrink-0"
                  >
                    <Lock class="w-3 h-3 text-red-400" />
                    <span>{{ t.startup.protectedLocked }}</span>
                  </div>

                  <template v-else>
                    <button
                      v-if="item.running"
                      type="button"
                      :disabled="stoppingId === item.id"
                      @click.stop="requestStop(item)"
                      class="inline-flex items-center gap-1 px-2 h-7 rounded border border-red-500/40 bg-red-500/10 text-micro text-red-300 hover:bg-red-500/20 disabled:opacity-40"
                    >
                      <Loader2 v-if="stoppingId === item.id" class="w-3 h-3 animate-spin" />
                      <Square v-else class="w-3 h-3" />
                      <span>{{ t.startup.stopProcess }}</span>
                    </button>

                    <button
                      type="button"
                      role="switch"
                      :aria-checked="item.enabled"
                      :disabled="togglingId === item.id || stoppingId === item.id"
                      @click.stop="requestToggle(item)"
                      class="relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border transition-colors disabled:opacity-50"
                      :class="
                        item.enabled
                          ? 'bg-emerald-500 border-emerald-400'
                          : 'bg-canvas border-border'
                      "
                    >
                      <span
                        class="inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform"
                        :class="item.enabled ? 'translate-x-4' : 'translate-x-0.5'"
                      />
                    </button>
                  </template>
                </template>
              </div>
            </article>
          </div>
        </div>
      </div>
    </div>
    </div>

    <!-- Bottom-Right Undo Toast -->
    <div
      v-if="undoToastItem"
      class="fixed bottom-12 right-5 z-40 rounded-lg border border-border bg-surface shadow-2xl px-3.5 py-2.5 flex items-center gap-3 text-xs"
    >
      <EyeOff class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="text-zinc-200 max-w-[240px] truncate">
        {{ t.startup.undoToastPrefix }}: <strong class="text-zinc-100">{{ undoToastItem.name }}</strong>
      </span>
      <button
        type="button"
        @click="undoWhitelist"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-emerald-500/40 bg-emerald-500/15 text-emerald-300 font-semibold hover:bg-emerald-500/25 shrink-0 transition-colors"
      >
        <RotateCcw class="w-3 h-3" />
        <span>{{ t.startup.undoBtn }}</span>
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

    <!-- Confirmation Modal for Caution / Driver items -->
    <ConfirmModal
      :open="Boolean(pendingCaution)"
      :title="t.startup.cautionTitle"
      :body="t.startup.cautionBody"
      :cancel-label="t.startup.cautionCancel"
      :confirm-label="t.startup.cautionProceed"
      tone="warning"
      icon="shield"
      @cancel="pendingCaution = null"
      @confirm="confirmCautionAction"
    >
      <div v-if="pendingCaution" class="rounded-md border border-border bg-canvas p-3">
        <div class="text-xs font-semibold text-zinc-100">{{ pendingCaution.item.name }}</div>
        <div class="text-micro text-amber-300 mt-1">{{ pendingCaution.item.safetyReason }}</div>
      </div>
    </ConfirmModal>
  </div>
</template>
