<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue'
import { Loader2, RefreshCw, Search, X } from 'lucide-vue-next'
import {
  GetContextMenuItems,
  OpenRegistryKey,
  RemoveContextMenuItem,
  RevealInExplorer,
  SetContextMenuItemEnabled,
} from '../../../wailsjs/go/main/App'
import type { system } from '../../../wailsjs/go/models'
import { useToast } from '../../composables/useToast'
import { getMessages, type Locale } from '../../i18n'
import type { InspectorInfo } from '../InspectorBar.vue'
import ConfirmModal from '../ui/ConfirmModal.vue'
import ErrorBanner from '../ui/ErrorBanner.vue'
import FilterPillBar, { type FilterPillOption } from '../ui/FilterPillBar.vue'
import SystemToggleItemRow, { type ToggleItemBadge } from '../ui/SystemToggleItemRow.vue'
import ToastBanner from '../ui/ToastBanner.vue'

type MenuFilter = 'all' | 'win11' | 'file' | 'folder' | 'background' | 'drive' | 'orphaned'

const props = defineProps<{
  locale: Locale
  isElevated: boolean
}>()

const emit = defineEmits<{
  requireAdmin: [reason: string]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))

const items = ref<system.ContextMenuItem[]>([])
const loading = ref(false)
const busyId = ref('')
const errorMsg = ref('')
const searchQuery = ref('')
const filter = ref<MenuFilter>('all')
const pendingDelete = ref<system.ContextMenuItem | null>(null)
const { toastMessage, showToast } = useToast(2600)

const counts = computed(() => {
  const c = { all: items.value.length, win11: 0, file: 0, folder: 0, background: 0, drive: 0, orphaned: 0 }
  for (const item of items.value) {
    if (item.scope === 'win11') c.win11++
    else if (item.scope === 'file') c.file++
    else if (item.scope === 'folder') c.folder++
    else if (item.scope === 'background') c.background++
    else if (item.scope === 'drive') c.drive++
    if (item.isOrphaned) c.orphaned++
  }
  return c
})

const filterOptions = computed<FilterPillOption[]>(() => [
  { id: 'all', label: t.value.startup.contextMenu.filters.all, count: counts.value.all },
  { id: 'win11', label: t.value.startup.contextMenu.filters.win11, count: counts.value.win11 },
  { id: 'file', label: t.value.startup.contextMenu.filters.file, count: counts.value.file },
  { id: 'folder', label: t.value.startup.contextMenu.filters.folder, count: counts.value.folder },
  { id: 'background', label: t.value.startup.contextMenu.filters.background, count: counts.value.background },
  { id: 'drive', label: t.value.startup.contextMenu.filters.drive, count: counts.value.drive },
  { id: 'orphaned', label: t.value.startup.contextMenu.filters.orphaned, count: counts.value.orphaned },
])

const visibleItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (filter.value === 'orphaned' && !item.isOrphaned) return false
    if (filter.value !== 'all' && filter.value !== 'orphaned' && item.scope !== filter.value) return false
    if (!q) return true
    return `${item.name} ${item.publisher} ${item.registryKey} ${item.binaryPath} ${item.clsid || ''}`.toLowerCase().includes(q)
  })
})

function itemBadges(item: system.ContextMenuItem): ToggleItemBadge[] {
  const scopes = t.value.startup.contextMenu.scopes as Record<string, string>
  const kinds = t.value.startup.contextMenu.kinds as Record<string, string>
  return [
    { label: scopes[item.scope] || item.scope, tone: 'accent' },
    { label: kinds[item.kind] || item.kind, tone: 'neutral' },
    { label: item.hive, tone: item.hive === 'HKCU' ? 'emerald' : 'neutral' },
  ]
}

function inspectItem(item: system.ContextMenuItem) {
  emit('inspect', {
    title: item.name,
    badge: `${item.scope.toUpperCase()} · ${item.hive}`,
    tone: item.isOrphaned ? 'safe' : item.safety === 'caution' ? 'review' : 'neutral',
    summary: item.publisher || item.command || item.clsid || item.kind,
    detail: item.binaryPath || item.registryKey,
  })
}

async function loadItems() {
  loading.value = true
  errorMsg.value = ''
  try {
    items.value = (await GetContextMenuItems()) || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

async function handleToggle(item: system.ContextMenuItem) {
  if (busyId.value || item.safety === 'protected') return
  if (!props.isElevated && item.needsAdmin) {
    emit('requireAdmin', t.value.elevation.contextMenuReason)
    return
  }
  busyId.value = item.id
  emit('busyChange', true)
  errorMsg.value = ''
  const next = !item.enabled
  try {
    await SetContextMenuItemEnabled(item, next)
    item.enabled = next
    showToast(t.value.startup.contextMenu.toggledToast.replace('{name}', item.name))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyId.value = ''
    emit('busyChange', false)
  }
}

function requestDelete(item: system.ContextMenuItem) {
  if (busyId.value || item.safety === 'protected') return
  if (!props.isElevated && item.needsAdmin) {
    emit('requireAdmin', t.value.elevation.contextMenuReason)
    return
  }
  pendingDelete.value = item
}

async function confirmDelete() {
  const target = pendingDelete.value
  pendingDelete.value = null
  if (!target) return
  busyId.value = target.id
  emit('busyChange', true)
  errorMsg.value = ''
  try {
    await RemoveContextMenuItem(target)
    items.value = items.value.filter((entry) => entry.id !== target.id)
    showToast(t.value.startup.contextMenu.deletedToast.replace('{name}', target.name))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyId.value = ''
    emit('busyChange', false)
  }
}

async function handleReveal(item: system.ContextMenuItem) {
  if (!item.binaryPath) return
  try {
    await RevealInExplorer(item.binaryPath)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleOpenRegistry(item: system.ContextMenuItem) {
  if (!item.registryKey) return
  try {
    await OpenRegistryKey(item.registryKey)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

onMounted(() => {
  void loadItems()
})
</script>

<template>
  <div class="flex flex-col gap-4 flex-1 min-h-0">
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="searchQuery"
          type="text"
          :placeholder="t.startup.contextMenu.searchPlaceholder"
          @keydown.escape="searchQuery = ''"
          class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
        />
        <button
          v-if="searchQuery"
          type="button"
          @click="searchQuery = ''"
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
        <FilterPillBar :model-value="filter" :options="filterOptions" @update:model-value="filter = $event as MenuFilter" />

        <button
          type="button"
          :disabled="loading"
          @click="loadItems"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-50"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ t.startup.refresh }}</span>
        </button>
      </div>
    </div>

    <ErrorBanner
      v-if="errorMsg"
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="loadItems"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <div v-if="loading && items.length === 0" class="flex-1 flex items-center justify-center text-xs text-zinc-400 gap-2">
      <Loader2 class="w-4 h-4 animate-spin text-accent-text" />
      <span>{{ t.startup.loading }}</span>
    </div>

    <div v-else-if="visibleItems.length === 0" class="flex-1 flex items-center justify-center text-xs text-zinc-400">
      {{ t.startup.contextMenu.empty }}
    </div>

    <div v-else class="flex-1 min-h-0 overflow-y-auto pr-1 flex flex-col gap-2">
      <SystemToggleItemRow
        v-for="item in visibleItems"
        :key="item.id"
        :title="item.name"
        :subtitle="item.publisher || item.command || item.clsid || ''"
        :path="item.binaryPath || item.registryKey"
        :badges="itemBadges(item)"
        :signature-status="item.signatureStatus"
        :signature-signer="item.signatureSigner"
        :enabled="item.enabled"
        :busy="busyId === item.id"
        :protected-item="item.safety === 'protected'"
        :orphaned="item.isOrphaned"
        :can-reveal="Boolean(item.binaryPath && !item.isOrphaned)"
        :can-open-registry="Boolean(item.registryKey)"
        :can-remove="item.kind !== 'win11'"
        :locale="locale"
        :toggle-aria-label="t.startup.contextMenu.toggleAria"
        :reveal-title="t.startup.contextMenu.revealTitle"
        :registry-title="t.startup.contextMenu.registryTitle"
        :remove-title="t.startup.contextMenu.removeTitle"
        :protected-badge="t.startup.protectedBadge"
        :orphaned-badge="t.badges.orphaned"
        @inspect="inspectItem(item)"
        @reveal="handleReveal(item)"
        @open-registry="handleOpenRegistry(item)"
        @remove="requestDelete(item)"
        @toggle="handleToggle(item)"
      />
    </div>

    <ConfirmModal
      :open="Boolean(pendingDelete)"
      :title="t.startup.contextMenu.confirmTitle"
      :body="t.startup.contextMenu.confirmBody.replace('{name}', pendingDelete?.name || '')"
      :cancel-label="t.startup.cautionCancel"
      :confirm-label="t.startup.contextMenu.confirmBtn"
      tone="danger"
      icon="alert"
      @cancel="pendingDelete = null"
      @confirm="confirmDelete"
    />

    <ToastBanner :message="toastMessage" />
  </div>
</template>
