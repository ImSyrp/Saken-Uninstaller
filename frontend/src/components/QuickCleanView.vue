<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import {
  CalendarClock,
  Download,
  ExternalLink,
  FolderOpen,
  HardDrive,
  Loader2,
  Monitor,
  PackageX,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import { CleanJunk, InvalidateCache, PrefetchTab, RevealInExplorer, SaveSettings, ScanSystemJunk } from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { getMessages, type Locale } from '../i18n'
import { localizeJunkCategory } from '../i18n/catalog'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import type ObsoleteInstallersPanelType from './ObsoleteInstallersPanel.vue'
import type AutoPilotPanelType from './quickclean/AutoPilotPanel.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import CleanupRulesPopover from './ui/CleanupRulesPopover.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import SubTabBar from './ui/SubTabBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

const ObsoleteInstallersPanel = defineAsyncComponent(() => import('./ObsoleteInstallersPanel.vue'))
const AutoPilotPanel = defineAsyncComponent(() => import('./quickclean/AutoPilotPanel.vue'))

type JunkGroupFilter = 'all' | 'system' | 'windows'

const HEAVY_JUNK_BYTES = 1024 * 1024 * 1024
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
  cleanableCount: [count: number]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
  settingsUpdated: [settings: system.AppSettings]
}>()

const t = computed(() => getMessages(props.locale))
const subTab = ref<'junk' | 'installers' | 'autopilot'>('junk')
const installersVisited = ref(false)
const autoPilotVisited = ref(false)
const installersRef = ref<InstanceType<typeof ObsoleteInstallersPanelType> | null>(null)
const autoPilotRef = ref<InstanceType<typeof AutoPilotPanelType> | null>(null)
const installersBusy = ref(false)
const autoPilotBusy = ref(false)
const autoPilotStats = ref({
  enabled: false,
  totalLifetimeFreed: 0,
  loading: false,
  busy: false,
})
const installersCount = ref<number | null>(null)
const installersStats = ref({
  totalCount: 0,
  totalBytes: 0,
  selectedCount: 0,
  selectedBytes: 0,
  loading: false,
})
const categories = ref<system.JunkCategory[]>([])
const selectedIds = ref<Set<string>>(new Set())
const groupFilter = ref<JunkGroupFilter>('all')
const scanning = ref(false)
const progress = useCleanupProgress('quickClean', (active) => emit('busyChange', active))
const cleaning = computed(() => progress.running.value)
const errorMsg = ref('')
const toolbarRef = ref<HTMLElement | null>(null)
const deleteToBin = computed(() => Boolean(props.settings.junkDeleteToBin))
const confirmCleanOpen = ref(false)
const togglingDeleteMode = ref(false)
const hasReviewSelected = computed(() =>
  selectedCategories.value.some((cat) => cat.risk !== 'safe')
)

const groupCounts = computed(() => {
  let systemCount = 0
  let windowsCount = 0
  for (const cat of categories.value) {
    if (cat.group === 'windows') windowsCount++
    else systemCount++
  }
  return {
    all: categories.value.length,
    system: systemCount,
    windows: windowsCount,
  }
})

const filteredCategories = computed(() => {
  const list =
    groupFilter.value === 'all'
      ? [...categories.value]
      : categories.value.filter((cat) => (cat.group || 'system') === groupFilter.value)

  // Keep pre-selected Recommended (safe) items grouped ahead of manual review items.
  return list.sort((a, b) => {
    const aTier = a.risk === 'safe' ? 0 : 1
    const bTier = b.risk === 'safe' ? 0 : 1
    return aTier - bTier
  })
})

const totalFoundBytes = computed(() =>
  categories.value.reduce((sum, cat) => sum + (cat.sizeBytes || 0), 0)
)

const selectedCategories = computed(() =>
  filteredCategories.value.filter((cat) => selectedIds.value.has(cat.id))
)

const selectedVisibleIdSet = computed(() =>
  new Set(selectedCategories.value.map((cat) => cat.id))
)

const selectedBytes = computed(() =>
  selectedCategories.value.reduce((sum, cat) => sum + (cat.sizeBytes || 0), 0)
)

const selectedFiles = computed(() =>
  selectedCategories.value.reduce((sum, cat) => sum + (cat.fileCount || 0), 0)
)

const breakdownSegments = computed(() => {
  const total = totalFoundBytes.value
  if (total <= 0) return []
  return categories.value
    .filter((cat) => (cat.sizeBytes || 0) > 0)
    .sort((a, b) => (b.sizeBytes || 0) - (a.sizeBytes || 0))
    .map((cat, idx) => ({
      cat,
      colorClass: BREAKDOWN_PALETTE[idx % BREAKDOWN_PALETTE.length],
      pct: Math.max(1.5, ((cat.sizeBytes || 0) / total) * 100),
      selected: selectedVisibleIdSet.value.has(cat.id),
    }))
})

const selectedSharePct = computed(() => {
  if (totalFoundBytes.value <= 0) return 0
  return Math.round((selectedBytes.value / totalFoundBytes.value) * 100)
})

function canOpenCategory(cat: system.JunkCategory): boolean {
  if (cat.id === 'recycle_bin') return true
  const first = cat.paths?.[0] || ''
  return /^[a-zA-Z]:\\/.test(first)
}

async function openCategoryFolder(cat: system.JunkCategory) {
  const target = cat.id === 'recycle_bin' ? 'shell:RecycleBinFolder' : cat.paths?.[0]
  if (!target) return
  try {
    await RevealInExplorer(target)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function selectRecommended() {
  const next = new Set(groupFilter.value === 'all' ? [] : selectedIds.value)
  for (const cat of filteredCategories.value) {
    if (cat.risk === 'safe' && (cat.sizeBytes > 0 || cat.fileCount > 0)) {
      next.add(cat.id)
    }
  }
  selectedIds.value = next
}

function onCategoryCardKeyDown(cat: system.JunkCategory, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  toggleCategory(cat.id)
  inspectCategory(cat)
}

async function scan(force = false) {
  if (scanning.value || cleaning.value) return
  scanning.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('junk')
    }
    const result = await ScanSystemJunk()
    categories.value = (result || []).filter((c) => c.group !== 'browser')
    selectRecommended()
    const activeCount = categories.value.filter((c) => c.sizeBytes > 0 || c.fileCount > 0).length
    emit('cleanableCount', activeCount)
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

function categoryIcon(cat: system.JunkCategory) {
  if (cat.group === 'windows' || cat.id.startsWith('win_')) return Monitor
  if (cat.id === 'windows_update') return Download
  if (cat.id === 'recycle_bin') return Trash2
  return HardDrive
}

function inspectCategory(cat: system.JunkCategory) {
  const dict = t.value.inspector.junk as Record<string, { what: string; impact: string }>
  const entry = dict[cat.id]
  const copy = localizeJunkCategory(t.value, cat)
  emit('inspect', {
    title: copy.name,
    badge: cat.risk === 'safe' ? t.value.badges.safe : t.value.badges.review,
    tone: cat.risk === 'safe' ? 'safe' : 'review',
    summary: entry?.what || copy.description,
    impact: entry?.impact,
    detail: cat.paths[0] ? `${cat.fileCount} ${t.value.quickClean.filesLabel} · ${cat.paths[0]}` : undefined,
  })
}

function requestClean() {
  if (selectedCategories.value.length === 0 || cleaning.value) return
  if (
    !props.isElevated &&
    selectedCategories.value.some((cat) => cat.id === 'windows_temp' || cat.id === 'windows_update')
  ) {
    emit('requireAdmin', t.value.elevation.quickCleanReason)
    return
  }
  confirmCleanOpen.value = true
}

async function toggleConfirmDeleteMode() {
  if (togglingDeleteMode.value || cleaning.value) return
  togglingDeleteMode.value = true
  try {
    const payload = system.AppSettings.createFrom({
      ...props.settings,
      junkDeleteToBin: !deleteToBin.value,
    })
    await SaveSettings(payload)
    emit('settingsUpdated', payload)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    togglingDeleteMode.value = false
  }
}

async function executeClean() {
  confirmCleanOpen.value = false
  if (selectedCategories.value.length === 0 || cleaning.value) return

  const snapshot = selectedCategories.value.map((cat) => ({
    id: cat.id,
    name: localizeJunkCategory(t.value, cat).name,
    estimatedBytes: cat.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))

  errorMsg.value = ''
  progress.start(snapshot)

  try {
    const result = await CleanJunk(snapshot.map((item) => item.id))
    progress.finish(result)
    emit('cleaned', result)
    await scan()
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

function openSubTab(nextTab: string) {
  const id = nextTab === 'installers' ? 'installers' : nextTab === 'autopilot' ? 'autopilot' : 'junk'
  subTab.value = id
  if (id === 'installers') {
    installersVisited.value = true
  } else if (id === 'autopilot') {
    autoPilotVisited.value = true
  }
}

function handleSubTabPrefetch(id: string) {
  if (id === 'installers') {
    void import('./ObsoleteInstallersPanel.vue')
    void PrefetchTab('obsoleteInstallers')
  } else if (id === 'autopilot') {
    void import('./quickclean/AutoPilotPanel.vue')
  }
}

function handleAutoPilotState(stats: {
  enabled: boolean
  totalLifetimeFreed: number
  loading: boolean
  busy: boolean
}) {
  autoPilotStats.value = stats
}

function handleInstallersStats(stats: {
  totalCount: number
  totalBytes: number
  selectedCount: number
  selectedBytes: number
  loading: boolean
}) {
  installersStats.value = stats
  installersCount.value = stats.totalCount
}

function handleRescanActiveTab() {
  if (subTab.value === 'installers') {
    void installersRef.value?.reload(true)
  } else if (subTab.value === 'autopilot') {
    void autoPilotRef.value?.reload()
  } else {
    void scan(true)
  }
}

function setGroupFilter(id: string) {
  if (id === 'system' || id === 'windows') {
    groupFilter.value = id
  } else {
    groupFilter.value = 'all'
  }
}

defineExpose({ reload: scan, openSubTab })

onMounted(() => {
  void scan()
})
</script>

<template>
  <div class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.quickClean.title"
      :subtitle="t.quickClean.subtitle"
      :meta="
        subTab === 'junk'
          ? `${formatBytes(totalFoundBytes)} · ${formatBytes(selectedBytes)} ${t.dock.selected}`
          : subTab === 'installers'
            ? `${formatBytes(installersStats.totalBytes)} · ${formatBytes(installersStats.selectedBytes)} ${t.dock.selected}`
            : formatBytes(autoPilotStats.totalLifetimeFreed)
      "
    >
      <template #actions>
        <SubTabBar
          :model-value="subTab"
          :tabs="[
            { id: 'junk', label: t.quickClean.subTabs.junk, count: categories.length, icon: Sparkles },
            { id: 'installers', label: t.quickClean.subTabs.installers, count: installersCount, icon: PackageX },
            { id: 'autopilot', label: t.quickClean.subTabs.autopilot, count: null, icon: CalendarClock },
          ]"
          @update:model-value="openSubTab"
          @prefetch="handleSubTabPrefetch"
        />

        <button
          type="button"
          :disabled="subTab === 'junk' ? (scanning || cleaning) : subTab === 'installers' ? (installersStats.loading || installersBusy) : (autoPilotStats.loading || autoPilotBusy)"
          @click="handleRescanActiveTab"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': subTab === 'junk' ? scanning : subTab === 'installers' ? installersStats.loading : autoPilotStats.loading }" />
          <span>{{ t.quickClean.rescan }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <div data-kb-scroll-root class="flex-1 min-h-0 overflow-y-auto pr-1 pb-2 flex flex-col gap-4">
    <ObsoleteInstallersPanel
      v-if="installersVisited"
      v-show="subTab === 'installers'"
      ref="installersRef"
      :locale="locale"
      :active="subTab === 'installers'"
      :default-permanent="!deleteToBin"
      @installers-count="installersCount = $event"
      @stats-change="handleInstallersStats"
      @cleaned="emit('cleaned', $event)"
      @busy-change="installersBusy = $event; emit('busyChange', $event)"
      @inspect="emit('inspect', $event)"
    />

    <AutoPilotPanel
      v-if="autoPilotVisited"
      v-show="subTab === 'autopilot'"
      ref="autoPilotRef"
      :locale="locale"
      :active="subTab === 'autopilot'"
      @state-change="handleAutoPilotState"
      @cleaned="emit('cleaned', $event)"
      @busy-change="autoPilotBusy = $event; emit('busyChange', $event)"
      @inspect="emit('inspect', $event)"
    />

    <div v-show="subTab === 'junk'" class="min-w-0 flex flex-col gap-4">
    <!-- Segmented Group Track + Controls -->
    <div ref="toolbarRef" class="flex flex-wrap items-center justify-between gap-2.5">
      <FilterPillBar
        :model-value="groupFilter"
        :options="[
          { id: 'all', label: t.quickClean.groups.all, count: groupCounts.all },
          { id: 'system', label: t.quickClean.groups.system, count: groupCounts.system },
          { id: 'windows', label: t.quickClean.groups.windows, count: groupCounts.windows },
        ]"
        :aria-label="t.quickClean.subTabs.junk"
        @update:model-value="setGroupFilter"
      />

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <CleanupRulesPopover
          :locale="locale"
          :settings="settings"
          :disabled="scanning || cleaning"
          @settings-updated="emit('settingsUpdated', $event)"
          @hours-changed="scan()"
          @error="errorMsg = $event"
        />

        <button
          type="button"
          :disabled="scanning || cleaning"
          @click="selectRecommended"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ t.quickClean.selectRecommended }}
        </button>
        <button
          type="button"
          :disabled="scanning || cleaning"
          @click="clearSelection"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.quickClean.clear }}
        </button>

        <button
          type="button"
          :disabled="selectedCategories.length === 0 || (selectedBytes === 0 && selectedFiles === 0) || scanning || cleaning"
          @click="requestClean"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
        >
          <Loader2 v-if="cleaning" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>{{ cleaning ? t.quickClean.cleaning : t.quickClean.cleanSelected }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="totalFoundBytes > 0"
      class="rounded-lg border border-border bg-surface px-4 py-3 flex flex-col gap-2.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-medium text-zinc-200">{{ t.quickClean.breakdownLabel }}</span>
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
          :key="seg.cat.id"
          :style="{ width: `${seg.pct}%` }"
          :title="`${localizeJunkCategory(t, seg.cat).name}: ${formatBytes(seg.cat.sizeBytes)}`"
          @mouseenter="inspectCategory(seg.cat)"
          class="h-full transition-opacity duration-200 first:rounded-l-full last:rounded-r-full"
          :class="[seg.colorClass, seg.selected ? 'opacity-100' : 'opacity-25']"
        />
      </div>

      <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-micro">
        <div
          v-for="seg in breakdownSegments"
          :key="`${seg.cat.id}-legend`"
          @mouseenter="inspectCategory(seg.cat)"
          class="inline-flex items-center gap-1.5 transition-opacity"
          :class="seg.selected ? 'opacity-100' : 'opacity-50'"
        >
          <span class="w-2 h-2 rounded-full shrink-0" :class="seg.colorClass" />
          <span class="text-zinc-300 truncate max-w-[160px]">{{ localizeJunkCategory(t, seg.cat).name }}</span>
          <span class="font-mono tabular-nums text-zinc-400">{{ formatBytes(seg.cat.sizeBytes) }}</span>
        </div>
      </div>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="scan(true)"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="scanning && categories.length === 0"
      aria-busy="true"
      :aria-label="t.quickClean.scanning"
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
          <div class="h-full w-1/2 rounded-l-full sk-skeleton-accent" />
          <div class="h-full w-1/4 sk-skeleton" style="--sk-delay: 80ms" />
          <div class="h-full w-1/6 sk-skeleton-subtle" style="--sk-delay: 140ms" />
        </div>
        <div class="flex flex-wrap items-center gap-4">
          <div v-for="idx in 4" :key="idx" class="flex items-center gap-1.5">
            <div class="w-2 h-2 rounded-full sk-skeleton" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="h-2.5 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          </div>
        </div>
      </div>

      <!-- 2-Column Category Cards Skeleton -->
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
              <div class="flex items-center gap-2 min-w-0 flex-1">
                <div
                  class="h-4 rounded sk-skeleton"
                  :style="{ width: `${38 + ((idx * 13) % 28)}%`, '--sk-delay': `${idx * 60}ms` }"
                />
                <div class="h-4 w-12 rounded-full sk-skeleton-accent shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              </div>
              <div class="h-3.5 w-14 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            </div>
            <div class="h-3 w-4/5 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="h-2.5 w-3/5 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          </div>
        </div>
      </div>
    </div>

    <div
      v-else-if="filteredCategories.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
    >
      {{ t.quickClean.empty }}
    </div>

    <div v-else class="grid grid-cols-1 lg:grid-cols-2 gap-3">
      <div
        v-for="cat in filteredCategories"
        :key="cat.id"
        @mouseenter="inspectCategory(cat)"
        class="min-w-0 group rounded-lg border p-4 transition-colors flex items-start gap-2"
        :class="
          selectedIds.has(cat.id)
            ? 'border-accent/50 bg-accent/[0.06] hover:bg-accent/[0.09]'
            : 'border-border bg-surface hover:bg-surfaceHover'
        "
      >
        <div
          role="checkbox"
          tabindex="0"
          :aria-checked="selectedIds.has(cat.id)"
          @click="toggleCategory(cat.id); inspectCategory(cat)"
          @keydown.enter="onCategoryCardKeyDown(cat, $event)"
          @keydown.space="onCategoryCardKeyDown(cat, $event)"
          class="flex-1 min-w-0 flex items-start gap-3 cursor-pointer rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
        >
          <SakenCheckbox
            :interactive="false"
            :checked="selectedIds.has(cat.id)"
            class="mt-0.5 shrink-0"
          />

          <component :is="categoryIcon(cat)" class="w-4 h-4 mt-0.5 text-zinc-400 shrink-0" />

          <div class="flex-1 min-w-0">
            <div class="flex items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1">
                <span class="text-sm font-medium text-zinc-100 truncate">{{ localizeJunkCategory(t, cat).name }}</span>
                <span
                  class="text-micro px-2 py-0.5 rounded-full border shrink-0"
                  :class="
                    cat.risk === 'safe'
                      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
                      : 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                  "
                >
                  {{ cat.risk === 'safe' ? t.badges.safe : t.badges.review }}
                </span>
              </div>

              <span
                class="font-mono text-xs tabular-nums shrink-0"
                :class="
                  cat.sizeBytes >= HEAVY_JUNK_BYTES
                    ? 'text-amber-400 font-semibold'
                    : cat.sizeBytes > 0
                      ? 'text-zinc-100'
                      : 'text-zinc-500/60'
                "
              >
                {{ formatBytes(cat.sizeBytes) }}
              </span>
            </div>

            <p class="text-xs text-zinc-400 mt-1">{{ localizeJunkCategory(t, cat).description }}</p>

            <div class="mt-2 flex items-center justify-between gap-3 text-micro font-mono text-zinc-500">
              <div class="flex items-center gap-1.5 min-w-0 flex-1 overflow-hidden" :title="cat.paths[0] || ''">
                <span class="shrink-0 whitespace-nowrap">{{ cat.fileCount }} {{ t.quickClean.filesLabel }}</span>
                <span class="shrink-0">·</span>
                <FolderOpen class="w-3 h-3 shrink-0" />
                <span class="min-w-0 flex-1 truncate text-zinc-400">{{ cat.paths[0] || '—' }}</span>
                <span v-if="cat.paths.length > 1" class="text-zinc-400 shrink-0">(+{{ cat.paths.length - 1 }})</span>
              </div>
            </div>
          </div>
        </div>

        <button
          v-if="canOpenCategory(cat)"
          type="button"
          :title="cat.id === 'recycle_bin' ? t.quickClean.openRecycleBin : t.quickClean.openFolder"
          :aria-label="cat.id === 'recycle_bin' ? t.quickClean.openRecycleBin : t.quickClean.openFolder"
          @click.stop="openCategoryFolder(cat)"
          class="w-7 h-7 -mt-0.5 rounded-md border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover flex items-center justify-center shrink-0 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 transition-opacity"
        >
          <ExternalLink class="w-3 h-3" />
        </button>
      </div>
    </div>

    <FloatingActionDock
      :sentinel="toolbarRef"
      :enabled="subTab === 'junk'"
      :selected-count="selectedCategories.length"
      :selected-label="t.dock.selected"
      :selected-bytes="selectedBytes"
      :primary-label="cleaning ? t.quickClean.cleaning : t.quickClean.cleanSelected"
      :primary-disabled="selectedCategories.length === 0 || (selectedBytes === 0 && selectedFiles === 0) || scanning || cleaning"
      :busy="scanning || cleaning"
      :secondary-label="t.quickClean.selectRecommended"
      :clear-label="t.quickClean.clear"
      :rescan-label="t.quickClean.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestClean"
      @secondary="selectRecommended"
      @clear="clearSelection"
      @rescan="scan(true)"
    />
    </div>
    </div>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="t.quickClean.progress.titleRunning"
      :subtitle="deleteToBin ? t.quickClean.rules.recycleOption : t.quickClean.rules.permanentOption"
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

    <ConfirmModal
      :open="confirmCleanOpen"
      :title="t.quickClean.confirm.title"
      :body="deleteToBin ? t.quickClean.confirm.bodyRecycle : t.quickClean.confirm.bodyPermanent"
      :cancel-label="t.quickClean.confirm.cancelBtn"
      :confirm-label="`${t.quickClean.confirm.proceedBtn} (${formatBytes(selectedBytes)})`"
      :tone="hasReviewSelected || !deleteToBin ? 'warning' : 'accent'"
      :icon="hasReviewSelected || !deleteToBin ? 'alert' : 'shield'"
      max-width="lg"
      @cancel="confirmCleanOpen = false"
      @confirm="executeClean"
    >
      <div class="flex flex-col gap-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-md border border-border bg-canvas text-xs">
          <div class="flex items-center gap-2 min-w-0">
            <span class="text-micro font-mono uppercase tracking-wider text-zinc-500">
              {{ t.quickClean.confirm.modeLabel }}:
            </span>
            <span
              class="inline-flex items-center px-2 py-0.5 rounded-full border text-micro font-medium"
              :class="
                deleteToBin
                  ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400'
                  : 'border-amber-500/40 bg-amber-500/15 text-amber-300'
              "
            >
              {{ deleteToBin ? t.quickClean.rules.recycleOption : t.quickClean.rules.permanentOption }}
            </span>
          </div>
          <button
            type="button"
            :disabled="togglingDeleteMode || cleaning"
            @click="toggleConfirmDeleteMode"
            class="px-2.5 h-7 rounded-md border border-border bg-surface text-micro font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            {{ deleteToBin ? t.quickClean.confirm.switchToPermanent : t.quickClean.confirm.switchToRecycle }}
          </button>
        </div>

        <ul class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-1.5 max-h-44 overflow-y-auto">
          <li
            v-for="cat in selectedCategories"
            :key="cat.id"
            class="flex items-center justify-between gap-2 text-xs font-mono"
            :class="cat.risk === 'safe' ? 'text-zinc-200' : 'text-amber-300'"
          >
            <span class="truncate">{{ localizeJunkCategory(t, cat).name }}</span>
            <span class="shrink-0">{{ formatBytes(cat.sizeBytes) }}</span>
          </li>
        </ul>
        <p v-if="hasReviewSelected" class="text-micro text-amber-300 leading-relaxed">
          {{ t.quickClean.confirm.reviewNote }}
        </p>
      </div>
    </ConfirmModal>
  </div>
</template>
