<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  AppWindow,
  Crosshair,
  ExternalLink,
  FileCode2,
  FolderOpen,
  FolderSearch,
  Globe,
  Loader2,
  Lock,
  Monitor,
  MoreHorizontal,
  PowerOff,
  RefreshCw,
  Search,
  ShieldAlert,
  Square,
  Terminal,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import {
  BrowseTargetFile,
  BrowseTargetFolder,
  InspectTarget,
  KillAndDeleteTarget,
  KillTargetProcess,
  ListTargetCandidates,
  OpenExternalURL,
  RevealInExplorer,
  ScanForcedTarget,
  SetStartupEnabled,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { getMessages, type Locale } from '../i18n'
import { formatBytes } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import SubTabBar from './ui/SubTabBar.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

type ForcedSubTab = 'desktop' | 'windows' | 'manual' | 'drop'

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
  isElevated: boolean
  hunterActive?: boolean
  externalTargetPath?: string
  externalDropNonce?: number
  externalInspection?: system.TargetInspection | null
  externalAction?: { action: string; nonce: number } | null
}>()

const emit = defineEmits<{
  openLeftovers: [payload: { subject: string; items: system.LeftoverItem[] }]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
  requireAdmin: [reason: string]
  startHunter: []
  requestDeepUninstall: [inspection: system.TargetInspection]
}>()

const t = computed(() => getMessages(props.locale))
const subTab = ref<ForcedSubTab>('desktop')
const candidates = ref<system.TargetCandidate[]>([])
const loadingCandidates = ref(false)
const lockedTarget = ref<system.TargetInspection | null>(null)
const targetPath = ref('')
const searchQuery = ref('')
const searchInputRef = ref<HTMLInputElement | null>(null)
const lockedCardRef = ref<HTMLElement | null>(null)
const scanning = ref(false)
const busyText = ref('')
const statusMsg = ref('')
const errorMsg = ref('')
const confirmDeleteOpen = ref(false)
const isDragOver = ref(false)
const moreMenuOpen = ref(false)
const moreMenuRef = ref<HTMLElement | null>(null)
let lockSeq = 0

function handleMoreDocClick(event: MouseEvent) {
  if (!moreMenuOpen.value) return
  const targetNode = event.target as Node | null
  if (moreMenuRef.value && targetNode && !moreMenuRef.value.contains(targetNode)) {
    moreMenuOpen.value = false
  }
}

function handleMoreKeyDown(event: KeyboardEvent) {
  if (event.key === 'Escape' && moreMenuOpen.value) {
    moreMenuOpen.value = false
  }
}

watch(
  () => scanning.value || Boolean(busyText.value),
  (active) => emit('busyChange', active)
)

function handleDropZoneLeave(e: DragEvent) {
  const current = e.currentTarget as HTMLElement | null
  const related = e.relatedTarget as Node | null
  if (!current || !related || !current.contains(related)) {
    isDragOver.value = false
  }
}

watch(lockedTarget, (nextTarget) => {
  moreMenuOpen.value = false
  if (!nextTarget) return
  void nextTick(() => {
    lockedCardRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  })
})

const desktopCandidates = computed(() =>
  candidates.value.filter((c) => c.source === 'desktop')
)

const windowCandidates = computed(() =>
  candidates.value.filter((c) => c.source === 'window')
)

const filteredDesktopCandidates = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return desktopCandidates.value
  return desktopCandidates.value.filter(
    (c) =>
      c.name.toLowerCase().includes(q) ||
      c.exePath.toLowerCase().includes(q) ||
      (c.shortcutPath || '').toLowerCase().includes(q)
  )
})

const filteredWindowCandidates = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return windowCandidates.value
  return windowCandidates.value.filter(
    (c) =>
      c.name.toLowerCase().includes(q) ||
      (c.windowTitle || '').toLowerCase().includes(q) ||
      c.exePath.toLowerCase().includes(q) ||
      String(c.pid).includes(q)
  )
})

function formatShortTargetPath(rawPath?: string): string {
  const trimmed = (rawPath || '').trim()
  if (!trimmed) return ''
  const parts = trimmed.split(/[\\/]+/).filter(Boolean)
  if (parts.length <= 2) return trimmed
  return `...\\${parts[parts.length - 2]}\\${parts[parts.length - 1]}`
}

function isCandidateLocked(c: system.TargetCandidate): boolean {
  const locked = lockedTarget.value
  if (!locked) return false
  const cExe = (c.exePath || '').trim().toLowerCase()
  const lExe = (locked.exePath || '').trim().toLowerCase()
  if (cExe && lExe && cExe === lExe) return true
  const cLnk = (c.shortcutPath || '').trim().toLowerCase()
  const lLnk = (locked.shortcutPath || '').trim().toLowerCase()
  return Boolean(cLnk && lLnk && cLnk === lLnk)
}

const isTargetProtected = computed(() => lockedTarget.value?.safety === 'protected')

const SHARED_LAUNCHER_EXES = new Set([
  'overwolflauncher.exe',
  'overwolf.exe',
  'riotclientservices.exe',
  'steam.exe',
  'epicgameslauncher.exe',
  'update.exe',
  'chrome_proxy.exe',
  'msedge_proxy.exe',
  'upc.exe',
  'eadesktop.exe',
])

const isSharedLauncherTarget = computed(() => {
  const exe = (lockedTarget.value?.exePath || '').trim().toLowerCase()
  if (!exe) return false
  const base = exe.split(/[\\/]/).pop() || ''
  return SHARED_LAUNCHER_EXES.has(base)
})

const primaryActionLabel = computed(() =>
  lockedTarget.value?.matchedApp || lockedTarget.value?.isUwpApp
    ? t.value.forced.actions.uninstallAndTrace
    : t.value.forced.actions.traceLeftovers
)

const isPortableCleanupBlocked = computed(() =>
  Boolean(lockedTarget.value && !lockedTarget.value.matchedApp && !lockedTarget.value.isUwpApp && props.settings.hunterAllowPortableCleanup === false)
)

function uninstallOrTraceLocked() {
  if (!lockedTarget.value || isTargetProtected.value || isPortableCleanupBlocked.value) return
  emit('requestDeepUninstall', lockedTarget.value)
}

function inspectCandidate(c: system.TargetCandidate) {
  emit('inspect', {
    title: c.name,
    badge: c.source === 'window' ? t.value.forced.tabs.windows : t.value.forced.tabs.desktop,
    tone: 'neutral',
    summary: c.windowTitle || c.exePath,
    detail: c.exePath,
  })
}

function inspectLockedTarget(item: system.TargetInspection) {
  emit('inspect', {
    title: item.name,
    badge:
      item.safety === 'protected'
        ? t.value.badges.protected
        : item.safety === 'caution'
          ? t.value.badges.caution
          : t.value.forced.lockedTarget,
    tone: item.safety === 'protected' ? 'danger' : item.safety === 'caution' ? 'review' : 'safe',
    summary: item.safetyReason,
    detail: item.exePath || item.installFolder,
  })
}

async function loadCandidates() {
  loadingCandidates.value = true
  try {
    candidates.value = (await ListTargetCandidates()) || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingCandidates.value = false
  }
}

async function lockPath(path: string) {
  const cleaned = path.trim()
  if (!cleaned) return
  const seq = ++lockSeq
  targetPath.value = cleaned
  busyText.value = cleaned
  errorMsg.value = ''
  statusMsg.value = ''
  try {
    const inspected = await InspectTarget(cleaned)
    if (seq !== lockSeq) return
    lockedTarget.value = inspected
    inspectLockedTarget(inspected)
  } catch (err) {
    if (seq !== lockSeq) return
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    if (seq === lockSeq) {
      busyText.value = ''
    }
  }
}

async function pickFolder() {
  errorMsg.value = ''
  try {
    const selected = await BrowseTargetFolder()
    if (selected) {
      await lockPath(selected)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function pickFile() {
  errorMsg.value = ''
  try {
    const selected = await BrowseTargetFile()
    if (selected) {
      await lockPath(selected)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function runTrace(overridePath?: string) {
  const path = (overridePath || targetPath.value).trim()
  if (!path || scanning.value) return
  if (isTargetProtected.value) {
    errorMsg.value = t.value.forced.statusMsg.protectedBlocked
    return
  }
  if (props.settings.hunterAllowPortableCleanup === false && (!lockedTarget.value || (!lockedTarget.value.matchedApp && !lockedTarget.value.isUwpApp))) {
    errorMsg.value = t.value.forced.statusMsg.portableCleanupDisabled
    return
  }
  scanning.value = true
  errorMsg.value = ''
  try {
    const items = await ScanForcedTarget(path)
    emit('openLeftovers', { subject: lockedTarget.value?.name || path, items: items || [] })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    scanning.value = false
  }
}

async function disableMatchedStartup() {
  const startup = lockedTarget.value?.matchedStartup
  if (!startup || !startup.enabled || busyText.value) return
  const needsAdmin =
    startup.kind === 'service' ||
    startup.source === 'Services' ||
    startup.source.startsWith('HKLM') ||
    startup.source === 'All Users Startup'
  if (!props.isElevated && needsAdmin) {
    emit('requireAdmin', t.value.elevation.startupReason)
    return
  }
  busyText.value = startup.name
  errorMsg.value = ''
  try {
    await SetStartupEnabled(startup, false)
    statusMsg.value = `${t.value.forced.statusMsg.startupDisabled} ${startup.name}`
    if (lockedTarget.value?.exePath) {
      lockedTarget.value = await InspectTarget(lockedTarget.value.shortcutPath || lockedTarget.value.exePath)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyText.value = ''
  }
}

async function killProcess() {
  const target = lockedTarget.value
  if (!target || !target.exePath || target.safety === 'protected' || busyText.value) return
  busyText.value = target.name
  errorMsg.value = ''
  try {
    await KillTargetProcess(target.exePath)
    statusMsg.value = `${t.value.forced.statusMsg.killed} ${target.name}`
    lockedTarget.value = await InspectTarget(target.shortcutPath || target.exePath)
    await loadCandidates()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyText.value = ''
  }
}

async function confirmKillAndDelete() {
  confirmDeleteOpen.value = false
  const target = lockedTarget.value
  if (!target || !target.exePath || target.safety === 'protected' || busyText.value) return
  busyText.value = target.name
  errorMsg.value = ''
  try {
    const result = await KillAndDeleteTarget(target.exePath, target.shortcutPath || '')
    emit('cleaned', result)
    lockedTarget.value = null
    targetPath.value = ''
    await loadCandidates()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busyText.value = ''
  }
}

async function openContainingFolder() {
  const path = lockedTarget.value?.exePath || lockedTarget.value?.installFolder
  if (!path) return
  try {
    await RevealInExplorer(path)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function searchOnGoogle() {
  const target = lockedTarget.value
  if (!target) return
  const exeBase = target.exePath ? target.exePath.split(/[/\\]/).pop() : ''
  const query = [target.name, exeBase].filter(Boolean).join(' ')
  try {
    await OpenExternalURL(`https://www.google.com/search?q=${encodeURIComponent(query)}`)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

useSearchShortcut(searchInputRef)

watch(
  [() => props.externalTargetPath, () => props.externalDropNonce],
  ([nextPath]) => {
    if (nextPath && nextPath.trim()) {
      isDragOver.value = false
      void lockPath(nextPath)
    }
  },
  { immediate: true }
)

watch(
  () => props.externalInspection,
  (nextTarget) => {
    if (nextTarget) {
      lockedTarget.value = nextTarget
      targetPath.value = nextTarget.exePath || nextTarget.installFolder
      inspectLockedTarget(nextTarget)
    }
  },
  { immediate: true }
)

watch(
  () => props.externalAction,
  (nextAction) => {
    if (nextAction?.action === 'uninstall') {
      void nextTick(() => {
        if (lockedTarget.value) {
          void uninstallOrTraceLocked()
        }
      })
    }
  },
  { immediate: true }
)

onMounted(() => {
  document.addEventListener('click', handleMoreDocClick)
  document.addEventListener('keydown', handleMoreKeyDown)
  void loadCandidates()
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleMoreDocClick)
  document.removeEventListener('keydown', handleMoreKeyDown)
})
</script>

<template>
  <div class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.forced.targetLockTitle"
      :subtitle="t.forced.targetLockSubtitle"
    >
      <template #actions>
        <button
          type="button"
          :disabled="!!busyText"
          @click="emit('startHunter')"
          class="inline-flex items-center gap-1.5 px-3.5 h-9 rounded-md text-ui font-semibold transition-colors disabled:opacity-40"
          :class="
            hunterActive
              ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/50 hover:bg-emerald-500/30'
              : lockedTarget || subTab === 'manual'
                ? 'border border-border bg-surface text-zinc-200 hover:bg-surfaceHover'
                : 'bg-accent-solid text-accent-fg hover:bg-accent-hover'
          "
        >
          <span
            v-if="hunterActive"
            class="w-2 h-2 rounded-full bg-emerald-400 animate-pulse shrink-0"
          />
          <Crosshair v-else class="w-3.5 h-3.5" />
          <span>{{ hunterActive ? t.forced.hunterModeActiveBtn : t.forced.hunterModeBtn }}</span>
        </button>

        <button
          type="button"
          :disabled="!!busyText"
          @click="pickFile"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
        >
          <FileCode2 class="w-3.5 h-3.5" />
          <span>{{ t.forced.browseFile }}</span>
        </button>

        <button
          type="button"
          :disabled="!!busyText"
          @click="pickFolder"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
        >
          <FolderOpen class="w-3.5 h-3.5" />
          <span>{{ t.forced.browseFolder }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <!-- Single-Row Toolbar: Search (Ctrl+K) + Sub-Tabs + Refresh -->
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="relative group w-72 lg:w-80 max-w-full shrink-0">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="searchInputRef"
          v-model="searchQuery"
          type="text"
          :placeholder="t.forced.filterPlaceholder"
          @keydown.escape="searchQuery ? (searchQuery = '') : searchInputRef?.blur()"
          class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
        />
        <button
          v-if="searchQuery"
          type="button"
          @click="searchQuery = ''; searchInputRef?.focus()"
          class="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
          :aria-label="t.forced.clearFilter"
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
        <SubTabBar
          :model-value="subTab"
          :tabs="[
            { id: 'desktop', label: t.forced.tabs.desktop, count: desktopCandidates.length, icon: Monitor },
            { id: 'windows', label: t.forced.tabs.windows, count: windowCandidates.length, icon: AppWindow },
            { id: 'manual', label: t.forced.tabs.manual, count: null, icon: Terminal },
            { id: 'drop', label: t.forced.tabs.drop, count: null, icon: Upload },
          ]"
          :aria-label="t.forced.targetLockTitle"
          @update:model-value="subTab = $event as ForcedSubTab"
        />

        <button
          type="button"
          :disabled="loadingCandidates"
          @click="loadCandidates"
          :title="t.forced.refreshTargets"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 shrink-0"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loadingCandidates }" />
          <span>{{ t.uninstaller.refresh }}</span>
        </button>
      </div>
    </div>

    <div class="flex-1 min-h-0 overflow-y-auto pr-1 flex flex-col gap-4">

    <div
      v-if="statusMsg"
      class="px-4 py-2.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-xs font-mono text-emerald-300 flex items-center justify-between gap-2"
    >
      <span class="truncate">{{ statusMsg }}</span>
      <button
        type="button"
        :aria-label="t.app.windowControls.dismiss"
        @click="statusMsg = ''"
        class="shrink-0 p-1 rounded hover:bg-emerald-500/20 transition-colors"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :is-elevated="isElevated"
      :can-retry="true"
      :can-elevate="true"
      @retry="loadCandidates"
      @require-admin="emit('requireAdmin', $event)"
      @dismiss="errorMsg = ''"
    />

    <!-- TARGET LOCKED CARD -->
    <section
      v-if="lockedTarget"
      ref="lockedCardRef"
      class="rounded-lg border border-emerald-500/40 bg-surface p-4 flex flex-col gap-3.5 shadow-sm"
    >
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <div class="w-11 h-11 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
            <img
              v-if="lockedTarget.iconDataUri"
              :src="lockedTarget.iconDataUri"
              :alt="lockedTarget.name"
              loading="lazy"
              @error="lockedTarget.iconDataUri = ''"
              class="w-full h-full object-contain p-1"
            />
            <AppWindow v-else class="w-5 h-5 text-emerald-400" />
          </div>

          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-micro font-mono uppercase px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-400 border border-emerald-500/30">
                {{ t.forced.lockedTarget }}
              </span>
              <h3 class="text-base font-semibold text-zinc-100 truncate">{{ lockedTarget.name }}</h3>
              <span
                class="text-micro px-2 py-0.5 rounded-full border"
                :class="
                  lockedTarget.safety === 'protected'
                    ? 'border-red-500/40 bg-red-500/10 text-red-300'
                    : lockedTarget.safety === 'caution'
                      ? 'border-amber-500/40 bg-amber-500/10 text-amber-300'
                      : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
                "
              >
                {{
                  lockedTarget.safety === 'protected'
                    ? t.badges.protected
                    : lockedTarget.safety === 'caution'
                      ? t.badges.caution
                      : t.badges.safe
                }}
              </span>
              <span
                class="font-mono text-badge px-2 py-0.5 rounded-full border"
                :class="
                  lockedTarget.running
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                    : 'border-border bg-canvas text-zinc-400'
                "
              >
                <template v-if="lockedTarget.running">
                  {{ t.badges.running }}
                  <template v-if="lockedTarget.pid > 0"> · PID {{ lockedTarget.pid }}</template>
                  <template v-if="lockedTarget.memoryBytes > 0"> · {{ formatBytes(lockedTarget.memoryBytes) }}</template>
                </template>
                <template v-else>{{ t.forced.statusStopped }}</template>
              </span>
            </div>
            <p v-if="lockedTarget.windowTitle" class="text-xs text-zinc-400 mt-0.5 truncate">
              {{ lockedTarget.windowTitle }}
            </p>
          </div>
        </div>

        <button
          type="button"
          @click="lockedTarget = null"
          :title="t.forced.actions.clearTarget"
          :aria-label="t.forced.actions.clearTarget"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors shrink-0"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <!-- Target Properties Grid -->
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-2.5 text-xs">
        <div class="min-w-0 rounded border border-border bg-canvas px-3 py-2">
          <div class="text-badge uppercase tracking-wider text-zinc-500">{{ t.forced.properties.exePath }}</div>
          <div class="font-mono text-zinc-200 break-all select-text mt-0.5">
            {{ lockedTarget.exePath || '—' }}
          </div>
        </div>
        <div class="min-w-0 rounded border border-border bg-canvas px-3 py-2">
          <div class="text-badge uppercase tracking-wider text-zinc-500">{{ t.forced.properties.installFolder }}</div>
          <div class="font-mono text-zinc-200 break-all select-text mt-0.5">
            {{ lockedTarget.installFolder || '—' }}
          </div>
        </div>
        <div class="min-w-0 rounded border border-border bg-canvas px-3 py-2">
          <div class="text-badge uppercase tracking-wider text-zinc-500">{{ t.forced.properties.matchedApp }}</div>
          <div class="text-zinc-200 truncate mt-0.5">
            {{
              lockedTarget.matchedApp
                ? `${lockedTarget.matchedApp.name} (${lockedTarget.matchedApp.version || lockedTarget.matchedApp.arch})`
                : lockedTarget.isUwpApp
                  ? `${lockedTarget.matchedWindowsApp?.name || lockedTarget.name} (${t.forced.properties.uwpMatchedBadge})`
                  : t.forced.properties.noneMatched
            }}
          </div>
        </div>
        <div class="min-w-0 rounded border border-border bg-canvas px-3 py-2 flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="text-badge uppercase tracking-wider text-zinc-500">{{ t.forced.properties.startup }}</div>
            <div class="text-zinc-200 truncate mt-0.5">
              {{
                lockedTarget.matchedStartup?.enabled
                  ? `${t.forced.properties.yesEnabled} (${lockedTarget.matchedStartup.source})`
                  : t.forced.properties.noStartup
              }}
            </div>
          </div>
          <div v-if="lockedTarget.fileSizeBytes > 0" class="text-right shrink-0">
            <div class="text-badge uppercase tracking-wider text-zinc-500">{{ t.forced.properties.fileSize }}</div>
            <div class="font-mono text-zinc-200 mt-0.5">{{ formatBytes(lockedTarget.fileSizeBytes) }}</div>
          </div>
        </div>
      </div>

      <div
        v-if="lockedTarget.safety === 'protected'"
        class="px-3 py-2 rounded border border-red-500/30 bg-red-500/10 text-xs text-red-300 flex items-center gap-2"
      >
        <Lock class="w-3.5 h-3.5 shrink-0" />
        <span>{{ t.forced.statusMsg.protectedBlocked }}</span>
      </div>

      <div
        v-else-if="isPortableCleanupBlocked"
        class="px-3 py-2 rounded border border-amber-500/30 bg-amber-500/10 text-xs text-amber-300 flex items-center gap-2"
      >
        <Lock class="w-3.5 h-3.5 shrink-0" />
        <span>{{ t.forced.statusMsg.portableCleanupDisabled }}</span>
      </div>

      <!-- Direct Action Bar -->
      <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-border/60">
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            :disabled="scanning || !!busyText || isPortableCleanupBlocked || isTargetProtected"
            @click="uninstallOrTraceLocked"
            class="inline-flex items-center gap-1.5 px-3.5 h-8 rounded-md bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
          >
            <Loader2 v-if="scanning || (lockedTarget.matchedApp && busyText === lockedTarget.matchedApp.name)" class="w-3.5 h-3.5 animate-spin" />
            <FolderSearch v-else class="w-3.5 h-3.5" />
            <span>{{ primaryActionLabel }}</span>
          </button>

          <button
            v-if="lockedTarget.running && lockedTarget.exePath"
            type="button"
            :disabled="lockedTarget.safety === 'protected' || !!busyText"
            @click="killProcess"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-red-500/40 bg-red-500/10 text-xs font-medium text-red-300 hover:bg-red-500/20 disabled:opacity-40"
          >
            <Square class="w-3.5 h-3.5" />
            <span>{{ t.forced.actions.killProcess }}</span>
          </button>

          <button
            v-if="lockedTarget.matchedStartup?.enabled"
            type="button"
            :disabled="!!busyText"
            :title="lockedTarget.matchedStartup.source"
            @click="disableMatchedStartup"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-amber-500/40 bg-amber-500/10 text-xs font-medium text-amber-300 hover:bg-amber-500/20 disabled:opacity-40 transition-colors"
          >
            <PowerOff class="w-3.5 h-3.5" />
            <span>{{ t.forced.actions.blockStartup }}</span>
          </button>

          <button
            type="button"
            :disabled="!lockedTarget.exePath && !lockedTarget.installFolder"
            @click="openContainingFolder"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
          >
            <ExternalLink class="w-3.5 h-3.5" />
            <span>{{ t.forced.actions.openLocation }}</span>
          </button>
        </div>

        <div ref="moreMenuRef" class="relative shrink-0">
          <button
            type="button"
            :aria-expanded="moreMenuOpen"
            aria-haspopup="menu"
            @click.stop="moreMenuOpen = !moreMenuOpen"
            class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
          >
            <MoreHorizontal class="w-3.5 h-3.5" />
            <span>{{ t.forced.actions.moreActions }}</span>
          </button>

          <div
            v-if="moreMenuOpen"
            role="menu"
            class="absolute right-0 bottom-full mb-1.5 z-30 min-w-[230px] rounded-md border border-borderStrong bg-surface p-1 shadow-lg flex flex-col gap-0.5"
          >
            <button
              v-if="lockedTarget.matchedApp"
              type="button"
              role="menuitem"
              :disabled="scanning || !!busyText || isTargetProtected"
              @click="moreMenuOpen = false; runTrace(lockedTarget.installFolder || lockedTarget.exePath)"
              class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded text-left text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
            >
              <FolderSearch class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
              <span>{{ t.forced.actions.traceLeftovers }}</span>
            </button>

            <button
              type="button"
              role="menuitem"
              @click="moreMenuOpen = false; searchOnGoogle()"
              class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded text-left text-xs text-zinc-200 hover:bg-surfaceHover transition-colors"
            >
              <Globe class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
              <span>{{ t.forced.actions.searchGoogle }}</span>
            </button>

            <template v-if="lockedTarget.exePath">
              <div class="my-1 border-t border-border/60" />
              <button
                type="button"
                role="menuitem"
                :disabled="isTargetProtected || isSharedLauncherTarget || !!busyText"
                @click="moreMenuOpen = false; confirmDeleteOpen = true"
                class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded text-left text-xs text-red-300 hover:bg-red-500/15 disabled:opacity-40 transition-colors"
              >
                <Trash2 class="w-3.5 h-3.5 shrink-0" />
                <span>{{ t.forced.actions.killAndDelete }}</span>
              </button>
              <p
                v-if="isSharedLauncherTarget"
                class="px-2.5 pb-1 text-micro text-amber-300/90 leading-snug"
              >
                {{ t.forced.actions.sharedLauncherGuard }}
              </p>
            </template>
          </div>
        </div>
      </div>
    </section>

    <!-- DESKTOP SHORTCUTS GRID -->
    <template v-if="subTab === 'desktop'">
      <div
        v-if="loadingCandidates && desktopCandidates.length === 0"
        aria-busy="true"
        :aria-label="t.forced.refreshTargets"
        class="flex flex-col gap-3"
      >
        <div class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
          <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
          <div
            v-for="idx in 8"
            :key="idx"
            class="min-w-0 rounded-lg border border-border bg-surface p-3.5 flex items-center gap-3"
          >
            <div class="w-10 h-10 rounded-md border border-border sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            <div class="min-w-0 flex-1 flex flex-col gap-1.5">
              <div
                class="h-3.5 rounded sk-skeleton"
                :style="{ width: `${45 + ((idx * 13) % 35)}%`, '--sk-delay': `${idx * 55}ms` }"
              />
              <div
                class="h-2.5 rounded sk-skeleton-subtle"
                :style="{ width: `${60 + ((idx * 11) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
              />
            </div>
            <div class="w-4 h-4 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
          </div>
        </div>
      </div>
      <div
        v-else-if="desktopCandidates.length === 0"
        class="rounded-lg border border-border bg-surface p-8 text-center text-xs font-mono text-zinc-400 flex flex-col items-center gap-2.5"
      >
        <span>{{ t.forced.emptyDesktop }}</span>
        <button
          type="button"
          :disabled="loadingCandidates"
          @click="loadCandidates"
          class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 font-sans transition-colors"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loadingCandidates }" />
          <span>{{ t.uninstaller.refresh }}</span>
        </button>
      </div>
      <div
        v-else-if="filteredDesktopCandidates.length === 0"
        class="rounded-lg border border-border bg-surface p-8 text-center text-xs font-mono text-zinc-400 flex flex-col items-center gap-2.5"
      >
        <span>{{ t.forced.emptyFilter }}</span>
        <button
          type="button"
          @click="searchQuery = ''"
          class="px-3 py-1 rounded border border-border bg-canvas text-zinc-200 hover:bg-surfaceHover font-sans"
        >
          {{ t.forced.clearFilter }}
        </button>
      </div>
      <div v-else class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
        <button
          v-for="item in filteredDesktopCandidates"
          :key="item.id"
          type="button"
          :title="item.exePath || item.shortcutPath"
          @mouseenter="inspectCandidate(item)"
          @click="lockPath(item.shortcutPath || item.exePath)"
          class="min-w-0 text-left rounded-lg border p-3.5 transition-colors flex items-center gap-3"
          :class="
            isCandidateLocked(item)
              ? 'border-emerald-500/50 bg-emerald-500/5'
              : 'border-border bg-surface hover:bg-surfaceHover hover:border-emerald-500/40'
          "
        >
          <div class="w-10 h-10 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
            <img
              v-if="item.iconDataUri"
              :src="item.iconDataUri"
              :alt="item.name"
              loading="lazy"
              @error="item.iconDataUri = ''"
              class="w-full h-full object-contain p-1"
            />
            <Monitor v-else class="w-4 h-4 text-zinc-400" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="text-sm font-medium text-zinc-100 truncate">{{ item.name }}</div>
            <div class="text-micro font-mono text-zinc-400 truncate mt-0.5">
              {{ formatShortTargetPath(item.exePath || item.shortcutPath) }}
            </div>
          </div>
          <Crosshair
            class="w-4 h-4 shrink-0"
            :class="isCandidateLocked(item) ? 'text-emerald-400' : 'text-zinc-500'"
          />
        </button>
      </div>
    </template>

    <!-- OPEN WINDOWS LIST -->
    <template v-else-if="subTab === 'windows'">
      <div
        v-if="loadingCandidates && windowCandidates.length === 0"
        aria-busy="true"
        :aria-label="t.forced.refreshTargets"
        class="flex flex-col gap-3"
      >
        <div class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
          <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
        </div>
        <div class="rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
          <div
            v-for="idx in 5"
            :key="idx"
            class="px-4 py-3 flex items-center justify-between gap-3"
          >
            <div class="flex items-center gap-3 min-w-0 flex-1">
              <div class="w-9 h-9 rounded-md border border-border sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              <div class="min-w-0 flex-1 flex flex-col gap-1.5">
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${38 + ((idx * 13) % 32)}%`, '--sk-delay': `${idx * 60}ms` }"
                />
                <div
                  class="h-2.5 rounded sk-skeleton-subtle"
                  :style="{ width: `${48 + ((idx * 17) % 30)}%`, '--sk-delay': `${idx * 60}ms` }"
                />
              </div>
            </div>
            <div class="flex items-center gap-3 shrink-0">
              <div class="h-3 w-14 rounded sk-skeleton-accent" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              <div class="h-3 w-12 rounded sk-skeleton-subtle hidden sm:block" :style="{ '--sk-delay': `${idx * 60}ms` }" />
              <div class="w-4 h-4 rounded-full sk-skeleton-accent shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            </div>
          </div>
        </div>
      </div>
      <div
        v-else-if="windowCandidates.length === 0"
        class="rounded-lg border border-border bg-surface p-8 text-center text-xs font-mono text-zinc-400 flex flex-col items-center gap-2.5"
      >
        <span>{{ t.forced.emptyWindows }}</span>
        <button
          type="button"
          :disabled="loadingCandidates"
          @click="loadCandidates"
          class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 font-sans transition-colors"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loadingCandidates }" />
          <span>{{ t.uninstaller.refresh }}</span>
        </button>
      </div>
      <div
        v-else-if="filteredWindowCandidates.length === 0"
        class="rounded-lg border border-border bg-surface p-8 text-center text-xs font-mono text-zinc-400 flex flex-col items-center gap-2.5"
      >
        <span>{{ t.forced.emptyFilter }}</span>
        <button
          type="button"
          @click="searchQuery = ''"
          class="px-3 py-1 rounded border border-border bg-canvas text-zinc-200 hover:bg-surfaceHover font-sans"
        >
          {{ t.forced.clearFilter }}
        </button>
      </div>
      <div v-else class="rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
        <button
          v-for="win in filteredWindowCandidates"
          :key="win.id"
          type="button"
          :title="win.exePath"
          @mouseenter="inspectCandidate(win)"
          @click="lockPath(win.exePath)"
          class="w-full text-left px-4 py-3 transition-colors flex items-center justify-between gap-3"
          :class="
            isCandidateLocked(win)
              ? 'sk-row-selected'
              : 'hover:bg-surfaceHover'
          "
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <div class="w-9 h-9 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
              <img
                v-if="win.iconDataUri"
                :src="win.iconDataUri"
                :alt="win.name"
                loading="lazy"
                @error="win.iconDataUri = ''"
                class="w-full h-full object-contain p-1"
              />
              <AppWindow v-else class="w-4 h-4 text-zinc-400" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="text-sm font-medium text-zinc-100 truncate">{{ win.name }}</span>
                <span class="text-xs text-zinc-400 truncate">· {{ win.windowTitle }}</span>
              </div>
              <div class="text-micro font-mono text-zinc-400 truncate mt-0.5">
                {{ formatShortTargetPath(win.exePath) }}
              </div>
            </div>
          </div>

          <div class="flex items-center gap-3 shrink-0 font-mono text-xs">
            <span v-if="win.memoryBytes > 0" class="text-emerald-400">{{ formatBytes(win.memoryBytes) }}</span>
            <span class="text-zinc-500">PID {{ win.pid }}</span>
            <Crosshair class="w-4 h-4 text-emerald-400" />
          </div>
        </button>
      </div>
    </template>

    <!-- CLASSIC MANUAL PATH TRACE -->
    <section v-else-if="subTab === 'manual'" class="rounded-lg border border-border bg-surface p-5 flex flex-col gap-4">
      <div>
        <div class="flex items-center gap-2 text-sm font-semibold text-zinc-100">
          <Terminal class="w-4 h-4 text-emerald-400" />
          <span>{{ t.forced.title }}</span>
        </div>
        <p class="text-xs text-zinc-400 mt-1">{{ t.forced.subtitle }}</p>
      </div>

      <div class="flex flex-col sm:flex-row gap-2">
        <input
          v-model="targetPath"
          type="text"
          :placeholder="t.forced.pathPlaceholder"
          @keydown.enter.prevent="targetPath.trim() && !scanning && runTrace()"
          class="flex-1 px-3 py-2 rounded-md border border-border bg-canvas font-mono text-xs text-zinc-100 placeholder-zinc-600 focus:outline-none focus:border-zinc-500"
        />
        <button
          type="button"
          :disabled="!targetPath.trim()"
          @click="lockPath(targetPath)"
          class="inline-flex items-center justify-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
        >
          <Crosshair class="w-3.5 h-3.5" />
          <span>{{ t.forced.lockedTarget }}</span>
        </button>
        <button
          type="button"
          :disabled="!targetPath.trim() || scanning"
          @click="runTrace()"
          class="inline-flex items-center gap-2 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
        >
          <Loader2 v-if="scanning" class="w-3.5 h-3.5 animate-spin" />
          <FolderSearch v-else class="w-3.5 h-3.5" />
          <span>{{ scanning ? t.forced.scanning : t.forced.scanButton }}</span>
        </button>
      </div>

      <div class="flex items-center gap-2 text-xs text-zinc-400">
        <ShieldAlert class="w-3.5 h-3.5 text-amber-400 shrink-0" />
        <span>{{ t.forced.safetyHint }}</span>
      </div>
    </section>

    <!-- DEDICATED DROP FILE ZONE -->
    <section
      v-else-if="subTab === 'drop'"
      @dragenter.prevent="isDragOver = true"
      @dragover.prevent="isDragOver = true"
      @dragleave="handleDropZoneLeave"
      @drop.prevent="isDragOver = false"
      class="sk-drop-zone rounded-xl border-2 border-dashed px-6 py-16 flex flex-col items-center justify-center text-center gap-3 transition-colors"
      :class="isDragOver ? 'border-emerald-500/70 bg-emerald-500/5' : 'border-borderStrong bg-surface/60'"
    >
      <div class="w-11 h-11 rounded-full border border-emerald-500/35 bg-emerald-500/10 flex items-center justify-center">
        <Upload class="w-5 h-5 text-emerald-400" />
      </div>
      <div class="max-w-md flex flex-col gap-1">
        <h3 class="text-sm font-semibold text-zinc-100">{{ t.forced.dropZone.title }}</h3>
        <p class="text-xs text-zinc-400 leading-relaxed">{{ t.forced.dropZone.subtitle }}</p>
      </div>
      <div class="flex items-center gap-2 pt-1 font-mono text-micro text-zinc-400">
        <span class="px-2 py-0.5 rounded border border-border bg-canvas">.exe</span>
        <span class="px-2 py-0.5 rounded border border-border bg-canvas">.lnk</span>
        <span class="px-2 py-0.5 rounded border border-border bg-canvas">.url</span>
        <span class="px-2 py-0.5 rounded border border-border bg-canvas">{{ t.forced.dropZone.folderBadge }}</span>
      </div>
    </section>
    </div>

    <!-- Kill & Delete Binary Confirmation Modal -->
    <ConfirmModal
      :open="Boolean(confirmDeleteOpen && lockedTarget)"
      :title="t.forced.confirmDelete.title"
      :body="t.forced.confirmDelete.body"
      :cancel-label="t.forced.confirmDelete.cancel"
      :confirm-label="t.forced.confirmDelete.confirm"
      tone="danger"
      icon="alert"
      @cancel="confirmDeleteOpen = false"
      @confirm="confirmKillAndDelete"
    >
      <div v-if="lockedTarget" class="rounded-md border border-border bg-canvas p-3 text-xs font-mono text-zinc-200 break-all">
        {{ lockedTarget.exePath }}
      </div>
    </ConfirmModal>
  </div>
</template>
