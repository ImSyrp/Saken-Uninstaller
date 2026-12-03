<script lang="ts" setup>
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import {
  CheckCircle2,
  ExternalLink,
  FolderOpen,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  CleanObsoleteInstallers,
  InvalidateCache,
  RevealInExplorer,
  ScanObsoleteInstallers,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { getMessages, type Locale } from '../i18n'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import BatchSelectionBar from './ui/BatchSelectionBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FilterPillBar, { type FilterPillOption } from './ui/FilterPillBar.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'

type InstallerFilter = 'all' | 'already_installed' | 'superseded' | 'stale_installer'

const props = withDefaults(
  defineProps<{
    locale: Locale
    active?: boolean
    defaultPermanent?: boolean
  }>(),
  {
    active: true,
    defaultPermanent: false,
  }
)

const emit = defineEmits<{
  installersCount: [count: number]
  statsChange: [stats: { totalCount: number; totalBytes: number; selectedCount: number; selectedBytes: number; loading: boolean }]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const items = shallowRef<system.ObsoleteInstallerItem[]>([])
const loading = ref(false)
const errorMsg = ref('')
const query = ref('')
const categoryFilter = ref<InstallerFilter>('all')
const selectedPaths = ref<Set<string>>(new Set())
const confirmOpen = ref(false)
const singleConfirmItem = ref<system.ObsoleteInstallerItem | null>(null)
const permanentDelete = ref(false)
const searchInputRef = ref<HTMLInputElement | null>(null)
const toolbarRef = ref<HTMLElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)

const rangeSelection = useRangeSelection()
const progress = useCleanupProgress('obsoleteInstallers', (active) => emit('busyChange', active))
const cleaning = computed(() => progress.running.value)

useSearchShortcut(searchInputRef)

watch([categoryFilter, query], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => selectedPaths.value.size > 0 && !loading.value && !cleaning.value && !confirmOpen.value,
  clearSelection
)

const counts = computed(() => {
  let installed = 0
  let superseded = 0
  let stale = 0
  for (const item of items.value) {
    if (item.category === 'already_installed') installed++
    else if (item.category === 'superseded') superseded++
    else if (item.category === 'stale_installer') stale++
  }
  return {
    all: items.value.length,
    already_installed: installed,
    superseded,
    stale_installer: stale,
  }
})

const pillOptions = computed<FilterPillOption[]>(() => [
  { id: 'all', label: t.value.quickClean.installers.filters.all, count: counts.value.all },
  {
    id: 'already_installed',
    label: t.value.quickClean.installers.filters.installed,
    count: counts.value.already_installed,
  },
  {
    id: 'superseded',
    label: t.value.quickClean.installers.filters.superseded,
    count: counts.value.superseded,
  },
  {
    id: 'stale_installer',
    label: t.value.quickClean.installers.filters.stale,
    count: counts.value.stale_installer,
  },
])

const filteredItems = computed(() => {
  const q = query.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (categoryFilter.value !== 'all' && item.category !== categoryFilter.value) return false
    if (!q) return true
    return (
      item.fileName.toLowerCase().includes(q) ||
      item.path.toLowerCase().includes(q) ||
      item.productKey.toLowerCase().includes(q) ||
      (item.matchedAppName || '').toLowerCase().includes(q) ||
      (item.supersededBy || '').toLowerCase().includes(q)
    )
  })
})

const selectedItems = computed(() =>
  items.value.filter((item) => selectedPaths.value.has(item.path))
)

const totalBytes = computed(() =>
  items.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

const selectedBytes = computed(() =>
  selectedItems.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

const pendingTargets = computed(() =>
  singleConfirmItem.value ? [singleConfirmItem.value] : selectedItems.value
)

const pendingBytes = computed(() =>
  pendingTargets.value.reduce((sum, item) => sum + (item.sizeBytes || 0), 0)
)

watch(
  [() => items.value.length, totalBytes, () => selectedItems.value.length, selectedBytes, loading],
  () => {
    emit('statsChange', {
      totalCount: items.value.length,
      totalBytes: totalBytes.value,
      selectedCount: selectedItems.value.length,
      selectedBytes: selectedBytes.value,
      loading: loading.value,
    })
  },
  { immediate: true }
)

function setCategoryFilter(id: string) {
  if (id === 'already_installed' || id === 'superseded' || id === 'stale_installer') {
    categoryFilter.value = id
  } else {
    categoryFilter.value = 'all'
  }
}

function selectRecommended() {
  const next = new Set<string>()
  for (const item of items.value) {
    if (item.recommended) next.add(item.path)
  }
  selectedPaths.value = next
}

function clearSelection() {
  selectedPaths.value = new Set()
  rangeSelection.resetAnchor()
}

function onRowClick(item: system.ObsoleteInstallerItem, event: MouseEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  selectedPaths.value = rangeSelection.toggle(
    selectedPaths.value,
    filteredItems.value.map((x) => x.path),
    item.path,
    event.shiftKey
  )
}

function onRowKeyDown(item: system.ObsoleteInstallerItem, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  selectedPaths.value = rangeSelection.toggle(
    selectedPaths.value,
    filteredItems.value.map((x) => x.path),
    item.path,
    event.shiftKey
  )
  inspectItem(item)
}

function categoryBadgeLabel(category: string): string {
  switch (category) {
    case 'already_installed':
      return t.value.quickClean.installers.categories.installed
    case 'superseded':
      return t.value.quickClean.installers.categories.superseded
    default:
      return t.value.quickClean.installers.categories.stale
  }
}

function inspectItem(item: system.ObsoleteInstallerItem) {
  emit('inspect', {
    title: item.fileName,
    badge: categoryBadgeLabel(item.category),
    tone: item.recommended ? 'safe' : 'review',
    summary: item.reason,
    detail: `${formatBytes(item.sizeBytes)} · ${item.path}`,
  })
}

async function openInstallerFolder(item: system.ObsoleteInstallerItem) {
  try {
    await RevealInExplorer(item.path)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function requestCleanSelected() {
  if (selectedItems.value.length === 0 || cleaning.value) return
  singleConfirmItem.value = null
  permanentDelete.value = Boolean(props.defaultPermanent)
  confirmOpen.value = true
}

function requestCleanSingle(item: system.ObsoleteInstallerItem) {
  if (cleaning.value) return
  singleConfirmItem.value = item
  permanentDelete.value = Boolean(props.defaultPermanent)
  confirmOpen.value = true
}

async function executeClean() {
  const targets = [...pendingTargets.value]
  const permanent = permanentDelete.value
  confirmOpen.value = false
  singleConfirmItem.value = null
  if (targets.length === 0 || cleaning.value) return

  const snapshot = targets.map((item) => ({
    id: item.path,
    name: item.fileName,
    estimatedBytes: item.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const result = await CleanObsoleteInstallers({
      paths: targets.map((item) => item.path),
      permanent,
    })
    progress.finish(result)
    emit('cleaned', result)
    clearSelection()
    await loadInstallers(true)
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

async function loadInstallers(force = false) {
  if (loading.value || cleaning.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('obsoleteInstallers')
    }
    const list = await ScanObsoleteInstallers()
    items.value = list || []
    selectRecommended()
    emit('installersCount', items.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

defineExpose({ reload: loadInstallers })

onMounted(() => {
  void loadInstallers(false)
})
</script>

<template>
  <section ref="rootRef" class="min-w-0 flex flex-col gap-4">
    <div ref="toolbarRef" class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="query"
          type="text"
          :placeholder="t.quickClean.installers.searchPlaceholder"
          @keydown.escape="query ? (query = '') : searchInputRef?.blur()"
          class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
        />
        <button
          v-if="query"
          type="button"
          :aria-label="t.common.clearSearch"
          @click="query = ''"
          class="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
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
          :model-value="categoryFilter"
          :options="pillOptions"
          :aria-label="t.quickClean.subTabs.installers"
          @update:model-value="setCategoryFilter"
        />

        <button
          type="button"
          :disabled="loading || cleaning || items.length === 0"
          @click="selectRecommended"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          <Sparkles class="w-3.5 h-3.5 text-accent-text" />
          <span>{{ t.quickClean.selectRecommended }}</span>
        </button>

        <button
          v-if="selectedItems.length > 0"
          type="button"
          :disabled="loading || cleaning"
          @click="clearSelection"
          class="px-3 h-9 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.quickClean.clear }}
        </button>
      </div>
    </div>

    <BatchSelectionBar
      :selected-count="selectedItems.length"
      :selected-bytes="selectedBytes"
      :selected-label="t.dock.selected"
      :primary-label="cleaning ? t.quickClean.installers.cleaning : t.quickClean.installers.cleanSelected"
      primary-tone="accent"
      :primary-disabled="selectedItems.length === 0 || loading || cleaning"
      :clear-label="t.quickClean.clear"
      :busy="loading || cleaning"
      @primary="requestCleanSelected"
      @clear="clearSelection"
    />

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="loadInstallers(true)"
      @dismiss="errorMsg = ''"
    />

    <!-- Loading Skeleton -->
    <div v-if="loading && items.length === 0" class="rounded-lg border border-border bg-surface divide-y divide-border">
      <div v-for="idx in 6" :key="idx" class="px-4 py-3 flex items-center justify-between gap-3">
        <div class="flex items-center gap-3 min-w-0 flex-1">
          <div class="w-4 h-4 rounded sk-skeleton shrink-0" />
          <div class="w-8 h-8 rounded-md sk-skeleton shrink-0" />
          <div class="flex-1 flex flex-col gap-1.5">
            <div class="h-3.5 w-48 rounded sk-skeleton" />
            <div class="h-2.5 w-72 rounded sk-skeleton-subtle" />
          </div>
        </div>
        <div class="h-3.5 w-16 rounded sk-skeleton shrink-0" />
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="filteredItems.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center flex flex-col items-center gap-2"
    >
      <CheckCircle2 v-if="items.length === 0" class="w-6 h-6 text-accent-text opacity-80" />
      <p class="text-xs font-mono text-zinc-400">
        {{ items.length === 0 ? t.quickClean.installers.empty : t.quickClean.installers.noMatch }}
      </p>
    </div>

    <!-- Installers List -->
    <div v-else class="rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
      <div
        v-for="item in filteredItems"
        :key="item.id"
        role="checkbox"
        tabindex="0"
        :aria-checked="selectedPaths.has(item.path)"
        @mouseenter="inspectItem(item)"
        @click="onRowClick(item, $event)"
        @keydown.enter="onRowKeyDown(item, $event)"
        @keydown.space="onRowKeyDown(item, $event)"
        class="sk-virtual-row group px-4 py-2.5 flex items-center justify-between gap-3 cursor-pointer hover:bg-surfaceHover transition-[background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/40"
        :class="selectedPaths.has(item.path) ? 'sk-row-selected' : 'sk-row-hover'"
      >
        <div class="flex items-center gap-3 min-w-0 flex-1">
          <SakenCheckbox
            :interactive="false"
            :checked="selectedPaths.has(item.path)"
            class="shrink-0"
          />

          <div class="w-8 h-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0">
            <span class="font-mono text-badge uppercase text-zinc-300">
              {{ item.extension.replace('.', '') }}
            </span>
          </div>

          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2 min-w-0">
              <span class="text-row font-medium text-zinc-100 truncate">{{ item.fileName }}</span>
              <span
                class="text-badge px-1.5 py-0.2 rounded-full border shrink-0"
                :class="
                  item.recommended
                    ? 'border-accent/35 bg-accent/10 text-accent-text'
                    : 'border-warning/35 bg-warning/10 text-warning-text'
                "
              >
                {{ categoryBadgeLabel(item.category) }}
              </span>
            </div>

            <div class="flex items-center gap-1.5 text-micro text-zinc-400 truncate mt-0.5">
              <span class="truncate text-zinc-300">{{ item.reason }}</span>
              <span class="text-zinc-600">·</span>
              <span class="font-mono shrink-0 tabular-nums">{{ item.ageDays }}d</span>
              <span class="text-zinc-600">·</span>
              <span class="font-mono truncate text-zinc-500">{{ item.folder }}</span>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-2 shrink-0">
          <span class="font-mono text-ui tabular-nums text-zinc-200 w-20 text-right">
            {{ formatBytes(item.sizeBytes) }}
          </span>
          <button
            type="button"
            :title="t.quickClean.openFolder"
            @click.stop="openInstallerFolder(item)"
            class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100 inline-flex items-center gap-1 px-2 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-opacity"
          >
            <FolderOpen class="w-3 h-3" />
            <ExternalLink class="w-2.5 h-2.5 opacity-70" />
          </button>
          <button
            type="button"
            :disabled="cleaning"
            @click.stop="requestCleanSingle(item)"
            class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100 inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-opacity"
          >
            <Trash2 class="w-3 h-3" />
          </button>
        </div>
      </div>
    </div>

    <ConfirmModal
      :open="confirmOpen"
      :title="t.quickClean.installers.confirmTitle"
      :body="permanentDelete ? t.quickClean.confirm.bodyPermanent : t.quickClean.confirm.bodyRecycle"
      :confirm-label="`${t.quickClean.confirm.proceedBtn} (${formatBytes(pendingBytes)})`"
      :cancel-label="t.quickClean.confirm.cancelBtn"
      :tone="permanentDelete ? 'warning' : 'accent'"
      :icon="permanentDelete ? 'alert' : 'shield'"
      max-width="lg"
      @cancel="confirmOpen = false; singleConfirmItem = null"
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
                !permanentDelete
                  ? 'border-accent/35 bg-accent/10 text-accent-text'
                  : 'border-warning/40 bg-warning/15 text-warning-text'
              "
            >
              {{ !permanentDelete ? t.quickClean.rules.recycleOption : t.quickClean.rules.permanentOption }}
            </span>
          </div>
          <button
            type="button"
            :disabled="cleaning"
            @click="permanentDelete = !permanentDelete"
            class="px-2.5 h-7 rounded-md border border-border bg-surface text-micro font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            {{ !permanentDelete ? t.quickClean.confirm.switchToPermanent : t.quickClean.confirm.switchToRecycle }}
          </button>
        </div>

        <ul class="max-h-44 overflow-y-auto rounded-md border border-border bg-canvas divide-y divide-border text-xs">
          <li
            v-for="item in pendingTargets"
            :key="item.id"
            class="px-3 py-2 flex items-center justify-between gap-2 font-mono text-zinc-300"
          >
            <span class="truncate">{{ item.fileName }}</span>
            <span class="shrink-0 text-zinc-400 tabular-nums">{{ formatBytes(item.sizeBytes) }}</span>
          </li>
        </ul>
      </div>
    </ConfirmModal>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="t.quickClean.installers.cleaning"
      :subtitle="!permanentDelete ? t.quickClean.rules.recycleOption : t.quickClean.rules.permanentOption"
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
      :enabled="active"
      :selected-count="selectedItems.length"
      :selected-bytes="selectedBytes"
      :selected-label="t.dock.selected"
      :primary-label="cleaning ? t.quickClean.installers.cleaning : t.quickClean.installers.cleanSelected"
      primary-tone="accent"
      :primary-disabled="selectedItems.length === 0 || loading || cleaning"
      :busy="loading || cleaning"
      :secondary-label="t.quickClean.selectRecommended"
      :clear-label="t.quickClean.clear"
      :rescan-label="t.quickClean.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestCleanSelected"
      @secondary="selectRecommended"
      @clear="clearSelection"
      @rescan="loadInstallers(true)"
    />
  </section>
</template>
