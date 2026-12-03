<script lang="ts" setup>
import { computed, onMounted, ref, shallowRef, triggerRef, watch } from 'vue'
import {
  AlertTriangle,
  ExternalLink,
  FolderOpen,
  Globe,
  Puzzle,
  Search,
  ShieldAlert,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  GetBrowserExtensions,
  InvalidateCache,
  RemoveBrowserExtensions,
  RevealInExplorer,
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
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'

type ExtFilter = 'all' | 'highPrivilege' | 'disabled' | 'sideload'

const props = withDefaults(
  defineProps<{
    locale: Locale
    active?: boolean
  }>(),
  {
    active: true,
  }
)

const emit = defineEmits<{
  extensionsCount: [count: number]
  statsChange: [stats: { totalCount: number; selectedCount: number; selectedBytes: number; loading: boolean }]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const extensions = shallowRef<system.BrowserExtension[]>([])
const loading = ref(false)
const errorMsg = ref('')
const query = ref('')
const browserFilter = ref('all')
const statusFilter = ref<ExtFilter>('all')
const selectedIds = ref<Set<string>>(new Set())
const confirmOpen = ref(false)
const singleConfirmExt = ref<system.BrowserExtension | null>(null)
const closeRunningBeforeRemove = ref(true)
const searchInputRef = ref<HTMLInputElement | null>(null)
const toolbarRef = ref<HTMLElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)

const rangeSelection = useRangeSelection()
const progress = useCleanupProgress('browserExtensions', (active) => emit('busyChange', active))
const removing = computed(() => progress.running.value)

useSearchShortcut(searchInputRef)

watch([browserFilter, statusFilter, query], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => selectedIds.value.size > 0 && !loading.value && !removing.value && !confirmOpen.value,
  clearSelection
)

const browserOptions = computed<SakenSelectOption<string>[]>(() => {
  const seen = new Map<string, string>()
  for (const ext of extensions.value) {
    if (ext.browserId && !seen.has(ext.browserId)) {
      seen.set(ext.browserId, ext.browserName || ext.browserId)
    }
  }
  const opts: SakenSelectOption<string>[] = [
    { value: 'all', label: t.value.browsers.extensions.allBrowsers, icon: Globe },
  ]
  for (const [id, name] of seen.entries()) {
    opts.push({ value: id, label: name, icon: Globe })
  }
  return opts
})

const filterCounts = computed(() => {
  let highPrivilege = 0
  let disabled = 0
  let sideload = 0
  for (const ext of extensions.value) {
    if (browserFilter.value !== 'all' && ext.browserId !== browserFilter.value) continue
    if (ext.highPrivilege) highPrivilege++
    if (!ext.enabled) disabled++
    if (ext.source === 'sideload') sideload++
  }
  const baseCount =
    browserFilter.value === 'all'
      ? extensions.value.length
      : extensions.value.filter((e) => e.browserId === browserFilter.value).length
  return { all: baseCount, highPrivilege, disabled, sideload }
})

const filteredExtensions = computed(() => {
  const q = query.value.trim().toLowerCase()
  return extensions.value.filter((ext) => {
    if (browserFilter.value !== 'all' && ext.browserId !== browserFilter.value) return false
    if (statusFilter.value === 'highPrivilege' && !ext.highPrivilege) return false
    if (statusFilter.value === 'disabled' && ext.enabled) return false
    if (statusFilter.value === 'sideload' && ext.source !== 'sideload') return false
    if (!q) return true
    return (
      ext.name.toLowerCase().includes(q) ||
      ext.extensionId.toLowerCase().includes(q) ||
      ext.browserName.toLowerCase().includes(q) ||
      (ext.description || '').toLowerCase().includes(q)
    )
  })
})

const removableFiltered = computed(() =>
  filteredExtensions.value.filter((ext) => ext.removable)
)

const selectedExtensions = computed(() =>
  extensions.value.filter((ext) => selectedIds.value.has(ext.id) && ext.removable)
)

const selectedBytes = computed(() =>
  selectedExtensions.value.reduce((sum, ext) => sum + (ext.sizeBytes || 0), 0)
)

const pendingTargets = computed(() =>
  singleConfirmExt.value ? [singleConfirmExt.value] : selectedExtensions.value
)

const pendingRunningBrowsers = computed(() => {
  const seen = new Map<string, string>()
  for (const ext of pendingTargets.value) {
    if (ext.browserRunning && ext.browserExe) {
      seen.set(ext.browserExe.toLowerCase(), ext.browserName)
    }
  }
  return Array.from(seen.entries()).map(([exeName, name]) => ({ exeName, name }))
})

const allFilteredSelected = computed(
  () =>
    removableFiltered.value.length > 0 &&
    removableFiltered.value.every((ext) => selectedIds.value.has(ext.id))
)

watch(
  [() => extensions.value.length, () => selectedExtensions.value.length, selectedBytes, loading],
  ([totalCount, selectedCount, bytes, busyLoading]) => {
    emit('statsChange', { totalCount, selectedCount, selectedBytes: bytes, loading: busyLoading })
  },
  { immediate: true }
)

function clearExtIcon(ext: system.BrowserExtension) {
  if (!ext.iconDataUri) return
  ext.iconDataUri = ''
  triggerRef(extensions)
}

function clearSelection() {
  selectedIds.value = new Set()
  rangeSelection.resetAnchor()
}

function toggleSelectAllFiltered() {
  const next = new Set(selectedIds.value)
  if (allFilteredSelected.value) {
    for (const ext of removableFiltered.value) {
      next.delete(ext.id)
    }
  } else {
    for (const ext of removableFiltered.value) {
      next.add(ext.id)
    }
  }
  selectedIds.value = next
}

function inspectExtension(ext: system.BrowserExtension) {
  const statusLabel = !ext.removable
    ? t.value.browsers.extensions.policyBadge
    : ext.highPrivilege
      ? t.value.browsers.extensions.highAccessBadge
      : ext.enabled
        ? t.value.browsers.extensions.enabledBadge
        : t.value.browsers.extensions.disabledBadge
  const tone: InspectorInfo['tone'] = !ext.removable
    ? 'neutral'
    : ext.highPrivilege
      ? 'review'
      : 'safe'
  const permNote =
    ext.permissions && ext.permissions.length > 0
      ? `${ext.permissions.slice(0, 6).join(', ')}${ext.permissions.length > 6 ? '…' : ''}`
      : t.value.browsers.extensions.noPermissions
  emit('inspect', {
    title: `${ext.name} ${ext.version ? `v${ext.version}` : ''}`.trim(),
    badge: statusLabel,
    tone,
    summary: ext.description || permNote,
    impact: `${ext.browserName} · ${ext.profileName} · ${formatBytes(ext.sizeBytes)}`,
    detail: ext.installPath || ext.extensionId,
  })
}

function onRowClick(ext: system.BrowserExtension, event?: MouseEvent | KeyboardEvent) {
  inspectExtension(ext)
  if (event && isInteractiveEventTarget(event.target, event.currentTarget)) return
  if (!ext.removable || removing.value) return
  if (window.getSelection()?.toString()) return
  const orderedIds = removableFiltered.value.map((item) => item.id)
  const shift = Boolean(event && 'shiftKey' in event && event.shiftKey)
  selectedIds.value = rangeSelection.toggle(selectedIds.value, orderedIds, ext.id, shift)
}

function onRowKeyDown(ext: system.BrowserExtension, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  onRowClick(ext, event)
}

async function revealExtensionFolder(ext: system.BrowserExtension) {
  if (!ext.installPath) return
  try {
    await RevealInExplorer(ext.installPath)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function requestRemoveSelected() {
  if (selectedExtensions.value.length === 0 || removing.value) return
  singleConfirmExt.value = null
  closeRunningBeforeRemove.value = pendingRunningBrowsers.value.length > 0
  confirmOpen.value = true
}

function requestRemoveSingle(ext: system.BrowserExtension) {
  if (!ext.removable || removing.value) return
  singleConfirmExt.value = ext
  closeRunningBeforeRemove.value = Boolean(ext.browserRunning && ext.browserExe)
  confirmOpen.value = true
}

async function executeRemove() {
  const targets = [...pendingTargets.value]
  const exesToClose = closeRunningBeforeRemove.value
    ? pendingRunningBrowsers.value.map((b) => b.exeName)
    : []
  confirmOpen.value = false
  singleConfirmExt.value = null
  if (targets.length === 0 || removing.value) return

  const snapshot = targets.map((ext) => ({
    id: ext.id,
    name: `${ext.name} (${ext.browserName})`,
    estimatedBytes: ext.sizeBytes || 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const result = await RemoveBrowserExtensions({
      extensionIds: targets.map((ext) => ext.id),
      closeBrowserExes: exesToClose,
    })
    progress.finish(result)
    emit('cleaned', result)
    clearSelection()
    await loadExtensions(false)
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

async function loadExtensions(force = false) {
  if (loading.value || removing.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('browserExtensions')
    }
    const list = await GetBrowserExtensions()
    extensions.value = list || []
    const validSet = new Set(extensions.value.filter((e) => e.removable).map((e) => e.id))
    const nextSel = new Set<string>()
    for (const id of selectedIds.value) {
      if (validSet.has(id)) nextSel.add(id)
    }
    selectedIds.value = nextSel
    emit('extensionsCount', extensions.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

defineExpose({ reload: loadExtensions })

onMounted(() => {
  void loadExtensions(false)
})
</script>

<template>
  <section ref="rootRef" class="min-w-0 flex flex-col gap-4">
    <div ref="toolbarRef" class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative group w-64 lg:w-72 max-w-full shrink-0">
          <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            ref="searchInputRef"
            v-model="query"
            type="text"
            :placeholder="t.browsers.extensions.searchPlaceholder"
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

        <div class="w-44 shrink-0">
          <SakenSelect
            v-model="browserFilter"
            :options="browserOptions"
            size="md"
            surface="surface"
            :min-menu-width="180"
            :aria-label="t.browsers.selectBrowser"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <FilterPillBar
          :model-value="statusFilter"
          :options="[
            { id: 'all', label: t.browsers.extensions.filters.all, count: filterCounts.all },
            { id: 'highPrivilege', label: t.browsers.extensions.filters.highAccess, count: filterCounts.highPrivilege },
            { id: 'disabled', label: t.browsers.extensions.filters.disabled, count: filterCounts.disabled },
            { id: 'sideload', label: t.browsers.extensions.filters.sideload, count: filterCounts.sideload },
          ]"
          :aria-label="t.browsers.subTabs.extensions"
          @update:model-value="statusFilter = $event as ExtFilter"
        />

        <button
          v-if="removableFiltered.length > 0"
          type="button"
          :disabled="loading || removing"
          @click="toggleSelectAllFiltered"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ allFilteredSelected ? t.browsers.clear : t.browsers.panel.selectAll }}
        </button>
      </div>
    </div>

    <BatchSelectionBar
      :selected-count="selectedExtensions.length"
      :selected-bytes="selectedBytes"
      :selected-label="t.dock.selected"
      :primary-label="removing ? t.browsers.extensions.removing : t.browsers.extensions.removeSelected"
      primary-tone="danger"
      :primary-disabled="selectedExtensions.length === 0 || loading || removing"
      :select-all-label="removableFiltered.length > 0 && !allFilteredSelected ? t.browsers.panel.selectAll : undefined"
      :clear-label="t.browsers.clear"
      :busy="loading || removing"
      @primary="requestRemoveSelected"
      @select-all="toggleSelectAllFiltered"
      @clear="clearSelection"
    />

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="loadExtensions(true)"
      @dismiss="errorMsg = ''"
    />

    <!-- Loading Skeleton -->
    <div v-if="loading && extensions.length === 0" class="rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
      <div class="grid grid-cols-[minmax(0,2fr)_155px_135px_90px_135px] gap-2 px-4 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
        <div class="flex items-center gap-3 min-w-0">
          <SakenCheckbox size="sm" :disabled="true" :checked="false" />
          <span class="truncate">{{ t.browsers.extensions.columns.extension }}</span>
        </div>
        <div class="truncate">{{ t.browsers.extensions.columns.browser }}</div>
        <div class="truncate">{{ t.browsers.extensions.columns.access }}</div>
        <div class="text-right truncate">{{ t.browsers.extensions.columns.size }}</div>
        <div class="text-right truncate">{{ t.browsers.extensions.columns.actions }}</div>
      </div>
      <div v-for="idx in 6" :key="idx" class="px-4 py-3 flex items-center justify-between gap-3">
        <div class="flex items-center gap-3 min-w-0 flex-1">
          <div class="w-4 h-4 rounded sk-skeleton shrink-0" />
          <div class="w-8 h-8 rounded-md sk-skeleton shrink-0" />
          <div class="flex-1 flex flex-col gap-1.5">
            <div class="h-3.5 w-44 rounded sk-skeleton" />
            <div class="h-2.5 w-64 rounded sk-skeleton-subtle" />
          </div>
        </div>
        <div class="h-3.5 w-16 rounded sk-skeleton shrink-0" />
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="filteredExtensions.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
    >
      {{ extensions.length === 0 ? t.browsers.extensions.empty : t.browsers.extensions.noMatch }}
    </div>

    <!-- Extensions Table -->
    <div v-else class="rounded-lg border border-border bg-surface overflow-hidden">
      <div class="grid grid-cols-[minmax(0,2fr)_155px_135px_90px_135px] gap-2 px-4 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
        <div class="flex items-center gap-3 min-w-0">
          <SakenCheckbox
            size="sm"
            :checked="allFilteredSelected"
            :disabled="removableFiltered.length === 0 || removing"
            :title="t.browsers.panel.selectAll"
            @change="toggleSelectAllFiltered"
          />
          <span class="truncate">{{ t.browsers.extensions.columns.extension }}</span>
        </div>
        <div class="truncate">{{ t.browsers.extensions.columns.browser }}</div>
        <div class="truncate">{{ t.browsers.extensions.columns.access }}</div>
        <div class="text-right truncate">{{ t.browsers.extensions.columns.size }}</div>
        <div class="text-right truncate">{{ t.browsers.extensions.columns.actions }}</div>
      </div>

      <div class="divide-y divide-border">
        <div
          v-for="ext in filteredExtensions"
          :key="ext.id"
          :role="ext.removable ? 'checkbox' : undefined"
          :tabindex="ext.removable ? 0 : -1"
          :aria-checked="ext.removable ? selectedIds.has(ext.id) : undefined"
          @mouseenter="inspectExtension(ext)"
          @click="onRowClick(ext, $event)"
          @keydown.enter="onRowKeyDown(ext, $event)"
          @keydown.space="onRowKeyDown(ext, $event)"
          class="sk-virtual-row group grid grid-cols-[minmax(0,2fr)_155px_135px_90px_135px] gap-2 px-4 py-2.5 items-center transition-[background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/40"
          :class="[
            ext.removable ? 'cursor-pointer hover:bg-surfaceHover' : 'opacity-75',
            ext.removable && selectedIds.has(ext.id) ? 'sk-row-selected' : 'sk-row-hover',
          ]"
        >
          <!-- Col 1: Extension -->
          <div class="flex items-center gap-3 min-w-0">
            <SakenCheckbox
              size="sm"
              :interactive="false"
              :disabled="!ext.removable"
              :checked="ext.removable && selectedIds.has(ext.id)"
              class="shrink-0"
            />

            <div class="w-8 h-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
              <img
                v-if="ext.iconDataUri"
                :src="ext.iconDataUri"
                :alt="ext.name"
                loading="lazy"
                @error="clearExtIcon(ext)"
                class="w-6 h-6 object-contain"
              />
              <Puzzle v-else class="w-4 h-4 text-zinc-400" />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2 min-w-0">
                <span class="text-row font-medium text-zinc-100 truncate">{{ ext.name }}</span>
                <span v-if="ext.version" class="font-mono text-micro tabular-nums text-zinc-500 shrink-0">
                  v{{ ext.version }}
                </span>
              </div>
              <div v-if="ext.description" class="text-micro text-zinc-500 truncate mt-0.5">
                {{ ext.description }}
              </div>
            </div>
          </div>

          <!-- Col 2: Browser & Profile -->
          <div class="flex items-center gap-2 min-w-0">
            <img
              v-if="ext.browserIcon"
              :src="ext.browserIcon"
              :alt="ext.browserName"
              loading="lazy"
              class="w-4 h-4 object-contain shrink-0"
            />
            <div class="min-w-0 flex-1">
              <div class="text-xs text-zinc-200 truncate">{{ ext.browserName }}</div>
              <div class="text-micro font-mono text-zinc-500 truncate">{{ ext.profileName }}</div>
            </div>
          </div>

          <!-- Col 3: Access / State Badges -->
          <div class="flex flex-wrap items-center gap-1 min-w-0">
            <span
              v-if="!ext.removable"
              class="text-badge px-1.5 py-0.5 rounded-full border border-border bg-canvas text-zinc-400 shrink-0"
            >
              {{ t.browsers.extensions.policyBadge }}
            </span>
            <span
              v-else-if="ext.highPrivilege"
              class="inline-flex items-center gap-1 text-badge px-1.5 py-0.5 rounded-full border border-amber-500/35 bg-amber-500/10 text-warning-text shrink-0"
            >
              <ShieldAlert class="w-2.5 h-2.5 shrink-0" />
              <span>{{ t.browsers.extensions.highAccessBadge }}</span>
            </span>
            <span
              v-else-if="!ext.enabled"
              class="text-badge px-1.5 py-0.5 rounded-full border border-border bg-canvas text-zinc-400 shrink-0"
            >
              {{ t.browsers.extensions.disabledBadge }}
            </span>
            <span
              v-else
              class="text-badge px-1.5 py-0.5 rounded-full border border-accent/35 bg-accent/10 text-accent-text shrink-0"
            >
              {{ t.browsers.extensions.enabledBadge }}
            </span>
          </div>

          <!-- Col 4: Size -->
          <div class="font-mono text-ui tabular-nums text-zinc-200 text-right truncate">
            {{ ext.sizeBytes > 0 ? formatBytes(ext.sizeBytes) : '—' }}
          </div>

          <!-- Col 5: Actions -->
          <div class="flex items-center justify-end gap-1.5 opacity-85 group-hover:opacity-100 transition-opacity">
            <button
              v-if="ext.installPath"
              type="button"
              :title="t.browsers.extensions.revealBtn"
              @click.stop="revealExtensionFolder(ext)"
              class="inline-flex items-center gap-1 px-2 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
            >
              <FolderOpen class="w-3 h-3" />
              <ExternalLink class="w-2.5 h-2.5 opacity-70" />
            </button>
            <button
              v-if="ext.removable"
              type="button"
              :disabled="removing"
              @click.stop="requestRemoveSingle(ext)"
              class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-red-500/35 bg-red-500/10 text-xs text-red-300 hover:bg-red-500/20 disabled:opacity-40 transition-colors"
            >
              <Trash2 class="w-3 h-3" />
              <span>{{ t.browsers.extensions.removeBtn }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <ConfirmModal
      :open="confirmOpen"
      :title="t.browsers.extensions.confirmTitle"
      :body="t.browsers.extensions.confirmBody"
      :confirm-label="t.browsers.extensions.confirmProceed"
      :cancel-label="t.browsers.confirmCancel"
      tone="danger"
      max-width="lg"
      @cancel="confirmOpen = false; singleConfirmExt = null"
      @confirm="executeRemove"
    >
      <ul class="max-h-48 overflow-y-auto rounded-md border border-border bg-canvas divide-y divide-border text-xs">
        <li
          v-for="item in pendingTargets"
          :key="item.id"
          class="px-3 py-2 flex items-center justify-between gap-2 font-mono text-zinc-300"
        >
          <span class="truncate">{{ item.name }} · {{ item.browserName }} ({{ item.profileName }})</span>
          <span class="shrink-0 text-zinc-400 tabular-nums">{{ formatBytes(item.sizeBytes) }}</span>
        </li>
      </ul>

      <button
        v-if="pendingRunningBrowsers.length > 0"
        type="button"
        role="checkbox"
        :aria-checked="closeRunningBeforeRemove"
        @click="closeRunningBeforeRemove = !closeRunningBeforeRemove"
        class="mt-2.5 w-full text-left group flex items-start gap-2.5 rounded-md border p-3 transition-colors cursor-pointer select-none"
        :class="
          closeRunningBeforeRemove
            ? 'border-amber-500/45 bg-amber-500/10 hover:bg-amber-500/15'
            : 'border-border bg-canvas hover:bg-surfaceHover'
        "
      >
        <SakenCheckbox
          size="sm"
          :interactive="false"
          :checked="closeRunningBeforeRemove"
          class="mt-0.5 shrink-0"
        />
        <div class="min-w-0 flex-1">
          <div class="text-xs font-medium text-zinc-100 flex items-center gap-1.5">
            <AlertTriangle class="w-3.5 h-3.5 text-warning-text shrink-0" />
            <span>
              {{
                t.browsers.closeRunningBeforeClean.replace(
                  '{browsers}',
                  pendingRunningBrowsers.map((b) => b.name).join(', ')
                )
              }}
            </span>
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
      :title-running="t.browsers.extensions.removing"
      :subtitle="t.browsers.subTabs.extensions"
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
      :selected-count="selectedExtensions.length"
      :selected-label="t.dock.selected"
      :selected-bytes="selectedBytes"
      :primary-label="removing ? t.browsers.extensions.removing : t.browsers.extensions.removeSelected"
      primary-tone="danger"
      :primary-disabled="selectedExtensions.length === 0 || loading || removing"
      :busy="loading || removing"
      :secondary-label="removableFiltered.length > 0 ? (allFilteredSelected ? t.browsers.clear : t.browsers.panel.selectAll) : undefined"
      :clear-label="t.browsers.clear"
      :rescan-label="t.browsers.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestRemoveSelected"
      @secondary="toggleSelectAllFiltered"
      @clear="clearSelection"
      @rescan="loadExtensions(true)"
    />
  </section>
</template>
