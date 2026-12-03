<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  ChevronUp,
  Loader2,
  Search,
  ShieldCheck,
} from 'lucide-vue-next'
import type { system } from '../../wailsjs/go/models'
import { getMessages, type Locale } from '../i18n'
import { formatBytes } from '../utils/format'
import SakenCheckbox from './ui/SakenCheckbox.vue'

const HEAVY_BYTES = 1024 * 1024 * 1024
const EXCLUDE_ALL_SENTINEL = '__saken_exclude_all__'

const props = defineProps<{
  locale: Locale
  loading: boolean
  closing: boolean
  error: string
  inspection: system.BrowserCategoryInspection | null
  categoryName: string
  excludedIds: Set<string>
}>()

const emit = defineEmits<{
  close: []
  toggleEntry: [entryId: string]
  setExcludedAll: [ids: string[]]
  clearExcluded: []
  closeBrowserAndReload: [exeName: string]
}>()

const t = computed(() => getMessages(props.locale))
const query = ref('')

watch(
  () => props.inspection?.categoryId,
  () => {
    query.value = ''
  }
)

const isFolderKind = computed(
  () => props.inspection?.kind === 'cache' || props.inspection?.kind === 'orphaned'
)

const allEntries = computed(() => props.inspection?.entries || [])

const isPhysicalFileList = computed(
  () =>
    !isFolderKind.value &&
    allEntries.value.length > 0 &&
    allEntries.value.every((entry) => Boolean(entry.path) && (entry.sizeBytes || 0) > 0)
)

const headerUnitLabel = computed(() => {
  const kind = props.inspection?.kind
  if (kind === 'cache' || kind === 'orphaned') return t.value.browsers.panel.subfoldersUnit
  if (isPhysicalFileList.value) return t.value.browsers.panel.filesUnit
  if (kind === 'forms') return t.value.browsers.panel.fieldsUnit
  return t.value.browsers.panel.domainsUnit
})

const footerUnitLabel = computed(() => {
  const kind = props.inspection?.kind
  if (kind === 'cache' || kind === 'orphaned') return t.value.browsers.panel.foldersUnit
  if (isPhysicalFileList.value) return t.value.browsers.panel.filesUnit
  if (kind === 'forms') return t.value.browsers.panel.fieldsUnit
  return t.value.browsers.panel.domainsUnit
})

const filteredEntries = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return allEntries.value
  return allEntries.value.filter(
    (entry) =>
      entry.label.toLowerCase().includes(q) ||
      entry.sublabel.toLowerCase().includes(q)
  )
})

const excludedCount = computed(() => {
  let count = 0
  for (const entry of allEntries.value) {
    if (props.excludedIds.has(entry.id)) count++
  }
  return count
})

const selectedCount = computed(() => Math.max(0, allEntries.value.length - excludedCount.value))

const selectedFolderBytes = computed(() => {
  if (!isFolderKind.value && !isPhysicalFileList.value) return 0
  let sum = 0
  for (const entry of allEntries.value) {
    if (!props.excludedIds.has(entry.id)) {
      sum += entry.sizeBytes || 0
    }
  }
  return sum
})

const allExcluded = computed(
  () =>
    allEntries.value.length > 0 &&
    allEntries.value.every((entry) => props.excludedIds.has(entry.id))
)
</script>

<template>
  <div class="rounded-md border border-border bg-canvas/70 overflow-hidden flex flex-col">
    <!-- Compact Header -->
    <div class="px-3.5 py-2.5 border-b border-border flex flex-wrap items-center justify-between gap-2.5 bg-surface/50">
      <div class="flex items-baseline gap-2 min-w-0">
        <span class="text-xs font-semibold text-zinc-100 truncate">{{ categoryName }}</span>
        <span v-if="!loading && inspection" class="font-mono text-micro text-zinc-500 whitespace-nowrap">
          {{ allEntries.length }} {{ headerUnitLabel }}
          <template v-if="inspection.truncated && inspection.totalUnique">
            ({{ t.browsers.panel.showingSubset.replace('{shown}', String(allEntries.length)).replace('{total}', String(inspection.totalUnique)) }})
          </template>
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div class="relative">
          <Search class="w-3 h-3 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="query"
            type="text"
            :placeholder="t.browsers.panel.filterPlaceholder"
            class="h-7 w-44 sm:w-52 pl-7 pr-2.5 rounded-md border border-border bg-surface text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
          />
        </div>

        <button
          v-if="allEntries.length > 0"
          type="button"
          :disabled="excludedIds.size === 0"
          @click="emit('clearExcluded')"
          class="px-2 h-7 rounded border border-border bg-surface text-micro font-medium text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          {{ t.browsers.panel.selectAll }}
        </button>

        <button
          v-if="allEntries.length > 0"
          type="button"
          :disabled="allExcluded"
          @click="emit('setExcludedAll', [...allEntries.map((e) => e.id), ...(inspection?.truncated ? [EXCLUDE_ALL_SENTINEL] : [])])"
          class="px-2 h-7 rounded border border-border bg-surface text-micro font-medium text-zinc-300 hover:text-zinc-100 hover:bg-surfaceHover disabled:opacity-40 transition-colors"
        >
          {{ isFolderKind ? t.browsers.panel.excludeAll : t.browsers.panel.protectAll }}
        </button>
      </div>
    </div>

    <!-- Locked DB Inline Notice -->
    <div
      v-if="inspection?.locked"
      class="mx-3 mt-2.5 px-3 py-2 rounded-md border border-amber-500/35 bg-amber-500/10 flex flex-wrap items-center justify-between gap-2"
    >
      <div class="flex items-center gap-2 text-xs text-warning-text min-w-0">
        <AlertTriangle class="w-3.5 h-3.5 text-amber-400 shrink-0" />
        <span class="truncate">{{ inspection.lockMessage || t.browsers.panel.lockedTitle }}</span>
      </div>
      <button
        v-if="inspection.running && inspection.browserExe"
        type="button"
        :disabled="closing || loading"
        @click="emit('closeBrowserAndReload', inspection.browserExe)"
        class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border border-amber-500/40 bg-amber-500/15 text-micro font-medium text-warning-text hover:bg-amber-500/25 disabled:opacity-40 shrink-0 transition-colors"
      >
        <Loader2 v-if="closing" class="w-3 h-3 animate-spin" />
        <span>{{ t.browsers.panel.closeAndInspect }}</span>
      </button>
    </div>

    <!-- Body: 2-column compact single-line rows -->
    <div v-if="loading" aria-busy="true" :aria-label="t.browsers.panel.loading" class="flex flex-col">
      <div class="h-[2px] w-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 p-3">
        <div
          v-for="idx in 6"
          :key="idx"
          class="h-8 px-2.5 rounded border border-border bg-surface/70 flex items-center gap-2 min-w-0"
        >
          <div class="w-3.5 h-3.5 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 45}ms` }" />
          <div
            class="h-3 rounded sk-skeleton flex-1"
            :style="{ maxWidth: `${48 + ((idx * 13) % 32)}%`, '--sk-delay': `${idx * 45}ms` }"
          />
          <div class="ml-auto h-3 w-12 rounded sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 45}ms` }" />
        </div>
      </div>
    </div>

    <div v-else-if="error" class="m-3 px-3 py-2 rounded-md border border-red-500/30 bg-red-500/10 text-xs font-mono text-red-300">
      {{ error }}
    </div>

    <div v-else-if="filteredEntries.length === 0" class="py-6 px-4 text-center text-xs text-zinc-500">
      {{ t.browsers.panel.emptyEntries }}
    </div>

    <div
      v-else
      class="grid grid-cols-1 sm:grid-cols-2 gap-2 p-3 max-h-56 overflow-y-auto sk-table-scroll"
    >
      <button
        v-for="entry in filteredEntries"
        :key="entry.id"
        type="button"
        role="checkbox"
        :aria-checked="!excludedIds.has(entry.id)"
        :title="entry.path || entry.sublabel"
        @click="emit('toggleEntry', entry.id)"
        class="h-8 px-2.5 rounded border cursor-pointer transition-colors flex items-center gap-2 min-w-0 text-left group"
        :class="
          excludedIds.has(entry.id)
            ? 'border-emerald-500/35 bg-emerald-500/5 hover:bg-emerald-500/10'
            : 'border-border bg-surface/70 hover:bg-surfaceHover'
        "
      >
        <SakenCheckbox
          size="sm"
          :interactive="false"
          :checked="!excludedIds.has(entry.id)"
          class="shrink-0"
        />

        <span class="text-xs text-zinc-200 truncate flex-1 min-w-0">
          {{ entry.label }}
        </span>

        <template v-if="isFolderKind || isPhysicalFileList">
          <span v-if="isFolderKind" class="font-mono text-micro tabular-nums text-zinc-500 shrink-0 whitespace-nowrap">
            {{ entry.itemCount }}
          </span>
          <ShieldCheck
            v-if="excludedIds.has(entry.id)"
            class="w-3.5 h-3.5 text-emerald-400 shrink-0"
          />
          <span
            v-else
            class="font-mono text-micro tabular-nums shrink-0 whitespace-nowrap"
            :class="
              entry.sizeBytes >= HEAVY_BYTES
                ? 'text-amber-400 font-semibold'
                : entry.sizeBytes === 0
                  ? 'text-zinc-500/60'
                  : 'text-zinc-300'
            "
          >
            {{ formatBytes(entry.sizeBytes) }}
          </span>
        </template>

        <template v-else>
          <span
            v-if="excludedIds.has(entry.id)"
            class="inline-flex items-center gap-1 text-badge px-1.5 py-0.5 rounded-full border border-emerald-500/35 bg-emerald-500/15 text-emerald-300 shrink-0"
          >
            <ShieldCheck class="w-2.5 h-2.5" />
            <span>{{ t.browsers.panel.protectedTag }}</span>
          </span>
          <span v-else class="font-mono text-micro tabular-nums text-zinc-500 shrink-0 whitespace-nowrap">
            {{ entry.sublabel }}
          </span>
        </template>
      </button>
    </div>

    <!-- Compact Footer -->
    <div class="px-3.5 py-2 border-t border-border bg-surface/60 flex flex-wrap items-center justify-between gap-2 text-micro">
      <div class="text-zinc-400 font-mono truncate">
        <template v-if="!loading && inspection">
          {{ selectedCount }} {{ t.browsers.panel.selectedOf }} {{ allEntries.length }} {{ footerUnitLabel }} {{ t.browsers.panel.selectedWord }}
          <template v-if="isFolderKind || isPhysicalFileList"> · {{ formatBytes(selectedFolderBytes) }}</template>
          <span v-else-if="excludedCount > 0" class="text-emerald-400">
            · {{ excludedCount }} {{ t.browsers.protectedBadge }}
          </span>
        </template>
      </div>

      <button
        type="button"
        @click="emit('close')"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded text-micro font-medium text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
      >
        <span>{{ t.browsers.panel.closeBtn }}</span>
        <ChevronUp class="w-3.5 h-3.5" />
      </button>
    </div>
  </div>
</template>
