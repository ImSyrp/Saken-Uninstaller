<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Check, CheckCircle2, Copy, ExternalLink, Heart, Loader2, RefreshCw, X } from 'lucide-vue-next'
import BaseModal from './ui/BaseModal.vue'
import SakenLogo from './SakenLogo.vue'
import { CheckSakenUpdate, OpenExternalURL } from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { getMessages, type Locale } from '../i18n'
import { buildSanitizedDiagnosticReport } from '../utils/diagnostics'

const GITHUB_URL = 'https://github.com/ImSyrp/Saken-Uninstaller'
const DONATIONS_URL = 'https://ko-fi.com/imsyrp'

const props = defineProps<{
  open: boolean
  locale: Locale
  version: string
  arch?: string
  os?: string
  isElevated?: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const t = computed(() => getMessages(props.locale))
const checkingUpdate = ref(false)
const updateInfo = ref<system.AppUpdateCheckInfo | null>(null)
const updateError = ref('')
const diagnosticsCopied = ref(false)
let copiedResetTimer: number | null = null

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      updateInfo.value = null
      updateError.value = ''
      diagnosticsCopied.value = false
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  if (copiedResetTimer !== null) {
    window.clearTimeout(copiedResetTimer)
    copiedResetTimer = null
  }
})

async function checkUpdates() {
  if (checkingUpdate.value) return
  checkingUpdate.value = true
  updateError.value = ''
  try {
    updateInfo.value = await CheckSakenUpdate()
  } catch (err) {
    updateError.value = err instanceof Error ? err.message : t.value.about.updates.error
  } finally {
    checkingUpdate.value = false
  }
}

async function openUrl(url: string) {
  try {
    await OpenExternalURL(url)
  } catch (err) {
    console.error('Failed to open URL:', err)
  }
}

async function copyDiagnostics() {
  const report = buildSanitizedDiagnosticReport({
    version: props.version,
    os: props.os,
    arch: props.arch,
    isElevated: props.isElevated,
    locale: props.locale,
    activeTab: 'about',
  })
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(report)
    }
    diagnosticsCopied.value = true
    if (copiedResetTimer !== null) {
      window.clearTimeout(copiedResetTimer)
    }
    copiedResetTimer = window.setTimeout(() => {
      diagnosticsCopied.value = false
      copiedResetTimer = null
    }, 2000)
  } catch (err) {
    console.error('Failed to copy diagnostics:', err)
  }
}
</script>

<template>
  <BaseModal :open="open" max-width="lg" :padded="false" panel-class="overflow-hidden" @close="emit('close')">
    <div class="px-5 py-4 border-b border-border flex items-center justify-between gap-4">
        <div class="flex items-center gap-2.5">
          <div class="h-8 w-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0">
            <SakenLogo class="w-6 h-6" />
          </div>
          <div>
            <div class="flex items-center gap-2">
              <h2 class="text-sm font-semibold text-zinc-100">{{ t.about.title }}</h2>
              <span class="font-mono text-micro px-1.5 py-0.5 rounded border border-border bg-canvas text-zinc-400">
                v{{ version }}<template v-if="arch"> · {{ arch }}</template>
              </span>
            </div>
            <span class="text-micro text-emerald-400">{{ t.about.licenseBadge }}</span>
          </div>
        </div>

        <button
          type="button"
          @click="emit('close')"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <div class="p-5 flex flex-col gap-4">
        <p class="text-xs text-zinc-300 leading-relaxed">{{ t.about.description }}</p>

        <div class="rounded-md border border-border bg-canvas p-3">
          <div class="text-micro text-zinc-400 mb-1">{{ t.about.githubHint }}</div>
          <div class="font-mono text-xs text-zinc-200 select-text break-all">{{ GITHUB_URL }}</div>
        </div>

        <div class="rounded-md border border-border bg-canvas p-3 flex flex-wrap items-center justify-between gap-2.5">
          <div class="min-w-0 flex-1 text-xs">
            <span v-if="checkingUpdate" class="text-zinc-400 font-mono">{{ t.about.updates.checking }}</span>
            <span v-else-if="updateError" class="text-danger-text font-mono">{{ updateError }}</span>
            <span
              v-else-if="updateInfo && updateInfo.updateAvailable"
              class="text-accent-text font-medium"
            >
              {{ t.about.updates.available.replace('{version}', updateInfo.latestVersion) }}
            </span>
            <span
              v-else-if="updateInfo"
              class="inline-flex items-center gap-1.5 text-accent-text"
            >
              <CheckCircle2 class="w-3.5 h-3.5 shrink-0" />
              <span>{{ t.about.updates.upToDate }}</span>
            </span>
            <span v-else class="text-zinc-400 font-mono">v{{ version }}</span>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <button
              v-if="updateInfo?.updateAvailable && updateInfo.releaseUrl"
              type="button"
              @click="openUrl(updateInfo.releaseUrl)"
              class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-accent/40 bg-accent/10 text-micro font-medium text-accent-text hover:bg-accent/20"
            >
              <ExternalLink class="w-3 h-3" />
              <span>{{ t.about.updates.openRelease }}</span>
            </button>
            <button
              type="button"
              :disabled="checkingUpdate"
              @click="checkUpdates"
              class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-md border border-border bg-surface text-micro font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
            >
              <Loader2 v-if="checkingUpdate" class="w-3 h-3 animate-spin" />
              <RefreshCw v-else class="w-3 h-3 text-accent-text" />
              <span>{{ t.about.updates.checkBtn }}</span>
            </button>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            @click="openUrl(GITHUB_URL)"
            class="flex-1 inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
          >
            <ExternalLink class="w-3.5 h-3.5 text-emerald-400" />
            <span>{{ t.about.openGithub }}</span>
          </button>

          <button
            type="button"
            @click="openUrl(DONATIONS_URL)"
            class="flex-1 inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-md border border-emerald-500/40 bg-emerald-500/10 text-xs font-medium text-emerald-300 hover:bg-emerald-500/20"
          >
            <Heart class="w-3.5 h-3.5" />
            <span>{{ t.about.openDonate }}</span>
          </button>

          <button
            type="button"
            data-test="copy-diagnostics-btn"
            @click="copyDiagnostics"
            class="w-full inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
          >
            <Check v-if="diagnosticsCopied" class="w-3.5 h-3.5 text-emerald-400" />
            <Copy v-else class="w-3.5 h-3.5 text-zinc-400" />
            <span>{{ diagnosticsCopied ? t.about.diagnosticsCopied : t.about.copyDiagnostics }}</span>
          </button>
        </div>
      </div>

      <div class="px-5 py-3 border-t border-border bg-surface flex justify-end">
        <button
          type="button"
          @click="emit('close')"
          class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
        >
          {{ t.about.close }}
        </button>
      </div>
  </BaseModal>
</template>
