<script lang="ts" setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  ArrowRightLeft,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  FileCode2,
  FileJson,
  FolderOpen,
  FolderSearch,
  Globe,
  KeyRound,
  Trash2,
  Zap,
} from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'

export interface AppContextMenuState {
  app: system.InstalledApp
  x: number
  y: number
  flipSubmenuLeft: boolean
  activeSubmenu: 'google' | 'export' | null
}

const props = defineProps<{
  menu: AppContextMenuState | null
  locale: Locale
  canQuietUninstall: boolean
  hasUninstallCmd: boolean
  hasAboutUrl: boolean
}>()

const emit = defineEmits<{
  updateSubmenu: [submenu: 'google' | 'export' | null]
  forceClean: [app: system.InstalledApp]
  uninstall: [app: system.InstalledApp, quiet: boolean]
  moveApp: [app: system.InstalledApp]
  openInstallLocation: []
  openRegistryKey: []
  copyUninstallCommand: []
  searchGoogle: [query: string]
  openAboutLink: []
  openExport: [format: 'html' | 'json']
}>()

const t = computed(() => getMessages(props.locale))
const rootEl = ref<HTMLElement | null>(null)
let submenuCloseTimer: ReturnType<typeof setTimeout> | null = null

function clearSubmenuTimer() {
  if (submenuCloseTimer) {
    clearTimeout(submenuCloseTimer)
    submenuCloseTimer = null
  }
}

function openSubmenu(name: 'google' | 'export') {
  clearSubmenuTimer()
  emit('updateSubmenu', name)
}

function scheduleCloseSubmenu(name: 'google' | 'export') {
  clearSubmenuTimer()
  submenuCloseTimer = setTimeout(() => {
    submenuCloseTimer = null
    if (props.menu?.activeSubmenu === name) {
      emit('updateSubmenu', null)
    }
  }, 200)
}

onBeforeUnmount(clearSubmenuTimer)

defineExpose({
  el: rootEl,
  clearSubmenuTimer,
})
</script>

<template>
  <div
    v-if="menu"
    ref="rootEl"
    :style="{ left: `${menu.x}px`, top: `${menu.y}px` }"
    class="fixed z-50 w-64 py-1.5 bg-surface border border-border shadow-2xl rounded-lg text-xs text-zinc-200 select-none"
    @click.stop
  >
    <button
      v-if="menu.app.isOrphaned"
      type="button"
      @click="emit('forceClean', menu.app)"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left text-amber-300 hover:bg-surfaceHover transition-colors"
    >
      <FolderSearch class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.forceClean }}</span>
    </button>

    <button
      type="button"
      @click="emit('uninstall', menu.app, false)"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover hover:text-red-300 transition-colors"
    >
      <Trash2 class="w-3.5 h-3.5 text-red-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.uninstall }}</span>
    </button>

    <button
      type="button"
      :disabled="!canQuietUninstall"
      @click="emit('uninstall', menu.app, true)"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <Zap class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.quietUninstall }}</span>
    </button>

    <div class="my-1 border-t border-border" />

    <button
      type="button"
      :disabled="!menu.app.openLocation"
      @click="emit('openInstallLocation')"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <FolderOpen class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.openInstallLocation }}</span>
    </button>

    <button
      type="button"
      :disabled="!menu.app.openLocation || menu.app.isOrphaned"
      @click="emit('moveApp', menu.app)"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <ArrowRightLeft class="w-3.5 h-3.5 text-accent-text shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.moveToDrive }}</span>
    </button>

    <button
      type="button"
      :disabled="!menu.app.registryKey"
      @click="emit('openRegistryKey')"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <KeyRound class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.openRegistryKey }}</span>
    </button>

    <button
      type="button"
      :disabled="!hasUninstallCmd"
      @click="emit('copyUninstallCommand')"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <Copy class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.copyUninstallCommand }}</span>
    </button>

    <div class="my-1 border-t border-border" />

    <div
      class="relative"
      @mouseenter="openSubmenu('google')"
      @mouseleave="scheduleCloseSubmenu('google')"
    >
      <button
        type="button"
        @click="menu.activeSubmenu === 'google' ? scheduleCloseSubmenu('google') : openSubmenu('google')"
        class="w-full px-3 py-1.5 flex items-center justify-between gap-2 text-left hover:bg-surfaceHover transition-colors"
      >
        <span class="flex items-center gap-2.5 min-w-0">
          <Globe class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
          <span class="truncate">{{ t.uninstaller.contextMenu.searchGoogle }}</span>
        </span>
        <ChevronRight class="w-3.5 h-3.5 text-zinc-500 shrink-0" />
      </button>

      <div
        v-if="menu.activeSubmenu === 'google'"
        :class="menu.flipSubmenuLeft ? 'right-full pr-1.5' : 'left-full pl-1.5'"
        class="absolute -top-1.5 z-50"
        @mouseenter="openSubmenu('google')"
        @mouseleave="scheduleCloseSubmenu('google')"
      >
        <div class="w-56 py-1.5 bg-surface border border-border shadow-2xl rounded-lg">
          <button
            type="button"
            @click="emit('searchGoogle', menu.app.name)"
            class="w-full px-3 py-1.5 text-left hover:bg-surfaceHover truncate transition-colors"
          >
            {{ t.uninstaller.contextMenu.searchApp.replace('{name}', menu.app.name) }}
          </button>
          <button
            type="button"
            :disabled="!menu.app.publisher"
            @click="emit('searchGoogle', menu.app.publisher)"
            class="w-full px-3 py-1.5 text-left hover:bg-surfaceHover truncate disabled:opacity-40 disabled:pointer-events-none transition-colors"
          >
            {{ t.uninstaller.contextMenu.searchPublisher.replace('{publisher}', menu.app.publisher || '—') }}
          </button>
        </div>
      </div>
    </div>

    <button
      type="button"
      :disabled="!hasAboutUrl"
      @click="emit('openAboutLink')"
      class="w-full px-3 py-1.5 flex items-center gap-2.5 text-left hover:bg-surfaceHover disabled:opacity-40 disabled:pointer-events-none transition-colors"
    >
      <ExternalLink class="w-3.5 h-3.5 text-zinc-400 shrink-0" />
      <span class="truncate">{{ t.uninstaller.contextMenu.openAboutLink }}</span>
    </button>

    <div class="my-1 border-t border-border" />

    <div
      class="relative"
      @mouseenter="openSubmenu('export')"
      @mouseleave="scheduleCloseSubmenu('export')"
    >
      <button
        type="button"
        @click="menu.activeSubmenu === 'export' ? scheduleCloseSubmenu('export') : openSubmenu('export')"
        class="w-full px-3 py-1.5 flex items-center justify-between gap-2 text-left hover:bg-surfaceHover transition-colors"
      >
        <span class="flex items-center gap-2.5 min-w-0">
          <Download class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <span class="truncate">{{ t.uninstaller.contextMenu.exportList }}</span>
        </span>
        <ChevronRight class="w-3.5 h-3.5 text-zinc-500 shrink-0" />
      </button>

      <div
        v-if="menu.activeSubmenu === 'export'"
        :class="menu.flipSubmenuLeft ? 'right-full pr-1.5' : 'left-full pl-1.5'"
        class="absolute -top-1.5 z-50"
        @mouseenter="openSubmenu('export')"
        @mouseleave="scheduleCloseSubmenu('export')"
      >
        <div class="w-48 py-1.5 bg-surface border border-border shadow-2xl rounded-lg">
          <button
            type="button"
            @click="emit('openExport', 'html')"
            class="w-full px-3 py-1.5 flex items-center gap-2 text-left hover:bg-surfaceHover transition-colors"
          >
            <FileCode2 class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
            <span class="truncate">{{ t.uninstaller.contextMenu.exportHtml }}</span>
          </button>
          <button
            type="button"
            @click="emit('openExport', 'json')"
            class="w-full px-3 py-1.5 flex items-center gap-2 text-left hover:bg-surfaceHover transition-colors"
          >
            <FileJson class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
            <span class="truncate">{{ t.uninstaller.contextMenu.exportJson }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
