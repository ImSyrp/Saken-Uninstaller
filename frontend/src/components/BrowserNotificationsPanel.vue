<script lang="ts" setup>
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import {
  AlertTriangle,
  Ban,
  Bell,
  BellOff,
  CheckCircle2,
  Globe,
  Search,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import {
  GetBrowserNotifications,
  InvalidateCache,
  RevokeBrowserNotifications,
} from '../../wailsjs/go/main/App'
import type { system } from '../../wailsjs/go/models'
import { useCleanupProgress } from '../composables/useCleanupProgress'
import { useEscapeClearSelection, useRangeSelection } from '../composables/useRangeSelection'
import { useSearchShortcut } from '../composables/useSearchShortcut'
import { getMessages, type Locale } from '../i18n'
import { isInteractiveEventTarget } from '../utils/dom'
import { formatUnixDate } from '../utils/format'
import type { InspectorInfo } from './InspectorBar.vue'
import CleanupProgressModal from './ui/CleanupProgressModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import ErrorBanner from './ui/ErrorBanner.vue'
import FilterPillBar, { type FilterPillOption } from './ui/FilterPillBar.vue'
import FloatingActionDock from './ui/FloatingActionDock.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'

type NotifFilter = 'all' | 'suspicious' | 'allow' | 'block'
type RevokeMode = 'block' | 'remove' | 'allow'

const props = withDefaults(
  defineProps<{
    locale: Locale
    active?: boolean
  }>(),
  {
    active: true,
  }
)

const emit = defineEmits<{
  notificationsCount: [count: number]
  statsChange: [stats: { totalCount: number; suspiciousCount: number; selectedCount: number; loading: boolean }]
  cleaned: [result: system.CleanResult]
  busyChange: [active: boolean]
  inspect: [info: InspectorInfo]
}>()

const t = computed(() => getMessages(props.locale))
const sites = shallowRef<system.BrowserNotificationSite[]>([])
const loading = ref(false)
const errorMsg = ref('')
const query = ref('')
const browserFilter = ref('all')
const statusFilter = ref<NotifFilter>('all')
const selectedIds = ref<Set<string>>(new Set())
const confirmOpen = ref(false)
const singleConfirmSite = ref<system.BrowserNotificationSite | null>(null)
const revokeMode = ref<RevokeMode>('remove')
const closeRunningBeforeRevoke = ref(false)
const searchInputRef = ref<HTMLInputElement | null>(null)
const toolbarRef = ref<HTMLElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)

const rangeSelection = useRangeSelection()
const progress = useCleanupProgress('browserNotifications', (active) => emit('busyChange', active))
const revoking = computed(() => progress.running.value)

useSearchShortcut(searchInputRef)

watch([browserFilter, statusFilter, query], () => {
  rangeSelection.resetAnchor()
})

useEscapeClearSelection(
  rootRef,
  () => selectedIds.value.size > 0 && !loading.value && !revoking.value && !confirmOpen.value,
  clearSelection
)

const browserOptions = computed<SakenSelectOption<string>[]>(() => {
  const seen = new Map<string, string>()
  for (const site of sites.value) {
    if (site.browserId && !seen.has(site.browserId)) {
      seen.set(site.browserId, site.browserName || site.browserId)
    }
  }
  const opts: SakenSelectOption<string>[] = [
    { value: 'all', label: t.value.browsers.notifications.allBrowsers, icon: Globe },
  ]
  for (const [id, name] of seen.entries()) {
    opts.push({ value: id, label: name, icon: Globe })
  }
  return opts
})

const filterCounts = computed(() => {
  let suspicious = 0
  let allow = 0
  let block = 0
  let baseCount = 0
  for (const site of sites.value) {
    if (browserFilter.value !== 'all' && site.browserId !== browserFilter.value) continue
    baseCount++
    if (site.riskLevel === 'suspicious') suspicious++
    if (site.permission === 'allow') allow++
    else block++
  }
  return { all: baseCount, suspicious, allow, block }
})

const totalSuspiciousCount = computed(() =>
  sites.value.filter((site) => site.riskLevel === 'suspicious').length
)

const pillOptions = computed<FilterPillOption[]>(() => [
  { id: 'all', label: t.value.browsers.notifications.filters.all, count: filterCounts.value.all },
  { id: 'suspicious', label: t.value.browsers.notifications.filters.suspicious, count: filterCounts.value.suspicious },
  { id: 'allow', label: t.value.browsers.notifications.filters.allow, count: filterCounts.value.allow },
  { id: 'block', label: t.value.browsers.notifications.filters.block, count: filterCounts.value.block },
])

const filteredSites = computed(() => {
  const q = query.value.trim().toLowerCase()
  return sites.value.filter((site) => {
    if (browserFilter.value !== 'all' && site.browserId !== browserFilter.value) return false
    if (statusFilter.value === 'suspicious' && site.riskLevel !== 'suspicious') return false
    if (statusFilter.value === 'allow' && site.permission !== 'allow') return false
    if (statusFilter.value === 'block' && site.permission !== 'block') return false
    if (!q) return true
    return (
      site.host.toLowerCase().includes(q) ||
      site.origin.toLowerCase().includes(q) ||
      site.browserName.toLowerCase().includes(q) ||
      site.profileName.toLowerCase().includes(q) ||
      (site.riskReason || '').toLowerCase().includes(q)
    )
  })
})

const selectedSites = computed(() =>
  sites.value.filter((site) => selectedIds.value.has(site.id))
)

const hasSelectedBlocked = computed(() =>
  selectedSites.value.some((site) => site.permission === 'block')
)

const hasSelectedAllowed = computed(() =>
  selectedSites.value.some((site) => site.permission === 'allow')
)

const activeModeHint = computed(() => {
  if (revokeMode.value === 'block') return t.value.browsers.notifications.modeBlockHint
  if (revokeMode.value === 'allow') return t.value.browsers.notifications.modeAllowHint
  return t.value.browsers.notifications.modeRemoveHint
})

const suspiciousVisibleSites = computed(() =>
  filteredSites.value.filter((site) => site.riskLevel === 'suspicious')
)

const allFilteredSelected = computed(
  () =>
    filteredSites.value.length > 0 &&
    filteredSites.value.every((site) => selectedIds.value.has(site.id))
)

const pendingTargets = computed(() =>
  singleConfirmSite.value ? [singleConfirmSite.value] : selectedSites.value
)

const pendingRunningBrowsers = computed(() => {
  const seen = new Map<string, string>()
  for (const site of pendingTargets.value) {
    if (site.browserRunning && site.browserExe) {
      seen.set(site.browserExe.toLowerCase(), site.browserName || site.browserExe)
    }
  }
  return Array.from(seen.entries()).map(([exeName, name]) => ({ exeName, name }))
})

watch(
  [() => sites.value.length, totalSuspiciousCount, () => selectedSites.value.length, loading],
  () => {
    emit('statsChange', {
      totalCount: sites.value.length,
      suspiciousCount: totalSuspiciousCount.value,
      selectedCount: selectedSites.value.length,
      loading: loading.value,
    })
  },
  { immediate: true }
)

function setStatusFilter(id: string) {
  if (id === 'suspicious' || id === 'allow' || id === 'block') {
    statusFilter.value = id
  } else {
    statusFilter.value = 'all'
  }
}

function clearSelection() {
  selectedIds.value = new Set()
  rangeSelection.resetAnchor()
}

function toggleSelectAllFiltered() {
  const next = new Set(selectedIds.value)
  if (allFilteredSelected.value) {
    for (const site of filteredSites.value) next.delete(site.id)
  } else {
    for (const site of filteredSites.value) next.add(site.id)
  }
  selectedIds.value = next
}

function selectSuspicious() {
  const next = new Set(selectedIds.value)
  for (const site of sites.value) {
    if (site.riskLevel === 'suspicious') next.add(site.id)
  }
  selectedIds.value = next
}

function onRowClick(site: system.BrowserNotificationSite, event: MouseEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  selectedIds.value = rangeSelection.toggle(
    selectedIds.value,
    filteredSites.value.map((item) => item.id),
    site.id,
    event.shiftKey
  )
}

function onRowKeyDown(site: system.BrowserNotificationSite, event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  selectedIds.value = rangeSelection.toggle(
    selectedIds.value,
    filteredSites.value.map((item) => item.id),
    site.id,
    event.shiftKey
  )
  inspectSite(site)
}

function inspectSite(site: system.BrowserNotificationSite) {
  const permLabel =
    site.permission === 'allow'
      ? t.value.browsers.notifications.allowBadge
      : t.value.browsers.notifications.blockBadge
  const tone =
    site.riskLevel === 'suspicious'
      ? 'review'
      : site.riskLevel === 'trusted'
        ? 'safe'
        : 'neutral'
  const summaryText = site.riskReason
    ? site.riskReason
    : site.riskLevel === 'trusted'
      ? t.value.browsers.notifications.trustedHint
      : t.value.browsers.notifications.normalHint

  emit('inspect', {
    title: site.host,
    badge: site.riskLevel === 'suspicious' ? t.value.browsers.notifications.suspiciousBadge : permLabel,
    tone,
    summary: summaryText,
    detail: `${site.browserName} · ${site.profileName} · ${site.origin}`,
  })
}

function requestActionSelected(mode: RevokeMode) {
  if (selectedSites.value.length === 0 || revoking.value) return
  singleConfirmSite.value = null
  revokeMode.value = mode
  closeRunningBeforeRevoke.value = pendingRunningBrowsers.value.length > 0
  confirmOpen.value = true
}

function requestActionSingle(site: system.BrowserNotificationSite, mode: RevokeMode) {
  if (revoking.value) return
  singleConfirmSite.value = site
  revokeMode.value = mode
  closeRunningBeforeRevoke.value = Boolean(site.browserRunning && site.browserExe)
  confirmOpen.value = true
}

async function executeRevoke() {
  const targets = [...pendingTargets.value]
  const exesToClose = closeRunningBeforeRevoke.value
    ? pendingRunningBrowsers.value.map((b) => b.exeName)
    : []
  const mode = revokeMode.value
  confirmOpen.value = false
  singleConfirmSite.value = null
  if (targets.length === 0 || revoking.value) return

  const snapshot = targets.map((site) => ({
    id: site.id,
    name: `${site.host} (${site.browserName})`,
    estimatedBytes: 0,
    status: 'pending' as const,
    freedBytes: 0,
    removedCount: 0,
    skippedCount: 0,
  }))
  errorMsg.value = ''
  progress.start(snapshot)
  try {
    const result = await RevokeBrowserNotifications({
      siteIds: targets.map((site) => site.id),
      mode,
      closeBrowserExes: exesToClose,
    })
    progress.finish(result)
    emit('cleaned', result)
    clearSelection()
    await loadNotifications(false)
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    errorMsg.value = msg
    progress.fail(msg)
  }
}

async function loadNotifications(force = false) {
  if (loading.value || revoking.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    if (force) {
      await InvalidateCache('browserNotifications')
    }
    const list = await GetBrowserNotifications()
    sites.value = list || []
    const validSet = new Set(sites.value.map((s) => s.id))
    const nextSel = new Set<string>()
    for (const id of selectedIds.value) {
      if (validSet.has(id)) nextSel.add(id)
    }
    selectedIds.value = nextSel
    emit('notificationsCount', sites.value.length)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

defineExpose({ reload: loadNotifications })

onMounted(() => {
  void loadNotifications(false)
})
</script>

<template>
  <section ref="rootRef" class="min-w-0 flex flex-col gap-4">
    <div ref="toolbarRef" class="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative group w-64 lg:w-72 max-w-full shrink-0">
          <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            ref="searchInputRef"
            v-model="query"
            type="text"
            :placeholder="t.browsers.notifications.searchPlaceholder"
            @keydown.escape="query ? (query = '') : searchInputRef?.blur()"
            class="w-full h-9 pl-9 pr-16 rounded-md border border-border bg-surface text-xs text-ellipsis text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
          />
          <button
            v-if="query"
            type="button"
            :aria-label="t.common.clearSearch"
            @click="query = ''"
            class="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover"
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

        <div class="w-44 shrink-0">
          <SakenSelect
            v-model="browserFilter"
            :options="browserOptions"
            size="md"
            surface="surface"
            :min-menu-width="180"
            :aria-label="t.browsers.selectBrowser"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <FilterPillBar
          :model-value="statusFilter"
          :options="pillOptions"
          :aria-label="t.browsers.subTabs.notifications"
          @update:model-value="setStatusFilter"
        />

        <button
          v-if="totalSuspiciousCount > 0"
          type="button"
          :disabled="loading || revoking"
          @click="selectSuspicious"
          class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-warning/35 bg-warning/10 text-warning-text hover:bg-warning/15 disabled:opacity-40 transition-colors"
        >
          <Sparkles class="w-3.5 h-3.5" />
          <span>{{ t.browsers.notifications.selectSuspicious }}</span>
        </button>

        <button
          v-if="filteredSites.length > 0"
          type="button"
          :disabled="loading || revoking"
          @click="toggleSelectAllFiltered"
          class="px-3 h-9 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40"
        >
          {{ allFilteredSelected ? t.browsers.clear : t.browsers.panel.selectAll }}
        </button>
      </div>
    </div>

    <div
      v-if="selectedSites.length > 0"
      class="shrink-0 rounded-lg border border-border bg-surface px-4 py-2.5 flex flex-wrap items-center justify-between gap-2.5"
    >
      <div class="flex items-center gap-2 text-xs">
        <span class="font-mono font-semibold tabular-nums text-accent-text">
          {{ selectedSites.length }}
        </span>
        <span class="text-zinc-300">{{ t.dock.selected }}</span>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <button
          type="button"
          :disabled="loading || revoking"
          @click="requestActionSelected('block')"
          class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-warning/40 bg-warning/10 text-warning-text font-medium hover:bg-warning/20 disabled:opacity-40 transition-colors"
        >
          <Ban class="w-3.5 h-3.5" />
          <span>{{ t.browsers.notifications.blockSelected }}</span>
        </button>

        <button
          v-if="hasSelectedBlocked"
          type="button"
          :disabled="loading || revoking"
          @click="requestActionSelected('allow')"
          class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-accent/40 bg-accent/10 text-accent-text font-medium hover:bg-accent/20 disabled:opacity-40 transition-colors"
        >
          <Bell class="w-3.5 h-3.5" />
          <span>{{ t.browsers.notifications.allowSelected }}</span>
        </button>

        <button
          type="button"
          :disabled="loading || revoking"
          @click="requestActionSelected('remove')"
          class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-danger/35 bg-danger/10 text-danger-text font-medium hover:bg-danger/20 disabled:opacity-40 transition-colors"
        >
          <Trash2 class="w-3.5 h-3.5" />
          <span>{{ t.browsers.notifications.deleteRulesSelected }}</span>
        </button>

        <button
          type="button"
          :disabled="loading || revoking"
          @click="clearSelection"
          class="px-2.5 h-8 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.browsers.clear }}
        </button>
      </div>
    </div>

    <ErrorBanner
      :message="errorMsg"
      :locale="locale"
      :can-retry="true"
      @retry="loadNotifications(true)"
      @dismiss="errorMsg = ''"
    />

    <!-- Loading Skeleton -->
    <div v-if="loading && sites.length === 0" class="rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
      <div class="grid grid-cols-[minmax(0,2fr)_150px_110px_115px_190px] gap-2 px-4 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
        <div class="flex items-center gap-3 min-w-0">
          <SakenCheckbox size="sm" :disabled="true" :checked="false" />
          <span class="truncate">{{ t.browsers.notifications.columns.website }}</span>
        </div>
        <div class="truncate">{{ t.browsers.notifications.columns.browser }}</div>
        <div class="truncate">{{ t.browsers.notifications.columns.status }}</div>
        <div class="truncate">{{ t.browsers.notifications.columns.updated }}</div>
        <div class="text-right truncate">{{ t.browsers.notifications.columns.actions }}</div>
      </div>
      <div v-for="idx in 6" :key="idx" class="px-4 py-3 flex items-center justify-between gap-3">
        <div class="flex items-center gap-3 min-w-0 flex-1">
          <div class="w-4 h-4 rounded sk-skeleton shrink-0" />
          <div class="w-8 h-8 rounded-md sk-skeleton shrink-0" />
          <div class="flex-1 flex flex-col gap-1.5">
            <div class="h-3.5 w-44 rounded sk-skeleton" />
            <div class="h-2.5 w-64 rounded sk-skeleton-subtle" />
          </div>
        </div>
        <div class="h-3.5 w-16 rounded sk-skeleton shrink-0" />
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="filteredSites.length === 0"
      class="rounded-lg border border-border bg-surface p-10 text-center flex flex-col items-center gap-2"
    >
      <CheckCircle2 v-if="sites.length === 0" class="w-6 h-6 text-accent-text opacity-80" />
      <p class="text-xs font-mono text-zinc-400">
        {{ sites.length === 0 ? t.browsers.notifications.empty : t.browsers.notifications.noMatch }}
      </p>
    </div>

    <!-- Notification Permissions Table -->
    <div v-else class="rounded-lg border border-border bg-surface overflow-hidden">
      <div class="grid grid-cols-[minmax(0,2fr)_150px_110px_115px_190px] gap-2 px-4 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
        <div class="flex items-center gap-3 min-w-0">
          <SakenCheckbox
            size="sm"
            :checked="allFilteredSelected"
            :disabled="filteredSites.length === 0 || revoking"
            :title="t.browsers.panel.selectAll"
            @change="toggleSelectAllFiltered"
          />
          <span class="truncate">{{ t.browsers.notifications.columns.website }}</span>
        </div>
        <div class="truncate">{{ t.browsers.notifications.columns.browser }}</div>
        <div class="truncate">{{ t.browsers.notifications.columns.status }}</div>
        <div class="truncate">{{ t.browsers.notifications.columns.updated }}</div>
        <div class="text-right truncate">{{ t.browsers.notifications.columns.actions }}</div>
      </div>

      <div class="divide-y divide-border">
        <div
          v-for="site in filteredSites"
          :key="site.id"
          role="checkbox"
          tabindex="0"
          :aria-checked="selectedIds.has(site.id)"
          @mouseenter="inspectSite(site)"
          @click="onRowClick(site, $event)"
          @keydown.enter="onRowKeyDown(site, $event)"
          @keydown.space="onRowKeyDown(site, $event)"
          class="sk-virtual-row group grid grid-cols-[minmax(0,2fr)_150px_110px_115px_190px] gap-2 px-4 py-2.5 items-center cursor-pointer hover:bg-surfaceHover transition-[background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/40"
          :class="selectedIds.has(site.id) ? 'sk-row-selected' : 'sk-row-hover'"
        >
          <!-- Col 1: Website -->
          <div class="flex items-center gap-3 min-w-0">
            <SakenCheckbox
              size="sm"
              :interactive="false"
              :checked="selectedIds.has(site.id)"
              class="shrink-0"
            />

            <div class="w-8 h-8 rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden">
              <img
                v-if="site.browserIcon"
                :src="site.browserIcon"
                :alt="site.browserName"
                loading="lazy"
                class="w-5 h-5 object-contain"
              />
              <Bell v-else class="w-4 h-4 text-zinc-400" />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-row font-medium text-zinc-100 truncate">{{ site.host }}</span>
                <span
                  v-if="site.riskLevel === 'suspicious'"
                  class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border border-warning/35 bg-warning/10 text-warning-text shrink-0"
                >
                  <ShieldAlert class="w-2.5 h-2.5" />
                  <span>{{ t.browsers.notifications.suspiciousBadge }}</span>
                </span>
                <span
                  v-else-if="site.riskLevel === 'trusted'"
                  class="inline-flex items-center gap-1 text-badge text-accent-text shrink-0"
                  :title="t.browsers.notifications.trustedBadge"
                >
                  <ShieldCheck class="w-3 h-3" />
                </span>
              </div>

              <div class="text-micro truncate mt-0.5" :class="site.riskReason ? 'text-warning-text' : 'font-mono text-zinc-500'">
                {{ site.riskReason || site.origin }}
              </div>
            </div>
          </div>

          <!-- Col 2: Browser & Profile -->
          <div class="min-w-0">
            <div class="text-xs text-zinc-200 truncate">{{ site.browserName }}</div>
            <div class="text-micro font-mono text-zinc-500 truncate">{{ site.profileName }}</div>
          </div>

          <!-- Col 3: Permission Status -->
          <div class="min-w-0">
            <span
              class="inline-flex items-center gap-1 text-badge px-2 py-0.5 rounded-full border font-medium"
              :class="
                site.permission === 'allow'
                  ? 'border-accent/35 bg-accent/10 text-accent-text'
                  : 'border-border bg-canvas text-zinc-400'
              "
            >
              <Bell v-if="site.permission === 'allow'" class="w-2.5 h-2.5 shrink-0" />
              <BellOff v-else class="w-2.5 h-2.5 shrink-0" />
              <span>{{ site.permission === 'allow' ? t.browsers.notifications.allowBadge : t.browsers.notifications.blockBadge }}</span>
            </span>
          </div>

          <!-- Col 4: Human-readable Date -->
          <div class="font-mono text-micro tabular-nums text-zinc-400 truncate">
            {{ formatUnixDate(site.lastModified, locale) }}
          </div>

          <!-- Col 5: Direct Actions -->
          <div class="flex items-center justify-end gap-1.5 opacity-85 group-hover:opacity-100 transition-opacity">
            <button
              v-if="site.permission === 'allow'"
              type="button"
              :disabled="revoking"
              @click.stop="requestActionSingle(site, 'block')"
              class="inline-flex items-center gap-1 px-2 h-7 rounded-md border border-warning/35 bg-warning/10 text-xs text-warning-text hover:bg-warning/20 disabled:opacity-40 transition-colors"
            >
              <Ban class="w-3 h-3" />
              <span>{{ t.browsers.notifications.blockBtn }}</span>
            </button>

            <button
              v-else
              type="button"
              :disabled="revoking"
              @click.stop="requestActionSingle(site, 'allow')"
              class="inline-flex items-center gap-1 px-2 h-7 rounded-md border border-accent/35 bg-accent/10 text-xs text-accent-text hover:bg-accent/20 disabled:opacity-40 transition-colors"
            >
              <Bell class="w-3 h-3" />
              <span>{{ t.browsers.notifications.allowBtn }}</span>
            </button>

            <button
              type="button"
              :disabled="revoking"
              :title="t.browsers.notifications.deleteRuleBtn"
              @click.stop="requestActionSingle(site, 'remove')"
              class="inline-flex items-center gap-1 px-2 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:text-danger-text hover:border-danger/35 hover:bg-danger/10 disabled:opacity-40 transition-colors"
            >
              <Trash2 class="w-3 h-3" />
              <span class="truncate max-w-[82px]">{{ t.browsers.notifications.deleteRuleBtn }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <ConfirmModal
      :open="confirmOpen"
      :title="t.browsers.notifications.confirmTitle"
      :body="t.browsers.notifications.confirmBody"
      :confirm-label="t.browsers.notifications.confirmProceed"
      :cancel-label="t.browsers.confirmCancel"
      :tone="revokeMode === 'allow' ? 'accent' : 'warning'"
      :icon="revokeMode === 'allow' ? 'shield' : 'alert'"
      max-width="lg"
      @cancel="confirmOpen = false; singleConfirmSite = null"
      @confirm="executeRevoke"
    >
      <div class="flex flex-col gap-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-md border border-border bg-canvas text-xs">
          <span class="text-micro font-mono uppercase tracking-wider text-zinc-500">
            {{ t.browsers.notifications.modeLabel }}
          </span>
          <div role="tablist" class="inline-flex items-center p-0.5 rounded-md border border-border bg-surface">
            <button
              type="button"
              role="tab"
              :aria-selected="revokeMode === 'block'"
              @click="revokeMode = 'block'"
              class="h-6 px-2.5 rounded text-micro transition-colors"
              :class="revokeMode === 'block' ? 'bg-zinc-100 text-zinc-950 font-semibold' : 'text-zinc-400 hover:text-zinc-200'"
            >
              {{ t.browsers.notifications.modeBlock }}
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="revokeMode === 'remove'"
              @click="revokeMode = 'remove'"
              class="h-6 px-2.5 rounded text-micro transition-colors"
              :class="revokeMode === 'remove' ? 'bg-zinc-100 text-zinc-950 font-semibold' : 'text-zinc-400 hover:text-zinc-200'"
            >
              {{ t.browsers.notifications.modeRemove }}
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="revokeMode === 'allow'"
              @click="revokeMode = 'allow'"
              class="h-6 px-2.5 rounded text-micro transition-colors"
              :class="revokeMode === 'allow' ? 'bg-zinc-100 text-zinc-950 font-semibold' : 'text-zinc-400 hover:text-zinc-200'"
            >
              {{ t.browsers.notifications.modeAllow }}
            </button>
          </div>
        </div>

        <p class="text-xs text-zinc-300 leading-relaxed px-3 py-2 rounded-md border border-border bg-canvas/70">
          {{ activeModeHint }}
        </p>

        <ul class="max-h-44 overflow-y-auto rounded-md border border-border bg-canvas divide-y divide-border text-xs">
          <li
            v-for="item in pendingTargets"
            :key="item.id"
            class="px-3 py-2 flex items-center justify-between gap-2 font-mono text-zinc-300"
          >
            <span class="truncate">{{ item.host }} · {{ item.browserName }} ({{ item.profileName }})</span>
            <span class="shrink-0 text-zinc-500">
              {{ item.permission === 'allow' ? t.browsers.notifications.allowBadge : t.browsers.notifications.blockBadge }}
            </span>
          </li>
        </ul>

        <p class="text-micro text-zinc-400 leading-relaxed">
          {{ t.browsers.notifications.backupNote }}
        </p>

        <button
          v-if="pendingRunningBrowsers.length > 0"
          type="button"
          role="checkbox"
          :aria-checked="closeRunningBeforeRevoke"
          @click="closeRunningBeforeRevoke = !closeRunningBeforeRevoke"
          class="w-full text-left group flex items-start gap-2.5 rounded-md border p-3 transition-colors cursor-pointer select-none"
          :class="
            closeRunningBeforeRevoke
              ? 'border-amber-500/45 bg-amber-500/10 hover:bg-amber-500/15'
              : 'border-border bg-canvas hover:bg-surfaceHover'
          "
        >
          <SakenCheckbox
            size="sm"
            :interactive="false"
            :checked="closeRunningBeforeRevoke"
            class="mt-0.5 shrink-0"
          />
          <div class="min-w-0 flex-1">
            <div class="text-xs font-medium text-zinc-100 flex items-center gap-1.5">
              <AlertTriangle class="w-3.5 h-3.5 text-warning-text shrink-0" />
              <span>
                {{
                  t.browsers.closeRunningBeforeClean.replace(
                    '{browsers}',
                    pendingRunningBrowsers.map((b) => b.name).join(', ')
                  )
                }}
              </span>
            </div>
            <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">
              {{ t.browsers.closeRunningHint }}
            </p>
          </div>
        </button>
      </div>
    </ConfirmModal>

    <CleanupProgressModal
      :open="progress.open.value"
      :locale="locale"
      :running="progress.running.value"
      :cancelling="progress.cancelling.value"
      :cancelled="progress.cancelled.value"
      :title-running="t.browsers.notifications.revoking"
      :subtitle="t.browsers.subTabs.notifications"
      :items="progress.rows.value"
      :completed-count="progress.completedCount.value"
      :total-count="progress.totalCount.value"
      :freed-bytes="progress.freedBytes.value"
      :removed-count="progress.removedCount.value"
      :skipped-count="progress.skippedCount.value"
      :elapsed-ms="progress.elapsedMs.value"
      :eta-seconds="progress.etaSeconds.value"
      :errors="progress.errors.value"
      @cancel="progress.cancel"
      @close="progress.close"
    />

    <FloatingActionDock
      :sentinel="toolbarRef"
      :enabled="active"
      :selected-count="selectedSites.length"
      :selected-label="t.dock.selected"
      :primary-label="
        revoking
          ? t.browsers.notifications.revoking
          : hasSelectedAllowed
            ? t.browsers.notifications.blockSelected
            : t.browsers.notifications.deleteRulesSelected
      "
      :primary-tone="hasSelectedAllowed ? 'accent' : 'danger'"
      :primary-disabled="selectedSites.length === 0 || loading || revoking"
      :busy="loading || revoking"
      :secondary-label="suspiciousVisibleSites.length > 0 ? t.browsers.notifications.selectSuspicious : undefined"
      :clear-label="t.browsers.clear"
      :rescan-label="t.browsers.rescan"
      :back-to-top-label="t.dock.backToTop"
      @primary="requestActionSelected(hasSelectedAllowed ? 'block' : 'remove')"
      @secondary="selectSuspicious"
      @clear="clearSelection"
      @rescan="loadNotifications(true)"
    />
  </section>
</template>
