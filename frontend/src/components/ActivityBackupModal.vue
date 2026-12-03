<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArchiveRestore,
  ChevronDown,
  ChevronRight,
  Clock,
  Download,
  ExternalLink,
  FolderArchive,
  History,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  ClearCleanupHistory,
  DeleteCleanupHistoryEntry,
  DeleteRegistryBackup,
  ExportCleanupHistory,
  GetCleanupHistory,
  ListRegistryBackups,
  OpenBackupFolder,
  PurgeOldRegistryBackups,
  RestoreRegistryBackup,
  RevealInExplorer,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { getMessages, type Locale } from '../i18n'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatBytes } from '../utils/format'
import AuditLogDrawer from './ui/AuditLogDrawer.vue'
import BaseModal from './ui/BaseModal.vue'
import ModalHeader from './ui/ModalHeader.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import SubTabBar from './ui/SubTabBar.vue'

type ManagerTab = 'activity' | 'backups'
type HistoryFilter = 'all' | 'uninstalls' | 'cleanups'

const PURGE_DAYS = 30
const UNINSTALL_OPS = new Set([
  'uninstall',
  'windowsApps',
  'browserExtensions',
  'leftovers',
  'forcedUninstall',
])

const props = withDefaults(
  defineProps<{
    open: boolean
    locale: Locale
    initialTab?: ManagerTab
  }>(),
  {
    initialTab: 'activity',
  }
)

const emit = defineEmits<{
  close: []
}>()

const t = computed(() => getMessages(props.locale))
const activeTab = ref<ManagerTab>(props.initialTab)
const historyFilter = ref<HistoryFilter>('all')
const searchQuery = ref('')
const expandedId = ref<string | null>(null)
const loading = ref(false)
const busy = ref(false)
const errorMsg = ref('')
const exportNotice = ref<{ path: string; count: number } | null>(null)

const summary = ref<system.CleanupHistorySummary | null>(null)
const backups = ref<system.RegistryBackupItem[]>([])

const confirmClearOpen = ref(false)
const confirmPurgeOpen = ref(false)
const confirmRestoreTarget = ref<system.RegistryBackupItem | null>(null)
const confirmDeleteTarget = ref<system.RegistryBackupItem | null>(null)

const entries = computed(() => summary.value?.entries || [])
const oldBackupsCount = computed(
  () => backups.value.filter((item) => item.ageDays >= PURGE_DAYS).length
)

const backupsByName = computed(() => {
  const map = new Map<string, system.RegistryBackupItem>()
  for (const item of backups.value) {
    map.set(item.fileName.toLowerCase(), item)
  }
  return map
})

const managerTabs = computed(() => [
  { id: 'activity', label: t.value.activityModal.tabs.activity, count: entries.value.length, icon: History },
  { id: 'backups', label: t.value.activityModal.tabs.backups, count: backups.value.length, icon: FolderArchive },
])

const filteredEntries = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return entries.value.filter((entry) => {
    const isUninstall = UNINSTALL_OPS.has(entry.operation)
    if (historyFilter.value === 'uninstalls' && !isUninstall) return false
    if (historyFilter.value === 'cleanups' && isUninstall) return false
    if (!q) return true

    const headerMatch = `${operationLabel(entry.operation)} ${entry.subject || ''} ${entry.publisher || ''} ${entry.version || ''} ${entry.backupPath || ''}`
      .toLowerCase()
      .includes(q)
    if (headerMatch) return true

    return (entry.items || []).some((item) =>
      `${item.path} ${item.label || ''} ${item.account || ''}`.toLowerCase().includes(q)
    )
  })
})

watch(
  () => [props.open, props.initialTab] as const,
  ([isOpen, tab]) => {
    if (!isOpen) return
    activeTab.value = tab
    historyFilter.value = 'all'
    searchQuery.value = ''
    expandedId.value = null
    exportNotice.value = null
    void loadAll()
  },
  { immediate: true }
)

async function loadAll() {
  loading.value = true
  errorMsg.value = ''
  try {
    const [histRes, backupsRes] = await Promise.all([
      GetCleanupHistory(),
      ListRegistryBackups(),
    ])
    summary.value = histRes
    backups.value = backupsRes || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

function setManagerTab(id: string) {
  activeTab.value = id === 'backups' ? 'backups' : 'activity'
}

function operationLabel(op: string): string {
  const dict = t.value.activityModal.ops as Record<string, string>
  return dict[op] || op
}

function findMatchingBackup(backupPath?: string): system.RegistryBackupItem | null {
  if (!backupPath) return null
  const base = backupPath.split(/[\\/]/).pop()?.toLowerCase() || ''
  if (!base) return null
  return backupsByName.value.get(base) || null
}

function toggleEntryExpand(entry: system.CleanupHistoryEntry) {
  if (!entry.items || entry.items.length === 0) return
  expandedId.value = expandedId.value === entry.id ? null : entry.id
}

function onEntryKeyDown(entry: system.CleanupHistoryEntry, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  if (!entry.items || entry.items.length === 0) return
  event.preventDefault()
  toggleEntryExpand(entry)
}

function formatDateTime(unixSec: number): string {
  if (!unixSec) return '—'
  return new Date(unixSec * 1000).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function ageLabel(ageDays: number): string {
  if (ageDays <= 0) return t.value.activityModal.ageToday
  return t.value.activityModal.ageDays.replace('{days}', String(ageDays))
}

async function revealPath(path: string) {
  errorMsg.value = ''
  try {
    await RevealInExplorer(path)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleOpenFolder() {
  errorMsg.value = ''
  try {
    await OpenBackupFolder()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleDeleteEntry(id: string) {
  if (!id || busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await DeleteCleanupHistoryEntry(id)
    if (expandedId.value === id) expandedId.value = null
    await loadAll()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function handleExportHistory(format: 'html' | 'json') {
  if (busy.value || entries.value.length === 0) return
  busy.value = true
  errorMsg.value = ''
  exportNotice.value = null
  try {
    const res = await ExportCleanupHistory(format)
    if (!res.cancelled && res.filePath) {
      exportNotice.value = { path: res.filePath, count: res.entryCount }
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmClearHistory() {
  confirmClearOpen.value = false
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await ClearCleanupHistory()
    expandedId.value = null
    exportNotice.value = null
    await loadAll()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmPurgeOld() {
  confirmPurgeOpen.value = false
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await PurgeOldRegistryBackups(PURGE_DAYS)
    await loadAll()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmRestoreBackup() {
  const item = confirmRestoreTarget.value
  confirmRestoreTarget.value = null
  if (!item || busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await RestoreRegistryBackup(item.fileName)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmDeleteBackup() {
  const item = confirmDeleteTarget.value
  confirmDeleteTarget.value = null
  if (!item || busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await DeleteRegistryBackup(item.fileName)
    await loadAll()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="2xl"
    :fixed-height="true"
    :padded="false"
    :close-on-escape="!busy"
    :close-on-backdrop="!busy"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.activityModal.title"
      :subtitle="t.activityModal.subtitle"
      :close-label="t.app.windowControls.close"
      :close-disabled="busy"
      @close="emit('close')"
    >
      <template #icon>
        <FolderArchive v-if="activeTab === 'backups'" class="w-4 h-4 text-accent-text" />
        <History v-else class="w-4 h-4 text-accent-text" />
      </template>
      <template #bottom>
        <SubTabBar
          :model-value="activeTab"
          :tabs="managerTabs"
          @update:model-value="setManagerTab"
        />
      </template>
    </ModalHeader>

    <!-- Error Notice -->
    <div
      v-if="errorMsg"
      class="px-5 py-2.5 border-b border-border bg-danger/10 text-danger-text text-xs font-mono flex items-center gap-2 shrink-0"
    >
      <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ errorMsg }}</span>
    </div>

    <!-- Body -->
    <div
      v-if="loading"
      aria-busy="true"
      :aria-label="t.activityModal.loading"
      class="flex-1 min-h-0 flex flex-col overflow-hidden"
    >
      <div class="h-[2px] w-full bg-accent/15 overflow-hidden pointer-events-none shrink-0">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>

      <template v-if="activeTab === 'activity'">
        <div class="px-5 pt-4 pb-3 grid grid-cols-3 gap-2.5 shrink-0">
          <div
            v-for="idx in 3"
            :key="idx"
            class="rounded-lg border border-border bg-canvas px-3.5 py-2.5 flex flex-col gap-2"
          >
            <div class="h-2.5 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 65}ms` }" />
            <div
              class="h-6 w-20 rounded"
              :class="idx === 1 ? 'sk-skeleton-accent' : 'sk-skeleton'"
              :style="{ '--sk-delay': `${idx * 65}ms` }"
            />
          </div>
        </div>

        <div class="flex-1 min-h-0 overflow-hidden px-5 pb-4 flex flex-col">
          <div class="flex-1 min-h-0 rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
            <div
              v-for="idx in 8"
              :key="idx"
              class="px-3.5 py-2.5 flex items-center justify-between gap-3"
            >
              <div class="min-w-0 flex-1 flex flex-col gap-1.5">
                <div class="flex items-center gap-2">
                  <div class="h-5 w-24 rounded-md sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                  <div
                    class="h-3.5 rounded sk-skeleton-subtle"
                    :style="{ width: `${22 + ((idx * 11) % 22)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                </div>
                <div class="h-2.5 w-48 max-w-full rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
              <div class="flex items-center gap-2.5 shrink-0">
                <div v-if="idx % 2 === 1" class="h-7 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-3.5 w-16 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="px-5 pt-4 pb-3 flex items-center justify-between gap-3 shrink-0">
          <div class="h-3 w-64 max-w-full rounded sk-skeleton-subtle" />
          <div class="flex items-center gap-2 shrink-0">
            <div class="h-8 w-28 rounded-md sk-skeleton-subtle" />
            <div class="h-8 w-24 rounded-md sk-skeleton-subtle" style="--sk-delay: 70ms" />
          </div>
        </div>

        <div class="flex-1 min-h-0 overflow-hidden px-5 pb-4 flex flex-col">
          <div class="flex-1 min-h-0 rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
            <div
              v-for="idx in 8"
              :key="idx"
              class="px-3.5 py-2.5 flex items-center justify-between gap-3"
            >
              <div class="min-w-0 flex-1 flex flex-col gap-1.5">
                <div class="flex items-center gap-2">
                  <div
                    class="h-3.5 rounded sk-skeleton"
                    :style="{ width: `${32 + ((idx * 13) % 28)}%`, '--sk-delay': `${idx * 55}ms` }"
                  />
                  <div class="h-4 w-14 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                </div>
                <div
                  class="h-2.5 rounded sk-skeleton-subtle"
                  :style="{ width: `${55 + ((idx * 9) % 25)}%`, '--sk-delay': `${idx * 55}ms` }"
                />
              </div>
              <div class="flex items-center gap-1.5 shrink-0">
                <div class="h-7 w-20 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-7 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
                <div class="h-7 w-7 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>

    <template v-else-if="activeTab === 'activity'">
      <div class="px-5 pt-4 pb-3 grid grid-cols-3 gap-2.5 shrink-0">
        <div class="rounded-lg border border-border bg-canvas px-3.5 py-2.5">
          <div class="text-micro uppercase tracking-wider text-zinc-500">{{ t.activityModal.stats.lifetimeFreed }}</div>
          <div class="font-mono text-xl font-semibold tabular-nums text-accent-text mt-0.5">
            {{ formatBytes(summary?.totalFreedBytes || 0) }}
          </div>
        </div>
        <div class="rounded-lg border border-border bg-canvas px-3.5 py-2.5">
          <div class="text-micro uppercase tracking-wider text-zinc-500">{{ t.activityModal.stats.sessions }}</div>
          <div class="flex items-baseline gap-2 mt-0.5">
            <span class="font-mono text-xl font-semibold tabular-nums text-zinc-100">
              {{ (summary?.totalSessions || 0).toLocaleString() }}
            </span>
            <span v-if="(summary?.totalUninstalls || 0) > 0" class="font-mono text-micro tabular-nums text-zinc-500">
              {{ t.activityModal.stats.uninstallsSub.replace('{count}', String(summary?.totalUninstalls || 0)) }}
            </span>
          </div>
        </div>
        <div class="rounded-lg border border-border bg-canvas px-3.5 py-2.5">
          <div class="text-micro uppercase tracking-wider text-zinc-500">{{ t.activityModal.stats.itemsRemoved }}</div>
          <div class="font-mono text-xl font-semibold tabular-nums text-zinc-100 mt-0.5">
            {{ (summary?.totalRemovedCount || 0).toLocaleString() }}
          </div>
        </div>
      </div>

      <!-- Filter Pills & Search -->
      <div v-if="entries.length > 0" class="px-5 pb-2.5 flex flex-wrap items-center justify-between gap-2.5 shrink-0">
        <div class="inline-flex items-center p-0.5 rounded-lg border border-border bg-canvas">
          <button
            v-for="flt in ([
              { id: 'all', label: t.activityModal.filters.all },
              { id: 'uninstalls', label: t.activityModal.filters.uninstalls },
              { id: 'cleanups', label: t.activityModal.filters.cleanups },
            ] as const)"
            :key="flt.id"
            type="button"
            @click="historyFilter = flt.id"
            class="h-7 px-2.5 rounded-md text-xs transition-colors"
            :class="
              historyFilter === flt.id
                ? 'bg-zinc-100 text-zinc-950 font-semibold'
                : 'text-zinc-400 hover:text-zinc-200'
            "
          >
            {{ flt.label }}
          </button>
        </div>

        <div class="relative flex-1 min-w-[180px] max-w-[260px]">
          <Search class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="t.activityModal.searchPlaceholder"
            class="w-full h-8 pl-8 pr-2.5 rounded-md border border-border bg-canvas text-xs text-zinc-100 placeholder:text-zinc-500"
          />
        </div>
      </div>

      <div
        v-if="exportNotice"
        class="mx-5 mb-2.5 px-3 py-1.5 rounded-md border border-accent/35 bg-accent/10 text-xs flex items-center justify-between gap-2 shrink-0"
      >
        <span class="font-mono text-micro text-accent-text truncate">
          {{ t.activityModal.exportedNotice.replace('{count}', String(exportNotice.count)) }} — {{ exportNotice.path }}
        </span>
        <button
          type="button"
          @click="revealPath(exportNotice.path)"
          class="inline-flex items-center gap-1 text-micro font-medium text-accent-text hover:underline shrink-0"
        >
          <ExternalLink class="w-3 h-3" />
          <span>{{ t.activityModal.revealBtn }}</span>
        </button>
      </div>

      <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto px-5 pb-4">
        <div
          v-if="entries.length === 0"
          class="h-full min-h-[180px] rounded-lg border border-border bg-canvas flex items-center justify-center px-6 text-center text-xs text-zinc-400"
        >
          {{ t.activityModal.emptyHistory }}
        </div>

        <div
          v-else-if="filteredEntries.length === 0"
          class="h-full min-h-[180px] rounded-lg border border-border bg-canvas flex items-center justify-center px-6 text-center text-xs font-mono text-zinc-400"
        >
          {{ t.activityModal.emptyFiltered }}
        </div>

        <div v-else class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
          <div v-for="entry in filteredEntries" :key="entry.id">
            <div
              :role="(entry.items?.length || 0) > 0 ? 'button' : undefined"
              :tabindex="(entry.items?.length || 0) > 0 ? 0 : undefined"
              @click="toggleEntryExpand(entry)"
              @keydown.enter="onEntryKeyDown(entry, $event)"
              class="px-3.5 py-2.5 flex items-center justify-between gap-3 transition-colors"
              :class="
                (entry.items?.length || 0) > 0
                  ? 'cursor-pointer hover:bg-surfaceHover/60'
                  : 'hover:bg-surfaceHover/40'
              "
            >
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-border bg-surface text-xs font-medium text-zinc-100">
                    <Sparkles class="w-3 h-3 text-accent-text shrink-0" />
                    <span>{{ operationLabel(entry.operation) }}</span>
                  </span>
                  <span v-if="entry.subject" class="text-xs font-medium text-zinc-200 truncate max-w-[200px]">
                    {{ entry.subject }}
                  </span>
                  <span v-if="entry.version" class="font-mono text-micro text-zinc-500">
                    v{{ entry.version }}
                  </span>
                  <span
                    v-if="entry.cancelled"
                    class="text-badge font-mono px-1.5 py-0.2 rounded-full border border-warning/35 bg-warning/10 text-warning-text"
                  >
                    {{ t.activityModal.cancelledTag }}
                  </span>
                  <span
                    v-if="entry.skippedCount > 0"
                    class="text-badge font-mono px-1.5 py-0.2 rounded-full border border-border bg-surface text-zinc-400"
                  >
                    {{ t.activityModal.skippedTag.replace('{count}', String(entry.skippedCount)) }}
                  </span>
                </div>

                <div class="mt-1 flex flex-wrap items-center gap-2 text-micro font-mono text-zinc-500">
                  <Clock class="w-3 h-3 shrink-0" />
                  <span>{{ formatDateTime(entry.timestamp) }}</span>
                  <span>·</span>
                  <span>{{ entry.removedCount.toLocaleString() }} {{ t.activityModal.removedLabel }}</span>
                  <template v-if="entry.publisher">
                    <span>·</span>
                    <span class="truncate max-w-[160px]">{{ entry.publisher }}</span>
                  </template>
                  <template v-if="(entry.items?.length || 0) > 0">
                    <span>·</span>
                    <span class="inline-flex items-center gap-0.5 text-accent-text">
                      <ChevronDown v-if="expandedId === entry.id" class="w-3 h-3" />
                      <ChevronRight v-else class="w-3 h-3" />
                      <span>{{ t.activityModal.detailsCount.replace('{count}', String(entry.items?.length || 0)) }}</span>
                    </span>
                  </template>
                </div>
              </div>

              <div class="flex items-center gap-1.5 shrink-0">
                <button
                  v-if="findMatchingBackup(entry.backupPath)"
                  type="button"
                  :disabled="busy"
                  @click.stop="confirmRestoreTarget = findMatchingBackup(entry.backupPath)"
                  class="inline-flex items-center gap-1 px-2 h-7 rounded border border-accent/40 bg-accent/10 text-micro font-medium text-accent-text hover:bg-accent/20 disabled:opacity-40 transition-colors"
                >
                  <ArchiveRestore class="w-3 h-3" />
                  <span>{{ t.activityModal.restoreBackupBtn }}</span>
                </button>
                <button
                  v-if="entry.backupPath"
                  type="button"
                  @click.stop="revealPath(entry.backupPath)"
                  class="inline-flex items-center gap-1 px-2 h-7 rounded border border-border bg-surface text-micro text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
                >
                  <ExternalLink class="w-3 h-3 text-accent-text" />
                  <span>{{ t.activityModal.revealBackupBtn }}</span>
                </button>
                <span class="font-mono text-xs font-semibold tabular-nums text-accent-text min-w-[66px] text-right">
                  {{ formatBytes(entry.freedBytes) }}
                </span>
                <button
                  type="button"
                  :disabled="busy"
                  @click.stop="handleDeleteEntry(entry.id)"
                  :title="t.activityModal.deleteEntryTooltip"
                  :aria-label="t.activityModal.deleteEntryTooltip"
                  class="p-1.5 h-7 w-7 rounded border border-border bg-surface text-zinc-500 hover:text-danger-text hover:border-danger/40 inline-flex items-center justify-center disabled:opacity-40 transition-colors"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </button>
              </div>
            </div>

            <AuditLogDrawer
              v-if="expandedId === entry.id && (entry.items?.length || 0) > 0"
              :items="entry.items || []"
              :truncated-count="entry.truncatedItems"
              :locale="locale"
            />
          </div>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="px-5 pt-4 pb-3 flex flex-wrap items-center justify-between gap-3 shrink-0">
        <p class="text-xs text-zinc-400 min-w-0 flex-1">{{ t.activityModal.backupInfoNote }}</p>

        <div class="flex items-center gap-2 shrink-0">
          <button
            type="button"
            :disabled="oldBackupsCount === 0 || busy"
            @click="confirmPurgeOpen = true"
            class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-warning/35 bg-warning/10 text-xs font-medium text-warning-text hover:bg-warning/20 disabled:opacity-40 transition-colors"
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>{{ t.activityModal.purgeOldBtn.replace('{days}', String(PURGE_DAYS)) }} ({{ oldBackupsCount }})</span>
          </button>

          <button
            type="button"
            @click="handleOpenFolder"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover transition-colors"
          >
            <ExternalLink class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.activityModal.openFolderBtn }}</span>
          </button>
        </div>
      </div>

      <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto px-5 pb-4">
        <div
          v-if="backups.length === 0"
          class="h-full min-h-[200px] rounded-lg border border-border bg-canvas flex items-center justify-center px-6 text-center text-xs text-zinc-400"
        >
          {{ t.activityModal.emptyBackups }}
        </div>

        <div v-else class="rounded-lg border border-border bg-canvas divide-y divide-border">
          <div
            v-for="item in backups"
            :key="item.fileName"
            class="px-3.5 py-2.5 flex items-center justify-between gap-3 hover:bg-surfaceHover/60 transition-colors"
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs font-medium text-zinc-100 truncate">{{ item.label }}</span>
                <span
                  class="font-mono text-badge px-1.5 py-0.2 rounded-full border shrink-0"
                  :class="
                    item.ageDays >= PURGE_DAYS
                      ? 'border-warning/35 bg-warning/10 text-warning-text'
                      : 'border-border bg-surface text-zinc-400'
                  "
                >
                  {{ ageLabel(item.ageDays) }}
                </span>
              </div>
              <div class="mt-0.5 text-micro font-mono text-zinc-500 truncate select-text" :title="item.path">
                {{ item.fileName }} · {{ formatDateTime(item.modifiedUnix) }} · {{ formatBytes(item.sizeBytes) }}
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                :disabled="busy"
                @click="confirmRestoreTarget = item"
                class="inline-flex items-center gap-1 px-2.5 h-7 rounded border border-accent/40 bg-accent/10 text-micro font-medium text-accent-text hover:bg-accent/20 disabled:opacity-40 transition-colors"
              >
                <ArchiveRestore class="w-3 h-3" />
                <span>{{ t.activityModal.restoreBtn }}</span>
              </button>
              <button
                type="button"
                @click="revealPath(item.path)"
                class="inline-flex items-center gap-1 px-2 h-7 rounded border border-border bg-surface text-micro text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
              >
                <ExternalLink class="w-3 h-3" />
                <span>{{ t.activityModal.revealBtn }}</span>
              </button>
              <button
                type="button"
                :disabled="busy"
                @click="confirmDeleteTarget = item"
                class="p-1.5 h-7 w-7 rounded border border-border bg-surface text-zinc-400 hover:text-danger-text hover:border-danger/40 inline-flex items-center justify-center disabled:opacity-40 transition-colors"
                :title="t.activityModal.deleteBtn"
                :aria-label="t.activityModal.deleteBtn"
              >
                <Trash2 class="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <!-- Shared Pinned Footer -->
    <div class="px-5 py-3 border-t border-border bg-surface flex flex-wrap items-center justify-between gap-2 shrink-0">
      <button
        v-if="!loading && activeTab === 'activity'"
        type="button"
        :disabled="entries.length === 0 || busy"
        @click="confirmClearOpen = true"
        class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-300 hover:text-danger-text hover:border-danger/40 disabled:opacity-40 transition-colors"
      >
        <Trash2 class="w-3.5 h-3.5" />
        <span>{{ t.activityModal.clearHistoryBtn }}</span>
      </button>
      <div v-else />

      <div class="flex items-center gap-2 shrink-0">
        <template v-if="!loading && activeTab === 'activity'">
          <button
            type="button"
            :disabled="entries.length === 0 || busy"
            @click="handleExportHistory('html')"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            <Download class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.activityModal.exportHtmlBtn }}</span>
          </button>
          <button
            type="button"
            :disabled="entries.length === 0 || busy"
            @click="handleExportHistory('json')"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            <Download class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ t.activityModal.exportJsonBtn }}</span>
          </button>
        </template>

        <button
          type="button"
          @click="emit('close')"
          class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
        >
          {{ t.activityModal.closeBtn }}
        </button>
      </div>
    </div>
  </BaseModal>

  <ConfirmModal
    :open="confirmClearOpen"
    :title="t.activityModal.clearConfirmTitle"
    :body="t.activityModal.clearConfirmBody"
    :cancel-label="t.activityModal.cancelBtn"
    :confirm-label="t.activityModal.clearConfirmBtn"
    tone="danger"
    icon="alert"
    @cancel="confirmClearOpen = false"
    @confirm="confirmClearHistory"
  />

  <ConfirmModal
    :open="confirmPurgeOpen"
    :title="t.activityModal.purgeConfirmTitle"
    :body="
      t.activityModal.purgeConfirmBody
        .replace('{count}', String(oldBackupsCount))
        .replace('{days}', String(PURGE_DAYS))
    "
    :cancel-label="t.activityModal.cancelBtn"
    :confirm-label="t.activityModal.purgeConfirmBtn"
    tone="warning"
    icon="alert"
    @cancel="confirmPurgeOpen = false"
    @confirm="confirmPurgeOld"
  />

  <ConfirmModal
    :open="Boolean(confirmRestoreTarget)"
    :title="t.activityModal.restoreConfirmTitle"
    :body="
      t.activityModal.restoreConfirmBody.replace('{name}', confirmRestoreTarget?.fileName || '')
    "
    :cancel-label="t.activityModal.cancelBtn"
    :confirm-label="t.activityModal.restoreConfirmBtn"
    tone="accent"
    icon="shield"
    @cancel="confirmRestoreTarget = null"
    @confirm="confirmRestoreBackup"
  />

  <ConfirmModal
    :open="Boolean(confirmDeleteTarget)"
    :title="t.activityModal.deleteConfirmTitle"
    :body="
      t.activityModal.deleteConfirmBody.replace('{name}', confirmDeleteTarget?.fileName || '')
    "
    :cancel-label="t.activityModal.cancelBtn"
    :confirm-label="t.activityModal.deleteConfirmBtn"
    tone="danger"
    icon="alert"
    @cancel="confirmDeleteTarget = null"
    @confirm="confirmDeleteBackup"
  />
</template>
