<script lang="ts" setup>
import { computed } from 'vue'
import { ArrowRight, ExternalLink, RotateCcw, ShieldAlert } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'

const props = defineProps<{
  updates: system.WindowsUpdateItem[]
  loading: boolean
  busy: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  openQuickClean: []
  inspect: [update: system.WindowsUpdateItem]
  contextMenu: [event: MouseEvent, update: system.WindowsUpdateItem]
  openSupport: [url: string]
  uninstall: [update: system.WindowsUpdateItem]
}>()

const t = computed(() => getMessages(props.locale))

function isSecurityUpdate(upd: system.WindowsUpdateItem): boolean {
  return (upd.description || '').toLowerCase().includes('security')
}

function kbSupportUrl(upd: system.WindowsUpdateItem): string {
  const caption = (upd.caption || '').trim()
  if (/^https?:\/\//i.test(caption)) {
    return caption
  }
  const kbDigits = (upd.hotFixId || '').replace(/^KB/i, '').trim()
  return kbDigits ? `https://support.microsoft.com/help/${kbDigits}` : ''
}
</script>

<template>
  <div class="shrink-0 rounded-lg border border-amber-500/30 bg-amber-500/[0.06] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3">
    <div class="flex items-start gap-2.5 min-w-0 flex-1">
      <ShieldAlert class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
      <div class="min-w-0">
        <div class="text-xs font-semibold text-zinc-100">{{ t.windowsApps.updates.advisoryTitle }}</div>
        <p class="text-micro text-zinc-400 mt-0.5 leading-relaxed">{{ t.windowsApps.updates.advisoryBody }}</p>
      </div>
    </div>
    <button
      type="button"
      @click="emit('openQuickClean')"
      class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover shrink-0 transition-colors"
    >
      <span>{{ t.windowsApps.updates.openQuickCleanBtn }}</span>
      <ArrowRight class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
    </button>
  </div>
  <div
    v-if="loading && updates.length === 0"
    aria-busy="true"
    :aria-label="t.windowsApps.loading"
    class="flex-1 min-h-0 flex flex-col rounded-lg border border-border bg-surface overflow-hidden"
  >
    <div class="relative shrink-0 grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500 items-center">
      <div class="truncate">{{ t.windowsApps.columns.update }}</div>
      <div class="truncate">{{ t.windowsApps.columns.installedOn }}</div>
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
          <div class="flex items-center gap-2">
            <div class="h-3.5 w-24 rounded sk-skeleton-accent shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
            <div class="h-4 w-16 rounded-full sk-skeleton-subtle shrink-0" :style="{ '--sk-delay': `${idx * 60}ms` }" />
          </div>
          <div
            class="h-2.5 rounded sk-skeleton-subtle"
            :style="{ width: `${48 + ((idx * 13) % 30)}%`, '--sk-delay': `${idx * 60}ms` }"
          />
        </div>
        <div class="h-3 w-20 rounded sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
        <div class="flex justify-end pr-1">
          <div class="h-7 w-22 rounded-md sk-skeleton-subtle" :style="{ '--sk-delay': `${idx * 60}ms` }" />
        </div>
      </div>
    </div>
  </div>
  <div
    v-else-if="updates.length === 0"
    class="rounded-lg border border-border bg-surface p-10 text-center text-xs font-mono text-zinc-400"
  >
    {{ t.windowsApps.updates.empty }}
  </div>
  <div v-else class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface">
    <div class="sticky top-0 z-10 grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500">
      <div>{{ t.windowsApps.columns.update }}</div>
      <div>{{ t.windowsApps.columns.installedOn }}</div>
      <div class="text-right pr-1">{{ t.windowsApps.columns.actions }}</div>
    </div>
    <div class="divide-y divide-border">
      <div
        v-for="upd in updates"
        :key="upd.hotFixId"
        @mouseenter="emit('inspect', upd)"
        @click="emit('inspect', upd)"
        @contextmenu.prevent="emit('contextMenu', $event, upd)"
        class="group grid grid-cols-[minmax(0,2fr)_120px_140px] gap-2 px-3.5 py-3 hover:bg-surfaceHover sk-row-hover items-center transition-[background-color,box-shadow]"
      >
        <div class="min-w-0 pr-2">
          <div class="flex items-center gap-2 min-w-0">
            <span class="font-mono text-row font-semibold text-emerald-400 shrink-0">{{ upd.hotFixId }}</span>
            <span
              class="text-badge font-mono px-1.5 py-0.5 rounded-full border shrink-0 cursor-help"
              :title="isSecurityUpdate(upd) ? t.windowsApps.updates.securityTooltip : t.windowsApps.updates.systemTooltip"
              :class="
                isSecurityUpdate(upd)
                  ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                  : 'border-border bg-canvas text-zinc-400'
              "
            >
              {{ isSecurityUpdate(upd) ? t.windowsApps.updates.securityBadge : t.windowsApps.updates.systemBadge }}
            </span>
          </div>
          <button
            v-if="kbSupportUrl(upd)"
            type="button"
            @click.stop="emit('openSupport', kbSupportUrl(upd))"
            class="inline-flex items-center gap-1 max-w-full text-micro font-mono text-zinc-500 hover:text-emerald-400 transition-colors mt-0.5 truncate"
            :title="kbSupportUrl(upd)"
          >
            <ExternalLink class="w-3 h-3 shrink-0" />
            <span class="shrink-0">{{ t.windowsApps.updates.viewDetailsLink }}</span>
            <span class="text-zinc-500/80 truncate">· {{ upd.caption || kbSupportUrl(upd) }}</span>
          </button>
        </div>
        <div class="font-mono tabular-nums text-xs text-zinc-400">
          {{ upd.installedOn || '—' }}
        </div>
        <div class="flex items-center justify-end pr-1" @click.stop>
          <button
            type="button"
            :disabled="busy"
            @click="emit('uninstall', upd)"
            class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-amber-500/40 hover:bg-amber-500/10 hover:text-amber-300 disabled:opacity-40 opacity-75 group-hover:opacity-100 transition-all"
          >
            <RotateCcw class="w-3.5 h-3.5" />
            <span>{{ t.windowsApps.updates.uninstallBtn }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
