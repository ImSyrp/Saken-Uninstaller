<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { AlertTriangle, AppWindow, CheckCircle2, Cpu, Download, Loader2, ShieldAlert, ShieldCheck, X } from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'
import BaseModal from '../ui/BaseModal.vue'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import type { PendingWindowsMeta, PendingWindowsRemoval, WindowsRemovalFlowState } from './types'

const props = defineProps<{
  pending: PendingWindowsRemoval | null
  meta: PendingWindowsMeta | null
  flow: WindowsRemovalFlowState | null
  locale: Locale
  wantRestorePoint: boolean
  wantLeftoverScan: boolean
  sessionRestorePointCreated: boolean
  sessionRestorePointTime: string
  needsCaution: boolean
}>()

const emit = defineEmits<{
  closePending: []
  confirmRemoval: []
  closeFlow: []
  continueAfterRestoreFailure: []
  'update:wantRestorePoint': [value: boolean]
  'update:wantLeftoverScan': [value: boolean]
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
    const active = Boolean(phase && phase !== 'restore_error' && phase !== 'remove_error')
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
</script>

<template>
  <!-- Confirm Windows Package Removal Modal -->
  <BaseModal :open="Boolean(pending && meta)" max-width="lg" @close="emit('closePending')">
    <template v-if="pending && meta">
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0">
          <div class="h-10 w-10 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
            <img
              v-if="pending.kind === 'store' && pending.app.iconDataUri"
              :src="pending.app.iconDataUri"
              :alt="meta.title"
              class="w-full h-full object-contain p-1"
            />
            <AppWindow v-else-if="pending.kind === 'store'" class="w-5 h-5 text-emerald-400" />
            <Cpu v-else-if="pending.kind === 'feature'" class="w-5 h-5 text-amber-400" />
            <Download v-else class="w-5 h-5 text-amber-400" />
          </div>
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="text-sm font-semibold text-zinc-100">{{ t.windowsApps.modal.title }}</h3>
              <span
                class="text-badge font-mono px-2 py-0.5 rounded-full border shrink-0"
                :class="
                  meta.isCaution
                    ? 'border-amber-500/35 bg-amber-500/10 text-amber-300'
                    : 'border-border bg-canvas text-zinc-300'
                "
              >
                {{ meta.badge }}
              </span>
            </div>
            <div class="text-xs text-zinc-100 font-medium mt-1 truncate">{{ meta.title }}</div>
            <div v-if="meta.subtitleParts.length > 0" class="text-micro font-mono text-zinc-400 mt-0.5">
              {{ meta.subtitleParts.join(' · ') }}
            </div>
          </div>
        </div>
        <button
          type="button"
          @click="emit('closePending')"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 shrink-0"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <div class="rounded-md border border-border bg-canvas px-3 py-2.5 flex flex-col gap-1">
        <div class="text-badge font-mono uppercase tracking-wider text-zinc-500">
          {{ meta.idLabel }}
        </div>
        <code class="text-xs font-mono text-zinc-200 break-all select-text">
          {{ meta.idValue }}
        </code>
        <div v-if="meta.commandPreview" class="pt-2 mt-1 border-t border-border/70 flex flex-col gap-1">
          <div class="text-badge font-mono uppercase tracking-wider text-zinc-500">
            {{ t.windowsApps.modal.commandLabel }}
          </div>
          <code class="text-xs font-mono text-emerald-300 break-all select-text">
            {{ meta.commandPreview }}
          </code>
        </div>
      </div>

      <div
        v-if="meta.warningBody"
        class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 flex items-start gap-2.5 text-xs text-amber-200"
      >
        <ShieldAlert class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
        <div class="min-w-0">
          <div class="font-semibold">{{ meta.warningTitle }}</div>
          <p class="text-amber-200/85 mt-0.5 leading-relaxed">{{ meta.warningBody }}</p>
        </div>
      </div>

      <div class="flex flex-col gap-2">
        <button
          type="button"
          role="checkbox"
          :aria-checked="wantRestorePoint"
          @click="emit('update:wantRestorePoint', !wantRestorePoint)"
          class="w-full text-left group flex items-start gap-3 p-3 rounded-md border cursor-pointer transition-colors select-none"
          :class="
            wantRestorePoint
              ? 'border-accent/45 bg-accent/[0.05] hover:bg-accent/[0.08]'
              : 'border-border bg-canvas hover:bg-surfaceHover'
          "
        >
          <SakenCheckbox :interactive="false" :checked="wantRestorePoint" class="mt-0.5 shrink-0" />
          <div class="min-w-0">
            <div class="text-xs font-medium text-zinc-100">{{ t.windowsApps.modal.restorePointLabel }}</div>
            <div v-if="sessionRestorePointCreated" class="text-micro text-emerald-400/90 mt-0.5">
              {{ t.windowsApps.modal.restorePointAlreadyCreated.replace('{time}', sessionRestorePointTime) }}
            </div>
            <div v-else class="text-micro text-zinc-400 mt-0.5">{{ t.windowsApps.modal.restorePointHint }}</div>
          </div>
        </button>

        <button
          v-if="pending.kind === 'store'"
          type="button"
          role="checkbox"
          :aria-checked="wantLeftoverScan"
          @click="emit('update:wantLeftoverScan', !wantLeftoverScan)"
          class="w-full text-left group flex items-start gap-3 p-3 rounded-md border cursor-pointer transition-colors select-none"
          :class="
            wantLeftoverScan
              ? 'border-accent/45 bg-accent/[0.05] hover:bg-accent/[0.08]'
              : 'border-border bg-canvas hover:bg-surfaceHover'
          "
        >
          <SakenCheckbox :interactive="false" :checked="wantLeftoverScan" class="mt-0.5 shrink-0" />
          <div class="min-w-0">
            <div class="text-xs font-medium text-zinc-100">{{ t.windowsApps.modal.leftoverScanLabel }}</div>
            <div class="text-micro text-zinc-400 mt-0.5">{{ t.windowsApps.modal.leftoverScanHint }}</div>
          </div>
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
        <button
          type="button"
          @click="emit('closePending')"
          class="px-3 py-1.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
        >
          {{ t.windowsApps.modal.cancelBtn }}
        </button>
        <button
          type="button"
          @click="emit('confirmRemoval')"
          class="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-md text-xs font-semibold transition-colors"
          :class="
            needsCaution
              ? 'bg-amber-500 text-zinc-950 hover:bg-amber-400'
              : 'bg-emerald-500 text-zinc-950 hover:bg-emerald-400'
          "
        >
          <ShieldCheck class="w-3.5 h-3.5" />
          <span>{{ meta.confirmLabel }}</span>
        </button>
      </div>
    </template>
  </BaseModal>

  <!-- Live Removal & UWP Leftover Scan Progress Modal -->
  <BaseModal
    :open="Boolean(flow)"
    max-width="md"
    :close-on-escape="flow?.phase === 'restore_error' || flow?.phase === 'remove_error'"
    @close="emit('closeFlow')"
  >
    <template v-if="flow">
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0">
          <div
            class="h-9 w-9 rounded-md border flex items-center justify-center shrink-0"
            :class="
              flow.phase === 'restore_error' || flow.phase === 'remove_error'
                ? 'border-amber-500/40 bg-amber-500/10'
                : 'border-emerald-500/40 bg-emerald-500/10'
            "
          >
            <AlertTriangle
              v-if="flow.phase === 'restore_error' || flow.phase === 'remove_error'"
              class="w-5 h-5 text-amber-400"
            />
            <Loader2 v-else class="w-5 h-5 animate-spin text-emerald-400" />
          </div>
          <div class="min-w-0">
            <h3 class="text-sm font-semibold text-zinc-100">{{ t.windowsApps.modal.progressTitle }}</h3>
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
            {{ flow.restoreDone ? t.windowsApps.modal.stepRestoreDone : t.windowsApps.modal.stepRestorePoint }}
          </span>
        </div>

        <div class="flex items-center gap-2">
          <CheckCircle2 v-if="flow.phase === 'scan'" class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <AlertTriangle v-else-if="flow.phase === 'remove_error'" class="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <Loader2 v-else-if="flow.phase === 'remove'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span v-else class="w-3.5 h-3.5 rounded-full border border-borderStrong shrink-0" />
          <span class="text-zinc-300">
            {{
              flow.phase === 'scan'
                ? t.windowsApps.modal.stepRemovingDone
                : flow.target.kind === 'store'
                  ? t.windowsApps.modal.stepRemovingStore
                  : flow.target.kind === 'feature'
                    ? t.windowsApps.modal.stepRemovingFeature
                    : t.windowsApps.modal.stepRemovingUpdate
            }}
          </span>
        </div>

        <div v-if="flow.target.kind === 'store' && flow.wantLeftoverScan" class="flex items-center gap-2">
          <Loader2 v-if="flow.phase === 'scan'" class="w-3.5 h-3.5 animate-spin text-emerald-400 shrink-0" />
          <span v-else class="w-3.5 h-3.5 rounded-full border border-borderStrong shrink-0" />
          <span :class="flow.phase === 'scan' ? 'text-emerald-300 font-medium' : 'text-zinc-400'">
            {{ t.windowsApps.modal.stepScanningLeftovers }}
          </span>
        </div>
      </div>

      <div
        v-if="flow.phase === 'restore_error'"
        class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 flex flex-col gap-2 text-xs text-amber-200"
      >
        <div class="font-semibold">{{ t.windowsApps.modal.restoreFailedTitle }}</div>
        <div class="font-mono text-micro break-words">{{ flow.errorMessage }}</div>
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="emit('closeFlow')"
            class="px-3 py-1.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
          >
            {{ t.windowsApps.modal.cancelBtn }}
          </button>
          <button
            type="button"
            @click="emit('continueAfterRestoreFailure')"
            class="px-3.5 py-1.5 rounded-md bg-emerald-500 text-zinc-950 text-xs font-semibold hover:bg-emerald-400"
          >
            {{ t.windowsApps.modal.continueWithoutRestore }}
          </button>
        </div>
      </div>

      <div
        v-else-if="flow.phase === 'remove_error'"
        class="rounded-md border border-red-500/40 bg-red-500/10 p-3 flex flex-col gap-2 text-xs text-red-200"
      >
        <div class="font-semibold">{{ t.windowsApps.modal.removeFailedTitle }}</div>
        <div class="font-mono text-micro break-words">{{ flow.errorMessage }}</div>
        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="emit('closeFlow')"
            class="px-3 py-1.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
          >
            {{ t.windowsApps.modal.closeBtn }}
          </button>
        </div>
      </div>
    </template>
  </BaseModal>
</template>
