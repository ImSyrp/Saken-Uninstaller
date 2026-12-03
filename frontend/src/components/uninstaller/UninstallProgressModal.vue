<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { AlertTriangle, CheckCircle2, Clock, FolderSearch, Loader2, Square } from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'
import BaseModal from '../ui/BaseModal.vue'
import type { BatchUninstallRow, UninstallFlowState } from './types'

const props = defineProps<{
  flow: UninstallFlowState | null
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
  continueAfterRestoreFailure: []
  recoverWithLeftoverScan: []
  requestAbort: []
  forceStop: [appId: string]
}>()

const t = computed(() => getMessages(props.locale))
const elapsedSec = ref(0)
let timer: ReturnType<typeof setInterval> | null = null
let startedAt = 0

function stopTimer() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}

watch(
  () => props.flow?.phase,
  (phase) => {
    const active = Boolean(phase && phase !== 'restore_error' && phase !== 'uninstall_error')
    if (active) {
      if (!timer) {
        startedAt = Date.now() - elapsedSec.value * 1000
        timer = setInterval(() => {
          elapsedSec.value = Math.max(0, Math.floor((Date.now() - startedAt) / 1000))
        }, 500)
      }
    } else {
      stopTimer()
      if (!phase) elapsedSec.value = 0
    }
  },
  { immediate: true }
)

onBeforeUnmount(stopTimer)

const formattedElapsed = computed(() => {
  const m = Math.floor(elapsedSec.value / 60)
  const s = elapsedSec.value % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
})

const singleAppHung = computed(() => {
  const f = props.flow
  if (!f || f.mode !== 'single' || f.phase !== 'uninstall') return false
  const limit = f.timeoutSeconds ?? 0
  return limit > 0 && elapsedSec.value >= limit
})

function stageLabel(row: BatchUninstallRow): string {
  const um = t.value.uninstaller.uninstallModal
  switch (row.stage) {
    case 'waiting_msi':
      return um.stageWaitingMsi
    case 'running':
      return um.stageRunning
    case 'hung':
      return um.stageHung
    case 'done':
      return um.stageDone
    case 'terminated':
      return um.stageTerminated
    case 'failed':
      return um.stageFailed
    default:
      return um.stageQueued
  }
}
</script>

<template>
  <BaseModal
    :open="Boolean(flow)"
    :max-width="flow?.mode === 'batch' && (flow.batchRows?.length || 0) > 0 ? 'lg' : 'md'"
    :close-on-escape="flow?.phase === 'restore_error' || flow?.phase === 'uninstall_error'"
    @close="emit('close')"
  >
    <template v-if="flow">
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0">
          <div
            class="h-9 w-9 rounded-md border flex items-center justify-center shrink-0"
            :class="
              flow.phase === 'restore_error' || flow.phase === 'uninstall_error'
                ? 'border-amber-500/40 bg-amber-500/10'
                : 'border-emerald-500/40 bg-emerald-500/10'
            "
          >
            <AlertTriangle
              v-if="flow.phase === 'restore_error' || flow.phase === 'uninstall_error'"
              class="w-5 h-5 text-amber-400"
            />
            <Loader2 v-else class="w-5 h-5 animate-spin text-emerald-400" />
          </div>
          <div class="min-w-0">
            <h3 class="text-sm font-semibold text-zinc-100">{{ t.uninstaller.uninstallModal.progressTitle }}</h3>
            <p class="text-xs text-zinc-300 mt-0.5 truncate font-medium">{{ flow.subject }}</p>
          </div>
        </div>
        <span class="px-2 py-0.5 rounded-full border border-border bg-canvas font-mono text-micro tabular-nums text-zinc-400 shrink-0">
          {{ formattedElapsed }}
        </span>
      </div>

      <div class="rounded-md border border-border bg-canvas p-3 flex flex-col gap-2 text-xs">
        <div v-if="flow.wantRestorePoint || flow.phase === 'restore_error'" class="flex items-center gap-2">
          <CheckCircle2 v-if="flow.restoreDone" class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <AlertTriangle v-else-if="flow.phase === 'restore_error'" class="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <Loader2 v-else-if="flow.phase === 'restore'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span class="text-zinc-300">
            {{ flow.restoreDone ? t.uninstaller.uninstallModal.stepRestoreDone : t.uninstaller.uninstallModal.stepRestorePoint }}
          </span>
        </div>

        <div v-if="flow.wantRegistryBackup" class="flex items-center gap-2">
          <CheckCircle2
            v-if="flow.backupName || flow.phase === 'uninstall' || flow.phase === 'scan' || flow.phase === 'uninstall_error'"
            class="w-3.5 h-3.5 text-emerald-400 shrink-0"
          />
          <Loader2 v-else-if="flow.phase === 'backup'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span v-else class="w-3.5 h-3.5 rounded-full border border-borderStrong shrink-0" />
          <span class="text-zinc-300 truncate">
            {{
              flow.backupName
                ? `${t.uninstaller.uninstallModal.stepBackupDone} ${flow.backupName}`
                : t.uninstaller.uninstallModal.stepBackup
            }}
          </span>
        </div>

        <div class="flex items-center gap-2">
          <CheckCircle2 v-if="flow.phase === 'scan'" class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <AlertTriangle v-else-if="flow.phase === 'uninstall_error'" class="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <Loader2 v-else-if="flow.phase === 'uninstall'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span v-else class="w-3.5 h-3.5 rounded-full border border-borderStrong shrink-0" />
          <span class="text-zinc-300">
            {{ flow.phase === 'scan' ? t.uninstaller.uninstallModal.stepRunningDone : t.uninstaller.uninstallModal.stepRunning }}
          </span>
        </div>

        <div class="flex items-center gap-2">
          <Loader2 v-if="flow.phase === 'scan'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span v-else class="w-3.5 h-3.5 rounded-full border border-borderStrong shrink-0" />
          <span :class="flow.phase === 'scan' ? 'text-emerald-300 font-medium' : 'text-zinc-400'">
            {{ t.uninstaller.uninstallModal.stepScanning }}
          </span>
        </div>
      </div>

      <div
        v-if="flow.mode === 'batch' && (flow.batchRows?.length || 0) > 0"
        class="rounded-md border border-border bg-canvas flex flex-col overflow-hidden"
      >
        <div class="px-3 py-1.5 border-b border-border flex items-center justify-between gap-2 text-micro font-mono text-zinc-400">
          <span>{{ t.uninstaller.uninstallModal.batchParallelHint.replace('{workers}', String(flow.maxConcurrency || 2)) }}</span>
          <span class="tabular-nums">
            {{ flow.batchRows?.filter((r) => r.stage === 'done' || r.stage === 'terminated' || r.stage === 'failed').length || 0 }}/{{ flow.batchRows?.length || 0 }}
          </span>
        </div>
        <div class="sk-table-scroll max-h-48 overflow-y-auto divide-y divide-border">
          <div
            v-for="row in flow.batchRows"
            :key="row.appId"
            class="px-3 py-2 flex items-center justify-between gap-2.5 text-xs"
          >
            <div class="flex items-center gap-2 min-w-0 flex-1">
              <CheckCircle2 v-if="row.stage === 'done'" class="w-3.5 h-3.5 text-accent-text shrink-0" />
              <AlertTriangle v-else-if="row.stage === 'hung' || row.stage === 'failed'" class="w-3.5 h-3.5 text-warning-text shrink-0" />
              <Square v-else-if="row.stage === 'terminated'" class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
              <Loader2 v-else-if="row.stage === 'running'" class="w-3.5 h-3.5 animate-spin text-accent-text shrink-0" />
              <Clock v-else class="w-3.5 h-3.5 text-zinc-500 shrink-0" />

              <span class="truncate text-zinc-200 font-medium">{{ row.appName }}</span>
              <span
                v-if="row.isMsi && row.stage === 'waiting_msi'"
                class="px-1.5 py-0.2 rounded-full border border-border bg-surface font-mono text-badge text-zinc-400 shrink-0"
              >
                MSI
              </span>
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <span
                class="text-micro font-mono tabular-nums"
                :class="
                  row.stage === 'hung'
                    ? 'text-warning-text'
                    : row.stage === 'done'
                      ? 'text-accent-text'
                      : 'text-zinc-400'
                "
              >
                {{ stageLabel(row) }}<template v-if="row.elapsedSec > 0"> · {{ row.elapsedSec }}s</template>
              </span>
              <button
                v-if="row.stage === 'hung'"
                type="button"
                @click="emit('forceStop', row.appId)"
                class="px-2 h-6 rounded border border-warning/40 bg-warning/15 text-micro font-medium text-warning-text hover:bg-warning/25 transition-colors"
              >
                {{ t.uninstaller.uninstallModal.forceStopBtn }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div
        v-if="singleAppHung && flow.app"
        class="rounded-md border border-warning/40 bg-warning/10 px-3 py-2.5 flex items-center justify-between gap-3 text-xs"
      >
        <div class="flex items-center gap-2 min-w-0 text-warning-text">
          <AlertTriangle class="w-4 h-4 shrink-0" />
          <span class="truncate">{{ t.uninstaller.uninstallModal.hungBanner }}</span>
        </div>
        <button
          type="button"
          @click="emit('forceStop', flow.app.id)"
          class="px-2.5 h-7 rounded border border-warning/40 bg-warning/15 text-xs font-medium text-warning-text hover:bg-warning/25 shrink-0 transition-colors"
        >
          {{ t.uninstaller.uninstallModal.forceStopBtn }}
        </button>
      </div>

      <div
        v-if="flow.mode === 'batch' && flow.phase !== 'restore_error' && flow.phase !== 'uninstall_error'"
        class="flex items-center justify-end pt-1"
      >
        <button
          type="button"
          :disabled="Boolean(flow.abortRequested)"
          @click="emit('requestAbort')"
          class="px-3 h-8 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-300 hover:bg-surfaceHover disabled:opacity-50 transition-colors"
        >
          {{
            flow.abortRequested
              ? t.uninstaller.uninstallModal.batchStopping
              : t.uninstaller.uninstallModal.batchStopAfterCurrent
          }}
        </button>
      </div>

      <div
        v-if="flow.phase === 'restore_error'"
        class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 flex flex-col gap-2 text-xs text-warning-text"
      >
        <div class="font-semibold">{{ t.uninstaller.uninstallModal.restoreFailedTitle }}</div>
        <div class="font-mono text-micro break-words">{{ flow.errorMessage }}</div>
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="emit('close')"
            class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
          >
            {{ t.uninstaller.backupPrompt.cancel }}
          </button>
          <button
            type="button"
            @click="emit('continueAfterRestoreFailure')"
            class="px-3.5 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
          >
            {{ t.uninstaller.uninstallModal.continueWithoutRestore }}
          </button>
        </div>
      </div>

      <div
        v-else-if="flow.phase === 'uninstall_error'"
        class="rounded-md border border-red-500/40 bg-red-500/10 p-3 flex flex-col gap-2 text-xs text-red-200"
      >
        <div class="font-semibold">{{ t.uninstaller.uninstallModal.uninstallFailedTitle }}</div>
        <div class="font-mono text-micro break-words">{{ flow.errorMessage }}</div>
        <p class="text-zinc-300">{{ t.uninstaller.uninstallModal.uninstallFailedHint }}</p>
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="emit('close')"
            class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
          >
            {{ t.uninstaller.uninstallModal.closeBtn }}
          </button>
          <button
            type="button"
            @click="emit('recoverWithLeftoverScan')"
            class="inline-flex items-center gap-1.5 px-3.5 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
          >
            <FolderSearch class="w-3.5 h-3.5" />
            <span>{{ t.uninstaller.uninstallModal.scanLeftoversNow }}</span>
          </button>
        </div>
      </div>
    </template>
  </BaseModal>
</template>
