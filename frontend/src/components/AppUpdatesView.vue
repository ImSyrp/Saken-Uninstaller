<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowDown,
  ArrowDownAZ,
  ArrowDownUp,
  ArrowRight,
  ArrowUp,
  ArrowUpCircle,
  CheckCircle2,
  Download,
  ExternalLink,
  Hash,
  LayoutGrid,
  List,
  Loader2,
  Package,
  PackageCheck,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Square,
  Table2,
  X,
} from 'lucide-vue-next'
import {
  CancelAppUpgrade,
  CheckAppUpdates,
  CheckRunningUpdates,
  CloseAppForUpdate,
  ExportAppsList,
  GetCachedAppUpdates,
  OpenExternalURL,
  UpgradeApp,
} from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { system } from '../../wailsjs/go/models'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { useViewMode } from '../composables/useViewMode'
import { getMessages, type Locale } from '../i18n'
import type { InspectorInfo } from './InspectorBar.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

type UpdateFilter = 'all' | 'winget' | 'msstore' | 'updated'
type UpdateSort = 'name' | 'source' | 'id'
type SortDir = 'asc' | 'desc'
type QueueStage = 'queued' | 'preparing' | 'stopping' | 'downloading' | 'verifying' | 'installing' | 'done' | 'failed' | 'cancelled'

interface UpdateQueueEntry {
  item: system.AppUpdateItem
  status: 'queued' | 'updating' | 'done' | 'failed' | 'cancelled'
  stage: QueueStage
  percent: number
  detail: string
  error: string
  cancelling?: boolean
  closeBeforeUpgrade?: boolean
}

const WINGET_HELP_URL = 'https://aka.ms/getwinget'

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
}>()

const emit = defineEmits<{
  updatesCount: [count: number]
  busyChange: [active: boolean]
  exported: [summary: string]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const showLabels = computed(() => props.settings.showButtonLabels !== false)

const loading = ref(false)
const wingetAvailable = ref(true)
const wingetVersion = ref('')
const items = ref<system.AppUpdateItem[]>([])
const query = ref('')
const filterPill = ref<UpdateFilter>('all')
const sortBy = ref<UpdateSort>('name')
const sortDir = ref<SortDir>('asc')
const { viewMode } = useViewMode(() => props.settings.defaultViewMode)
const filtersOpen = ref(false)
const filtersMenuRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)
const rangeSelection = useRangeSelection()

useSearchShortcut(searchInputRef)

watch([filterPill, query, sortBy, sortDir], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => selectedIds.value.size > 0 && !filtersOpen.value,
  clearSelection
)

const selectedIds = ref<Set<string>>(new Set())
const updatedIds = ref<Set<string>>(new Set())
const queueEntries = ref<UpdateQueueEntry[]>([])
const queueProcessing = ref(false)
const checkingRunning = ref(false)
const forceCancelTarget = ref<UpdateQueueEntry | null>(null)
const pendingRunningConfirm = ref<{ allTargets: system.AppUpdateItem[]; runningApps: system.AppUpdateItem[] } | null>(null)
const exporting = ref(false)
const exportResult = ref<system.WingetExportResult | null>(null)
const errorMsg = ref('')
let stopProgressListener: (() => void) | null = null

const hasActiveSecondaryFilters = computed(
  () => sortBy.value !== 'name' || sortDir.value !== 'asc'
)

function toggleColumnSort(col: UpdateSort) {
  if (sortBy.value === col) {
    sortDir.value = sortDir.value === 'asc' ? 'desc' : 'asc'
    return
  }
  sortBy.value = col
  sortDir.value = 'asc'
}

function handleDocClickFilters(event: MouseEvent) {
  if (!filtersOpen.value || !filtersMenuRef.value) return
  const target = event.target as HTMLElement | null
  if (target?.closest('[data-saken-select-menu]')) return
  if (!filtersMenuRef.value.contains(event.target as Node)) {
    filtersOpen.value = false
  }
}

const updateSortOptions = computed<SakenSelectOption<UpdateSort>[]>(() => [
  { value: 'name', label: t.value.updates.sort.name, icon: ArrowDownAZ },
  { value: 'source', label: t.value.updates.sort.source, icon: Package },
  { value: 'id', label: t.value.updates.sort.id, icon: Hash },
])

const activeQueueIds = computed(() => {
  const ids = new Set<string>()
  for (const entry of queueEntries.value) {
    if (entry.status === 'queued' || entry.status === 'updating') {
      ids.add(entry.item.id)
    }
  }
  return ids
})

const visibleInQueueIds = computed(() => {
  const ids = new Set<string>()
  for (const entry of queueEntries.value) {
    ids.add(entry.item.id)
  }
  return ids
})

const updatingEntry = computed(() => queueEntries.value.find((e) => e.status === 'updating') || null)
const queuedCount = computed(() => queueEntries.value.filter((e) => e.status === 'queued').length)
const doneQueueCount = computed(() => queueEntries.value.filter((e) => e.status === 'done').length)
const failedQueueCount = computed(() => queueEntries.value.filter((e) => e.status === 'failed').length)
const cancelledQueueCount = computed(() => queueEntries.value.filter((e) => e.status === 'cancelled').length)
const finishedQueueCount = computed(() => doneQueueCount.value + failedQueueCount.value + cancelledQueueCount.value)
const hasActiveWork = computed(() => queueProcessing.value || activeQueueIds.value.size > 0)

watch(hasActiveWork, (active) => emit('busyChange', active))

const pendingItems = computed(() =>
  items.value.filter((item) => !updatedIds.value.has(item.id))
)

const availablePendingItems = computed(() =>
  items.value.filter((item) => !updatedIds.value.has(item.id) && !visibleInQueueIds.value.has(item.id))
)

const counts = computed(() => {
  let winget = 0
  let msstore = 0
  for (const item of availablePendingItems.value) {
    if (item.source.toLowerCase() === 'msstore') msstore++
    else winget++
  }
  return {
    all: availablePendingItems.value.length,
    winget,
    msstore,
    updated: updatedIds.value.size,
  }
})

const filteredItems = computed(() => {
  const q = query.value.trim().toLowerCase()
  const baseList =
    filterPill.value === 'updated'
      ? items.value.filter((item) => updatedIds.value.has(item.id))
      : availablePendingItems.value

  const list = baseList.filter((item) => {
    const isStore = item.source.toLowerCase() === 'msstore'
    if (filterPill.value === 'winget' && isStore) return false
    if (filterPill.value === 'msstore' && !isStore) return false
    if (!q) return true
    return (
      item.name.toLowerCase().includes(q) ||
      item.id.toLowerCase().includes(q) ||
      item.source.toLowerCase().includes(q)
    )
  })

  const dir = sortDir.value === 'asc' ? 1 : -1

  return [...list].sort((a, b) => {
    if (sortBy.value === 'source') {
      const cmp = a.source.toLowerCase().localeCompare(b.source.toLowerCase())
      if (cmp !== 0) return cmp * dir
      return a.name.toLowerCase().localeCompare(b.name.toLowerCase())
    }
    if (sortBy.value === 'id') {
      return a.id.toLowerCase().localeCompare(b.id.toLowerCase()) * dir
    }
    return a.name.toLowerCase().localeCompare(b.name.toLowerCase()) * dir
  })
})

const selectableFiltered = computed(() =>
  filterPill.value === 'updated'
    ? []
    : filteredItems.value.filter((item) => !updatedIds.value.has(item.id) && !activeQueueIds.value.has(item.id))
)

const allFilteredSelected = computed(
  () =>
    selectableFiltered.value.length > 0 &&
    selectableFiltered.value.every((item) => selectedIds.value.has(item.id))
)

const someFilteredSelected = computed(
  () =>
    !allFilteredSelected.value &&
    selectableFiltered.value.some((item) => selectedIds.value.has(item.id))
)

const selectedPendingItems = computed(() =>
  selectableFiltered.value.filter((item) => selectedIds.value.has(item.id))
)

const selectedPendingCount = computed(() => selectedPendingItems.value.length)

function itemInitial(name: string): string {
  const clean = (name || '?').trim()
  return clean ? clean[0].toUpperCase() : '?'
}

const refreshing = ref(false)

async function checkUpdates(background = false) {
  if (loading.value || refreshing.value || hasActiveWork.value) return
  if (background && items.value.length > 0) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  errorMsg.value = ''
  try {
    const res = await CheckAppUpdates()
    wingetAvailable.value = Boolean(res?.wingetAvailable)
    wingetVersion.value = res?.wingetVersion || ''
    items.value = res?.items || []
    if (background) {
      const validIds = new Set(items.value.map((i) => i.id))
      selectedIds.value = new Set(Array.from(selectedIds.value).filter((id) => validIds.has(id)))
    } else {
      selectedIds.value = new Set()
      updatedIds.value = new Set()
      queueEntries.value = []
    }
    emit('updatesCount', items.value.length)
  } catch (err) {
    if (!background || items.value.length === 0) {
      errorMsg.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

function toggleSelect(id: string, shiftKey = false) {
  const orderedIds = filteredItems.value.map((i) => i.id)
  selectedIds.value = rangeSelection.toggle(
    selectedIds.value,
    orderedIds,
    id,
    shiftKey,
    (targetId) => !updatedIds.value.has(targetId) && !activeQueueIds.value.has(targetId)
  )
}

function toggleSelectAllVisible() {
  if (allFilteredSelected.value) {
    clearSelection()
    return
  }
  selectedIds.value = new Set(selectableFiltered.value.map((i) => i.id))
  rangeSelection.resetAnchor()
}

function clearSelection() {
  selectedIds.value = new Set()
  rangeSelection.resetAnchor()
}

function inspectItem(item: system.AppUpdateItem) {
  emit('inspect', {
    title: item.name,
    badge: item.source.toUpperCase(),
    tone: updatedIds.value.has(item.id) ? 'safe' : 'neutral',
    summary: `${item.id} · ${item.installedVersion} → ${item.availableVersion}`,
    impact: t.value.inspector.tabs.updates.impact,
    detail: `winget upgrade --id ${item.id} --exact --silent`,
  })
}

function stageLabel(entry: UpdateQueueEntry): string {
  if (entry.status === 'queued') return t.value.updates.queuedBadge
  const stages = t.value.updates.stages
  if (entry.stage === 'stopping') return stages.stopping
  if (entry.stage === 'downloading') return stages.downloading
  if (entry.stage === 'verifying') return stages.verifying
  if (entry.stage === 'installing') return stages.installing
  if (entry.stage === 'done') return stages.done
  if (entry.stage === 'failed') return stages.failed
  if (entry.stage === 'cancelled') return stages.cancelled
  return stages.preparing
}

async function requestEnqueue(targets: system.AppUpdateItem[]) {
  const validTargets = targets.filter(
    (item) => !updatedIds.value.has(item.id) && !activeQueueIds.value.has(item.id)
  )
  if (validTargets.length === 0 || checkingRunning.value) return

  checkingRunning.value = true
  try {
    const runningApps = (await CheckRunningUpdates(validTargets)) || []
    const runningById = new Map(runningApps.map((r) => [r.id, r]))
    for (const item of items.value) {
      const match = runningById.get(item.id)
      if (match) {
        item.running = true
        item.runningExe = match.runningExe
      } else if (validTargets.some((v) => v.id === item.id)) {
        item.running = false
      }
    }
    if (runningApps.length > 0) {
      pendingRunningConfirm.value = { allTargets: validTargets, runningApps }
      return
    }
    enqueueItems(validTargets, false)
  } catch {
    enqueueItems(validTargets, false)
  } finally {
    checkingRunning.value = false
  }
}

function confirmCloseAndEnqueue() {
  const pending = pendingRunningConfirm.value
  pendingRunningConfirm.value = null
  if (!pending) return
  const runningById = new Map(pending.runningApps.map((r) => [r.id, r]))
  const updatedTargets = pending.allTargets.map((item) => {
    const match = runningById.get(item.id)
    if (match) {
      item.running = true
      item.runningExe = match.runningExe
    }
    return item
  })
  enqueueItems(updatedTargets, new Set(runningById.keys()))
}

function enqueueItems(targets: system.AppUpdateItem[], closeTargetIds: Set<string> | boolean = false) {
  if (targets.length === 0) return
  errorMsg.value = ''

  const nextSel = new Set(selectedIds.value)
  const freshEntries: UpdateQueueEntry[] = []
  const replacedIds = new Set<string>()

  for (const item of targets) {
    nextSel.delete(item.id)
    if (updatedIds.value.has(item.id) || activeQueueIds.value.has(item.id)) continue
    replacedIds.add(item.id)
    const shouldClose =
      typeof closeTargetIds === 'boolean' ? closeTargetIds : closeTargetIds.has(item.id)
    freshEntries.push({
      item,
      status: 'queued',
      stage: 'queued',
      percent: 0,
      detail: '',
      error: '',
      cancelling: false,
      closeBeforeUpgrade: shouldClose,
    })
  }

  selectedIds.value = nextSel
  if (freshEntries.length === 0) return

  queueEntries.value = [
    ...queueEntries.value.filter((entry) => !replacedIds.has(entry.item.id)),
    ...freshEntries,
  ]
  void drainQueue()
}

function enqueueSelected() {
  void requestEnqueue([...selectedPendingItems.value])
}

function removeFromQueue(id: string) {
  queueEntries.value = queueEntries.value.filter(
    (entry) => !(entry.item.id === id && entry.status !== 'updating')
  )
}

function retryQueueItem(id: string) {
  const entry = queueEntries.value.find(
    (e) => e.item.id === id && (e.status === 'failed' || e.status === 'cancelled')
  )
  if (!entry) return
  void requestEnqueue([entry.item])
}

function clearCompletedQueue() {
  queueEntries.value = queueEntries.value.filter(
    (entry) => entry.status === 'queued' || entry.status === 'updating'
  )
}

function requestCancelUpdating(entry: UpdateQueueEntry) {
  if (entry.status !== 'updating' || entry.cancelling) return
  if (entry.stage === 'installing') {
    forceCancelTarget.value = entry
    return
  }
  void confirmCancelUpdating(entry)
}

async function confirmCancelUpdating(entry: UpdateQueueEntry) {
  forceCancelTarget.value = null
  if (entry.status !== 'updating' || entry.cancelling) return
  entry.cancelling = true
  // Wait for CloseAppForUpdate to finish if upgrade has not spawned winget yet; drainQueue aborts before UpgradeApp.
  if (entry.stage === 'stopping') {
    return
  }
  try {
    await CancelAppUpgrade(entry.item.id)
  } catch (err) {
    console.error('Failed to cancel upgrade:', err)
  }
}

function cancelAllPendingQueue() {
  queueEntries.value = queueEntries.value.filter((entry) => entry.status !== 'queued')
  const running = updatingEntry.value
  if (running) {
    requestCancelUpdating(running)
  }
}

async function drainQueue() {
  if (queueProcessing.value) return
  queueProcessing.value = true

  try {
    while (true) {
      const nextEntry = queueEntries.value.find((entry) => entry.status === 'queued')
      if (!nextEntry) break

      nextEntry.status = 'updating'
      nextEntry.stage = 'preparing'
      nextEntry.percent = -1
      nextEntry.detail = ''
      nextEntry.error = ''
      nextEntry.cancelling = false

      try {
        if (nextEntry.closeBeforeUpgrade) {
          nextEntry.stage = 'stopping'
          nextEntry.percent = -1
          await CloseAppForUpdate(nextEntry.item)
          if (nextEntry.cancelling) {
            throw new Error('upgrade cancelled by user')
          }
          nextEntry.item.running = false
          nextEntry.stage = 'preparing'
        }
        await UpgradeApp(nextEntry.item.id)
        nextEntry.status = 'done'
        nextEntry.stage = 'done'
        nextEntry.percent = 100
        nextEntry.cancelling = false
        nextEntry.detail = `${nextEntry.item.installedVersion} → ${nextEntry.item.availableVersion}`

        const nextUpdated = new Set(updatedIds.value)
        nextUpdated.add(nextEntry.item.id)
        updatedIds.value = nextUpdated

        const nextSel = new Set(selectedIds.value)
        nextSel.delete(nextEntry.item.id)
        selectedIds.value = nextSel

        emit('updatesCount', pendingItems.value.length)
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err)
        const wasCancelled =
          Boolean(nextEntry.cancelling) || msg.toLowerCase().includes('cancelled by user')
        nextEntry.cancelling = false
        if (wasCancelled) {
          nextEntry.status = 'cancelled'
          nextEntry.stage = 'cancelled'
          nextEntry.percent = 0
          nextEntry.detail = ''
          nextEntry.error = ''
        } else {
          nextEntry.status = 'failed'
          nextEntry.stage = 'failed'
          nextEntry.percent = 0
          nextEntry.error = msg
          errorMsg.value = `${nextEntry.item.name}: ${msg}`
        }
      }
    }
  } finally {
    queueProcessing.value = false
  }
}

async function handleExportPC() {
  if (exporting.value) return
  errorMsg.value = ''
  exporting.value = true
  try {
    const res = await ExportAppsList()
    if (res?.path) {
      exportResult.value = res
      emit('exported', `${t.value.updates.exportSuccess} ${res.path} (${res.packageCount} ${t.value.updates.exportPackages})`)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    exporting.value = false
  }
}

async function openWingetDocs() {
  try {
    await OpenExternalURL(WINGET_HELP_URL)
  } catch (err) {
    console.error('Failed to open winget URL:', err)
  }
}

onMounted(() => {
  document.addEventListener('click', handleDocClickFilters)
  stopProgressListener = EventsOn('saken:winget-progress', (raw: {
    id?: string
    stage?: string
    percent?: number
    detail?: string
  } | null) => {
    if (!raw?.id) return
    const target = queueEntries.value.find(
      (entry) => entry.item.id === raw.id && entry.status === 'updating'
    )
    if (!target) return
    if (
      raw.stage === 'preparing' ||
      raw.stage === 'downloading' ||
      raw.stage === 'verifying' ||
      raw.stage === 'installing' ||
      raw.stage === 'done' ||
      raw.stage === 'failed' ||
      raw.stage === 'cancelled'
    ) {
      target.stage = raw.stage
    }
    if (typeof raw.percent === 'number') {
      target.percent = raw.percent
    }
    if (typeof raw.detail === 'string' && raw.detail.trim()) {
      target.detail = raw.detail.trim()
    }
  })
  void (async () => {
    try {
      const cached = await GetCachedAppUpdates()
      if (cached?.wingetAvailable) {
        wingetAvailable.value = true
        wingetVersion.value = cached.wingetVersion || ''
        items.value = cached.items || []
        emit('updatesCount', items.value.length)
        void checkUpdates(true)
        return
      }
    } catch {
      // Ignore cache read issues and fall back to live scan.
    }
    void checkUpdates(false)
  })()
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleDocClickFilters)
  stopProgressListener?.()
})
</script>

<template>
  <section ref="rootRef" class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.updates.title"
      :count="pendingItems.length"
      :subtitle="t.updates.subtitle"
      :meta="wingetAvailable && wingetVersion ? `winget ${wingetVersion}` : ''"
    >
      <template #actions>
        <div v-if="selectedPendingCount > 0" class="flex items-center gap-1.5">
          <button
            type="button"
            :disabled="loading"
            @click="enqueueSelected"
            class="inline-flex items-center gap-1.5 px-3.5 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
          >
            <Plus v-if="hasActiveWork" class="w-3.5 h-3.5" />
            <ArrowUpCircle v-else class="w-3.5 h-3.5" />
            <span class="tabular-nums">
              {{ hasActiveWork ? `${t.updates.addToQueue} (+${selectedPendingCount})` : `${t.updates.updateSelected} (${selectedPendingCount})` }}
            </span>
          </button>
          <button
            type="button"
            @click="clearSelection"
            class="px-2.5 h-9 rounded-md text-xs text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
          >
            {{ t.updates.clear }}
          </button>
        </div>

        <div
          v-if="wingetAvailable"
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

        <button
          type="button"
          :disabled="!wingetAvailable || exporting"
          @click="handleExportPC"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
        >
          <Download class="w-3.5 h-3.5 text-emerald-400" />
          <span>{{ exporting ? t.updates.exporting : t.updates.exportBtn }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <!-- Saved JSON Export Summary -->
    <div
      v-if="exportResult?.path"
      class="shrink-0 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 flex flex-col gap-1.5 text-xs"
    >
      <div class="flex items-center justify-between gap-2 text-emerald-300 font-medium">
        <div class="flex items-center gap-2 min-w-0">
          <PackageCheck class="w-4 h-4 shrink-0" />
          <span class="truncate">{{ t.updates.exportSuccess }} {{ exportResult.path }} ({{ exportResult.packageCount }} {{ t.updates.exportPackages }})</span>
        </div>
        <button
          type="button"
          :aria-label="t.app.windowControls.dismiss"
          @click="exportResult = null"
          class="text-accent-text hover:text-ink-primary p-1 rounded hover:bg-accent/15 transition-colors shrink-0"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>
      <div class="text-micro text-zinc-300">
        {{ t.updates.restoreCmdLabel }}
        <code class="ml-1 px-1.5 py-0.5 rounded bg-canvas border border-border font-mono text-emerald-300 select-all">
          winget import -i "{{ exportResult.path }}" --accept-package-agreements --accept-source-agreements
        </code>
      </div>
    </div>

    <!-- Error Notice -->
    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="checkUpdates(false)"
      @dismiss="errorMsg = ''"
    />

    <!-- Winget Missing Fallback -->
    <div
      v-if="!loading && !wingetAvailable"
      class="rounded-md border border-amber-500/30 bg-amber-500/10 p-6 flex flex-col items-start gap-3"
    >
      <h3 class="text-sm font-semibold text-amber-200">{{ t.updates.missingTitle }}</h3>
      <p class="text-xs text-zinc-300 leading-relaxed max-w-2xl">{{ t.updates.missingHint }}</p>
      <button
        type="button"
        @click="openWingetDocs"
        class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-amber-500/40 bg-canvas text-xs font-medium text-amber-200 hover:bg-surfaceHover"
      >
        <ExternalLink class="w-3.5 h-3.5" />
        <span>{{ t.updates.installWingetBtn }}</span>
      </button>
    </div>

    <template v-else>
      <!-- Single-Row Toolbar: Search (Ctrl+K) + Filter Pills + Filters + Check Updates -->
      <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
        <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
          <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            ref="searchInputRef"
            v-model="query"
            type="text"
            :placeholder="t.updates.searchPlaceholder"
            @keydown.escape="query ? (query = '') : searchInputRef?.blur()"
            class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
          />
          <button
            v-if="query"
            type="button"
            @click="query = ''; searchInputRef?.focus()"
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
            :model-value="filterPill"
            :options="[
              { id: 'all', label: t.updates.filters.all, count: counts.all },
              { id: 'winget', label: t.updates.filters.winget, count: counts.winget },
              { id: 'msstore', label: t.updates.filters.msstore, count: counts.msstore },
              { id: 'updated', label: t.updates.filters.updated, count: counts.updated },
            ]"
            :aria-label="t.updates.title"
            @update:model-value="filterPill = $event as UpdateFilter"
          />

          <div ref="filtersMenuRef" class="relative">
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

                <div class="flex flex-col gap-1">
                  <span class="text-micro text-zinc-500">{{ t.updates.sort.label }}</span>
                  <div class="flex items-center gap-1.5">
                    <SakenSelect
                      v-model="sortBy"
                      :options="updateSortOptions"
                      size="sm"
                      surface="canvas"
                      :aria-label="t.updates.sort.label"
                      @change="sortDir = 'asc'"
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
            :disabled="loading || refreshing || hasActiveWork"
            @click="checkUpdates(false)"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
          >
            <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading || refreshing }" />
            <span>{{ t.updates.checkUpdates }}</span>
          </button>
        </div>
      </div>

      <!-- Loading Skeleton (ViewMode-Aware) -->
      <div
        v-if="loading"
        aria-busy="true"
        :aria-label="t.updates.checking"
        class="flex-1 min-h-0 flex flex-col gap-3"
      >
        <div
          v-if="viewMode === 'details'"
          class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden"
        >
          <div class="relative shrink-0 grid grid-cols-[minmax(0,2fr)_120px_130px_90px_130px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
            <div class="flex items-center gap-3 min-w-0">
              <SakenCheckbox size="sm" :disabled="true" :checked="false" />
              <span class="truncate">{{ t.updates.columns.app }}</span>
            </div>
            <div class="truncate">{{ t.updates.columns.installed }}</div>
            <div class="truncate">{{ t.updates.columns.available }}</div>
            <div class="truncate">{{ t.updates.columns.source }}</div>
            <div class="text-right pr-1 truncate">{{ t.updates.columns.actions }}</div>
            <div class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none">
              <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
            </div>
          </div>

          <div class="flex-1 min-h-0 divide-y divide-border overflow-hidden">
            <div
              v-for="idx in 14"
              :key="idx"
              class="grid grid-cols-[minmax(0,2fr)_120px_130px_90px_130px] gap-2 px-3.5 py-3 items-center"
            >
              <div class="flex items-center gap-3 min-w-0 pr-2">
                <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="w-8 h-8 rounded-md border border-border sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="min-w-0 flex-1 flex flex-col gap-1.5">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${38 + ((idx * 13) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                  <div
                    class="h-2.5 rounded sk-skeleton-subtle"
                    :style="{ width: `${46 + ((idx * 11) % 28)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                </div>
              </div>
              <div class="h-3 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              <div class="flex items-center gap-1.5">
                <div class="w-3 h-3 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-3.5 w-16 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
              <div class="h-5 w-14 rounded-full sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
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
                <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 50}ms` }" />
                <div class="w-7 h-7 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 50}ms` }" />
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${26 + ((idx * 11) % 24)}%`, '--sk-delay': `${idx * 50}ms` }"
                />
                <div
                  class="h-3 rounded sk-skeleton-subtle hidden md:block"
                  :style="{ width: `${18 + ((idx * 7) % 16)}%`, '--sk-delay': `${idx * 50}ms` }"
                />
              </div>
              <div class="flex items-center gap-3 shrink-0">
                <div class="hidden sm:flex items-center gap-1.5">
                  <div class="h-3 w-12 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
                  <div class="h-3 w-12 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 50}ms` }" />
                </div>
                <div class="h-7 w-7 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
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
                  <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                  <div class="h-4 w-12 rounded-full sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                </div>
                <div class="w-11 h-11 rounded-lg border border-border sk-skeleton mb-3" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div
                  class="h-3.5 rounded sk-skeleton mb-1.5"
                  :style="{ width: `${56 + ((idx * 9) % 28)}%`, '--sk-delay': `${idx * 55}ms` }"
                />
                <div class="h-3 w-24 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
              <div class="pt-2 border-t border-border flex items-center justify-between gap-2">
                <div class="h-3 w-12 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-7 w-16 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
            </div>
          </div>
        </template>
      </div>

      <template v-else>
        <!-- TOP TABLE: Active Updating & Queue (only shown when queue has items) -->
        <section
          v-if="queueEntries.length > 0"
          class="shrink-0 rounded-lg border border-emerald-500/30 bg-surface overflow-hidden"
        >
          <div class="px-3.5 py-2 border-b border-border bg-canvas flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <Loader2 v-if="updatingEntry" class="w-3.5 h-3.5 text-emerald-400 animate-spin shrink-0" />
              <CheckCircle2 v-else-if="failedQueueCount === 0 && cancelledQueueCount === 0" class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
              <AlertTriangle v-else class="w-3.5 h-3.5 text-amber-400 shrink-0" />
              <span class="text-xs font-semibold text-zinc-100">{{ t.updates.queueTitle }}</span>
              <span class="font-mono text-micro tabular-nums text-zinc-400">
                <template v-if="updatingEntry">1 {{ t.updates.queueStats.updating }}</template>
                <template v-if="queuedCount > 0">{{ updatingEntry ? ' · ' : '' }}{{ queuedCount }} {{ t.updates.queueStats.queued }}</template>
                <template v-if="doneQueueCount > 0">{{ updatingEntry || queuedCount > 0 ? ' · ' : '' }}{{ doneQueueCount }} {{ t.updates.queueStats.done }}</template>
                <template v-if="failedQueueCount > 0">{{ updatingEntry || queuedCount > 0 || doneQueueCount > 0 ? ' · ' : '' }}<span class="text-red-400">{{ failedQueueCount }} {{ t.updates.queueStats.failed }}</span></template>
                <template v-if="cancelledQueueCount > 0">{{ updatingEntry || queuedCount > 0 || doneQueueCount > 0 || failedQueueCount > 0 ? ' · ' : '' }}<span class="text-amber-400">{{ cancelledQueueCount }} {{ t.updates.cancelledBadge }}</span></template>
              </span>
            </div>

            <div class="flex items-center gap-2">
              <button
                v-if="hasActiveWork && queuedCount > 0"
                type="button"
                @click="cancelAllPendingQueue"
                class="px-2.5 h-7 rounded-md border border-red-500/35 bg-red-500/10 text-micro font-medium text-red-300 hover:bg-red-500/20 transition-colors"
              >
                {{ t.updates.cancelAllBtn }}
              </button>
              <button
                v-if="finishedQueueCount > 0"
                type="button"
                @click="clearCompletedQueue"
                class="px-2.5 h-7 rounded-md border border-border bg-surface text-micro font-medium text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 transition-colors"
              >
                {{ t.updates.clearCompleted }}
              </button>
            </div>
          </div>

          <div class="sk-table-scroll max-h-[210px] overflow-y-auto divide-y divide-border">
            <div
              v-for="entry in queueEntries"
              :key="`q-${entry.item.id}`"
              @mouseenter="inspectItem(entry.item)"
              class="px-3.5 py-2.5 flex items-center justify-between gap-3 transition-colors"
              :class="entry.status === 'updating' ? 'bg-emerald-500/[0.04]' : 'hover:bg-surfaceHover'"
            >
              <div class="flex items-center gap-3 min-w-0 flex-1">
                <div class="w-7 h-7 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
                  <img
                    v-if="entry.item.iconDataUri"
                    :src="entry.item.iconDataUri"
                    :alt="entry.item.name"
                    loading="lazy"
                    @error="entry.item.iconDataUri = ''"
                    class="w-full h-full object-contain p-0.5"
                  />
                  <span v-else class="font-mono text-micro font-semibold text-zinc-400">{{ itemInitial(entry.item.name) }}</span>
                </div>

                <div class="min-w-0 flex-1 flex flex-col gap-1">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="text-ui font-medium text-zinc-100 truncate">{{ entry.item.name }}</span>
                      <span class="font-mono tabular-nums text-micro text-zinc-400 shrink-0">
                        {{ entry.item.installedVersion }} → <span class="text-emerald-400">{{ entry.item.availableVersion }}</span>
                      </span>
                    </div>

                    <div class="flex items-center gap-2 font-mono text-micro tabular-nums shrink-0">
                      <span
                        :class="
                          entry.status === 'failed'
                            ? 'text-red-400'
                            : entry.status === 'cancelled'
                              ? 'text-amber-400'
                              : entry.status === 'done'
                                ? 'text-emerald-400'
                                : entry.status === 'updating'
                                  ? 'text-emerald-300'
                                  : 'text-zinc-400'
                        "
                      >
                        {{ entry.cancelling ? t.updates.cancellingBtn : stageLabel(entry) }}
                      </span>
                      <span v-if="entry.status === 'updating' && entry.detail" class="text-zinc-400">
                        · {{ entry.detail }}
                      </span>
                      <span v-if="entry.status === 'updating' && entry.percent >= 0" class="text-emerald-400 font-semibold">
                        {{ entry.percent }}%
                      </span>
                    </div>
                  </div>

                  <div class="w-full h-1.5 rounded-full bg-canvas border border-border/70 overflow-hidden relative">
                    <div
                      v-if="entry.status === 'done'"
                      class="h-full bg-emerald-500 transition-[width] duration-200"
                      style="width: 100%"
                    />
                    <div
                      v-else-if="entry.status === 'failed'"
                      class="h-full bg-red-500/80"
                      style="width: 100%"
                    />
                    <div
                      v-else-if="entry.status === 'cancelled'"
                      class="h-full bg-amber-500/60"
                      style="width: 100%"
                    />
                    <div
                      v-else-if="entry.status === 'updating' && entry.percent >= 0"
                      class="h-full bg-emerald-500 transition-[width] duration-150"
                      :style="{ width: `${Math.max(4, entry.percent)}%` }"
                    />
                    <div
                      v-else-if="entry.status === 'updating'"
                      class="sk-indeterminate-bar h-full w-2/5 rounded-full bg-emerald-400/90"
                    />
                  </div>
                </div>
              </div>

              <div class="flex items-center gap-1.5 shrink-0">
                <button
                  v-if="entry.status === 'updating'"
                  type="button"
                  :disabled="Boolean(entry.cancelling)"
                  @click="requestCancelUpdating(entry)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-red-500/35 bg-red-500/10 text-micro font-medium text-red-300 hover:bg-red-500/20 disabled:opacity-50"
                >
                  <Loader2 v-if="entry.cancelling" class="w-3 h-3 animate-spin" />
                  <Square v-else class="w-3 h-3" />
                  <span>{{ entry.cancelling ? t.updates.cancellingBtn : t.updates.cancelBtn }}</span>
                </button>
                <button
                  v-if="entry.status === 'failed' || entry.status === 'cancelled'"
                  type="button"
                  @click="retryQueueItem(entry.item.id)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-amber-500/40 bg-amber-500/10 text-micro font-medium text-amber-300 hover:bg-amber-500/20"
                >
                  <RotateCcw class="w-3 h-3" />
                  <span>{{ t.updates.retryBtn }}</span>
                </button>
                <button
                  v-if="entry.status !== 'updating'"
                  type="button"
                  @click="removeFromQueue(entry.item.id)"
                  :title="t.updates.removeFromQueue"
                  class="p-1.5 rounded-md border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
                >
                  <X class="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- BOTTOM TABLE HEADER LABEL (only when queue is visible) -->
        <div
          v-if="queueEntries.length > 0 && filteredItems.length > 0"
          class="shrink-0 flex items-center justify-between px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-400"
        >
          <span>{{ filterPill === 'updated' ? t.updates.filters.updated : t.updates.pendingTitle }}</span>
          <span class="tabular-nums">{{ filteredItems.length }}</span>
        </div>

        <!-- Empty / All Up-to-date State -->
        <div
          v-if="filteredItems.length === 0"
          class="rounded-lg border border-border bg-surface p-10 flex flex-col items-center justify-center gap-2 text-center"
        >
          <Sparkles class="w-6 h-6 text-emerald-400" />
          <h3 class="text-sm font-medium text-zinc-100">
            {{ hasActiveWork && filterPill !== 'updated' ? t.updates.queueTitle : t.updates.upToDateTitle }}
          </h3>
          <p class="text-xs text-zinc-400 max-w-md">
            {{ hasActiveWork && filterPill !== 'updated' ? t.updates.allInQueueHint : t.updates.upToDateHint }}
          </p>
        </div>

        <!-- DETAILS VIEW -->
        <div v-else-if="viewMode === 'details'" class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface">
          <div class="w-full min-w-0">
            <div class="sticky top-0 z-10 grid grid-cols-[minmax(0,2fr)_120px_130px_90px_130px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
              <div class="flex items-center gap-3">
                <SakenCheckbox
                  size="sm"
                  :disabled="selectableFiltered.length === 0"
                  :checked="allFilteredSelected"
                  :indeterminate="someFilteredSelected"
                  @toggle="toggleSelectAllVisible"
                />
                <button
                  type="button"
                  @click="toggleColumnSort('name')"
                  class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                  :class="sortBy === 'name' ? 'text-zinc-200 font-semibold' : ''"
                >
                  <span>{{ t.updates.columns.app }}</span>
                  <component
                    :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                    v-if="sortBy === 'name'"
                    class="w-3 h-3 text-accent-text shrink-0"
                  />
                </button>
              </div>
              <div>{{ t.updates.columns.installed }}</div>
              <div>{{ t.updates.columns.available }}</div>
              <div>
                <button
                  type="button"
                  @click="toggleColumnSort('source')"
                  class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
                  :class="sortBy === 'source' ? 'text-zinc-200 font-semibold' : ''"
                >
                  <span>{{ t.updates.columns.source }}</span>
                  <component
                    :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                    v-if="sortBy === 'source'"
                    class="w-3 h-3 text-accent-text shrink-0"
                  />
                </button>
              </div>
              <div class="text-right pr-1">{{ t.updates.columns.actions }}</div>
            </div>

            <div class="divide-y divide-border">
              <article
                v-for="item in filteredItems"
                :key="item.id"
                @mouseenter="inspectItem(item)"
                @click="inspectItem(item)"
                class="sk-virtual-row group grid grid-cols-[minmax(0,2fr)_120px_130px_90px_130px] gap-2 px-3.5 py-3 items-center hover:bg-surfaceHover transition-[background-color,box-shadow]"
                :class="
                  selectedIds.has(item.id)
                    ? 'sk-row-selected'
                    : 'sk-row-hover'
                "
              >
                <div class="flex items-center gap-3 min-w-0 pr-2">
                  <SakenCheckbox
                    size="sm"
                    :disabled="updatedIds.has(item.id)"
                    :checked="selectedIds.has(item.id)"
                    @toggle="toggleSelect(item.id, $event.shiftKey)"
                  />
                  <div class="w-8 h-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
                    <img
                      v-if="item.iconDataUri"
                      :src="item.iconDataUri"
                      :alt="item.name"
                      loading="lazy"
                      @error="item.iconDataUri = ''"
                      class="w-full h-full object-contain p-0.5"
                    />
                    <span v-else class="font-mono text-xs font-semibold text-zinc-400">{{ itemInitial(item.name) }}</span>
                  </div>
                  <div class="min-w-0 flex-1">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="text-row font-medium text-zinc-100 truncate">{{ item.name }}</span>
                      <span
                        v-if="item.running && !updatedIds.has(item.id)"
                        class="text-badge font-mono px-1.5 py-0.2 rounded-full border border-amber-500/30 bg-amber-500/10 text-amber-300 shrink-0"
                      >
                        {{ t.updates.runningBadge }}
                      </span>
                    </div>
                    <div class="text-xs font-mono text-zinc-500 truncate mt-0.5">{{ item.id }}</div>
                  </div>
                </div>

                <div class="font-mono tabular-nums text-xs text-zinc-400 truncate">
                  {{ item.installedVersion }}
                </div>

                <div class="font-mono tabular-nums text-xs text-emerald-400 flex items-center gap-1 truncate">
                  <ArrowRight class="w-3 h-3 shrink-0 text-zinc-500" />
                  <span class="truncate">{{ item.availableVersion }}</span>
                </div>

                <div>
                  <span class="text-micro font-mono text-zinc-400">{{ item.source }}</span>
                </div>

                <div class="flex items-center justify-end pr-1" @click.stop>
                  <span
                    v-if="updatedIds.has(item.id)"
                    class="inline-flex items-center gap-1 font-mono text-micro px-2 py-0.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                  >
                    <CheckCircle2 class="w-3 h-3" />
                    <span>{{ t.updates.updatedBadge }}</span>
                  </span>

                  <button
                    v-else
                    type="button"
                    :disabled="checkingRunning"
                    @click="requestEnqueue([item])"
                    class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-emerald-500/40 hover:bg-emerald-500/10 hover:text-emerald-300 disabled:opacity-40 opacity-75 group-hover:opacity-100 transition-[opacity,background-color,border-color,color]"
                  >
                    <Plus v-if="hasActiveWork" class="w-3.5 h-3.5" />
                    <ArrowUpCircle v-else class="w-3.5 h-3.5" />
                    <span v-if="showLabels">{{ hasActiveWork ? t.updates.queueBtn : t.updates.updateBtn }}</span>
                  </button>
                </div>
              </article>
            </div>
          </div>
        </div>

        <!-- COMPACT LIST VIEW -->
        <div v-else-if="viewMode === 'list'" class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface divide-y divide-border">
          <div
            v-for="item in filteredItems"
            :key="item.id"
            @mouseenter="inspectItem(item)"
            @click="inspectItem(item)"
            class="sk-virtual-row group px-4 py-2.5 hover:bg-surfaceHover flex items-center justify-between gap-3 transition-[background-color,box-shadow]"
            :class="
              selectedIds.has(item.id)
                ? 'sk-row-selected'
                : 'sk-row-hover'
            "
          >
            <div class="flex items-center gap-3 min-w-0 flex-1">
              <SakenCheckbox
                size="sm"
                :disabled="updatedIds.has(item.id)"
                :checked="selectedIds.has(item.id)"
                @toggle="toggleSelect(item.id, $event.shiftKey)"
              />
              <div class="w-7 h-7 rounded border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
                <img
                  v-if="item.iconDataUri"
                  :src="item.iconDataUri"
                  :alt="item.name"
                  loading="lazy"
                  @error="item.iconDataUri = ''"
                  class="w-full h-full object-contain p-0.5"
                />
                <span v-else class="font-mono text-badge text-zinc-400">{{ itemInitial(item.name) }}</span>
              </div>
              <span class="text-ui font-medium text-zinc-100 truncate">{{ item.name }}</span>
              <span
                v-if="item.running && !updatedIds.has(item.id)"
                class="text-badge font-mono px-1.5 py-0.2 rounded-full border border-amber-500/30 bg-amber-500/10 text-amber-300 shrink-0"
              >
                {{ t.updates.runningBadge }}
              </span>
              <span class="text-xs font-mono text-zinc-500 truncate hidden md:inline">· {{ item.id }}</span>
            </div>

            <div class="flex items-center gap-3 shrink-0" @click.stop>
              <span class="font-mono text-xs tabular-nums text-zinc-400 hidden sm:inline">
                {{ item.installedVersion }} → <span class="text-emerald-400">{{ item.availableVersion }}</span>
              </span>
              <span
                v-if="updatedIds.has(item.id)"
                class="inline-flex items-center gap-1 font-mono text-micro px-2 py-0.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
              >
                <CheckCircle2 class="w-3 h-3" />
                <span>{{ t.updates.updatedBadge }}</span>
              </span>
              <button
                v-else
                type="button"
                :disabled="checkingRunning"
                @click="requestEnqueue([item])"
                class="p-1.5 rounded border border-border bg-canvas text-zinc-300 hover:border-emerald-500/40 hover:text-emerald-400 disabled:opacity-40"
                :title="hasActiveWork ? t.updates.queueBtn : t.updates.updateBtn"
              >
                <Plus v-if="hasActiveWork" class="w-3.5 h-3.5" />
                <ArrowUpCircle v-else class="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        </div>

        <!-- ICONS GRID VIEW -->
        <div v-else class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain pr-0.5">
          <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6 gap-3">
            <article
              v-for="item in filteredItems"
              :key="item.id"
              @mouseenter="inspectItem(item)"
              @click="inspectItem(item)"
              class="sk-virtual-card min-w-0 rounded-lg border border-border bg-surface hover:bg-surfaceHover p-4 flex flex-col justify-between gap-3 transition-colors"
            >
              <div>
                <div class="flex items-center justify-between gap-2 mb-3">
                  <SakenCheckbox
                    size="sm"
                    :disabled="updatedIds.has(item.id)"
                    :checked="selectedIds.has(item.id)"
                    @toggle="toggleSelect(item.id, $event.shiftKey)"
                  />
                  <span class="font-mono text-micro text-zinc-400">{{ item.source }}</span>
                </div>

                <div class="flex flex-col items-center text-center gap-1.5">
                  <div class="w-12 h-12 rounded-lg border border-border bg-canvas flex items-center justify-center overflow-hidden">
                    <img
                      v-if="item.iconDataUri"
                      :src="item.iconDataUri"
                      :alt="item.name"
                      loading="lazy"
                      @error="item.iconDataUri = ''"
                      class="w-full h-full object-contain p-1.5"
                    />
                    <span v-else class="font-mono text-base font-semibold text-zinc-400">{{ itemInitial(item.name) }}</span>
                  </div>
                  <h3 class="text-ui font-semibold text-zinc-100 line-clamp-2 mt-1">{{ item.name }}</h3>
                  <div class="text-micro font-mono text-zinc-500 truncate max-w-full">{{ item.id }}</div>
                  <div class="text-xs font-mono tabular-nums text-zinc-400">
                    {{ item.installedVersion }} → <span class="text-emerald-400">{{ item.availableVersion }}</span>
                  </div>
                </div>
              </div>

              <div class="pt-2 border-t border-border flex justify-center" @click.stop>
                <span
                  v-if="updatedIds.has(item.id)"
                  class="inline-flex items-center gap-1 font-mono text-micro px-2.5 py-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                >
                  <CheckCircle2 class="w-3 h-3" />
                  <span>{{ t.updates.updatedBadge }}</span>
                </span>
                <button
                  v-else
                  type="button"
                  :disabled="checkingRunning"
                  @click="requestEnqueue([item])"
                  class="w-full inline-flex items-center justify-center gap-1.5 px-2.5 py-1.5 rounded border border-border bg-canvas text-xs text-zinc-200 hover:border-emerald-500/40 hover:bg-emerald-500/10 hover:text-emerald-300 disabled:opacity-40"
                >
                  <Plus v-if="hasActiveWork" class="w-3.5 h-3.5" />
                  <ArrowUpCircle v-else class="w-3.5 h-3.5" />
                  <span>{{ hasActiveWork ? t.updates.queueBtn : t.updates.updateBtn }}</span>
                </button>
              </div>
            </article>
          </div>
        </div>
      </template>
    </template>

    <!-- Close Running App Before Updating Confirmation Modal -->
    <ConfirmModal
      :open="Boolean(pendingRunningConfirm)"
      :title="t.updates.runningModal.title"
      :body="t.updates.runningModal.body"
      :cancel-label="t.updates.runningModal.cancelBtn"
      :confirm-label="t.updates.runningModal.confirmBtn"
      tone="accent"
      icon="alert"
      @cancel="pendingRunningConfirm = null"
      @confirm="confirmCloseAndEnqueue"
    >
      <div
        v-if="pendingRunningConfirm"
        class="rounded-md border border-border bg-canvas divide-y divide-border max-h-40 overflow-y-auto"
      >
        <div
          v-for="runApp in pendingRunningConfirm.runningApps"
          :key="`run-${runApp.id}`"
          class="px-3 py-2 flex items-center justify-between gap-2 text-xs"
        >
          <div class="min-w-0">
            <div class="font-medium text-zinc-100 truncate">{{ runApp.name }}</div>
            <div class="font-mono text-micro text-zinc-400 truncate">{{ runApp.runningExe || runApp.id }}</div>
          </div>
          <span class="font-mono text-badge px-1.5 py-0.5 rounded-full border border-amber-500/30 bg-amber-500/10 text-amber-300 shrink-0">
            {{ t.updates.runningBadge }}
          </span>
        </div>
      </div>
    </ConfirmModal>

    <!-- Force Cancel Mid-Install Confirmation Modal -->
    <ConfirmModal
      :open="Boolean(forceCancelTarget)"
      :title="t.updates.forceCancelConfirmTitle"
      :body="forceCancelTarget ? t.updates.forceCancelConfirmBody.replace('{name}', forceCancelTarget.item.name) : ''"
      :cancel-label="t.updates.cancelBtn"
      :confirm-label="t.updates.forceCancelConfirmBtn"
      tone="warning"
      icon="alert"
      @cancel="forceCancelTarget = null"
      @confirm="forceCancelTarget && confirmCancelUpdating(forceCancelTarget)"
    />
  </section>
</template>

<style scoped>
@keyframes sk-indeterminate {
  0% {
    transform: translateX(-100%);
  }
  100% {
    transform: translateX(350%);
  }
}

.sk-indeterminate-bar {
  animation: sk-indeterminate 1.4s ease-in-out infinite;
}
</style>
