<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Cpu,
  ExternalLink,
  FolderSearch,
  Globe,
  HardDrive,
  Loader2,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  Trash2,
  Wrench,
  X,
} from 'lucide-vue-next'
import {
  InvalidateCache,
  OpenExternalURL,
  RepairApp,
  RunDiagnostics,
  RunSmartSweep,
  ScanForcedTarget,
  ScanJunk,
  ScanLeftovers,
  ScanSpaceRadar,
} from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { getMessages, type Locale } from '../i18n'
import { localizeJunkCategory } from '../i18n/catalog'
import { formatBytes } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import WorkspaceHeader from './WorkspaceHeader.vue'

type TargetTabId = 'uninstaller' | 'quickClean' | 'browsers' | 'startup' | 'spaceRadar'
type SweepGroupKey = 'system' | 'browsers' | 'devGaming'

interface SmartSweepCandidate {
  key: string
  categoryId: string
  group: SweepGroupKey
  label: string
  sizeBytes: number
  fileCount: number
  browserRunning?: boolean
  browserExe?: string
  browserName?: string
}

const props = defineProps<{
  locale: Locale
  settings: system.AppSettings
}>()

const heavyThresholdLabel = computed(() => {
  const mb = props.settings.heavyThresholdMB ?? 1024
  if (mb <= 0) return t.value.quickClean.rules.ageOff
  if (mb >= 1024 && mb % 1024 === 0) return `≥ ${mb / 1024} GB`
  return `≥ ${mb} MB`
})

const emit = defineEmits<{
  insightsCount: [count: number]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  navigate: [tab: TargetTabId, subTab?: string]
  inspect: [info: InspectorInfo]
  openLeftovers: [payload: { subject: string; items: system.LeftoverItem[]; createBackup?: boolean }]
}>()

const t = computed(() => getMessages(props.locale))
const report = ref<system.DiagnosticReport | null>(null)
const scanning = ref(false)
const errorMsg = ref('')
const statusMsg = ref('')
const actionBusyId = ref('')

const sweepProgress = useCleanupProgress('smartSweep', (active) => emit('busyChange', active || Boolean(actionBusyId.value)))
const sweepPreparing = ref(false)
const sweepConfirmOpen = ref(false)
const sweepCandidates = ref<SmartSweepCandidate[]>([])
const sweepSelectedKeys = ref<Set<string>>(new Set())
const sweepCloseRunning = ref(false)
const scoreDelta = ref<{ before: number; after: number; diff: number } | null>(null)

watch(
  () => Boolean(actionBusyId.value) || sweepProgress.running.value,
  (active) => emit('busyChange', active)
)

const corruptedApps = computed(() => report.value?.corruptedApps || [])

const sweepGroups = computed(() => {
  const specs: Array<{ key: SweepGroupKey; label: string }> = [
    { key: 'system', label: t.value.diagnostics.smartSweep.groupSystem },
    { key: 'browsers', label: t.value.diagnostics.smartSweep.groupBrowsers },
    { key: 'devGaming', label: t.value.diagnostics.smartSweep.groupDevGaming },
  ]
  return specs
    .map((spec) => ({
      ...spec,
      items: sweepCandidates.value.filter((item) => item.group === spec.key),
    }))
    .filter((group) => group.items.length > 0)
})

const sweepSelectedItems = computed(() =>
  sweepCandidates.value.filter((item) => sweepSelectedKeys.value.has(item.key))
)

const sweepSelectedBytes = computed(() =>
  sweepSelectedItems.value.reduce((sum, item) => sum + item.sizeBytes, 0)
)

const sweepRunningBrowsers = computed(() => {
  const seen = new Map<string, string>()
  for (const item of sweepSelectedItems.value) {
    if (item.group === 'browsers' && item.browserRunning && item.browserExe) {
      seen.set(item.browserExe.toLowerCase(), item.browserName || item.browserExe)
    }
  }
  return Array.from(seen.entries()).map(([exeName, name]) => ({ exeName, name }))
})

function toggleSweepItem(key: string) {
  const next = new Set(sweepSelectedKeys.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  sweepSelectedKeys.value = next
}

async function openSmartSweep() {
  if (scanning.value || sweepPreparing.value || sweepProgress.running.value) return
  sweepPreparing.value = true
  errorMsg.value = ''
  try {
    const [junkRes, radarRes] = await Promise.all([ScanJunk(), ScanSpaceRadar('', 100)])
    const list: SmartSweepCandidate[] = []

    for (const cat of junkRes || []) {
      if ((cat.sizeBytes || 0) <= 0 && (cat.fileCount || 0) <= 0) continue
      const localized = localizeJunkCategory(t.value, cat)
      if (cat.group === 'browser') {
        if (!cat.id.endsWith('_cache')) continue
        list.push({
          key: `browser:${cat.id}`,
          categoryId: cat.id,
          group: 'browsers',
          label: cat.browserName ? `${cat.browserName} · ${localized.name}` : localized.name,
          sizeBytes: cat.sizeBytes || 0,
          fileCount: cat.fileCount || 0,
          browserRunning: Boolean(cat.browserRunning),
          browserExe: cat.browserExe || '',
          browserName: cat.browserName || '',
        })
      } else if (cat.risk === 'safe') {
        list.push({
          key: `junk:${cat.id}`,
          categoryId: cat.id,
          group: 'system',
          label: localized.name,
          sizeBytes: cat.sizeBytes || 0,
          fileCount: cat.fileCount || 0,
        })
      }
    }

    for (const cache of radarRes?.devGamingCaches || []) {
      if (cache.risk !== 'safe') continue
      if ((cache.sizeBytes || 0) <= 0 && (cache.fileCount || 0) <= 0) continue
      list.push({
        key: `dev:${cache.id}`,
        categoryId: cache.id,
        group: 'devGaming',
        label: localizeJunkCategory(t.value, cache).name,
        sizeBytes: cache.sizeBytes || 0,
        fileCount: cache.fileCount || 0,
      })
    }

    sweepCandidates.value = list
    sweepSelectedKeys.value = new Set(list.map((item) => item.key))
    sweepCloseRunning.value = false
    sweepConfirmOpen.value = true
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    sweepPreparing.value = false
  }
}

async function executeSmartSweep() {
  const beforeScore = report.value?.score ?? null
  const selected = sweepSelectedItems.value
  const closeExes = sweepCloseRunning.value
    ? sweepRunningBrowsers.value.map((b) => b.exeName)
    : []
  sweepConfirmOpen.value = false
  if (selected.length === 0 || sweepProgress.running.value) return

  const snapshot = selected.map((item) => ({
    id: item.categoryId,
    name: item.label,
    estimatedBytes: item.sizeBytes,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))

  errorMsg.value = ''
  sweepProgress.start(snapshot)
  try {
    const res = await RunSmartSweep(
      system.SmartSweepRequest.createFrom({
        junkCategoryIds: selected.filter((i) => i.group === 'system').map((i) => i.categoryId),
        browserTargets: selected
          .filter((i) => i.group === 'browsers')
          .map((i) => ({ categoryId: i.categoryId, excludedIds: [] })),
        devCacheIds: selected.filter((i) => i.group === 'devGaming').map((i) => i.categoryId),
        closeBrowserExes: closeExes,
      })
    )
    sweepProgress.finish(res)
    emit('cleaned', res)
    await runCheck(true)
    if (beforeScore !== null && report.value && report.value.score > beforeScore) {
      scoreDelta.value = {
        before: beforeScore,
        after: report.value.score,
        diff: report.value.score - beforeScore,
      }
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    sweepProgress.fail(msg)
  }
}

const scoreToneClass = computed(() => {
  const s = report.value?.score ?? 100
  if (s >= 85) return 'text-emerald-400 border-emerald-500/40 bg-emerald-500/10'
  if (s >= 65) return 'text-amber-300 border-amber-500/40 bg-amber-500/10'
  return 'text-red-300 border-red-500/40 bg-red-500/10'
})

const scoreBarClass = computed(() => {
  const s = report.value?.score ?? 100
  if (s >= 85) return 'bg-emerald-500'
  if (s >= 65) return 'bg-amber-500'
  return 'bg-red-500'
})

function insightCopy(id: string) {
  const dict = t.value.diagnostics.insights as Record<
    string,
    { title: string; description: string; actionLabel: string }
  >
  return (
    dict[id] || {
      title: id,
      description: '',
      actionLabel: t.value.diagnostics.rescan,
    }
  )
}

function severityBadgeClass(severity: string): string {
  if (severity === 'warning') return 'border-amber-500/40 bg-amber-500/10 text-amber-300'
  if (severity === 'good') return 'border-emerald-500/40 bg-emerald-500/10 text-emerald-400'
  return 'border-border bg-canvas text-zinc-300'
}

function severityLabel(severity: string): string {
  const map = t.value.diagnostics.severity as Record<string, string>
  return map[severity] || severity
}

function formatInsightCount(insight: system.DiagnosticInsight): string {
  const units = t.value.diagnostics.countUnits as Record<string, { one: string; many: string }>
  const unit = units[insight.id] || units.default
  const label = insight.count === 1 ? unit.one : unit.many
  return `${insight.count} ${label}`
}

function inspectInsight(insight: system.DiagnosticInsight) {
  const copy = insightCopy(insight.id)
  const countText = insight.count > 0 ? formatInsightCount(insight) : ''
  const impactNote =
    insight.bytesImpact > 0
      ? `${formatBytes(insight.bytesImpact)}${countText ? ` · ${countText}` : ''}`
      : countText || undefined
  emit('inspect', {
    title: copy.title,
    badge: severityLabel(insight.severity),
    tone: insight.severity === 'warning' ? 'review' : insight.severity === 'good' ? 'safe' : 'neutral',
    summary: copy.description,
    impact: impactNote,
  })
}

function navigateTo(tab: string, subTab?: string) {
  if (
    tab === 'uninstaller' ||
    tab === 'quickClean' ||
    tab === 'browsers' ||
    tab === 'startup' ||
    tab === 'spaceRadar'
  ) {
    emit('navigate', tab, subTab)
  }
}

function issueLabel(item: system.CorruptedAppItem): string {
  const dict = t.value.diagnostics.corrupted.issues as Record<string, string>
  return dict[item.issueCode] || item.issueCode
}

function adviceText(item: system.CorruptedAppItem): string {
  const advice = t.value.diagnostics.corrupted.fixAdvice
  if (item.issueCode === 'missing_folder') {
    return item.canRepair ? advice.missing_folder_msi : advice.missing_folder
  }
  return item.folderAlive ? advice.missing_uninstaller_alive : advice.missing_uninstaller_gone
}

function inspectCorrupted(item: system.CorruptedAppItem) {
  emit('inspect', {
    title: item.app.name,
    badge: issueLabel(item),
    tone: 'review',
    summary: adviceText(item),
    detail: item.missingPath,
  })
}

async function handleRepair(item: system.CorruptedAppItem) {
  if (actionBusyId.value) return
  errorMsg.value = ''
  statusMsg.value = ''
  actionBusyId.value = `repair:${item.app.id}`
  try {
    await RepairApp(item.app)
    statusMsg.value = `${t.value.diagnostics.corrupted.repairLaunched} ${item.app.name}`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    actionBusyId.value = ''
  }
}

async function handleTraceFolder(item: system.CorruptedAppItem) {
  if (actionBusyId.value || !item.app.installLocation) return
  errorMsg.value = ''
  actionBusyId.value = `trace:${item.app.id}`
  try {
    const items = await ScanForcedTarget(item.app.installLocation)
    emit('openLeftovers', {
      subject: item.app.name,
      items: items || [],
      createBackup: Boolean(props.settings.createRegistryBackup),
    })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    actionBusyId.value = ''
  }
}

async function handleCleanEntry(item: system.CorruptedAppItem) {
  if (actionBusyId.value) return
  errorMsg.value = ''
  actionBusyId.value = `clean:${item.app.id}`
  try {
    const items = await ScanLeftovers(item.app)
    emit('openLeftovers', {
      subject: item.app.name,
      items: items || [],
      createBackup: Boolean(props.settings.createRegistryBackup),
    })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    actionBusyId.value = ''
  }
}

async function handleOpenSite(url: string) {
  try {
    await OpenExternalURL(url)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function runCheck(preserveDelta = false, force = false) {
  if (scanning.value) return
  scanning.value = true
  errorMsg.value = ''
  if (!preserveDelta) {
    scoreDelta.value = null
  }
  try {
    if (force) {
      await InvalidateCache('diagnostics')
    }
    const res = await RunDiagnostics()
    report.value = res
    const actionable =
      (res.insights || []).filter((i) => i.severity !== 'good').length +
      ((res.corruptedApps || []).length > 0 ? 1 : 0)
    emit('insightsCount', actionable)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    scanning.value = false
  }
}

defineExpose({ reload: runCheck })

onMounted(() => {
  void runCheck()
})
</script>

<template>
  <div class="flex-1 min-h-0 min-w-0 flex flex-col gap-4">
    <WorkspaceHeader
      :title="t.diagnostics.title"
      :subtitle="t.diagnostics.subtitle"
    >
      <template #actions>
        <div
          v-if="report"
          class="inline-flex items-center gap-2 h-9 px-3 rounded-lg border"
          :class="scoreToneClass"
        >
          <span class="text-micro uppercase tracking-wider">{{ t.diagnostics.scoreLabel }}</span>
          <span class="font-mono text-base font-semibold tabular-nums leading-none">{{ report.score }}</span>
          <span class="font-mono text-xs opacity-70">/100</span>
          <span
            v-if="scoreDelta && scoreDelta.diff > 0"
            class="ml-1 font-mono text-badge px-1.5 py-0.5 rounded-full border border-accent/40 bg-accent/15 text-accent-text font-semibold"
          >
            {{ scoreDelta.before }}→{{ scoreDelta.after }} ({{ t.diagnostics.smartSweep.scoreDelta.replace('{delta}', String(scoreDelta.diff)) }})
          </span>
        </div>

        <button
          type="button"
          :disabled="scanning || sweepPreparing || sweepProgress.running.value"
          @click="runCheck(false, true)"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': scanning }" />
          <span>{{ t.diagnostics.rescan }}</span>
        </button>

        <button
          type="button"
          :disabled="scanning || sweepPreparing || sweepProgress.running.value"
          @click="openSmartSweep"
          class="inline-flex items-center gap-1.5 px-3.5 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover disabled:opacity-40"
        >
          <Loader2 v-if="sweepPreparing || sweepProgress.running.value" class="w-3.5 h-3.5 animate-spin" />
          <Sparkles v-else class="w-3.5 h-3.5" />
          <span>{{ sweepPreparing ? t.diagnostics.smartSweep.scanningBtn : t.diagnostics.smartSweep.btn }}</span>
        </button>
      </template>
    </WorkspaceHeader>

    <div data-kb-scroll-root class="flex-1 min-h-0 overflow-y-auto pr-1 pb-2 flex flex-col gap-4">
    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="runCheck(false, true)"
      @dismiss="errorMsg = ''"
    />

    <div
      v-if="scanning && report"
      aria-busy="true"
      :aria-label="t.diagnostics.scanning"
      class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none"
    >
      <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
    </div>

    <div
      v-if="scanning && !report"
      aria-busy="true"
      :aria-label="t.diagnostics.scanning"
      class="flex flex-col gap-4"
    >
      <div class="h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>

      <!-- Score Bar + 4 KPI Cards Skeleton -->
      <div class="rounded-lg border border-border bg-surface p-4 flex flex-col gap-3">
        <div class="h-2 w-full rounded-full bg-canvas overflow-hidden">
          <div class="h-full w-2/3 rounded-full sk-skeleton-accent" />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          <div
            v-for="idx in 4"
            :key="idx"
            class="min-w-0 rounded-md border border-border bg-canvas p-3.5 flex flex-col gap-2"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="h-2.5 w-24 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 65}ms` }" />
              <div v-if="idx === 1" class="h-2.5 w-10 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 65}ms` }" />
            </div>
            <div class="flex items-baseline justify-between gap-2 mt-0.5">
              <div
                class="h-7 w-20 rounded"
                :class="idx === 3 ? 'sk-skeleton-accent' : 'sk-skeleton'"
                :style="{ '--sk-delay': `${idx * 65}ms` }"
              />
              <div class="h-3 w-14 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 65}ms` }" />
            </div>
          </div>
        </div>
      </div>

      <!-- Corrupted & Broken Apps Placeholder -->
      <div class="rounded-lg border border-border bg-surface p-4 flex flex-col gap-3">
        <div class="flex items-center gap-2">
          <div class="h-4 w-48 rounded sk-skeleton" />
          <div class="h-5 w-8 rounded-full sk-skeleton-accent" />
        </div>
        <div class="h-3 w-72 max-w-full rounded sk-skeleton-subtle" />
        <div class="rounded-md border border-border bg-canvas px-4 py-3 flex items-center gap-2.5">
          <div class="w-4 h-4 rounded-full sk-skeleton-accent shrink-0" />
          <div class="h-3.5 w-64 max-w-full rounded sk-skeleton" />
        </div>
      </div>

      <!-- Actionable Insights Grid Skeleton -->
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
        <div
          v-for="idx in 4"
          :key="idx"
          class="min-w-0 rounded-lg border border-border bg-surface p-4 flex flex-col justify-between gap-3"
        >
          <div class="flex flex-col gap-2">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-2 min-w-0 flex-1">
                <div class="h-5 w-14 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
                <div
                  class="h-4 rounded sk-skeleton"
                  :style="{ width: `${45 + ((idx * 11) % 30)}%`, '--sk-delay': `${idx * 70}ms` }"
                />
              </div>
              <div class="h-4 w-16 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 70}ms` }" />
            </div>
            <div class="h-3 w-11/12 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 70}ms` }" />
            <div class="h-3 w-3/4 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 70}ms` }" />
          </div>
          <div class="flex items-center justify-end">
            <div class="h-8 w-28 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 70}ms` }" />
          </div>
        </div>
      </div>
    </div>

    <template v-else-if="report">
      <!-- Score Bar + 4 Metrics -->
      <div class="rounded-lg border border-border bg-surface p-4 flex flex-col gap-3">
        <div class="h-2 w-full rounded-full bg-canvas overflow-hidden">
          <div
            class="h-full rounded-full transition-[width] duration-300"
            :class="scoreBarClass"
            :style="{ width: `${report.score}%` }"
          />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          <div class="min-w-0 rounded-md border border-border bg-canvas p-3.5">
            <div class="flex items-center justify-between gap-2 text-micro text-zinc-500 uppercase tracking-wider">
              <span class="truncate">{{ t.diagnostics.metrics.heavyApps }}</span>
              <span class="font-mono text-badge text-zinc-400 shrink-0">{{ heavyThresholdLabel }}</span>
            </div>
            <div class="mt-1.5 flex items-baseline justify-between gap-2 min-w-0">
              <span class="font-mono text-2xl font-semibold tabular-nums text-zinc-100 shrink-0">{{ report.heavyAppsCount }}</span>
              <span class="font-mono text-xs tabular-nums text-zinc-400 truncate">{{ formatBytes(report.heavyAppsBytes) }}</span>
            </div>
          </div>

          <div class="min-w-0 rounded-md border border-border bg-canvas p-3.5">
            <div class="text-micro text-zinc-500 uppercase tracking-wider truncate">{{ t.diagnostics.metrics.startupRam }}</div>
            <div class="mt-1.5 flex items-baseline justify-between gap-2 min-w-0">
              <span class="font-mono text-2xl font-semibold tabular-nums text-zinc-100 shrink-0">{{ formatBytes(report.activeStartupRamBytes) }}</span>
              <span class="font-mono text-xs tabular-nums text-zinc-400 truncate">{{ report.heavyServicesCount }} ≥ 80 MB</span>
            </div>
          </div>

          <div class="min-w-0 rounded-md border border-border bg-canvas p-3.5">
            <div class="text-micro text-zinc-500 uppercase tracking-wider truncate">{{ t.diagnostics.metrics.safeJunk }}</div>
            <div class="mt-1.5 flex items-baseline justify-between gap-2 min-w-0">
              <span class="font-mono text-2xl font-semibold tabular-nums text-emerald-400 shrink-0">
                {{ formatBytes(report.reclaimableJunkBytes + report.devGamingCacheBytes) }}
              </span>
              <span class="font-mono text-xs text-zinc-400 truncate">{{ t.diagnostics.metrics.safeJunkScope }}</span>
            </div>
          </div>

          <div class="min-w-0 rounded-md border border-border bg-canvas p-3.5">
            <div class="text-micro text-zinc-500 uppercase tracking-wider truncate">{{ t.diagnostics.metrics.orphanedTraces }}</div>
            <div class="mt-1.5 flex items-baseline justify-between gap-2 min-w-0">
              <span class="font-mono text-2xl font-semibold tabular-nums text-zinc-100 shrink-0">
                {{ report.orphanedAppsCount + report.orphanedBrowsersCount }}
              </span>
              <span class="font-mono text-xs tabular-nums text-zinc-400 truncate">{{ formatBytes(report.orphanedBrowsersBytes) }}</span>
            </div>
          </div>
        </div>
      </div>

      <div
        v-if="statusMsg"
        class="px-4 py-2.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-xs font-mono text-emerald-300 flex items-center justify-between gap-2"
      >
        <span>{{ statusMsg }}</span>
        <button
          type="button"
          :aria-label="t.app.windowControls.dismiss"
          @click="statusMsg = ''"
          class="shrink-0 p-1 rounded hover:bg-emerald-500/20 transition-colors"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <!-- Corrupted & Broken Applications (with repair / cleanup options) -->
      <div
        class="rounded-lg border border-border bg-surface p-4 flex flex-col gap-3"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div class="flex items-center gap-2">
              <h2 class="text-sm font-semibold text-zinc-100">{{ t.diagnostics.corrupted.title }}</h2>
              <span
                class="font-mono text-micro px-2 py-0.2 rounded-full border"
                :class="
                  corruptedApps.length > 0
                    ? 'border-amber-500/40 bg-amber-500/10 text-amber-300'
                    : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-400'
                "
              >
                {{ corruptedApps.length }}
              </span>
            </div>
            <p class="text-xs text-zinc-400 mt-0.5">{{ t.diagnostics.corrupted.subtitle }}</p>
          </div>
        </div>

        <div
          v-if="corruptedApps.length === 0"
          class="rounded-md border border-border bg-canvas px-4 py-3 flex items-center gap-2.5 text-xs"
        >
          <CheckCircle2 class="w-4 h-4 text-emerald-400 shrink-0" />
          <div>
            <span class="font-medium text-zinc-100">{{ t.diagnostics.corrupted.healthyTitle }}</span>
            <span class="text-zinc-400 ml-1.5">— {{ t.diagnostics.corrupted.healthyHint }}</span>
          </div>
        </div>

        <div v-else class="flex flex-col gap-2.5">
          <article
            v-for="item in corruptedApps"
            :key="item.app.id"
            @mouseenter="inspectCorrupted(item)"
            @click="inspectCorrupted(item)"
            class="rounded-md border border-border bg-canvas p-3.5 flex flex-col gap-2.5 hover:bg-surfaceHover transition-colors"
          >
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div class="flex items-center gap-3 min-w-0 flex-1">
                <div class="w-8 h-8 rounded-md border border-border bg-surface flex items-center justify-center shrink-0 overflow-hidden">
                  <img
                    v-if="item.app.iconDataUri"
                    :src="item.app.iconDataUri"
                    :alt="item.app.name"
                    loading="lazy"
                    @error="item.app.iconDataUri = ''"
                    class="w-full h-full object-contain p-0.5"
                  />
                  <AlertTriangle v-else class="w-4 h-4 text-amber-400" />
                </div>

                <div class="min-w-0 flex-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <h3 class="text-row font-medium text-zinc-100 truncate">{{ item.app.name }}</h3>
                    <span class="text-badge px-2 py-0.2 rounded-full border border-amber-500/40 bg-amber-500/10 text-amber-300 shrink-0">
                      {{ issueLabel(item) }}
                    </span>
                  </div>
                  <div
                    class="text-micro font-mono text-zinc-500 truncate mt-0.5"
                    :title="item.missingPath"
                  >
                    {{ item.app.publisher || t.uninstaller.meta.unknownPublisher }}
                    <span v-if="item.app.version"> · v{{ item.app.version }}</span>
                    · {{ t.diagnostics.corrupted.missingLabel }}: {{ item.missingPath }}
                  </div>
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-1.5 shrink-0" @click.stop>
                <button
                  v-if="item.canRepair"
                  type="button"
                  :disabled="Boolean(actionBusyId)"
                  @click="handleRepair(item)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-accent/40 bg-accent/10 text-accent-text text-xs font-medium hover:bg-accent/20 transition-colors disabled:opacity-40"
                >
                  <Loader2 v-if="actionBusyId === `repair:${item.app.id}`" class="w-3.5 h-3.5 animate-spin" />
                  <Wrench v-else class="w-3.5 h-3.5" />
                  <span>{{ t.diagnostics.corrupted.actions.repairMsi }}</span>
                </button>

                <button
                  v-if="item.folderAlive"
                  type="button"
                  :disabled="Boolean(actionBusyId)"
                  @click="handleTraceFolder(item)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
                >
                  <Loader2 v-if="actionBusyId === `trace:${item.app.id}`" class="w-3.5 h-3.5 animate-spin" />
                  <FolderSearch v-else class="w-3.5 h-3.5 text-emerald-400" />
                  <span>{{ t.diagnostics.corrupted.actions.traceFolder }}</span>
                </button>

                <button
                  type="button"
                  :disabled="Boolean(actionBusyId)"
                  @click="handleCleanEntry(item)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-surface text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 disabled:opacity-40 transition-colors"
                >
                  <Loader2 v-if="actionBusyId === `clean:${item.app.id}`" class="w-3.5 h-3.5 animate-spin" />
                  <Trash2 v-else class="w-3.5 h-3.5" />
                  <span>{{ t.diagnostics.corrupted.actions.cleanEntry }}</span>
                </button>

                <button
                  v-if="item.app.website && item.app.website.toLowerCase().startsWith('https://')"
                  type="button"
                  @click="handleOpenSite(item.app.website)"
                  class="inline-flex items-center gap-1 px-2 h-7 rounded-md border border-border bg-surface text-xs text-zinc-300 hover:text-zinc-100"
                >
                  <ExternalLink class="w-3.5 h-3.5" />
                  <span>{{ t.diagnostics.corrupted.actions.officialSite }}</span>
                </button>
              </div>
            </div>

            <div class="rounded border border-border/70 bg-surface px-3 py-2 text-xs text-zinc-300">
              <span class="font-semibold text-zinc-100">{{ t.diagnostics.corrupted.howToFixLabel }}</span>
              {{ adviceText(item) }}
            </div>
          </article>
        </div>
      </div>

      <!-- Actionable Insights -->
      <div v-if="report.insights.length > 0" class="grid grid-cols-1 lg:grid-cols-2 gap-3">
        <article
          v-for="insight in report.insights"
          :key="insight.id"
          @mouseenter="inspectInsight(insight)"
          @click="inspectInsight(insight)"
          class="min-w-0 rounded-lg border border-border bg-surface hover:bg-surfaceHover p-4 transition-colors flex flex-col justify-between gap-3"
        >
          <div class="flex items-start gap-3">
            <div class="h-9 w-9 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0">
              <CheckCircle2 v-if="insight.severity === 'good'" class="w-4 h-4 text-emerald-400" />
              <ShieldAlert v-else-if="insight.severity === 'warning'" class="w-4 h-4 text-amber-400" />
              <Cpu v-else-if="insight.category === 'ram'" class="w-4 h-4 text-emerald-400" />
              <Globe v-else-if="insight.category === 'browser'" class="w-4 h-4 text-emerald-400" />
              <HardDrive v-else-if="insight.category === 'disk'" class="w-4 h-4 text-emerald-400" />
              <Sparkles v-else class="w-4 h-4 text-emerald-400" />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="text-sm font-medium text-zinc-100">{{ insightCopy(insight.id).title }}</h3>
                <span
                  class="text-micro px-2 py-0.5 rounded-full border"
                  :class="severityBadgeClass(insight.severity)"
                >
                  {{ severityLabel(insight.severity) }}
                </span>
              </div>
              <p class="text-xs text-zinc-400 mt-1">{{ insightCopy(insight.id).description }}</p>
            </div>
          </div>

          <div class="pt-2.5 border-t border-border flex items-center justify-between gap-2">
            <div class="font-mono text-xs text-zinc-300 flex items-center gap-2">
              <span v-if="insight.bytesImpact > 0" class="text-emerald-400 font-semibold">
                {{ formatBytes(insight.bytesImpact) }}
              </span>
              <span v-if="insight.count > 0" class="text-zinc-400">
                <template v-if="insight.bytesImpact > 0">· </template>{{ formatInsightCount(insight) }}
              </span>
            </div>

            <button
              type="button"
              @click.stop="navigateTo(insight.targetTab, insight.id === 'obsolete_installers' ? 'installers' : undefined)"
              class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover hover:border-emerald-500/40 transition-colors"
            >
              <span>{{ insightCopy(insight.id).actionLabel }}</span>
              <ArrowRight class="w-3.5 h-3.5 text-emerald-400" />
            </button>
          </div>
        </article>
      </div>
    </template>
    </div>

    <ConfirmModal
      :open="sweepConfirmOpen"
      :title="t.diagnostics.smartSweep.modalTitle"
      :body="sweepCandidates.length > 0 ? t.diagnostics.smartSweep.modalBody : t.diagnostics.smartSweep.emptyHint"
      :cancel-label="t.diagnostics.smartSweep.cancelBtn"
      :confirm-label="`${t.diagnostics.smartSweep.confirmBtn} (${formatBytes(sweepSelectedBytes)})`"
      :confirm-disabled="sweepSelectedItems.length === 0"
      tone="accent"
      icon="shield"
      max-width="xl"
      @cancel="sweepConfirmOpen = false"
      @confirm="executeSmartSweep"
    >
      <div
        v-if="sweepCandidates.length === 0"
        class="rounded-md border border-border bg-canvas p-4 flex items-center gap-2.5 text-xs text-zinc-200"
      >
        <CheckCircle2 class="w-4 h-4 text-accent-text shrink-0" />
        <span>{{ t.diagnostics.smartSweep.emptyTitle }}</span>
      </div>

      <div v-else class="flex flex-col gap-2.5">
        <div class="sk-table-scroll max-h-60 overflow-y-auto rounded-md border border-border bg-canvas p-3 flex flex-col gap-3">
          <div v-for="group in sweepGroups" :key="group.key" class="flex flex-col gap-1.5">
            <div class="text-micro font-mono uppercase tracking-wider text-zinc-500 px-1">
              {{ group.label }}
            </div>
            <button
              v-for="item in group.items"
              :key="item.key"
              type="button"
              role="checkbox"
              :aria-checked="sweepSelectedKeys.has(item.key)"
              @click="toggleSweepItem(item.key)"
              class="w-full text-left group px-2.5 py-2 rounded-md border flex items-center justify-between gap-2.5 transition-colors cursor-pointer"
              :class="
                sweepSelectedKeys.has(item.key)
                  ? 'border-accent/45 bg-accent/[0.06] hover:bg-accent/[0.09]'
                  : 'border-border bg-surface/60 hover:bg-surfaceHover'
              "
            >
              <div class="flex items-center gap-2.5 min-w-0 flex-1">
                <SakenCheckbox
                  size="sm"
                  :interactive="false"
                  :checked="sweepSelectedKeys.has(item.key)"
                  class="shrink-0"
                />
                <span class="text-xs text-zinc-100 truncate">{{ item.label }}</span>
                <span
                  v-if="item.browserRunning"
                  class="text-badge px-1.5 py-0.2 rounded-full border border-warning/35 bg-warning/10 text-warning-text shrink-0"
                >
                  {{ t.browsers.runningBadge }}
                </span>
              </div>
              <span class="font-mono text-xs tabular-nums text-zinc-300 shrink-0">
                {{ formatBytes(item.sizeBytes) }}
              </span>
            </button>
          </div>
        </div>

        <button
          v-if="sweepRunningBrowsers.length > 0"
          type="button"
          role="checkbox"
          :aria-checked="sweepCloseRunning"
          @click="sweepCloseRunning = !sweepCloseRunning"
          class="w-full text-left group flex items-start gap-2.5 rounded-md border p-3 transition-colors cursor-pointer select-none"
          :class="
            sweepCloseRunning
              ? 'border-warning/45 bg-warning/10 hover:bg-warning/15'
              : 'border-border bg-canvas hover:bg-surfaceHover'
          "
        >
          <SakenCheckbox
            size="sm"
            :interactive="false"
            :checked="sweepCloseRunning"
            class="mt-0.5 shrink-0"
          />
          <div class="min-w-0 flex-1">
            <div class="text-xs font-medium text-zinc-100">
              {{
                t.browsers.closeRunningBeforeClean.replace(
                  '{browsers}',
                  sweepRunningBrowsers.map((b) => b.name).join(', ')
                )
              }}
            </div>
            <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">
              {{ t.browsers.closeRunningHint }}
            </p>
          </div>
        </button>
      </div>
    </ConfirmModal>

    <CleanupProgressModal
      :open="sweepProgress.open.value"
      :locale="locale"
      :running="sweepProgress.running.value"
      :cancelling="sweepProgress.cancelling.value"
      :cancelled="sweepProgress.cancelled.value"
      :title-running="t.cleanupProgress.smartSweepTitleRunning"
      :subtitle="t.diagnostics.smartSweep.modalTitle"
      :items="sweepProgress.rows.value"
      :completed-count="sweepProgress.completedCount.value"
      :total-count="sweepProgress.totalCount.value"
      :freed-bytes="sweepProgress.freedBytes.value"
      :removed-count="sweepProgress.removedCount.value"
      :skipped-count="sweepProgress.skippedCount.value"
      :elapsed-ms="sweepProgress.elapsedMs.value"
      :eta-seconds="sweepProgress.etaSeconds.value"
      :errors="sweepProgress.errors.value"
      @cancel="sweepProgress.cancel"
      @close="sweepProgress.close"
    />
  </div>
</template>
