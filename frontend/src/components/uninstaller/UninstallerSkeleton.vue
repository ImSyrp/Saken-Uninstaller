<script lang="ts" setup>
import { computed } from 'vue'
import { getMessages, type Locale } from '../../i18n'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import type { ResizableCol } from './types'

const props = defineProps<{
  viewMode: 'details' | 'list' | 'icons'
  locale: Locale
  showSmallIcons: boolean
  hasCustomColWidths: boolean
  colStyle: (col: ResizableCol) => Record<string, string>
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <div
    aria-busy="true"
    :aria-label="t.uninstaller.scanningApps"
    class="flex-1 min-h-0 flex flex-col gap-3"
  >
    <div v-if="viewMode === 'details'" class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden">
      <div class="relative shrink-0 flex items-center px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500">
        <div :style="colStyle('app')" class="pr-3 flex items-center gap-3 truncate">
          <SakenCheckbox size="sm" :disabled="true" :checked="false" />
          <span>{{ t.uninstaller.columns.application }}</span>
        </div>
        <div :style="colStyle('size')" class="text-right shrink-0 truncate px-2">
          {{ t.uninstaller.columns.size }}
        </div>
        <div :style="colStyle('version')" :class="{ 'hidden xl:block': !hasCustomColWidths }" class="shrink-0 truncate px-2">
          {{ t.uninstaller.columns.version }}
        </div>
        <div :style="colStyle('type')" :class="{ 'hidden xl:block': !hasCustomColWidths }" class="shrink-0 truncate px-2">
          {{ t.uninstaller.columns.type }}
        </div>
        <div :style="colStyle('installDate')" class="shrink-0 truncate px-2">
          {{ t.uninstaller.columns.installDate }}
        </div>
        <div :style="colStyle('company')" class="shrink-0 truncate px-2">
          {{ t.uninstaller.columns.company }}
        </div>
        <div :style="colStyle('actions')" class="text-right shrink-0 truncate pl-2 pr-1">
          {{ t.uninstaller.columns.actions }}
        </div>
        <div class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none">
          <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
        </div>
      </div>

      <div class="flex-1 min-h-0 divide-y divide-border overflow-hidden">
        <div
          v-for="idx in 14"
          :key="idx"
          class="flex items-center px-3.5 py-3"
        >
          <div :style="colStyle('app')" class="flex items-center gap-3 min-w-0 pr-3">
            <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 50}ms` }" />
            <div
              class="rounded-md border border-border sk-skeleton shrink-0"
              :class="showSmallIcons ? 'w-7 h-7' : 'w-8 h-8'"
              :style="{ '--sk-delay': `${idx * 50}ms` }"
            />
            <div class="min-w-0 flex-1 flex flex-col gap-1.5">
              <div class="flex items-center gap-2">
                <div
                  class="h-3.5 rounded sk-skeleton"
                  :style="{ width: `${32 + ((idx * 13) % 34)}%`, '--sk-delay': `${idx * 50}ms` }"
                />
                <div
                  v-if="idx % 3 === 1"
                  class="h-4 w-12 rounded-full sk-skeleton-accent shrink-0"
                  :style="{ '--sk-delay': `${idx * 50}ms` }"
                />
              </div>
              <div
                class="h-2.5 rounded sk-skeleton-subtle"
                :style="{ width: `${20 + ((idx * 7) % 18)}%`, '--sk-delay': `${idx * 50}ms` }"
              />
            </div>
          </div>
          <div :style="colStyle('size')" class="flex justify-end px-2 shrink-0">
            <div class="h-3.5 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 50}ms` }" />
          </div>
          <div :style="colStyle('version')" class="hidden xl:flex px-2 shrink-0">
            <div class="h-3 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
          </div>
          <div :style="colStyle('type')" class="hidden xl:flex px-2 shrink-0">
            <div class="h-5 w-12 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
          </div>
          <div :style="colStyle('installDate')" class="px-2 shrink-0">
            <div class="h-3 w-16 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
          </div>
          <div :style="colStyle('company')" class="px-2 shrink-0">
            <div
              class="h-3 rounded sk-skeleton-subtle"
              :style="{ width: `${52 + ((idx * 9) % 32)}%`, '--sk-delay': `${idx * 50}ms` }"
            />
          </div>
          <div :style="colStyle('actions')" class="flex items-center justify-end gap-1.5 pl-2 pr-1 shrink-0">
            <div class="h-7 w-20 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 50}ms` }" />
          </div>
        </div>
      </div>
    </div>

    <template v-else-if="viewMode === 'list'">
      <div class="shrink-0 h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>
      <div class="flex-1 min-h-0 rounded-lg border border-border bg-surface divide-y divide-border overflow-hidden">
        <div
          v-for="idx in 16"
          :key="idx"
          class="px-4 flex items-center justify-between gap-3"
          :class="showSmallIcons ? 'py-2' : 'py-2.5'"
        >
          <div class="flex items-center gap-3 min-w-0 flex-1">
            <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 45}ms` }" />
            <div
              class="rounded sk-skeleton shrink-0"
              :class="showSmallIcons ? 'w-5 h-5' : 'w-7 h-7'"
              :style="{ '--sk-delay': `${idx * 45}ms` }"
            />
            <div
              class="h-3.5 rounded sk-skeleton"
              :style="{ width: `${22 + ((idx * 11) % 24)}%`, '--sk-delay': `${idx * 45}ms` }"
            />
            <div
              class="h-3 rounded sk-skeleton-subtle hidden md:block"
              :style="{ width: `${14 + ((idx * 7) % 16)}%`, '--sk-delay': `${idx * 45}ms` }"
            />
          </div>
          <div class="flex items-center gap-3 shrink-0">
            <div class="h-3.5 w-16 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 45}ms` }" />
            <div class="h-7 w-7 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 45}ms` }" />
          </div>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="shrink-0 h-[2px] w-full rounded-full bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>
      <div class="flex-1 min-h-0 grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6 gap-3 content-start overflow-hidden">
        <div
          v-for="idx in 12"
          :key="idx"
          class="min-w-0 rounded-lg border border-border bg-surface p-4 flex flex-col justify-between gap-3"
        >
          <div>
            <div class="flex items-start justify-between gap-2 mb-3">
              <div class="w-4 h-4 rounded sk-skeleton shrink-0" :style="{ '--sk-delay': `${idx * 55}ms` }" />
              <div class="h-4 w-12 rounded-full sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            </div>
            <div class="w-11 h-11 rounded-lg border border-border sk-skeleton mb-3" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            <div
              class="h-3.5 rounded sk-skeleton mb-1.5"
              :style="{ width: `${55 + ((idx * 9) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
            />
            <div
              class="h-3 rounded sk-skeleton-subtle"
              :style="{ width: `${40 + ((idx * 7) % 25)}%`, '--sk-delay': `${idx * 55}ms` }"
            />
          </div>
          <div class="pt-2 border-t border-border flex items-center justify-between gap-2">
            <div class="h-3 w-14 rounded sk-skeleton" :style="{ '--sk-delay': `${idx * 55}ms` }" />
            <div class="h-7 w-16 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
