<script lang="ts" setup>
import { computed } from 'vue'
import { AlertTriangle, FolderSearch, ShieldCheck, Trash2, X, Zap } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import BaseModal from '../ui/BaseModal.vue'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import SignatureBadge from '../ui/SignatureBadge.vue'
import type { PendingUninstallState, ScanLevel } from './types'

const props = defineProps<{
  pending: PendingUninstallState | null
  locale: Locale
  wantRestorePoint: boolean
  wantRegistryBackup: boolean
  scanLevel: ScanLevel
  sessionRestorePointCreated: boolean
  sessionRestorePointTime: string
  quietDefaultsSummary: string
  hasRecordedUninstaller: (app: system.InstalledApp) => boolean
}>()

const emit = defineEmits<{
  close: []
  confirm: []
  jumpToLeftovers: []
  'update:wantRestorePoint': [value: boolean]
  'update:wantRegistryBackup': [value: boolean]
  'update:scanLevel': [value: ScanLevel]
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <!-- Dedicated Compact Quiet Uninstall Confirmation Modal -->
  <BaseModal
    v-if="pending && pending.quiet"
    :open="true"
    max-width="md"
    panel-class="gap-3.5"
    @close="emit('close')"
  >
    <div class="flex items-start justify-between gap-3">
      <div class="flex items-start gap-3 min-w-0">
        <div class="h-10 w-10 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
          <img
            v-if="pending.mode === 'single' && pending.app.iconDataUri"
            :src="pending.app.iconDataUri"
            :alt="pending.app.name"
            class="w-full h-full object-contain p-1"
          />
          <Zap v-else class="w-5 h-5 text-emerald-400" />
        </div>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-sm font-semibold text-zinc-100">
              {{
                pending.mode === 'batch'
                  ? t.uninstaller.uninstallModal.batchTitle
                  : t.uninstaller.uninstallModal.quietConfirmTitle
              }}
            </h3>
            <span class="text-badge font-mono px-2 py-0.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 shrink-0">
              {{
                pending.mode === 'batch'
                  ? t.uninstaller.uninstallModal.batchBadge
                  : t.uninstaller.uninstallModal.quietBadge
              }}
            </span>
          </div>

          <div v-if="pending.mode === 'single'" class="text-xs text-zinc-300 mt-1 flex flex-wrap items-center gap-1.5">
            <span class="font-medium text-zinc-100">{{ pending.app.name }}</span>
            <span v-if="pending.app.version" class="font-mono text-micro text-zinc-400">
              v{{ pending.app.version }}
            </span>
            <span v-if="pending.app.publisher" class="text-zinc-500">
              · {{ pending.app.publisher }}
            </span>
            <SignatureBadge
              :status="pending.app.signatureStatus"
              :signer="pending.app.signatureSigner"
              :bundle-flag="pending.app.bundleFlag"
              :bundle-reason="pending.app.bundleReason"
              :locale="locale"
            />
          </div>
          <div v-else class="text-xs text-zinc-400 mt-1">
            {{ pending.apps.length }} {{ t.uninstaller.actions.selectedCount }}
            <span v-if="pending.totalBytes > 0" class="font-mono tabular-nums text-zinc-200">
              ({{ formatBytes(pending.totalBytes) }})
            </span>
            · {{ pending.apps.map((a) => a.name).slice(0, 3).join(', ') }}{{ pending.apps.length > 3 ? '...' : '' }}
          </div>
        </div>
      </div>

      <button
        type="button"
        :aria-label="t.uninstaller.uninstallModal.closeBtn"
        @click="emit('close')"
        class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 shrink-0"
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <div
      v-if="pending.mode === 'single' && pending.app.bundleFlag"
      class="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 flex items-start gap-2 text-xs text-warning-text"
    >
      <AlertTriangle class="w-3.5 h-3.5 shrink-0 mt-0.5" />
      <span class="leading-relaxed">
        {{ t.signature.bundleware }}: {{ pending.app.bundleReason || t.signature.unsignedTooltip }}
      </span>
    </div>

    <div
      v-if="pending.mode === 'batch' && pending.skippedCount > 0"
      class="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 flex items-start gap-2 text-xs text-warning-text"
    >
      <AlertTriangle class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
      <span class="leading-relaxed">
        {{ t.uninstaller.uninstallModal.batchSkippedNotice.replace('{count}', String(pending.skippedCount)) }}
      </span>
    </div>

    <div class="rounded-md border border-amber-500/35 bg-amber-500/10 px-3 py-2 flex items-start gap-2 text-xs text-warning-text">
      <Zap class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
      <span class="leading-relaxed">{{ t.uninstaller.uninstallModal.quietNotice }}</span>
    </div>

    <div v-if="pending.mode === 'single'" class="rounded-md border border-border bg-canvas px-3 py-2.5 flex flex-col gap-1">
      <div class="text-badge font-mono uppercase tracking-wider text-zinc-500">
        {{ t.uninstaller.uninstallModal.commandLabel }}
      </div>
      <div v-if="pending.loadingPreview" class="py-0.5" aria-busy="true">
        <div class="h-3.5 w-4/5 rounded sk-skeleton" />
      </div>
      <code v-else-if="hasRecordedUninstaller(pending.app)" class="text-xs font-mono text-zinc-200 break-all select-text">
        {{ pending.preview?.command || pending.app.uninstallString }}
      </code>
      <div v-else class="text-xs font-mono text-zinc-400">
        {{ t.uninstaller.uninstallModal.noCommandLabel }}
      </div>
    </div>

    <div
      v-if="pending.mode === 'single' && pending.preview && !pending.preview.existsOnDisk"
      class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 flex flex-col gap-2 text-xs text-warning-text"
    >
      <div class="flex items-start gap-2">
        <AlertTriangle class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
        <div>
          <div class="font-medium">{{ t.uninstaller.uninstallModal.missingBinaryTitle }}</div>
          <p class="text-warning-text/90 mt-0.5">{{ t.uninstaller.uninstallModal.missingBinaryHint }}</p>
        </div>
      </div>
      <div class="flex justify-end">
        <button
          type="button"
          @click="emit('jumpToLeftovers')"
          class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-md border border-amber-500/40 bg-canvas text-xs font-medium text-warning-text hover:bg-surfaceHover"
        >
          <FolderSearch class="w-3.5 h-3.5 text-emerald-400" />
          <span>{{ t.uninstaller.uninstallModal.scanLeftoversNow }}</span>
        </button>
      </div>
    </div>

    <div class="rounded-md border border-border/70 bg-canvas/70 px-3 py-2 text-micro font-mono text-zinc-400 truncate">
      {{ t.uninstaller.uninstallModal.quietDefaultsPrefix }} {{ quietDefaultsSummary }}
    </div>

    <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
      <button
        type="button"
        @click="emit('close')"
        class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
      >
        {{ t.uninstaller.backupPrompt.cancel }}
      </button>
      <button
        type="button"
        @click="emit('confirm')"
        class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-danger text-white text-ui font-semibold hover:bg-red-500 transition-colors"
      >
        <Zap class="w-3.5 h-3.5" />
        <span>{{ t.uninstaller.uninstallModal.quietConfirmBtn }}</span>
      </button>
    </div>
  </BaseModal>

  <!-- Pre-Uninstall Confirmation & Safety Options Modal (Standard / Target Lock) -->
  <BaseModal
    v-else-if="pending && pending.mode === 'single'"
    :open="true"
    max-width="lg"
    @close="emit('close')"
  >
    <div class="flex items-start justify-between gap-3">
      <div class="flex items-start gap-3 min-w-0">
        <div class="h-10 w-10 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
          <img
            v-if="pending.app.iconDataUri"
            :src="pending.app.iconDataUri"
            :alt="pending.app.name"
            class="w-full h-full object-contain p-1"
          />
          <ShieldCheck v-else class="w-5 h-5 text-emerald-400" />
        </div>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-sm font-semibold text-zinc-100">
              {{ t.uninstaller.uninstallModal.standardTitle }}
            </h3>
            <span class="text-badge font-mono px-2 py-0.5 rounded-full border border-border bg-canvas text-zinc-300 shrink-0">
              {{ t.uninstaller.uninstallModal.standardBadge }}
            </span>
          </div>

          <div class="text-xs text-zinc-300 mt-1 flex flex-wrap items-center gap-1.5">
            <span class="font-medium text-zinc-100">{{ pending.app.name }}</span>
            <span v-if="pending.app.version" class="font-mono text-micro text-zinc-400">
              v{{ pending.app.version }}
            </span>
            <span v-if="pending.app.publisher" class="text-zinc-500">
              · {{ pending.app.publisher }}
            </span>
            <SignatureBadge
              :status="pending.app.signatureStatus"
              :signer="pending.app.signatureSigner"
              :bundle-flag="pending.app.bundleFlag"
              :bundle-reason="pending.app.bundleReason"
              :locale="locale"
            />
          </div>
        </div>
      </div>

      <button
        type="button"
        :aria-label="t.uninstaller.uninstallModal.closeBtn"
        @click="emit('close')"
        class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 shrink-0"
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <div class="rounded-md border border-border bg-canvas px-3 py-2.5 flex flex-col gap-1">
      <div class="text-badge font-mono uppercase tracking-wider text-zinc-500">
        {{ t.uninstaller.uninstallModal.commandLabel }}
      </div>
      <div v-if="pending.loadingPreview" class="py-0.5" aria-busy="true">
        <div class="h-3.5 w-4/5 rounded sk-skeleton" />
      </div>
      <code v-else-if="hasRecordedUninstaller(pending.app)" class="text-xs font-mono text-zinc-200 break-all select-text">
        {{ pending.preview?.command || pending.app.uninstallString }}
      </code>
      <div v-else class="text-xs font-mono text-zinc-400">
        {{ t.uninstaller.uninstallModal.noCommandLabel }}
      </div>
    </div>

    <div
      v-if="pending.preview && !pending.preview.existsOnDisk"
      class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 flex flex-col gap-2 text-xs text-warning-text"
    >
      <div class="flex items-start gap-2">
        <AlertTriangle class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
        <div>
          <div class="font-medium">{{ t.uninstaller.uninstallModal.missingBinaryTitle }}</div>
          <p class="text-warning-text/90 mt-0.5">{{ t.uninstaller.uninstallModal.missingBinaryHint }}</p>
        </div>
      </div>
      <div class="flex justify-end">
        <button
          type="button"
          @click="emit('jumpToLeftovers')"
          class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-md border border-amber-500/40 bg-canvas text-xs font-medium text-warning-text hover:bg-surfaceHover"
        >
          <FolderSearch class="w-3.5 h-3.5 text-emerald-400" />
          <span>{{ t.uninstaller.uninstallModal.scanLeftoversNow }}</span>
        </button>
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
          <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.uninstallModal.restorePointLabel }}</div>
          <div v-if="sessionRestorePointCreated" class="text-micro text-emerald-400/90 mt-0.5">
            {{ t.uninstaller.uninstallModal.restorePointAlreadyCreated.replace('{time}', sessionRestorePointTime) }}
          </div>
          <div v-else class="text-micro text-zinc-400 mt-0.5">{{ t.uninstaller.uninstallModal.restorePointHint }}</div>
        </div>
      </button>

      <button
        type="button"
        role="checkbox"
        :aria-checked="wantRegistryBackup"
        @click="emit('update:wantRegistryBackup', !wantRegistryBackup)"
        class="w-full text-left group flex items-start gap-3 p-3 rounded-md border cursor-pointer transition-colors select-none"
        :class="
          wantRegistryBackup
            ? 'border-accent/45 bg-accent/[0.05] hover:bg-accent/[0.08]'
            : 'border-border bg-canvas hover:bg-surfaceHover'
        "
      >
        <SakenCheckbox :interactive="false" :checked="wantRegistryBackup" class="mt-0.5 shrink-0" />
        <div class="min-w-0">
          <div class="text-xs font-medium text-zinc-100">{{ t.uninstaller.uninstallModal.registryBackupLabel }}</div>
          <div class="text-micro text-zinc-400 mt-0.5">{{ t.uninstaller.uninstallModal.registryBackupHint }}</div>
        </div>
      </button>

      <!-- Scan Depth Segmented Control (Safe / Moderate / Advanced) -->
      <div class="p-3 rounded-md border border-border bg-canvas flex flex-col gap-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-xs font-medium text-zinc-100">{{ t.uninstaller.uninstallModal.scanDepthLabel }}</span>
          <div class="inline-flex items-center p-0.5 rounded-md bg-surface border border-border">
            <button
              v-for="tier in (['safe', 'moderate', 'advanced'] as const)"
              :key="tier"
              type="button"
              @click="emit('update:scanLevel', tier)"
              class="px-2.5 py-1 rounded text-micro font-medium transition-colors"
              :class="
                scanLevel === tier
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              {{ t.uninstaller.uninstallModal.scanDepths[tier].label }}
            </button>
          </div>
        </div>
        <div class="text-micro text-zinc-400 leading-relaxed">
          {{ t.uninstaller.uninstallModal.scanDepths[scanLevel].desc }}
        </div>
      </div>
    </div>

    <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
      <button
        type="button"
        @click="emit('close')"
        class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
      >
        {{ t.uninstaller.backupPrompt.cancel }}
      </button>
      <button
        type="button"
        @click="emit('confirm')"
        class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-danger text-white text-ui font-semibold hover:bg-red-500 transition-colors"
      >
        <Trash2 class="w-3.5 h-3.5" />
        <span>{{ t.uninstaller.uninstallModal.continueBtn }}</span>
      </button>
    </div>
  </BaseModal>
</template>
