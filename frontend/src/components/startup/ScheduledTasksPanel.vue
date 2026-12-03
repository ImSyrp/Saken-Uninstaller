<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue'
import { Loader2, RefreshCw, Search, ShieldAlert, X } from 'lucide-vue-next'
import {
  DeleteScheduledTask,
  GetScheduledTasksReport,
  RevealInExplorer,
  SetScheduledTaskEnabled,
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

type TaskFilter = 'all' | 'enabled' | 'disabled' | 'orphaned'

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

const tasks = ref<system.ScheduledTaskItem[]>([])
const skippedByAcl = ref(0)
const loading = ref(false)
const busyId = ref('')
const errorMsg = ref('')
const searchQuery = ref('')
const filter = ref<TaskFilter>('all')
const pendingDelete = ref<system.ScheduledTaskItem | null>(null)
const { toastMessage, showToast } = useToast(2600)

const counts = computed(() => {
  let enabled = 0
  let disabled = 0
  let orphaned = 0
  for (const item of tasks.value) {
    if (item.enabled) enabled++
    else disabled++
    if (item.isOrphaned) orphaned++
  }
  return { all: tasks.value.length, enabled, disabled, orphaned }
})

const filterOptions = computed<FilterPillOption[]>(() => [
  { id: 'all', label: t.value.startup.tasks.filters.all, count: counts.value.all },
  { id: 'enabled', label: t.value.startup.tasks.filters.enabled, count: counts.value.enabled },
  { id: 'disabled', label: t.value.startup.tasks.filters.disabled, count: counts.value.disabled },
  { id: 'orphaned', label: t.value.startup.tasks.filters.orphaned, count: counts.value.orphaned },
])

const visibleTasks = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return tasks.value.filter((item) => {
    if (filter.value === 'enabled' && !item.enabled) return false
    if (filter.value === 'disabled' && item.enabled) return false
    if (filter.value === 'orphaned' && !item.isOrphaned) return false
    if (!q) return true
    return `${item.name} ${item.taskPath} ${item.author} ${item.command} ${item.triggerSummary}`.toLowerCase().includes(q)
  })
})

function taskBadges(item: system.ScheduledTaskItem): ToggleItemBadge[] {
  const badges: ToggleItemBadge[] = []
  if (item.triggerSummary) {
    badges.push({ label: item.triggerSummary, tone: 'accent' })
  }
  if (item.folder && item.folder !== '\\') {
    badges.push({ label: item.folder, tone: 'neutral' })
  }
  return badges
}

function inspectTask(item: system.ScheduledTaskItem) {
  emit('inspect', {
    title: item.name,
    badge: item.triggerSummary || undefined,
    tone: item.isOrphaned ? 'safe' : item.safety === 'caution' ? 'review' : 'neutral',
    summary: [item.author, item.description].filter(Boolean).join(' · ') || item.taskPath,
    detail: `${item.taskPath} -> ${item.command} ${item.arguments || ''}`.trim(),
  })
}

async function loadTasks() {
  loading.value = true
  errorMsg.value = ''
  try {
    const report = await GetScheduledTasksReport()
    tasks.value = report?.tasks || []
    skippedByAcl.value = report?.skippedByAcl || 0
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

async function handleToggle(item: system.ScheduledTaskItem) {
  if (busyId.value || item.safety === 'protected') return
  if (!props.isElevated && item.needsAdmin) {
    emit('requireAdmin', t.value.elevation.tasksReason)
    return
  }
  busyId.value = item.id
  emit('busyChange', true)
  errorMsg.value = ''
  const next = !item.enabled
  try {
    await SetScheduledTaskEnabled(item.taskPath, next)
    item.enabled = next
    showToast(t.value.startup.tasks.toggledToast.replace('{name}', item.name))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyId.value = ''
    emit('busyChange', false)
  }
}

function requestDelete(item: system.ScheduledTaskItem) {
  if (busyId.value || item.safety === 'protected') return
  if (!props.isElevated && item.needsAdmin) {
    emit('requireAdmin', t.value.elevation.tasksReason)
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
    await DeleteScheduledTask(target.taskPath)
    tasks.value = tasks.value.filter((tItem) => tItem.id !== target.id)
    showToast(t.value.startup.tasks.deletedToast.replace('{name}', target.name))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyId.value = ''
    emit('busyChange', false)
  }
}

async function handleReveal(item: system.ScheduledTaskItem) {
  if (!item.binaryPath) return
  try {
    await RevealInExplorer(item.binaryPath)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

onMounted(() => {
  void loadTasks()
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
          :placeholder="t.startup.tasks.searchPlaceholder"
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
        <FilterPillBar :model-value="filter" :options="filterOptions" @update:model-value="filter = $event as TaskFilter" />

        <button
          type="button"
          :disabled="loading"
          @click="loadTasks"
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
      @retry="loadTasks"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="!isElevated && skippedByAcl > 0"
      class="shrink-0 rounded-lg border border-warning/35 bg-warning/10 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-warning-text"
    >
      <span class="flex items-center gap-2 min-w-0">
        <ShieldAlert class="w-4 h-4 shrink-0" />
        <span>{{ t.startup.tasks.aclSkippedNotice.replace('{count}', String(skippedByAcl)) }}</span>
      </span>
      <button
        type="button"
        @click="emit('requireAdmin', t.elevation.tasksReason)"
        class="px-2.5 py-1 rounded border border-warning/40 bg-warning/15 text-micro font-medium text-warning-text hover:bg-warning/25 shrink-0"
      >
        {{ t.startup.tasks.elevateToSeeAllBtn }}
      </button>
    </div>

    <div v-if="loading && tasks.length === 0" class="flex-1 flex items-center justify-center text-xs text-zinc-400 gap-2">
      <Loader2 class="w-4 h-4 animate-spin text-accent-text" />
      <span>{{ t.startup.loading }}</span>
    </div>

    <div v-else-if="visibleTasks.length === 0" class="flex-1 flex items-center justify-center text-xs text-zinc-400">
      {{ t.startup.tasks.empty }}
    </div>

    <div v-else class="flex-1 min-h-0 overflow-y-auto pr-1 flex flex-col gap-2">
      <SystemToggleItemRow
        v-for="item in visibleTasks"
        :key="item.id"
        :title="item.name"
        :subtitle="[item.author, item.description].filter(Boolean).join(' · ')"
        :path="`${item.command} ${item.arguments || ''}`.trim()"
        :badges="taskBadges(item)"
        :signature-status="item.signatureStatus"
        :signature-signer="item.signatureSigner"
        :enabled="item.enabled"
        :busy="busyId === item.id"
        :protected-item="item.safety === 'protected'"
        :orphaned="item.isOrphaned"
        :can-reveal="Boolean(item.binaryPath && !item.isOrphaned)"
        :can-remove="true"
        :locale="locale"
        :toggle-aria-label="t.startup.tasks.toggleAria"
        :reveal-title="t.startup.tasks.revealTitle"
        :remove-title="t.startup.tasks.removeTitle"
        :protected-badge="t.startup.protectedBadge"
        :orphaned-badge="t.badges.orphaned"
        @inspect="inspectTask(item)"
        @reveal="handleReveal(item)"
        @remove="requestDelete(item)"
        @toggle="handleToggle(item)"
      />
    </div>

    <ConfirmModal
      :open="Boolean(pendingDelete)"
      :title="t.startup.tasks.confirmTitle"
      :body="t.startup.tasks.confirmBody.replace('{name}', pendingDelete?.name || '')"
      :cancel-label="t.startup.cautionCancel"
      :confirm-label="t.startup.tasks.confirmBtn"
      tone="danger"
      icon="alert"
      @cancel="pendingDelete = null"
      @confirm="confirmDelete"
    />

    <ToastBanner :message="toastMessage" />
  </div>
</template>
