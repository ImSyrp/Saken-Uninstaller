<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  Activity,
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Clock,
  FolderOpen,
  History,
  Play,
  Plus,
  Search,
  Sparkles,
  Square,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  BrowseTargetFile,
  BuildLeftoversFromTrace,
  CancelInstallMonitor,
  DeleteInstallTrace,
  FinishInstallMonitor,
  GetActiveInstallMonitor,
  ListInstallTraces,
  StartInstallMonitor,
} from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import { getMessages, type Locale } from '../i18n'
import { isInteractiveEventTarget } from '../utils/dom'
import AuditLogDrawer from './ui/AuditLogDrawer.vue'
import BaseModal from './ui/BaseModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import FormFieldLabel from './ui/FormFieldLabel.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import ModalHeader from './ui/ModalHeader.vue'
import SubTabBar from './ui/SubTabBar.vue'

type MonitorTab = 'session' | 'traces'

const props = defineProps<{
  open: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
  activeChange: [active: boolean]
  openLeftovers: [payload: { subject: string; items: system.LeftoverItem[]; createBackup?: boolean }]
}>()

const t = computed(() => getMessages(props.locale))
const activeTab = ref<MonitorTab>('session')
const busy = ref(false)
const errorMsg = ref('')
const noticeMsg = ref('')

const appName = ref('')
const installerPath = ref('')
const launchInstaller = ref(true)

const activeSession = ref<system.InstallSnapshotSummary | null>(null)
const latestResult = ref<system.InstallTraceRecord | null>(null)
const traces = ref<system.InstallTraceRecord[]>([])
const searchQuery = ref('')
const expandedTraceId = ref<string | null>(null)
const confirmDeleteTarget = ref<system.InstallTraceRecord | null>(null)

const nowSec = ref(Math.floor(Date.now() / 1000))
let tickTimer: ReturnType<typeof setInterval> | null = null

function syncTimer(running: boolean) {
  if (running) {
    nowSec.value = Math.floor(Date.now() / 1000)
    if (tickTimer === null) {
      tickTimer = setInterval(() => {
        nowSec.value = Math.floor(Date.now() / 1000)
      }, 1000)
    }
  } else if (tickTimer !== null) {
    clearInterval(tickTimer)
    tickTimer = null
  }
}

onBeforeUnmount(() => {
  syncTimer(false)
})

const elapsedClock = computed(() => {
  if (!activeSession.value) return '00:00'
  const sec = Math.max(0, nowSec.value - activeSession.value.startedUnix)
  const mins = Math.floor(sec / 60)
  const rem = sec % 60
  return `${String(mins).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
})

const monitorTabs = computed(() => [
  { id: 'session', label: t.value.installMonitor.tabs.session, icon: Activity },
  { id: 'traces', label: t.value.installMonitor.tabs.traces, count: traces.value.length, icon: History },
])

const filteredTraces = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return traces.value
  return traces.value.filter((tr) => {
    if (`${tr.name} ${tr.installerPath || ''}`.toLowerCase().includes(q)) return true
    return (tr.items || []).some((it) => `${it.path} ${it.valueName || ''}`.toLowerCase().includes(q))
  })
})

function setMonitorTab(id: string) {
  activeTab.value = id === 'traces' ? 'traces' : 'session'
}

function toAuditItems(items?: system.InstallTraceItem[]): system.HistoryRemovedItem[] {
  return (items || []).map((item) =>
    system.HistoryRemovedItem.createFrom({
      kind: item.kind,
      path: item.path,
      label: item.valueName || '',
    })
  )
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

async function refreshState() {
  try {
    const [sessionRes, tracesRes] = await Promise.all([
      GetActiveInstallMonitor(),
      ListInstallTraces(),
    ])
    activeSession.value = sessionRes?.sessionId ? sessionRes : null
    traces.value = tracesRes || []
    emit('activeChange', Boolean(activeSession.value))
    syncTimer(Boolean(activeSession.value))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      syncTimer(false)
      confirmDeleteTarget.value = null
      return
    }
    errorMsg.value = ''
    noticeMsg.value = ''
    void refreshState()
  },
  { immediate: true }
)

async function pickInstaller() {
  errorMsg.value = ''
  try {
    const picked = await BrowseTargetFile()
    if (picked) {
      installerPath.value = picked
      if (!appName.value.trim()) {
        const base = picked.split(/[\\/]/).pop() || ''
        appName.value = base.replace(/\.(exe|msi|lnk)$/i, '')
      }
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleStart() {
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  noticeMsg.value = ''
  latestResult.value = null
  try {
    const summary = await StartInstallMonitor(
      appName.value.trim(),
      installerPath.value.trim(),
      Boolean(installerPath.value.trim() && launchInstaller.value)
    )
    activeSession.value = summary
    emit('activeChange', true)
    syncTimer(true)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function handleFinish() {
  if (busy.value || !activeSession.value) return
  busy.value = true
  errorMsg.value = ''
  noticeMsg.value = ''
  try {
    const rec = await FinishInstallMonitor()
    activeSession.value = null
    latestResult.value = rec
    emit('activeChange', false)
    syncTimer(false)
    await refreshState()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function handleCancelMonitor() {
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await CancelInstallMonitor()
    activeSession.value = null
    emit('activeChange', false)
    syncTimer(false)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function handleCleanTrace(trace: system.InstallTraceRecord) {
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  noticeMsg.value = ''
  try {
    const items = await BuildLeftoversFromTrace(trace.id)
    if (!items || items.length === 0) {
      noticeMsg.value = t.value.installMonitor.noRemainingNotice
      return
    }
    emit('openLeftovers', {
      subject: trace.name,
      items,
      createBackup: true,
    })
    emit('close')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmDeleteTrace() {
  const target = confirmDeleteTarget.value
  confirmDeleteTarget.value = null
  if (!target || busy.value) return
  busy.value = true
  errorMsg.value = ''
  try {
    await DeleteInstallTrace(target.id)
    if (expandedTraceId.value === target.id) expandedTraceId.value = null
    await refreshState()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

function toggleExpandTrace(trace: system.InstallTraceRecord) {
  if (!trace.items || trace.items.length === 0) return
  expandedTraceId.value = expandedTraceId.value === trace.id ? null : trace.id
}

function onTraceKeyDown(trace: system.InstallTraceRecord, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  if (!trace.items || trace.items.length === 0) return
  event.preventDefault()
  toggleExpandTrace(trace)
}

function resetNewSession() {
  latestResult.value = null
  appName.value = ''
  installerPath.value = ''
  noticeMsg.value = ''
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="2xl"
    :fixed-height="true"
    :padded="false"
    :close-on-escape="!busy"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.installMonitor.title"
      :subtitle="t.installMonitor.subtitle"
      :close-label="t.app.windowControls.close"
      :close-disabled="busy"
      @close="emit('close')"
    >
      <template #icon>
        <Activity class="w-4 h-4 text-accent-text" />
      </template>
      <template #bottom>
        <SubTabBar :model-value="activeTab" :tabs="monitorTabs" @update:model-value="setMonitorTab" />
      </template>
    </ModalHeader>

    <div
      v-if="errorMsg"
      class="px-5 py-2.5 border-b border-border bg-danger/10 text-danger-text text-xs font-mono flex items-center gap-2 shrink-0"
    >
      <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ errorMsg }}</span>
    </div>

    <div
      v-if="noticeMsg"
      class="px-5 py-2 border-b border-border bg-warning/10 text-warning-text text-xs font-mono flex items-center gap-2 shrink-0"
    >
      <Sparkles class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ noticeMsg }}</span>
    </div>

    <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-4">
      <template v-if="activeTab === 'session'">
        <!-- Active Monitoring Session -->
        <div v-if="activeSession" class="rounded-lg border border-accent/40 bg-canvas p-5 flex flex-col gap-4">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="inline-block w-2 h-2 rounded-full bg-accent animate-pulse shrink-0" />
                <h3 class="text-sm font-semibold text-zinc-100 truncate">
                  {{ t.installMonitor.activeTitle }} — {{ activeSession.appName }}
                </h3>
              </div>
              <p class="text-xs text-zinc-400 mt-1">{{ t.installMonitor.activeSubtitle }}</p>
            </div>

            <div class="px-3 py-1.5 rounded-md border border-border bg-surface text-right shrink-0">
              <div class="text-badge font-mono uppercase tracking-wider text-zinc-500">{{ t.installMonitor.elapsedLabel }}</div>
              <div class="font-mono text-lg font-semibold tabular-nums text-accent-text">{{ elapsedClock }}</div>
            </div>
          </div>

          <div class="px-3.5 py-2.5 rounded-md border border-border bg-surface text-xs font-mono text-zinc-400">
            {{
              t.installMonitor.baselineLabel
                .replace('{folders}', activeSession.folderCount.toLocaleString())
                .replace('{keys}', activeSession.registryCount.toLocaleString())
            }}
          </div>

          <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
            <button
              type="button"
              :disabled="busy"
              @click="handleCancelMonitor"
              class="px-3.5 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-300 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
            >
              {{ t.installMonitor.cancelBtn }}
            </button>
            <button
              type="button"
              :disabled="busy"
              @click="handleFinish"
              class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40 transition-colors"
            >
              <Square class="w-3.5 h-3.5" />
              <span>{{ t.installMonitor.finishBtn }}</span>
            </button>
          </div>
        </div>

        <!-- Result Diff View -->
        <div v-else-if="latestResult" class="rounded-lg border border-border bg-canvas overflow-hidden flex flex-col">
          <div class="px-4 py-3.5 flex flex-wrap items-center justify-between gap-3">
            <div class="min-w-0 flex-1">
              <div class="text-sm font-semibold text-zinc-100">
                {{ t.installMonitor.resultTitle.replace('{name}', latestResult.name) }}
              </div>
              <div class="mt-1 flex items-center gap-2 text-micro font-mono text-zinc-500">
                <Clock class="w-3 h-3 shrink-0" />
                <span>{{ t.installMonitor.durationSec.replace('{sec}', String(latestResult.durationSec)) }}</span>
                <span>·</span>
                <span>{{ t.installMonitor.itemsCount.replace('{count}', String(latestResult.items?.length || 0)) }}</span>
              </div>
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <button
                type="button"
                @click="resetNewSession"
                class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
              >
                <Plus class="w-3.5 h-3.5" />
                <span>{{ t.installMonitor.newTraceBtn }}</span>
              </button>
              <button
                v-if="(latestResult.items?.length || 0) > 0"
                type="button"
                :disabled="busy"
                @click="handleCleanTrace(latestResult)"
                class="inline-flex items-center gap-1.5 px-3.5 h-8 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40"
              >
                <Sparkles class="w-3.5 h-3.5" />
                <span>{{ t.installMonitor.cleanTracedBtn }}</span>
              </button>
            </div>
          </div>

          <div
            v-if="!latestResult.items || latestResult.items.length === 0"
            class="px-4 py-6 border-t border-border text-center text-xs text-zinc-400"
          >
            {{ t.installMonitor.resultEmpty }}
          </div>
          <AuditLogDrawer
            v-else
            :items="toAuditItems(latestResult.items)"
            :truncated-count="latestResult.truncated"
            :locale="locale"
          />
        </div>

        <!-- Start New Session Form -->
        <form v-else @submit.prevent="handleStart" class="rounded-lg border border-border bg-canvas p-5 flex flex-col gap-4">
          <p class="text-xs text-zinc-400 leading-relaxed">{{ t.installMonitor.idleHint }}</p>

          <div class="flex flex-col gap-1.5">
            <FormFieldLabel for-id="sk-monitor-app-name" :label="t.installMonitor.appNameLabel" />
            <input
              id="sk-monitor-app-name"
              v-model="appName"
              type="text"
              :placeholder="t.installMonitor.appNamePlaceholder"
              class="h-9 px-3 rounded-md border border-border bg-surface text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
            />
          </div>

          <div class="flex flex-col gap-1.5">
            <FormFieldLabel for-id="sk-monitor-installer" :label="t.installMonitor.installerLabel" />
            <div class="flex gap-2">
              <input
                id="sk-monitor-installer"
                v-model="installerPath"
                type="text"
                :placeholder="t.installMonitor.installerPlaceholder"
                class="flex-1 h-9 px-3 rounded-md border border-border bg-surface font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
              />
              <button
                type="button"
                @click="pickInstaller"
                class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover shrink-0"
              >
                <FolderOpen class="w-3.5 h-3.5 text-accent-text" />
                <span>{{ t.installMonitor.browseBtn }}</span>
              </button>
            </div>
          </div>

          <div v-if="installerPath.trim()" class="flex items-center gap-2.5">
            <SakenCheckbox
              :checked="launchInstaller"
              size="sm"
              :aria-label="t.installMonitor.launchCheckbox"
              @toggle="launchInstaller = !launchInstaller"
            />
            <span class="text-xs text-zinc-300">{{ t.installMonitor.launchCheckbox }}</span>
          </div>

          <div class="flex justify-end pt-1">
            <button
              type="submit"
              :disabled="busy || (!appName.trim() && !installerPath.trim())"
              class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40 transition-colors"
            >
              <Play class="w-3.5 h-3.5" />
              <span>{{ t.installMonitor.startBtn }}</span>
            </button>
          </div>
        </form>
      </template>

      <!-- Saved Traces Tab -->
      <template v-else>
        <div v-if="traces.length > 0" class="relative shrink-0">
          <Search class="w-3.5 h-3.5 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="t.installMonitor.searchPlaceholder"
            class="w-full h-9 pl-9 pr-3 rounded-md border border-border bg-canvas text-xs text-zinc-100 placeholder:text-zinc-500"
          />
        </div>

        <div
          v-if="traces.length === 0"
          class="flex-1 min-h-[180px] rounded-lg border border-border bg-canvas flex items-center justify-center px-6 text-center text-xs text-zinc-400"
        >
          {{ t.installMonitor.emptyTraces }}
        </div>

        <div
          v-else-if="filteredTraces.length === 0"
          class="flex-1 min-h-[180px] rounded-lg border border-border bg-canvas flex items-center justify-center px-6 text-center text-xs font-mono text-zinc-400"
        >
          {{ t.installMonitor.emptySearch }}
        </div>

        <div v-else class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
          <div v-for="tr in filteredTraces" :key="tr.id">
            <div
              :role="(tr.items?.length || 0) > 0 ? 'button' : undefined"
              :tabindex="(tr.items?.length || 0) > 0 ? 0 : undefined"
              @click="toggleExpandTrace(tr)"
              @keydown.enter="onTraceKeyDown(tr, $event)"
              class="px-3.5 py-2.5 flex items-center justify-between gap-3 transition-colors"
              :class="(tr.items?.length || 0) > 0 ? 'cursor-pointer hover:bg-surfaceHover/60' : 'hover:bg-surfaceHover/40'"
            >
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="text-xs font-semibold text-zinc-100 truncate">{{ tr.name }}</span>
                  <span class="font-mono text-badge px-1.5 py-0.2 rounded-full border border-border bg-surface text-zinc-400">
                    {{ t.installMonitor.itemsCount.replace('{count}', String(tr.items?.length || 0)) }}
                  </span>
                </div>
                <div class="mt-1 flex flex-wrap items-center gap-2 text-micro font-mono text-zinc-500">
                  <Clock class="w-3 h-3 shrink-0" />
                  <span>{{ formatDateTime(tr.finishedUnix) }}</span>
                  <span>·</span>
                  <span>{{ t.installMonitor.durationSec.replace('{sec}', String(tr.durationSec)) }}</span>
                  <template v-if="(tr.items?.length || 0) > 0">
                    <span>·</span>
                    <span class="inline-flex items-center gap-0.5 text-accent-text">
                      <ChevronDown v-if="expandedTraceId === tr.id" class="w-3 h-3" />
                      <ChevronRight v-else class="w-3 h-3" />
                      <span>{{ t.activityModal.detailsCount.replace('{count}', String(tr.items?.length || 0)) }}</span>
                    </span>
                  </template>
                </div>
              </div>

              <div class="flex items-center gap-1.5 shrink-0">
                <button
                  v-if="(tr.items?.length || 0) > 0"
                  type="button"
                  :disabled="busy"
                  @click.stop="handleCleanTrace(tr)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded border border-accent/40 bg-accent/10 text-micro font-medium text-accent-text hover:bg-accent/20 disabled:opacity-40 transition-colors"
                >
                  <Sparkles class="w-3 h-3" />
                  <span>{{ t.installMonitor.cleanTracedBtn }}</span>
                </button>
                <button
                  type="button"
                  :disabled="busy"
                  @click.stop="confirmDeleteTarget = tr"
                  :title="t.installMonitor.deleteTooltip"
                  :aria-label="t.installMonitor.deleteTooltip"
                  class="p-1.5 h-7 w-7 rounded border border-border bg-surface text-zinc-400 hover:text-danger-text hover:border-danger/40 inline-flex items-center justify-center disabled:opacity-40 transition-colors"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </button>
              </div>
            </div>

            <AuditLogDrawer
              v-if="expandedTraceId === tr.id && (tr.items?.length || 0) > 0"
              :items="toAuditItems(tr.items)"
              :truncated-count="tr.truncated"
              :locale="locale"
            />
          </div>
        </div>
      </template>
    </div>

    <div class="px-5 py-3 border-t border-border bg-surface flex justify-end shrink-0">
      <button
        type="button"
        @click="emit('close')"
        class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
      >
        {{ t.installMonitor.closeBtn }}
      </button>
    </div>
  </BaseModal>

  <ConfirmModal
    :open="Boolean(confirmDeleteTarget)"
    :title="t.installMonitor.deleteConfirmTitle"
    :body="t.installMonitor.deleteConfirmBody.replace('{name}', confirmDeleteTarget?.name || '')"
    :cancel-label="t.installMonitor.cancelBtn"
    :confirm-label="t.activityModal.deleteBtn"
    tone="danger"
    icon="alert"
    @cancel="confirmDeleteTarget = null"
    @confirm="confirmDeleteTrace"
  />
</template>
