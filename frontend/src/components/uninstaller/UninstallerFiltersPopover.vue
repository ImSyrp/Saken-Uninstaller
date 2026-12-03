<script lang="ts" setup>
import { computed, ref } from 'vue'
import { Search, SlidersHorizontal, X } from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import SakenSelect, { type SakenSelectOption } from '../ui/SakenSelect.vue'
import type { FilterPill, SearchField } from './types'

const props = defineProps<{
  open: boolean
  locale: Locale
  filterPill: FilterPill
  searchBy: SearchField
  searchByOptions: SakenSelectOption<SearchField>[]
  showHiddenSystem: boolean
  hasCustomColWidths: boolean
  hasActiveSecondaryFilters: boolean
  counts: {
    games: number
    packages: number
    signed: number
    unsigned: number
    bundleware: number
  }
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  'update:filterPill': [pill: FilterPill]
  'update:searchBy': [field: SearchField]
  'update:showHiddenSystem': [val: boolean]
  resetColWidths: []
}>()

const t = computed(() => getMessages(props.locale))
const rootEl = ref<HTMLElement | null>(null)

function toggleSecondaryPill(id: FilterPill) {
  emit('update:filterPill', props.filterPill === id ? 'all' : id)
}

defineExpose({ el: rootEl })
</script>

<template>
  <div ref="rootEl" class="relative">
    <button
      type="button"
      :aria-expanded="open"
      @click="emit('update:open', !open)"
      class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover"
    >
      <SlidersHorizontal class="w-3.5 h-3.5 text-zinc-400" />
      <span>{{ t.uninstaller.filtersBtn }}</span>
      <span v-if="hasActiveSecondaryFilters" class="w-1.5 h-1.5 rounded-full bg-emerald-400" />
    </button>

    <Transition name="sk-popover">
      <div
        v-if="open"
        class="absolute right-0 mt-1.5 w-72 rounded-lg border border-border bg-surface shadow-xl p-4 z-40 flex flex-col gap-3.5"
      >
        <div class="flex items-center justify-between">
          <span class="text-xs font-semibold text-zinc-100">{{ t.uninstaller.filtersBtn }}</span>
          <button
            type="button"
            :aria-label="t.uninstaller.uninstallModal.closeBtn"
            @click="emit('update:open', false)"
            class="text-zinc-500 hover:text-zinc-200"
          >
            <X class="w-3.5 h-3.5" />
          </button>
        </div>

        <!-- Additional Sources -->
        <div class="flex flex-col gap-1.5">
          <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.uninstaller.moreSources }}</span>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="pill in [
                { id: 'games', label: t.uninstaller.filters.games, count: counts.games },
                { id: 'packages', label: t.uninstaller.filters.packages, count: counts.packages },
              ] as const"
              :key="pill.id"
              type="button"
              @click="toggleSecondaryPill(pill.id)"
              class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs border transition-colors"
              :class="
                filterPill === pill.id
                  ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40 font-medium'
                  : 'bg-canvas text-zinc-300 border-border hover:bg-surfaceHover'
              "
            >
              <span>{{ pill.label }}</span>
              <span class="font-mono text-micro text-zinc-500 tabular-nums">{{ pill.count }}</span>
            </button>
          </div>
        </div>

        <!-- Trust & Signatures -->
        <div class="flex flex-col gap-1.5">
          <span class="text-micro uppercase tracking-wider text-zinc-500">{{ t.uninstaller.trustGroup }}</span>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="pill in [
                { id: 'signed', label: t.uninstaller.filters.signed, count: counts.signed },
                { id: 'unsigned', label: t.uninstaller.filters.unsigned, count: counts.unsigned },
                { id: 'bundleware', label: t.uninstaller.filters.bundleware, count: counts.bundleware },
              ] as const"
              :key="pill.id"
              type="button"
              @click="toggleSecondaryPill(pill.id)"
              class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs border transition-colors"
              :class="
                filterPill === pill.id
                  ? pill.id === 'bundleware'
                    ? 'bg-warning/15 text-warning-text border-warning/40 font-medium'
                    : 'bg-accent/15 text-accent-text border-accent/40 font-medium'
                  : 'bg-canvas text-zinc-300 border-border hover:bg-surfaceHover'
              "
            >
              <span>{{ pill.label }}</span>
              <span class="font-mono text-micro text-zinc-500 tabular-nums">{{ pill.count }}</span>
            </button>
          </div>
        </div>

        <!-- Search Scope -->
        <div class="flex flex-col gap-1">
          <span class="text-micro text-zinc-500">{{ t.uninstaller.searchByLabel }}</span>
          <SakenSelect
            :model-value="searchBy"
            :options="searchByOptions"
            size="sm"
            surface="canvas"
            :icon="Search"
            :aria-label="t.uninstaller.searchByLabel"
            @update:model-value="emit('update:searchBy', $event)"
          />
        </div>

        <button
          type="button"
          role="checkbox"
          :aria-checked="showHiddenSystem"
          @click="emit('update:showHiddenSystem', !showHiddenSystem)"
          class="w-full text-left group flex items-center gap-2.5 pt-1 text-xs text-zinc-300 hover:text-zinc-100 cursor-pointer"
        >
          <SakenCheckbox size="sm" :interactive="false" :checked="showHiddenSystem" />
          <span>{{ t.uninstaller.showHiddenToggle }}</span>
        </button>

        <div v-if="hasCustomColWidths" class="pt-2 border-t border-border flex items-center justify-end text-xs">
          <button
            type="button"
            @click="emit('resetColWidths')"
            class="text-zinc-400 hover:text-zinc-100"
          >
            {{ t.uninstaller.resetColumns }}
          </button>
        </div>
      </div>
    </Transition>
  </div>
</template>
