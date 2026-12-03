<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  Cpu,
  FlaskConical,
  History,
  Loader2,
  Pause,
  Play,
  Save,
  ShieldCheck,
  Square,
  Trash2,
} from 'lucide-vue-next'
import {
  ClearAutoPilotHistory,
  DeleteAutoPilotTask,
  GetAutoPilotState,
  PauseAutoPilotTask,
  RunAutoPilotNow,
  SaveAutoPilotConfig,
  StopAutoPilotRun,
} from '../../../wailsjs/go/main/App'
import { system } from '../../../wailsjs/go/models'
import { useToast } from '../../composables/useToast'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import type { InspectorInfo } from '../InspectorBar.vue'
import ConfirmModal from '../ui/ConfirmModal.vue'
import ErrorBanner from '../ui/ErrorBanner.vue'
import FilterPillBar from '../ui/FilterPillBar.vue'
import FormFieldLabel from '../ui/FormFieldLabel.vue'
import SakenSelect, { type SakenSelectOption } from '../ui/SakenSelect.vue'
import SakenSwitch from '../ui/SakenSwitch.vue'
import SettingToggleRow from '../ui/SettingToggleRow.vue'
import ToastBanner from '../ui/ToastBanner.vue'

interface DraftConfig {
  enabled: boolean
  paused: boolean
  mode: 'audit' | 'clean'
  frequency: 'daily' | 'weekly' | 'monthly'
  dayOfWeek: number
  dayOfMonth: number
  timeOfDay: string
  includeSystemTemp: boolean
  includeObsoleteInstallers: boolean
  skipOnBattery: boolean
  minReclaimMB: number
}

const props = defineProps<{
  locale: Locale
  active: boolean
}>()

const emit = defineEmits<{
  stateChange: [stats: { enabled: boolean; totalLifetimeFreed: number; loading: boolean; busy: boolean }]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const { toastMessage, showToast, clearToast } = useToast(3600)

function defaultDraft(): DraftConfig {
  return {
    enabled: false,
    paused: false,
    mode: 'audit',
    frequency: 'weekly',
    dayOfWeek: 0,
    dayOfMonth: 1,
    timeOfDay: '10:00',
    includeSystemTemp: true,
    includeObsoleteInstallers: true,
    skipOnBattery: true,
    minReclaimMB: 100,
  }
}

const state = ref<system.AutoPilotState | null>(null)
const draft = ref<DraftConfig>(defaultDraft())
const savedSnapshot = ref<string>(JSON.stringify(defaultDraft()))
const loading = ref(false)
const saving = ref(false)
const running = ref(false)
const stopping = ref(false)
const clearing = ref(false)
const confirmDeleteOpen = ref(false)
const errorMsg = ref('')

const isBusy = computed(() => saving.value || running.value || clearing.value)
const isRunningActive = computed(() => running.value || Boolean(state.value?.taskRunning))
const isDirty = computed(() => JSON.stringify(draft.value) !== savedSnapshot.value)

function emitParentState() {
  emit('stateChange', {
    enabled: Boolean(state.value?.config.enabled && !state.value?.config.paused),
    totalLifetimeFreed: state.value?.totalLifetimeFreed ?? 0,
    loading: loading.value,
    busy: isBusy.value,
  })
}

watch(isBusy, (val) => {
  emit('busyChange', val)
  emitParentState()
})

watch(loading, () => {
  emitParentState()
})

function syncDraftFromState(st: system.AutoPilotState) {
  const cfg = st.config
  const next: DraftConfig = {
    enabled: Boolean(cfg.enabled),
    paused: Boolean(cfg.paused),
    mode: cfg.mode === 'clean' ? 'clean' : 'audit',
    frequency: cfg.frequency === 'daily' || cfg.frequency === 'monthly' ? cfg.frequency : 'weekly',
    dayOfWeek: Number.isFinite(cfg.dayOfWeek) ? cfg.dayOfWeek : 0,
    dayOfMonth: Number.isFinite(cfg.dayOfMonth) ? cfg.dayOfMonth : 1,
    timeOfDay: cfg.timeOfDay || '10:00',
    includeSystemTemp: Boolean(cfg.includeSystemTemp),
    includeObsoleteInstallers: Boolean(cfg.includeObsoleteInstallers),
    skipOnBattery: Boolean(cfg.skipOnBattery),
    minReclaimMB: Number.isFinite(cfg.minReclaimMB) ? cfg.minReclaimMB : 100,
  }
  draft.value = next
  savedSnapshot.value = JSON.stringify(next)
}

async function reload() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await GetAutoPilotState()
    state.value = res
    syncDraftFromState(res)
    emitParentState()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

async function persistConfig(showSavedToast = true) {
  if (isBusy.value) return
  if (!draft.value.includeSystemTemp && !draft.value.includeObsoleteInstallers) {
    draft.value.includeSystemTemp = true
  }
  if (!draft.value.enabled) {
    draft.value.paused = false
  }
  saving.value = true
  errorMsg.value = ''
  try {
    const payload = system.AutoPilotConfig.createFrom({
      enabled: draft.value.enabled,
      paused: draft.value.paused,
      mode: draft.value.mode,
      frequency: draft.value.frequency,
      dayOfWeek: draft.value.dayOfWeek,
      dayOfMonth: draft.value.dayOfMonth,
      timeOfDay: draft.value.timeOfDay,
      includeSystemTemp: draft.value.includeSystemTemp,
      includeObsoleteInstallers: draft.value.includeObsoleteInstallers,
      skipOnBattery: draft.value.skipOnBattery,
      minReclaimMB: draft.value.minReclaimMB,
    })
    const res = await SaveAutoPilotConfig(payload)
    state.value = res
    syncDraftFromState(res)
    emitParentState()
    if (showSavedToast) {
      showToast(t.value.quickClean.autopilot.savedToast)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
    await reload()
  } finally {
    saving.value = false
  }
}

async function toggleMasterEnabled() {
  if (isBusy.value) return
  draft.value.enabled = !draft.value.enabled
  if (!draft.value.enabled) {
    draft.value.paused = false
  }
  await persistConfig(true)
}

async function setTaskPaused(nextPaused: boolean) {
  if (isBusy.value) return
  saving.value = true
  errorMsg.value = ''
  try {
    const res = await PauseAutoPilotTask(nextPaused)
    state.value = res
    syncDraftFromState(res)
    emitParentState()
    showToast(nextPaused ? t.value.quickClean.autopilot.pausedToast : t.value.quickClean.autopilot.resumedToast)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
    await reload()
  } finally {
    saving.value = false
  }
}

async function stopActiveRun() {
  if (stopping.value) return
  stopping.value = true
  errorMsg.value = ''
  try {
    await StopAutoPilotRun()
    showToast(t.value.quickClean.autopilot.stoppedToast)
    await reload()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    stopping.value = false
  }
}

async function confirmAndDeleteTask() {
  confirmDeleteOpen.value = false
  if (isBusy.value) return
  saving.value = true
  errorMsg.value = ''
  try {
    const res = await DeleteAutoPilotTask()
    state.value = res
    syncDraftFromState(res)
    emitParentState()
    showToast(t.value.quickClean.autopilot.deletedTaskToast)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
    await reload()
  } finally {
    saving.value = false
  }
}

async function adoptOrphanedTask() {
  draft.value.enabled = true
  draft.value.paused = false
  await persistConfig(true)
}

async function runPass(dryRun: boolean) {
  if (isBusy.value) return
  if (isDirty.value) {
    await persistConfig(false)
    if (errorMsg.value) return
  }
  running.value = true
  errorMsg.value = ''
  try {
    const rec = await RunAutoPilotNow(dryRun)
    if (!dryRun && (rec.freedBytes > 0 || rec.removedFiles > 0)) {
      emit(
        'cleaned',
        system.CleanResult.createFrom({
          removedCount: rec.removedFiles,
          failedCount: 0,
          freedBytes: rec.freedBytes,
          backupPath: '',
          errors: [],
        })
      )
    }
    await reload()
    if (rec.status === 'stopped') {
      showToast(t.value.quickClean.autopilot.stoppedToast)
    } else if (dryRun) {
      showToast(t.value.quickClean.autopilot.dryRunToast.replace('{size}', formatBytes(rec.reclaimableBytes)))
    } else {
      showToast(
        t.value.quickClean.autopilot.runDoneToast
          .replace('{status}', statusLabel(rec.status))
          .replace('{size}', formatBytes(rec.freedBytes > 0 ? rec.freedBytes : rec.reclaimableBytes))
      )
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    running.value = false
  }
}

async function handleClearHistory() {
  if (isBusy.value) return
  clearing.value = true
  errorMsg.value = ''
  try {
    await ClearAutoPilotHistory()
    await reload()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    clearing.value = false
  }
}

function formatDateTime(iso?: string): string {
  if (!iso) return t.value.quickClean.autopilot.notScheduled
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  try {
    return new Intl.DateTimeFormat(props.locale, {
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(d)
  } catch {
    return d.toLocaleString()
  }
}

function statusLabel(status: string): string {
  const dict = t.value.quickClean.autopilot.statuses as Record<string, string>
  return dict[status] || status
}

function triggerLabel(trig: string): string {
  const dict = t.value.quickClean.autopilot.triggers as Record<string, string>
  return dict[trig] || trig
}

function driftMessage(code: string): string {
  const dict = t.value.quickClean.autopilot.drift as Record<string, string>
  return dict[code] || code
}

function statusPillClass(status: string): string {
  switch (status) {
    case 'cleaned':
      return 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400'
    case 'audited':
    case 'dry_run':
      return 'border-sky-500/35 bg-sky-500/10 text-sky-300'
    case 'skipped_battery':
    case 'skipped_threshold':
    case 'stopped':
      return 'border-warning/35 bg-warning/10 text-warning-text'
    case 'error':
      return 'border-danger/40 bg-danger/10 text-danger-text'
    default:
      return 'border-border bg-canvas text-zinc-400'
  }
}

const statusPresentation = computed(() => {
  if (isRunningActive.value) {
    return {
      label: t.value.quickClean.autopilot.statusRunning,
      dotClass: 'bg-sky-400 animate-pulse',
      textClass: 'text-sky-300',
    }
  }
  if (!draft.value.enabled) {
    return {
      label: t.value.quickClean.autopilot.statusOff,
      dotClass: 'bg-zinc-500',
      textClass: 'text-zinc-400',
    }
  }
  if (draft.value.paused) {
    return {
      label: t.value.quickClean.autopilot.statusPaused,
      dotClass: 'bg-amber-400',
      textClass: 'text-warning-text',
    }
  }
  return {
    label: t.value.quickClean.autopilot.statusActive,
    dotClass: 'bg-emerald-400',
    textClass: 'text-emerald-400',
  }
})

const weekdayOptions = computed<SakenSelectOption[]>(() => {
  const w = t.value.quickClean.autopilot.weekdays
  return [
    { value: '0', label: w.sun },
    { value: '1', label: w.mon },
    { value: '2', label: w.tue },
    { value: '3', label: w.wed },
    { value: '4', label: w.thu },
    { value: '5', label: w.fri },
    { value: '6', label: w.sat },
  ]
})

const monthDayOptions = computed<SakenSelectOption[]>(() =>
  Array.from({ length: 28 }, (_, i) => ({
    value: String(i + 1),
    label: String(i + 1),
  }))
)

const thresholdOptions = computed<SakenSelectOption[]>(() => {
  const th = t.value.quickClean.autopilot.thresholds
  return [
    { value: '0', label: th.any },
    { value: '100', label: th.mb100 },
    { value: '250', label: th.mb250 },
    { value: '500', label: th.mb500 },
    { value: '1024', label: th.gb1 },
  ]
})

function updateIncludeTemp(val: boolean) {
  if (!val && !draft.value.includeObsoleteInstallers) {
    draft.value.includeObsoleteInstallers = true
  }
  draft.value.includeSystemTemp = val
}

function updateIncludeInstallers(val: boolean) {
  if (!val && !draft.value.includeSystemTemp) {
    draft.value.includeSystemTemp = true
  }
  draft.value.includeObsoleteInstallers = val
}

function inspectHero() {
  emit('inspect', {
    title: t.value.quickClean.autopilot.title,
    badge: t.value.quickClean.autopilot.zeroRamBadge,
    tone: state.value?.config.enabled && !state.value?.config.paused ? 'safe' : 'neutral',
    summary: t.value.quickClean.autopilot.subtitle,
    detail: state.value?.exePath || undefined,
  })
}

defineExpose({ reload })

onMounted(() => {
  void reload()
})
</script>

<template>
  <section class="min-w-0 flex flex-col gap-4">
    <!-- Hero Status Card -->
    <div
      @mouseenter="inspectHero"
      class="rounded-xl border border-border bg-surface p-4 flex flex-col gap-3.5"
    >
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <div
            class="w-9 h-9 rounded-lg border flex items-center justify-center shrink-0"
            :class="
              draft.enabled && !draft.paused
                ? 'border-accent/35 bg-accent/10 text-accent-text'
                : draft.enabled && draft.paused
                  ? 'border-warning/35 bg-warning/10 text-warning-text'
                  : 'border-border bg-canvas text-zinc-400'
            "
          >
            <CalendarClock class="w-4 h-4" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-sm font-semibold text-zinc-100">{{ t.quickClean.autopilot.title }}</h2>
              <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border border-accent/30 bg-accent/10 font-mono text-badge text-accent-text">
                <Cpu class="w-3 h-3" />
                <span>{{ t.quickClean.autopilot.zeroRamBadge }}</span>
              </span>
            </div>
            <p class="text-xs text-zinc-400 mt-1 leading-relaxed">
              {{ t.quickClean.autopilot.subtitle }}
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <button
            type="button"
            :disabled="isBusy"
            :title="t.quickClean.autopilot.dryRunTooltip"
            @click="runPass(true)"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            <FlaskConical class="w-3.5 h-3.5 text-sky-400" />
            <span>{{ t.quickClean.autopilot.dryRunBtn }}</span>
          </button>

          <button
            type="button"
            :disabled="isBusy"
            :title="t.quickClean.autopilot.runNowTooltip"
            @click="runPass(false)"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            <Loader2 v-if="running" class="w-3.5 h-3.5 animate-spin text-accent-text" />
            <Play v-else class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ running ? t.quickClean.autopilot.runningBtn : t.quickClean.autopilot.runNowBtn }}</span>
          </button>

          <button
            v-if="isRunningActive"
            type="button"
            :disabled="stopping"
            @click="stopActiveRun"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-danger/40 bg-danger/10 text-xs font-medium text-danger-text hover:bg-danger/20 disabled:opacity-40 transition-colors"
          >
            <Square class="w-3 h-3 fill-current" />
            <span>{{ t.quickClean.autopilot.stopBtn }}</span>
          </button>

          <template v-if="state?.taskInstalled || draft.enabled">
            <button
              type="button"
              :disabled="isBusy"
              @click="setTaskPaused(!draft.paused)"
              class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
            >
              <Play v-if="draft.paused" class="w-3.5 h-3.5 text-emerald-400" />
              <Pause v-else class="w-3.5 h-3.5 text-amber-400" />
              <span>{{ draft.paused ? t.quickClean.autopilot.resumeBtn : t.quickClean.autopilot.pauseBtn }}</span>
            </button>

            <button
              type="button"
              :disabled="isBusy"
              :title="t.quickClean.autopilot.deleteTaskBtn"
              @click="confirmDeleteOpen = true"
              class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-400 hover:border-danger/40 hover:bg-danger/10 hover:text-danger-text disabled:opacity-40 transition-colors"
            >
              <Trash2 class="w-3.5 h-3.5" />
              <span>{{ t.quickClean.autopilot.deleteTaskBtn }}</span>
            </button>
          </template>

          <div class="pl-2 ml-1 border-l border-border flex items-center gap-2">
            <SakenSwitch
              :checked="draft.enabled"
              :disabled="isBusy"
              :aria-label="t.quickClean.autopilot.title"
              @toggle="toggleMasterEnabled"
            />
          </div>
        </div>
      </div>

      <div class="pt-3 border-t border-border grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
        <div class="flex flex-col gap-0.5">
          <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.quickClean.autopilot.statusLabel }}</span>
          <div class="flex items-center gap-1.5 font-medium" :class="statusPresentation.textClass">
            <span class="w-2 h-2 rounded-full" :class="statusPresentation.dotClass" />
            <span>{{ statusPresentation.label }}</span>
            <span v-if="state?.taskInstalled" class="font-mono text-badge text-zinc-500">· {{ state.taskName }}</span>
          </div>
        </div>

        <div class="flex flex-col gap-0.5">
          <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.quickClean.autopilot.nextRunLabel }}</span>
          <span class="font-mono tabular-nums text-zinc-200 truncate">
            {{ draft.enabled && !draft.paused ? formatDateTime(state?.nextRunTime) : t.quickClean.autopilot.notScheduled }}
          </span>
        </div>

        <div class="flex flex-col gap-0.5 sm:text-right">
          <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.quickClean.autopilot.lifetimeFreedLabel }}</span>
          <span class="font-mono tabular-nums font-semibold text-accent-text">
            {{ formatBytes(state?.totalLifetimeFreed ?? 0) }}
          </span>
        </div>
      </div>
    </div>

    <!-- External Windows Task Drift Banner -->
    <div
      v-if="state?.taskDrift"
      class="rounded-lg border border-warning/35 bg-warning/10 px-4 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-warning-text"
    >
      <span class="flex items-center gap-2 min-w-0 flex-1">
        <AlertTriangle class="w-4 h-4 shrink-0" />
        <span>{{ driftMessage(state.taskDrift) }}</span>
      </span>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <template v-if="state.taskDrift === 'missing_externally'">
          <button
            type="button"
            :disabled="isBusy"
            @click="persistConfig(true)"
            class="px-3 py-1 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.recreate }}
          </button>
          <button
            type="button"
            :disabled="isBusy"
            @click="confirmAndDeleteTask"
            class="px-3 py-1 rounded border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.turnOff }}
          </button>
        </template>

        <template v-else-if="state.taskDrift === 'disabled_externally'">
          <button
            type="button"
            :disabled="isBusy"
            @click="setTaskPaused(false)"
            class="px-3 py-1 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.reenable }}
          </button>
          <button
            type="button"
            :disabled="isBusy"
            @click="setTaskPaused(true)"
            class="px-3 py-1 rounded border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.keepPaused }}
          </button>
        </template>

        <template v-else-if="state.taskDrift === 'enabled_externally'">
          <button
            type="button"
            :disabled="isBusy"
            @click="setTaskPaused(false)"
            class="px-3 py-1 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.syncActive }}
          </button>
          <button
            type="button"
            :disabled="isBusy"
            @click="setTaskPaused(true)"
            class="px-3 py-1 rounded border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.pauseAgain }}
          </button>
        </template>

        <template v-else-if="state.taskDrift === 'orphaned_task'">
          <button
            type="button"
            :disabled="isBusy"
            @click="confirmAndDeleteTask"
            class="px-3 py-1 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.deleteOrphan }}
          </button>
          <button
            type="button"
            :disabled="isBusy"
            @click="adoptOrphanedTask"
            class="px-3 py-1 rounded border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            {{ t.quickClean.autopilot.driftActions.adopt }}
          </button>
        </template>
      </div>
    </div>

    <!-- Portable Exe Path Mismatch Warning -->
    <div
      v-if="state?.exePathMismatch && state.config.enabled"
      class="rounded-lg border border-warning/35 bg-warning/10 px-4 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-warning-text"
    >
      <span class="flex items-center gap-2 min-w-0">
        <AlertTriangle class="w-4 h-4 shrink-0" />
        <span>{{ t.quickClean.autopilot.mismatchNotice }}</span>
      </span>
      <button
        type="button"
        :disabled="isBusy"
        @click="persistConfig(true)"
        class="px-3 py-1 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 disabled:opacity-40 shrink-0"
      >
        {{ t.quickClean.autopilot.relinkBtn }}
      </button>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="reload"
      @dismiss="errorMsg = ''"
    />

    <ToastBanner :message="toastMessage" @dismiss="clearToast" />

    <!-- 2-Column Config Cards -->
    <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <!-- Schedule & Mode Card -->
      <div class="rounded-xl border border-border bg-surface p-4 flex flex-col gap-4">
        <div class="flex items-center gap-2 text-xs font-semibold text-zinc-100">
          <CalendarClock class="w-4 h-4 text-accent-text" />
          <span>{{ t.quickClean.autopilot.scheduleCardTitle }}</span>
        </div>

        <div class="flex flex-col gap-1.5">
          <FormFieldLabel :label="t.quickClean.autopilot.modeLabel" />
          <FilterPillBar
            :model-value="draft.mode"
            :options="[
              { id: 'audit', label: t.quickClean.autopilot.modes.audit },
              { id: 'clean', label: t.quickClean.autopilot.modes.clean },
            ]"
            :aria-label="t.quickClean.autopilot.modeLabel"
            @update:model-value="draft.mode = $event === 'clean' ? 'clean' : 'audit'"
          />
          <p class="text-micro text-zinc-400 leading-relaxed">
            {{ draft.mode === 'clean' ? t.quickClean.autopilot.modeHints.clean : t.quickClean.autopilot.modeHints.audit }}
          </p>
        </div>

        <div class="flex flex-col gap-1.5">
          <FormFieldLabel :label="t.quickClean.autopilot.frequencyLabel" />
          <FilterPillBar
            :model-value="draft.frequency"
            :options="[
              { id: 'daily', label: t.quickClean.autopilot.frequencies.daily },
              { id: 'weekly', label: t.quickClean.autopilot.frequencies.weekly },
              { id: 'monthly', label: t.quickClean.autopilot.frequencies.monthly },
            ]"
            :aria-label="t.quickClean.autopilot.frequencyLabel"
            @update:model-value="draft.frequency = ($event === 'daily' || $event === 'monthly' ? $event : 'weekly')"
          />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div v-if="draft.frequency === 'weekly'" class="flex flex-col gap-1.5">
            <FormFieldLabel :label="t.quickClean.autopilot.dayOfWeekLabel" />
            <SakenSelect
              :model-value="String(draft.dayOfWeek)"
              :options="weekdayOptions"
              size="md"
              surface="canvas"
              :aria-label="t.quickClean.autopilot.dayOfWeekLabel"
              @update:model-value="draft.dayOfWeek = Number($event)"
            />
          </div>

          <div v-else-if="draft.frequency === 'monthly'" class="flex flex-col gap-1.5">
            <FormFieldLabel :label="t.quickClean.autopilot.dayOfMonthLabel" />
            <SakenSelect
              :model-value="String(draft.dayOfMonth)"
              :options="monthDayOptions"
              size="md"
              surface="canvas"
              :aria-label="t.quickClean.autopilot.dayOfMonthLabel"
              @update:model-value="draft.dayOfMonth = Number($event)"
            />
          </div>

          <div class="flex flex-col gap-1.5">
            <FormFieldLabel :label="t.quickClean.autopilot.timeLabel" />
            <input
              v-model="draft.timeOfDay"
              type="time"
              class="w-full h-9 px-3 rounded-md border border-border bg-canvas text-ui font-mono tabular-nums text-zinc-100 focus:outline-none focus:border-zinc-500"
            />
          </div>
        </div>
      </div>

      <!-- Scope & Safety Guardrails Card -->
      <div class="rounded-xl border border-border bg-surface p-4 flex flex-col gap-4">
        <div class="flex items-center gap-2 text-xs font-semibold text-zinc-100">
          <ShieldCheck class="w-4 h-4 text-accent-text" />
          <span>{{ t.quickClean.autopilot.safetyCardTitle }}</span>
        </div>

        <div class="rounded-lg border border-border bg-canvas/40 divide-y divide-border overflow-hidden">
          <SettingToggleRow
            :model-value="draft.includeSystemTemp"
            :title="t.quickClean.autopilot.includeTempTitle"
            :description="t.quickClean.autopilot.includeTempDesc"
            :badge="t.quickClean.autopilot.safeBadge"
            badge-tone="accent"
            @update:model-value="updateIncludeTemp"
          />
          <SettingToggleRow
            :model-value="draft.includeObsoleteInstallers"
            :title="t.quickClean.autopilot.includeInstallersTitle"
            :description="t.quickClean.autopilot.includeInstallersDesc"
            :badge="t.quickClean.autopilot.recommendedBadge"
            badge-tone="neutral"
            @update:model-value="updateIncludeInstallers"
          />
          <SettingToggleRow
            :model-value="draft.skipOnBattery"
            :title="t.quickClean.autopilot.skipBatteryTitle"
            :description="t.quickClean.autopilot.skipBatteryDesc"
            @update:model-value="draft.skipOnBattery = $event"
          />
        </div>

        <div class="flex flex-col gap-1.5">
          <FormFieldLabel :label="t.quickClean.autopilot.thresholdLabel" />
          <SakenSelect
            :model-value="String(draft.minReclaimMB)"
            :options="thresholdOptions"
            size="md"
            surface="canvas"
            :aria-label="t.quickClean.autopilot.thresholdLabel"
            @update:model-value="draft.minReclaimMB = Number($event)"
          />
        </div>

        <div class="mt-auto pt-1 flex items-center justify-end">
          <button
            type="button"
            :disabled="!isDirty || isBusy"
            @click="persistConfig(true)"
            class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
          >
            <Loader2 v-if="saving" class="w-3.5 h-3.5 animate-spin" />
            <Save v-else class="w-3.5 h-3.5" />
            <span>{{ saving ? t.quickClean.autopilot.savingBtn : t.quickClean.autopilot.saveBtn }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Recent Auto-Pilot Runs Log -->
    <div class="rounded-xl border border-border bg-surface overflow-hidden">
      <div class="px-4 py-3 border-b border-border flex items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-xs font-semibold text-zinc-100">
          <History class="w-4 h-4 text-zinc-400" />
          <span>{{ t.quickClean.autopilot.recentRunsTitle }}</span>
        </div>
        <button
          v-if="(state?.recentRuns?.length ?? 0) > 0"
          type="button"
          :disabled="isBusy"
          @click="handleClearHistory"
          class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md text-xs text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          <Trash2 class="w-3 h-3" />
          <span>{{ t.quickClean.autopilot.clearHistoryBtn }}</span>
        </button>
      </div>

      <div
        v-if="!state?.recentRuns?.length"
        class="px-4 py-8 text-center flex flex-col items-center gap-1.5 text-xs text-zinc-400"
      >
        <CheckCircle2 class="w-5 h-5 text-zinc-500" />
        <span>{{ t.quickClean.autopilot.emptyRuns }}</span>
      </div>

      <div v-else class="divide-y divide-border">
        <div
          v-for="run in state.recentRuns"
          :key="run.id"
          class="px-4 py-2.5 flex flex-wrap items-center justify-between gap-3 text-xs hover:bg-surfaceHover/40 transition-colors"
        >
          <div class="min-w-0 flex-1 flex flex-col gap-0.5">
            <div class="flex flex-wrap items-center gap-2">
              <span
                class="font-mono text-badge px-1.5 py-0.2 rounded-full border shrink-0"
                :class="statusPillClass(run.status)"
              >
                {{ statusLabel(run.status) }}
              </span>
              <span class="font-mono text-badge px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-400 shrink-0">
                {{ triggerLabel(run.trigger) }}
              </span>
              <span class="font-mono tabular-nums text-zinc-300">{{ formatDateTime(run.timestamp) }}</span>
            </div>
            <p v-if="run.error || run.summary" class="text-micro truncate" :class="run.error ? 'text-danger-text' : 'text-zinc-400'">
              {{ run.error || run.summary }}
            </p>
          </div>

          <div class="flex items-center gap-4 shrink-0 font-mono tabular-nums">
            <span class="text-zinc-200 font-medium">
              {{ run.freedBytes > 0 ? formatBytes(run.freedBytes) : formatBytes(run.reclaimableBytes) }}
            </span>
            <span class="text-micro text-zinc-500 w-14 text-right">{{ run.durationMs }} ms</span>
          </div>
        </div>
      </div>
    </div>

    <ConfirmModal
      :open="confirmDeleteOpen"
      :title="t.quickClean.autopilot.deleteConfirmTitle"
      :body="t.quickClean.autopilot.deleteConfirmBody"
      :confirm-label="t.quickClean.autopilot.deleteConfirmBtn"
      :cancel-label="t.quickClean.confirm.cancelBtn"
      tone="danger"
      @confirm="confirmAndDeleteTask"
      @cancel="confirmDeleteOpen = false"
    />
  </section>
</template>
