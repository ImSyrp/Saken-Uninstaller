<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowRight,
  ArrowRightLeft,
  CheckCircle2,
  FolderOpen,
  HardDrive,
  Loader2,
  RotateCcw,
  ShieldAlert,
  Square,
  Trash2,
} from 'lucide-vue-next'
import {
  BrowseTargetFolder,
  CancelAppMove,
  ListDriveVolumes,
  ListMovedApps,
  MoveAppFolder,
  PreviewAppMove,
  RemoveMovedAppRecord,
  RestoreMovedApp,
  RevealInExplorer,
} from '../../../wailsjs/go/main/App'
import { EventsOn } from '../../../wailsjs/runtime/runtime'
import { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import BaseModal from '../ui/BaseModal.vue'
import DriveCapacityBar from '../ui/DriveCapacityBar.vue'
import ErrorBanner from '../ui/ErrorBanner.vue'
import FilterPillBar from '../ui/FilterPillBar.vue'
import FormFieldLabel from '../ui/FormFieldLabel.vue'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import SakenSelect, { type SakenSelectOption } from '../ui/SakenSelect.vue'
import ModalHeader from '../ui/ModalHeader.vue'

type MoverTab = 'move' | 'moved'

interface AppMoveProgressEvent {
  stage: string
  message?: string
  copiedFiles: number
  totalFiles: number
  copiedBytes: number
  totalBytes: number
  percent: number
}

const props = withDefaults(
  defineProps<{
    open: boolean
    locale: Locale
    apps: system.InstalledApp[]
    initialApp?: system.InstalledApp | null
    isElevated: boolean
  }>(),
  {
    initialApp: null,
  }
)

const emit = defineEmits<{
  close: []
  moved: [result: system.AppMoveResult]
  restored: [result: system.AppMoveResult]
  requireAdmin: [reason: string]
  busyChange: [active: boolean]
  notice: [message: string]
}>()

const t = computed(() => getMessages(props.locale))

const activeTab = ref<MoverTab>('move')
const drives = ref<system.DriveVolumeInfo[]>([])
const movedApps = ref<system.MovedAppRecord[]>([])
const selectedAppId = ref('')
const selectedDriveRoot = ref('')
const targetRoot = ref('')
const stopProcesses = ref(true)

const preview = ref<system.AppMovePreview | null>(null)
const previewLoading = ref(false)
const moving = ref(false)
const cancelling = ref(false)
const restoringId = ref('')
const errorMsg = ref('')
const progress = ref<AppMoveProgressEvent | null>(null)

let previewTimer: ReturnType<typeof setTimeout> | null = null
let previewSeq = 0
let stopProgressListener: (() => void) | null = null

const isBusy = computed(() => moving.value || Boolean(restoringId.value))

watch(isBusy, (active) => {
  emit('busyChange', active)
})

const movableApps = computed(() => {
  return [...props.apps]
    .filter((app) => Boolean(app.openLocation) && !app.isOrphaned && !app.isSystemComponent)
    .sort((a, b) => (b.sizeBytes || 0) - (a.sizeBytes || 0) || a.name.localeCompare(b.name))
})

const selectedApp = computed(() => {
  return movableApps.value.find((app) => app.id === selectedAppId.value) ?? null
})

const appSelectOptions = computed<SakenSelectOption[]>(() => {
  return movableApps.value.map((app) => ({
    value: app.id,
    label: app.name,
    badge: app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : undefined,
  }))
})

const tabOptions = computed(() => [
  { id: 'move', label: t.value.uninstaller.appMover.tabs.move },
  { id: 'moved', label: t.value.uninstaller.appMover.tabs.moved, count: movedApps.value.length },
])

const recommendedDriveLetter = computed(() => {
  const srcDrive = preview.value?.sourceDrive || ''
  let best: system.DriveVolumeInfo | null = null
  for (const d of drives.value) {
    if (!d.supportsJunction) continue
    if (srcDrive && d.letter.toUpperCase() === srcDrive.toUpperCase()) continue
    if (!best || d.freeBytes > best.freeBytes) best = d
  }
  return best?.letter || ''
})

function syncDefaultTargetRoot(sourcePath: string) {
  const srcDrive = sourcePath.slice(0, 2).toUpperCase()
  const nonSource = drives.value
    .filter((d) => d.supportsJunction && d.letter.toUpperCase() !== srcDrive)
    .sort((a, b) => b.freeBytes - a.freeBytes)
  const fallback = drives.value.find((d) => d.supportsJunction)
  const chosen = nonSource[0] || fallback
  if (chosen) {
    selectedDriveRoot.value = chosen.rootPath
    targetRoot.value = `${chosen.rootPath}SakenMovedApps`
  }
}

async function refreshInventory() {
  errorMsg.value = ''
  try {
    const [volList, movedList] = await Promise.all([ListDriveVolumes(), ListMovedApps()])
    drives.value = volList || []
    movedApps.value = movedList || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function schedulePreview() {
  if (previewTimer) {
    clearTimeout(previewTimer)
    previewTimer = null
  }
  const app = selectedApp.value
  if (!app || !app.openLocation) {
    preview.value = null
    return
  }
  previewLoading.value = true
  previewTimer = setTimeout(async () => {
    const seq = ++previewSeq
    try {
      const res = await PreviewAppMove(
        system.AppMoveRequest.createFrom({
          appId: app.id,
          appName: app.name,
          publisher: app.publisher,
          sourcePath: app.openLocation,
          targetRoot: targetRoot.value.trim(),
          stopProcesses: stopProcesses.value,
        })
      )
      if (seq === previewSeq) {
        preview.value = res
      }
    } catch (err) {
      if (seq === previewSeq) {
        errorMsg.value = err instanceof Error ? err.message : String(err)
      }
    } finally {
      if (seq === previewSeq) {
        previewLoading.value = false
      }
    }
  }, 150)
}

function attachProgressListener() {
  if (stopProgressListener) return
  stopProgressListener = EventsOn('appmover:progress', (evt: AppMoveProgressEvent) => {
    progress.value = evt
  })
}

function detachProgressListener() {
  if (stopProgressListener) {
    stopProgressListener()
    stopProgressListener = null
  }
}

watch(
  () => props.open,
  async (isOpen) => {
    if (!isOpen) {
      detachProgressListener()
      return
    }
    attachProgressListener()
    progress.value = null
    errorMsg.value = ''
    await refreshInventory()

    if (props.initialApp && movableApps.value.some((a) => a.id === props.initialApp?.id)) {
      activeTab.value = 'move'
      selectedAppId.value = props.initialApp.id
    } else if (!selectedAppId.value && movableApps.value.length > 0) {
      selectedAppId.value = movableApps.value[0].id
    } else if (movableApps.value.length === 0 && movedApps.value.length > 0) {
      activeTab.value = 'moved'
    }

    if (selectedApp.value?.openLocation) {
      syncDefaultTargetRoot(selectedApp.value.openLocation)
    }
    schedulePreview()
  },
  { immediate: true }
)

watch(selectedAppId, () => {
  if (!props.open) return
  if (selectedApp.value?.openLocation) {
    syncDefaultTargetRoot(selectedApp.value.openLocation)
  }
  schedulePreview()
})

watch(targetRoot, () => {
  if (!props.open) return
  schedulePreview()
})

onBeforeUnmount(() => {
  if (previewTimer) clearTimeout(previewTimer)
  detachProgressListener()
})

function handleSelectDrive(drive: system.DriveVolumeInfo) {
  if (!drive.supportsJunction || isBusy.value) return
  selectedDriveRoot.value = drive.rootPath
  targetRoot.value = `${drive.rootPath}SakenMovedApps`
}

async function handleBrowseTarget() {
  if (isBusy.value) return
  try {
    const picked = await BrowseTargetFolder()
    if (picked) {
      selectedDriveRoot.value = `${picked.slice(0, 2).toUpperCase()}\\`
      targetRoot.value = picked
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleExecuteMove() {
  const app = selectedApp.value
  const pv = preview.value
  if (!app || !pv || !pv.canMove || isBusy.value) return
  if (pv.needsAdmin && !props.isElevated) {
    emit('requireAdmin', t.value.elevation.appMoverReason)
    return
  }

  errorMsg.value = ''
  moving.value = true
  cancelling.value = false
  progress.value = { stage: 'validating', copiedFiles: 0, totalFiles: 0, copiedBytes: 0, totalBytes: 0, percent: 0 }
  try {
    const res = await MoveAppFolder(
      system.AppMoveRequest.createFrom({
        appId: app.id,
        appName: app.name,
        publisher: app.publisher,
        sourcePath: app.openLocation,
        targetRoot: targetRoot.value.trim(),
        stopProcesses: stopProcesses.value,
      })
    )
    await refreshInventory()
    emit('moved', res)
    if (res.warning) {
      errorMsg.value = res.warning
    } else {
      emit('notice', t.value.uninstaller.appMover.movedToast.replace('{name}', res.record.appName))
    }
    activeTab.value = 'moved'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    moving.value = false
    cancelling.value = false
  }
}

async function handleCancelTransfer() {
  if (!isBusy.value || cancelling.value) return
  cancelling.value = true
  try {
    await CancelAppMove()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
    cancelling.value = false
  }
}

async function handleRemoveBrokenRecord(rec: system.MovedAppRecord) {
  if (isBusy.value) return
  errorMsg.value = ''
  try {
    await RemoveMovedAppRecord(rec.id)
    await refreshInventory()
    emit('notice', t.value.uninstaller.appMover.removedRecordToast.replace('{name}', rec.appName))
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleRestore(rec: system.MovedAppRecord) {
  if (isBusy.value) return
  errorMsg.value = ''
  restoringId.value = rec.id
  cancelling.value = false
  progress.value = { stage: 'validating', copiedFiles: 0, totalFiles: 0, copiedBytes: 0, totalBytes: 0, percent: 0 }
  try {
    const res = await RestoreMovedApp(rec.id, stopProcesses.value)
    await refreshInventory()
    emit('restored', res)
    if (res.warning) {
      errorMsg.value = res.warning
    } else {
      emit('notice', t.value.uninstaller.appMover.restoredToast.replace('{name}', rec.appName))
    }
  } catch (err) {
    const raw = err instanceof Error ? err.message : String(err)
    if (!props.isElevated && raw.toLowerCase().includes('administrator')) {
      emit('requireAdmin', t.value.elevation.appMoverReason)
    } else {
      errorMsg.value = raw
    }
  } finally {
    restoringId.value = ''
    cancelling.value = false
  }
}

async function handleReveal(path: string) {
  try {
    await RevealInExplorer(path)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function stageLabel(stage: string): string {
  const stages = t.value.uninstaller.appMover.stages as Record<string, string>
  return stages[stage] || stage
}

function handleClose() {
  if (isBusy.value) return
  emit('close')
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="3xl"
    :fixed-height="true"
    :padded="false"
    :close-on-escape="!isBusy"
    :close-on-backdrop="!isBusy"
    @close="handleClose"
  >
    <ModalHeader
      :title="t.uninstaller.appMover.title"
      :subtitle="t.uninstaller.appMover.subtitle"
      :close-label="t.app.windowControls.close"
      :close-disabled="isBusy"
      @close="handleClose"
    >
      <template #icon>
        <ArrowRightLeft class="w-4 h-4 text-accent-text" />
      </template>
      <template #bottom>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <FilterPillBar v-model="activeTab" :options="tabOptions" />
          <span v-if="previewLoading" class="inline-flex items-center gap-1.5 text-micro text-zinc-400 font-mono">
            <Loader2 class="w-3.5 h-3.5 animate-spin text-accent-text" />
          </span>
        </div>
      </template>
    </ModalHeader>

    <div class="sk-table-scroll p-5 overflow-y-auto flex-1 min-h-0 flex flex-col gap-4">
      <ErrorBanner
        v-if="errorMsg"
        :message="errorMsg"
        :locale="locale"
        :is-elevated="isElevated"
        :can-elevate="true"
        @require-admin="emit('requireAdmin', $event)"
        @dismiss="errorMsg = ''"
      />

      <!-- Live Transfer Progress -->
      <div v-if="isBusy && progress" class="rounded-lg border border-accent/35 bg-accent/10 p-3.5 flex flex-col gap-2">
        <div class="flex items-center justify-between gap-2 text-xs">
          <span class="inline-flex items-center gap-2 font-medium text-accent-text">
            <Loader2 class="w-3.5 h-3.5 animate-spin" />
            <span>{{ stageLabel(progress.stage) }}</span>
          </span>
          <div class="flex items-center gap-2">
            <span class="font-mono tabular-nums text-zinc-200">{{ progress.percent }}%</span>
            <button
              v-if="progress.stage === 'copying' || progress.stage === 'validating' || progress.stage === 'stopping_processes'"
              type="button"
              :disabled="cancelling"
              @click="handleCancelTransfer"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-danger/40 bg-danger/10 text-micro font-medium text-danger-text hover:bg-danger/20 disabled:opacity-50"
            >
              <Square class="w-2.5 h-2.5" />
              <span>{{ cancelling ? t.uninstaller.appMover.cancellingBtn : t.uninstaller.appMover.cancelMoveBtn }}</span>
            </button>
          </div>
        </div>
        <div class="h-1.5 w-full rounded-full bg-canvas overflow-hidden">
          <div class="h-full bg-accent transition-[width] duration-150" :style="{ width: `${progress.percent}%` }" />
        </div>
        <div class="flex items-center justify-between gap-2 text-micro text-zinc-400 font-mono tabular-nums">
          <span class="truncate">{{ progress.message }}</span>
          <span v-if="progress.totalFiles > 0">
            {{ progress.copiedFiles }} / {{ progress.totalFiles }} · {{ formatBytes(progress.copiedBytes) }} / {{ formatBytes(progress.totalBytes) }}
          </span>
        </div>
      </div>

      <!-- TAB 1: Move Application Folder -->
      <template v-if="activeTab === 'move'">
        <div v-if="movableApps.length === 0" class="py-10 text-center text-xs text-zinc-400">
          {{ t.uninstaller.appMover.noMovableApps }}
        </div>

        <template v-else>
          <div class="flex flex-col gap-1.5">
            <FormFieldLabel :label="t.uninstaller.appMover.selectAppLabel" />
            <SakenSelect
              v-model="selectedAppId"
              :options="appSelectOptions"
              :disabled="isBusy"
              size="md"
              surface="canvas"
            />
            <div
              v-if="selectedApp"
              class="text-micro font-mono text-zinc-400 bg-canvas border border-border rounded-md px-2.5 py-1.5 flex items-center justify-between gap-2"
            >
              <span class="truncate" :title="selectedApp.openLocation">
                <span class="text-zinc-500 mr-1.5">{{ t.uninstaller.appMover.sourceFolderLabel }}:</span>
                {{ selectedApp.openLocation }}
              </span>
              <span v-if="selectedApp.sizeBytes > 0" class="shrink-0 text-zinc-200 tabular-nums">
                {{ formatBytes(selectedApp.sizeBytes) }}
              </span>
            </div>
          </div>

          <!-- Target Volumes Grid -->
          <div class="flex flex-col gap-2">
            <FormFieldLabel :label="t.uninstaller.appMover.targetDriveLabel" />
            <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
              <DriveCapacityBar
                v-for="drive in drives"
                :key="drive.letter"
                :drive="drive"
                :disabled="isBusy"
                :selected="targetRoot.toUpperCase().startsWith(drive.letter.toUpperCase())"
                :projected-add-bytes="preview?.sourceBytes || selectedApp?.sizeBytes || 0"
                :source-badge="preview?.sourceDrive?.toUpperCase() === drive.letter.toUpperCase() ? t.uninstaller.appMover.sourceDriveBadge : ''"
                :recommended-badge="recommendedDriveLetter === drive.letter ? t.uninstaller.appMover.recommendedBadge : ''"
                :unsupported-badge="t.uninstaller.appMover.unsupportedFsBadge"
                @select="handleSelectDrive"
              />
            </div>
          </div>

          <!-- Custom Target Base Folder -->
          <div class="flex flex-col gap-1.5">
            <FormFieldLabel for-id="sk-mover-target-root" :label="t.uninstaller.appMover.targetFolderLabel" />
            <div class="flex items-center gap-2">
              <input
                id="sk-mover-target-root"
                v-model="targetRoot"
                type="text"
                :disabled="isBusy"
                class="flex-1 h-9 px-3 rounded-md border border-border bg-canvas text-xs font-mono text-zinc-200 focus:outline-none focus:border-accent/60"
              />
              <button
                type="button"
                :disabled="isBusy"
                @click="handleBrowseTarget"
                class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 shrink-0"
              >
                <FolderOpen class="w-3.5 h-3.5 text-zinc-400" />
                <span>{{ t.uninstaller.appMover.browseBtn }}</span>
              </button>
            </div>
          </div>

          <!-- Pre-Flight Summary Card -->
          <div v-if="preview" class="rounded-lg border border-border bg-canvas p-3.5 flex flex-col gap-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
              <span class="font-semibold text-zinc-200">{{ t.uninstaller.appMover.previewSummary }}</span>
              <span class="font-mono text-micro tabular-nums text-zinc-400">
                {{ formatBytes(preview.sourceBytes) }} · {{ t.uninstaller.appMover.filesCount.replace('{count}', String(preview.fileCount)) }}
              </span>
            </div>

            <div class="flex items-center gap-2 text-micro font-mono text-zinc-300 bg-surface rounded px-2.5 py-1.5 border border-border">
              <span class="truncate flex-1">{{ preview.sourcePath }}</span>
              <ArrowRight class="w-3.5 h-3.5 text-accent-text shrink-0" />
              <span class="truncate flex-1 text-accent-text">{{ preview.targetPath || '—' }}</span>
            </div>

            <div v-if="preview.targetFreeBytes > 0" class="flex items-center justify-between text-micro font-mono">
              <span class="text-zinc-400">{{ t.uninstaller.appMover.freeAfterLabel }}</span>
              <span class="tabular-nums" :class="preview.enoughSpace ? 'text-emerald-400' : 'text-danger-text'">
                {{ formatBytes(Math.max(0, preview.targetFreeBytes - preview.sourceBytes)) }}
              </span>
            </div>

            <div
              v-if="preview.blockReason"
              class="rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger-text flex items-center gap-2"
            >
              <AlertTriangle class="w-4 h-4 shrink-0" />
              <span>{{ preview.blockReason }}</span>
            </div>

            <div
              v-else-if="preview.needsAdmin && !isElevated"
              class="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300 flex items-center justify-between gap-2"
            >
              <span class="flex items-center gap-2">
                <ShieldAlert class="w-4 h-4 shrink-0" />
                <span>{{ t.uninstaller.appMover.needsAdminNotice }}</span>
              </span>
              <button
                type="button"
                @click="emit('requireAdmin', t.elevation.appMoverReason)"
                class="px-2.5 py-1 rounded border border-amber-400/50 bg-amber-500/20 text-micro font-medium text-amber-200 hover:bg-amber-500/30 shrink-0"
              >
                {{ t.elevation.confirmBtn }}
              </button>
            </div>

            <div
              v-for="warnCode in preview.warnings || []"
              :key="warnCode"
              class="rounded-md border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning-text flex items-start gap-2 leading-relaxed"
            >
              <AlertTriangle class="w-4 h-4 mt-0.5 shrink-0" />
              <span>
                {{
                  warnCode === 'anticheat'
                    ? t.uninstaller.appMover.anticheatWarning
                    : t.uninstaller.appMover.removableDriveWarning
                }}
              </span>
            </div>
          </div>

          <label class="flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
            <SakenCheckbox
              :checked="stopProcesses"
              :disabled="isBusy"
              size="sm"
              :aria-label="t.uninstaller.appMover.stopProcessesLabel"
              @toggle="stopProcesses = !stopProcesses"
            />
            <span>{{ t.uninstaller.appMover.stopProcessesLabel }}</span>
          </label>
        </template>
      </template>

      <!-- TAB 2: Moved Apps & Restore -->
      <template v-else>
        <div v-if="movedApps.length === 0" class="py-12 text-center text-xs text-zinc-400">
          {{ t.uninstaller.appMover.emptyMoved }}
        </div>

        <div v-else class="flex flex-col gap-2.5">
          <div
            v-for="rec in movedApps"
            :key="rec.id"
            class="rounded-lg border border-border bg-canvas p-3.5 flex flex-col gap-2"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-2 min-w-0">
                <HardDrive class="w-4 h-4 text-accent-text shrink-0" />
                <span class="text-xs font-semibold text-zinc-100 truncate">{{ rec.appName }}</span>
                <span class="font-mono text-micro text-zinc-400 tabular-nums">{{ formatBytes(rec.sizeBytes) }}</span>
              </div>
              <span
                class="inline-flex items-center gap-1 text-badge px-2 py-0.5 rounded-full border"
                :class="
                  rec.junctionHealthy
                    ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-300'
                    : 'border-amber-500/35 bg-amber-500/10 text-amber-300'
                "
              >
                <CheckCircle2 v-if="rec.junctionHealthy" class="w-3 h-3" />
                <AlertTriangle v-else class="w-3 h-3" />
                <span>{{ rec.junctionHealthy ? t.uninstaller.appMover.healthyBadge : t.uninstaller.appMover.brokenBadge }}</span>
              </span>
            </div>

            <div class="text-micro font-mono text-zinc-400 flex flex-col gap-0.5">
              <div class="truncate" :title="rec.originalPath">{{ rec.originalPath }}</div>
              <div class="truncate text-accent-text" :title="rec.targetPath">↳ {{ rec.targetPath }}</div>
            </div>

            <div class="flex items-center justify-end gap-2 pt-1">
              <button
                v-if="!rec.junctionHealthy"
                type="button"
                :disabled="isBusy"
                @click="handleRemoveBrokenRecord(rec)"
                class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-danger/35 bg-danger/10 text-xs text-danger-text hover:bg-danger/20 disabled:opacity-40"
              >
                <Trash2 class="w-3.5 h-3.5" />
                <span>{{ t.uninstaller.appMover.removeRecordBtn }}</span>
              </button>
              <button
                type="button"
                @click="handleReveal(rec.targetPath)"
                class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover"
              >
                <FolderOpen class="w-3.5 h-3.5 text-zinc-400" />
                <span>{{ t.uninstaller.appMover.openTargetBtn }}</span>
              </button>
              <button
                type="button"
                :disabled="isBusy"
                @click="handleRestore(rec)"
                class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-accent/45 bg-accent/15 text-xs font-medium text-accent-text hover:bg-accent/25 disabled:opacity-40"
              >
                <Loader2 v-if="restoringId === rec.id" class="w-3.5 h-3.5 animate-spin" />
                <RotateCcw v-else class="w-3.5 h-3.5" />
                <span>
                  {{ restoringId === rec.id ? t.uninstaller.appMover.restoringBtn : t.uninstaller.appMover.restoreBtn }}
                </span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <div class="px-5 py-3.5 border-t border-border bg-canvas/50 flex items-center justify-end gap-2 shrink-0">
      <button
        type="button"
        :disabled="isBusy"
        @click="handleClose"
        class="px-3.5 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-40"
      >
        {{ t.uninstaller.uninstallModal.closeBtn }}
      </button>
      <button
        v-if="activeTab === 'move' && movableApps.length > 0"
        type="button"
        :disabled="isBusy || !preview?.canMove"
        @click="handleExecuteMove"
        class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40"
      >
        <Loader2 v-if="moving" class="w-3.5 h-3.5 animate-spin" />
        <ArrowRightLeft v-else class="w-3.5 h-3.5" />
        <span>{{ moving ? t.uninstaller.appMover.movingBtn : t.uninstaller.appMover.moveBtn }}</span>
      </button>
    </div>
  </BaseModal>
</template>
