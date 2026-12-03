<script lang="ts" setup>
import { computed } from 'vue'
import { Lock, Trash2 } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'

const props = defineProps<{
  features: system.WindowsFeature[]
  loading: boolean
  busy: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  inspect: [feature: system.WindowsFeature]
  contextMenu: [event: MouseEvent, feature: system.WindowsFeature]
  disable: [feature: system.WindowsFeature]
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <p class="shrink-0 text-xs text-zinc-400">{{ t.windowsApps.features.subtitle }}</p>
  <div
    v-if="loading && features.length === 0"
    aria-busy="true"
    :aria-label="t.windowsApps.loading"
    class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden"
  >
    <div class="relative shrink-0 grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
      <div class="truncate">{{ t.windowsApps.columns.feature }}</div>
      <div class="truncate">{{ t.windowsApps.columns.safety }}</div>
      <div class="text-right pr-1 truncate">{{ t.windowsApps.columns.actions }}</div>
      <div class="absolute inset-x-0 bottom-0 h-[2px] bg-accent/15 overflow-hidden pointer-events-none">
        <div class="h-full w-2/5 rounded-full bg-accent sk-indeterminate-bar" />
      </div>
    </div>

    <div class="flex-1 min-h-0 divide-y divide-border overflow-hidden">
      <div
        v-for="idx in 14"
        :key="idx"
        class="grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-3 items-center"
      >
        <div class="min-w-0 pr-2 flex flex-col gap-1.5">
          <div
            class="h-3.5 rounded sk-skeleton"
            :style="{ width: `${38 + ((idx * 13) % 34)}%`, '--sk-delay': `${idx * 55}ms` }"
          />
          <div
            class="h-2.5 rounded sk-skeleton-subtle"
            :style="{ width: `${46 + ((idx * 11) % 30)}%`, '--sk-delay': `${idx * 55}ms` }"
          />
        </div>
        <div>
          <div
            class="h-5 w-16 rounded-full"
            :class="idx % 3 === 1 ? 'sk-skeleton-accent' : 'sk-skeleton-subtle'"
            :style="{ '--sk-delay': `${idx * 55}ms` }"
          />
        </div>
        <div class="flex justify-end pr-1">
          <div class="h-7 w-20 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 55}ms` }" />
        </div>
      </div>
    </div>
  </div>
  <div
    v-else-if="features.length === 0"
    class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
  >
    {{ t.windowsApps.features.empty }}
  </div>
  <div v-else class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface">
    <div class="sticky top-0 z-10 grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500">
      <div>{{ t.windowsApps.columns.feature }}</div>
      <div>{{ t.windowsApps.columns.safety }}</div>
      <div class="text-right pr-1">{{ t.windowsApps.columns.actions }}</div>
    </div>
    <div class="divide-y divide-border">
      <article
        v-for="feat in features"
        :key="feat.name"
        @mouseenter="emit('inspect', feat)"
        @click="emit('inspect', feat)"
        @contextmenu.prevent="emit('contextMenu', $event, feat)"
        class="group grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-3 items-center hover:bg-surfaceHover sk-row-hover transition-[background-color,box-shadow]"
      >
        <div class="min-w-0 pr-2">
          <div class="text-row font-medium text-zinc-100 truncate">{{ feat.displayName }}</div>
          <div class="text-xs font-mono text-zinc-500 truncate mt-0.5">{{ feat.name }}</div>
        </div>
        <div>
          <span
            class="text-badge px-2 py-0.5 rounded-full border shrink-0"
            :class="
              feat.safety === 'protected'
                ? 'border-red-500/30 bg-red-500/10 text-red-300'
                : feat.safety === 'caution'
                  ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                  : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
            "
          >
            {{ feat.safety === 'protected' ? t.badges.protected : feat.safety === 'caution' ? t.badges.caution : t.badges.safe }}
          </span>
        </div>
        <div class="flex items-center justify-end pr-1" @click.stop>
          <span v-if="feat.safety === 'protected'" class="inline-flex items-center gap-1 text-xs font-mono text-zinc-500">
            <Lock class="w-3.5 h-3.5" />
            <span>{{ t.windowsApps.protectedLocked }}</span>
          </span>
          <button
            v-else
            type="button"
            :disabled="busy"
            @click="emit('disable', feat)"
            class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 disabled:opacity-40 opacity-75 group-hover:opacity-100 transition-all"
          >
            <Trash2 class="w-3.5 h-3.5" />
            <span>{{ t.windowsApps.features.disableBtn }}</span>
          </button>
        </div>
      </article>
    </div>
  </div>
</template>
