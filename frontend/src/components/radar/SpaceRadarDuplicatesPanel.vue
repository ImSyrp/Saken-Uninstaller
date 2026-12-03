<script lang="ts" setup>
import { computed } from 'vue'
import { Copy, ExternalLink } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import { isInteractiveEventTarget } from '../../utils/dom'
import SakenCheckbox from '../ui/SakenCheckbox.vue'

const props = defineProps<{
  groups: system.DuplicateGroup[]
  loading: boolean
  selectedPaths: Set<string>
  locale: Locale
}>()

const emit = defineEmits<{
  inspect: [file: system.DuplicateFileItem, group: system.DuplicateGroup]
  rowClick: [file: system.DuplicateFileItem, group: system.DuplicateGroup, event?: MouseEvent | KeyboardEvent]
  reveal: [path: string]
}>()

const t = computed(() => getMessages(props.locale))

function formatDate(unixSec: number): string {
  if (!unixSec) return '—'
  return new Date(unixSec * 1000).toLocaleDateString()
}

function isGroupFullySelected(group: system.DuplicateGroup): boolean {
  return group.files.length > 0 && group.files.every((f) => props.selectedPaths.has(f.path))
}

function onRowKeyDown(
  file: system.DuplicateFileItem,
  group: system.DuplicateGroup,
  event: KeyboardEvent
) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  emit('rowClick', file, group, event)
}
</script>

<template>
  <div
    v-if="loading"
    aria-busy="true"
    :aria-label="t.spaceRadar.duplicates.scanning"
    class="flex flex-col gap-3"
  >
    <section
      v-for="gIdx in 3"
      :key="gIdx"
      class="rounded-lg border border-border bg-surface overflow-hidden"
    >
      <div class="px-4 py-2.5 border-b border-border bg-canvas/60 flex items-center justify-between gap-3">
        <div class="flex items-center gap-2 min-w-0 flex-1">
          <div class="w-3.5 h-3.5 rounded sk-skeleton-accent shrink-0" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
          <div
            class="h-3.5 rounded sk-skeleton"
            :style="{ width: `${24 + ((gIdx * 11) % 20)}%`, '--sk-delay': `${gIdx * 80}ms` }"
          />
          <div class="h-4 w-14 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="h-3 w-14 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
          <div class="h-3.5 w-16 rounded sk-skeleton" :style="{ '--sk-delay': `${gIdx * 80}ms` }" />
        </div>
      </div>

      <div class="divide-y divide-border">
        <div
          v-for="rIdx in (gIdx === 1 ? 3 : 2)"
          :key="rIdx"
          class="px-4 py-2.5 flex items-center justify-between gap-3"
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }" />
            <div class="min-w-0 flex-1 flex flex-col gap-1.5">
              <div class="flex items-center gap-2">
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${28 + ((rIdx * 13) % 24)}%`, '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }"
                />
                <div
                  v-if="rIdx === 1"
                  class="h-4 w-14 rounded-full sk-skeleton-accent shrink-0"
                  :style="{ '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }"
                />
              </div>
              <div
                class="h-2.5 rounded sk-skeleton-subtle"
                :style="{ width: `${46 + ((gIdx * 9 + rIdx * 11) % 30)}%`, '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }"
              />
            </div>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <div class="h-3 w-16 rounded sk-skeleton-subtle hidden sm:block" :style="{ '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }" />
            <div class="h-7 w-16 rounded border border-border sk-skeleton-subtle" :style="{ '--sk-delay': `${(gIdx * 3 + rIdx) * 45}ms` }" />
          </div>
        </div>
      </div>
    </section>
  </div>

  <div
    v-else-if="groups.length === 0"
    class="rounded-lg border border-border bg-surface py-14 px-6 flex flex-col items-center justify-center text-center gap-2"
  >
    <Copy class="w-5 h-5 text-zinc-500/70" />
    <div class="text-xs font-medium text-zinc-200">{{ t.spaceRadar.duplicates.emptyTitle }}</div>
    <div class="text-micro text-zinc-500">{{ t.spaceRadar.duplicates.emptyHint }}</div>
  </div>

  <div v-else class="flex flex-col gap-3">
    <section
      v-for="group in groups"
      :key="group.hash"
      class="rounded-lg border border-border bg-surface overflow-hidden"
    >
      <div class="px-4 py-2.5 border-b border-border bg-canvas/60 flex flex-wrap items-center justify-between gap-2 text-xs">
        <div class="flex items-center gap-2 min-w-0">
          <Copy class="w-3.5 h-3.5 text-accent-text shrink-0" />
          <span class="font-medium text-zinc-100 truncate">{{ group.files[0]?.name }}</span>
          <span class="font-mono text-badge px-1.5 py-0.2 rounded-full border border-border bg-surface text-zinc-400 shrink-0">
            {{ t.spaceRadar.duplicates.copiesTag.replace('{count}', String(group.files.length)) }}
          </span>
          <span
            v-if="isGroupFullySelected(group)"
            class="font-mono text-badge px-1.5 py-0.2 rounded-full border border-red-500/40 bg-red-500/15 text-red-300 shrink-0"
          >
            {{ t.spaceRadar.duplicates.allCopiesWarningTag }}
          </span>
        </div>
        <div class="font-mono text-xs tabular-nums text-zinc-400 shrink-0">
          <span>{{ formatBytes(group.sizeBytes) }}</span>
          <span class="mx-1.5 text-zinc-600">·</span>
          <span class="text-amber-300 font-semibold">+{{ formatBytes(group.reclaimableBytes) }}</span>
        </div>
      </div>

      <div class="divide-y divide-border">
        <div
          v-for="(file, idx) in group.files"
          :key="file.path"
          role="checkbox"
          tabindex="0"
          :aria-checked="selectedPaths.has(file.path)"
          @mouseenter="emit('inspect', file, group)"
          @click="emit('rowClick', file, group, $event)"
          @keydown.enter="onRowKeyDown(file, group, $event)"
          @keydown.space="onRowKeyDown(file, group, $event)"
          class="px-4 py-2.5 group cursor-pointer hover:bg-surfaceHover sk-row-hover flex items-center justify-between gap-3 transition-[background-color,box-shadow] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/40"
          :class="{ 'sk-row-selected': selectedPaths.has(file.path) }"
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <SakenCheckbox
              size="sm"
              :interactive="false"
              :checked="selectedPaths.has(file.path)"
              class="shrink-0"
            />
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="text-xs font-medium text-zinc-100 truncate">{{ file.name }}</span>
                <span
                  v-if="idx === 0"
                  class="font-mono text-badge px-1.5 py-0.2 rounded-full border border-accent/35 bg-accent/10 text-accent-text shrink-0"
                >
                  {{ t.spaceRadar.duplicates.newestTag }}
                </span>
              </div>
              <div class="text-micro font-mono text-zinc-500 truncate select-text" :title="file.path">
                {{ file.folder }}
              </div>
            </div>
          </div>

          <div class="flex items-center gap-3 shrink-0">
            <span class="font-mono text-xs text-zinc-400 hidden sm:inline">
              {{ formatDate(file.modifiedUnix) }}
            </span>
            <button
              type="button"
              @click.stop="emit('reveal', file.path)"
              class="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-border bg-canvas text-xs text-zinc-300 hover:text-zinc-100"
            >
              <ExternalLink class="w-3 h-3" />
              <span>{{ t.spaceRadar.actions.reveal }}</span>
            </button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
