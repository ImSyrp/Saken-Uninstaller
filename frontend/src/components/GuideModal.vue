<script lang="ts" setup>
import { computed, ref } from 'vue'
import { BookOpen, Lightbulb, Search, X } from 'lucide-vue-next'
import BaseModal from './ui/BaseModal.vue'
import FilterPillBar, { type FilterPillOption } from './ui/FilterPillBar.vue'
import ModalHeader from './ui/ModalHeader.vue'
import { getMessages, type Locale } from '../i18n'

type GuideCategory = 'all' | 'software' | 'cleanup' | 'autopilot' | 'system'

const props = defineProps<{
  open: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
}>()

const t = computed(() => getMessages(props.locale))
const query = ref('')
const activeCategory = ref<GuideCategory>('all')

const items = computed(() => t.value.guide.items)

const categoryCounts = computed(() => {
  const c = { all: items.value.length, software: 0, cleanup: 0, autopilot: 0, system: 0 }
  for (const item of items.value) {
    if (item.category === 'software') c.software++
    else if (item.category === 'cleanup') c.cleanup++
    else if (item.category === 'autopilot') c.autopilot++
    else if (item.category === 'system') c.system++
  }
  return c
})

const categoryOptions = computed<FilterPillOption[]>(() => [
  { id: 'all', label: t.value.guide.categories.all, count: categoryCounts.value.all },
  { id: 'software', label: t.value.guide.categories.software, count: categoryCounts.value.software },
  { id: 'cleanup', label: t.value.guide.categories.cleanup, count: categoryCounts.value.cleanup },
  { id: 'autopilot', label: t.value.guide.categories.autopilot, count: categoryCounts.value.autopilot },
  { id: 'system', label: t.value.guide.categories.system, count: categoryCounts.value.system },
])

const filteredItems = computed(() => {
  const q = query.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (activeCategory.value !== 'all' && item.category !== activeCategory.value) {
      return false
    }
    if (!q) return true
    return `${item.term} ${item.desc} ${item.tip}`.toLowerCase().includes(q)
  })
})

function categoryLabel(cat: string): string {
  const dict = t.value.guide.categories as Record<string, string>
  return dict[cat] || cat
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="3xl"
    :fixed-height="true"
    :padded="false"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.guide.title"
      :subtitle="t.guide.subtitle"
      :close-label="t.app.windowControls.close"
      @close="emit('close')"
    >
      <template #icon>
        <BookOpen class="w-4 h-4 text-emerald-400" />
      </template>
    </ModalHeader>

    <!-- Search + Category Filter Header -->
    <div class="shrink-0 px-5 py-3 border-b border-border bg-surface/60 flex flex-col gap-2.5">
      <div class="relative">
        <Search class="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="query"
          type="text"
          :placeholder="t.guide.searchPlaceholder"
          @keydown.escape="query && ($event.stopPropagation(), (query = ''))"
          class="w-full h-9 pl-9 pr-8 rounded-md border border-border bg-canvas text-ui text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
        />
        <button
          v-if="query"
          type="button"
          :aria-label="t.common.clearSearch"
          @click="query = ''"
          class="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded text-zinc-400 hover:text-zinc-100"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <FilterPillBar
        :model-value="activeCategory"
        :options="categoryOptions"
        :aria-label="t.guide.title"
        @update:model-value="activeCategory = $event as GuideCategory"
      />
    </div>

    <div class="flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-3">
      <div
        v-if="filteredItems.length === 0"
        class="flex-1 flex flex-col items-center justify-center text-center py-10 text-xs text-zinc-400"
      >
        {{ t.guide.emptySearch }}
      </div>

      <article
        v-for="item in filteredItems"
        :key="item.term"
        class="rounded-lg border border-border bg-canvas p-4 flex flex-col gap-2"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-xs font-semibold text-emerald-400">{{ item.term }}</h3>
          <span class="font-mono text-badge px-2 py-0.5 rounded-full border border-border bg-surface text-zinc-400 shrink-0">
            {{ categoryLabel(item.category) }}
          </span>
        </div>

        <p class="text-xs text-zinc-300 leading-relaxed">{{ item.desc }}</p>

        <div class="rounded-md border border-accent/20 bg-accent/[0.05] px-3 py-2 flex items-start gap-2 text-micro text-zinc-200 leading-relaxed">
          <Lightbulb class="w-3.5 h-3.5 text-accent-text shrink-0 mt-0.5" />
          <span><strong class="text-accent-text font-medium">{{ t.guide.tipPrefix }}:</strong> {{ item.tip }}</span>
        </div>
      </article>
    </div>

    <div class="shrink-0 px-5 py-3 border-t border-border bg-surface flex justify-end">
      <button
        type="button"
        @click="emit('close')"
        class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
      >
        {{ t.guide.close }}
      </button>
    </div>
  </BaseModal>
</template>
