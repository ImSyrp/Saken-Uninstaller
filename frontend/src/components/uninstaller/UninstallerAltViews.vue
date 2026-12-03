<script setup lang="ts">
import { computed } from 'vue'
import { FolderSearch, Trash2, Zap } from 'lucide-vue-next'
import { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import SignatureBadge from '../ui/SignatureBadge.vue'
import { appInitial } from './rowHelpers'

const props = defineProps<{
  mode: 'list' | 'icons'
  apps: system.InstalledApp[]
  selectedIds: Set<string>
  locale: Locale
  showSmallIcons: boolean
  showLabels: boolean
  heavyThresholdBytes: number
  busy: boolean
}>()

const emit = defineEmits<{
  (e: 'inspect', app: system.InstalledApp): void
  (e: 'keydown-row', event: KeyboardEvent, app: system.InstalledApp): void
  (e: 'context-menu', event: MouseEvent, app: system.InstalledApp): void
  (e: 'toggle-select', id: string, shiftKey: boolean): void
  (e: 'clear-icon', app: system.InstalledApp): void
  (e: 'force-clean', app: system.InstalledApp): void
  (e: 'uninstall', app: system.InstalledApp, quiet: boolean): void
}>()

const t = computed(() => getMessages(props.locale))
</script>

<template>
  <!-- COMPACT LIST VIEW -->
  <div
    v-if="mode === 'list'"
    class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain rounded-lg border border-border bg-surface divide-y divide-border"
  >
    <div
      v-for="app in apps"
      :key="app.id"
      data-app-row
      tabindex="0"
      @mouseenter="emit('inspect', app)"
      @focus="emit('inspect', app)"
      @click="emit('inspect', app)"
      @keydown="emit('keydown-row', $event, app)"
      @contextmenu.prevent="emit('context-menu', $event, app)"
      class="sk-virtual-row group px-4 hover:bg-surfaceHover flex items-center justify-between gap-3 transition-[background-color,box-shadow]"
      :class="[
        showSmallIcons ? 'py-1.5' : 'py-2.5',
        selectedIds.has(app.id) ? 'sk-row-selected' : 'sk-row-hover',
      ]"
    >
      <div class="flex items-center gap-3 min-w-0 flex-1">
        <SakenCheckbox
          size="sm"
          :checked="selectedIds.has(app.id)"
          @toggle="emit('toggle-select', app.id, $event.shiftKey)"
        />
        <div
          class="rounded border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden"
          :class="showSmallIcons ? 'w-5 h-5' : 'w-7 h-7'"
        >
          <img
            v-if="app.iconDataUri"
            :src="app.iconDataUri"
            :alt="app.name"
            loading="lazy"
            @error="emit('clear-icon', app)"
            class="w-full h-full object-contain p-0.5"
          />
          <span v-else class="font-mono text-badge text-zinc-400">{{ appInitial(app.name) }}</span>
        </div>
        <span class="text-ui font-medium text-zinc-100 truncate">{{ app.name }}</span>
        <SignatureBadge
          compact
          :status="app.signatureStatus"
          :signer="app.signatureSigner"
          :bundle-flag="app.bundleFlag"
          :bundle-reason="app.bundleReason"
          :locale="locale"
        />
        <span class="text-xs text-zinc-400 truncate hidden md:inline">
          · {{ app.publisher || t.uninstaller.meta.unknownPublisher }}
        </span>
        <span
          v-if="app.hasQuietUninstall"
          :title="t.tooltips.quietReady"
          class="text-badge px-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 shrink-0"
        >
          {{ t.badges.quiet }}
        </span>
        <span
          v-if="app.isOrphaned"
          :title="t.tooltips.orphaned"
          class="text-badge px-1.5 rounded-full border border-amber-500/35 bg-amber-500/10 text-warning-text cursor-help shrink-0"
        >
          {{ t.badges.orphaned }}
        </span>
      </div>

      <div class="flex items-center gap-3 shrink-0">
        <span
          :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
          class="font-mono tabular-nums text-ui w-24 text-right"
          :class="
            heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
              ? 'text-amber-400 font-medium'
              : app.sizeBytes > 0
                ? 'text-zinc-200'
                : 'text-zinc-500/50'
          "
        >
          {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
        </span>
        <div class="flex items-center gap-1">
          <button
            v-if="app.isOrphaned"
            type="button"
            :disabled="busy"
            :title="t.tooltips.forceCleanAction"
            @click="emit('force-clean', app)"
            class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-amber-500/40 bg-amber-500/15 text-xs font-medium text-amber-300 hover:bg-amber-500/25 disabled:opacity-40 transition-colors"
          >
            <FolderSearch class="w-3.5 h-3.5 shrink-0" />
            <span v-if="showLabels">{{ t.uninstaller.actions.forceClean }}</span>
          </button>
          <template v-else>
            <button
              v-if="app.hasQuietUninstall"
              type="button"
              :disabled="busy"
              :title="t.tooltips.quietAction"
              @click="emit('uninstall', app, true)"
              class="inline-flex items-center gap-1 px-2 h-7 rounded-md text-xs text-emerald-400 hover:bg-emerald-500/15 opacity-55 group-hover:opacity-100 disabled:opacity-30 transition-opacity"
            >
              <Zap class="w-3.5 h-3.5 shrink-0" />
              <span v-if="showLabels">{{ t.uninstaller.actions.quietUninstall }}</span>
            </button>
            <button
              type="button"
              :disabled="busy"
              :title="t.tooltips.uninstallAction"
              @click="emit('uninstall', app, false)"
              class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 opacity-85 group-hover:opacity-100 disabled:opacity-40 transition-[opacity,background-color,border-color,color]"
            >
              <Trash2 class="w-3.5 h-3.5 shrink-0" />
              <span v-if="showLabels">{{ t.uninstaller.actions.uninstall }}</span>
            </button>
          </template>
        </div>
      </div>
    </div>
  </div>

  <!-- ICONS GRID VIEW -->
  <div v-else class="sk-table-scroll flex-1 min-h-0 overflow-y-auto overflow-x-hidden overscroll-y-contain pr-0.5">
    <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6 gap-3">
      <article
        v-for="app in apps"
        :key="app.id"
        data-app-row
        tabindex="0"
        @mouseenter="emit('inspect', app)"
        @focus="emit('inspect', app)"
        @click="emit('inspect', app)"
        @keydown="emit('keydown-row', $event, app)"
        @contextmenu.prevent="emit('context-menu', $event, app)"
        class="sk-virtual-card group min-w-0 rounded-lg border hover:bg-surfaceHover p-4 flex flex-col justify-between gap-3 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/45"
        :class="
          selectedIds.has(app.id)
            ? 'border-accent/60 bg-accent/[0.05] ring-1 ring-accent/35'
            : 'border-border bg-surface'
        "
      >
        <div>
          <div class="flex items-start justify-between gap-2 mb-3">
            <SakenCheckbox
              size="sm"
              :checked="selectedIds.has(app.id)"
              @toggle="emit('toggle-select', app.id, $event.shiftKey)"
            />
            <span
              :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
              class="font-mono tabular-nums text-xs"
              :class="
                heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
                  ? 'text-amber-400 font-medium'
                  : app.sizeBytes > 0
                    ? 'text-zinc-300'
                    : 'text-zinc-500/50'
              "
            >
              {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
            </span>
          </div>

          <div class="flex flex-col items-center text-center gap-2">
            <div
              class="rounded-lg border border-border bg-canvas flex items-center justify-center overflow-hidden"
              :class="showSmallIcons ? 'w-9 h-9' : 'w-12 h-12'"
            >
              <img
                v-if="app.iconDataUri"
                :src="app.iconDataUri"
                :alt="app.name"
                loading="lazy"
                @error="emit('clear-icon', app)"
                class="w-full h-full object-contain p-1.5"
              />
              <span v-else class="font-mono text-base font-semibold text-zinc-400">
                {{ appInitial(app.name) }}
              </span>
            </div>

            <h3 class="text-ui font-semibold text-zinc-100 line-clamp-2">{{ app.name }}</h3>
            <div class="text-xs text-zinc-400 truncate max-w-full">
              {{ app.publisher || t.uninstaller.meta.unknownPublisher }}
            </div>
            <div class="flex flex-wrap justify-center gap-1">
              <span
                v-if="app.hasQuietUninstall"
                :title="t.tooltips.quietReady"
                class="text-badge px-1.5 py-0.2 rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
              >
                {{ t.badges.quiet }}
              </span>
              <span
                v-if="app.isOrphaned"
                :title="t.tooltips.orphaned"
                class="text-badge px-1.5 py-0.2 rounded-full border border-amber-500/35 bg-amber-500/10 text-warning-text"
              >
                {{ t.badges.orphaned }}
              </span>
            </div>
          </div>
        </div>

        <div class="pt-2 border-t border-border flex items-center justify-center gap-1.5">
          <button
            v-if="app.isOrphaned"
            type="button"
            :disabled="busy"
            :title="t.tooltips.forceCleanAction"
            @click="emit('force-clean', app)"
            class="flex-1 inline-flex items-center justify-center gap-1 px-2.5 h-8 rounded-md border border-amber-500/40 bg-amber-500/15 text-xs font-medium text-amber-300 hover:bg-amber-500/25 disabled:opacity-40 transition-colors"
          >
            <FolderSearch class="w-3.5 h-3.5 shrink-0" />
            <span v-if="showLabels">{{ t.uninstaller.actions.forceClean }}</span>
          </button>
          <template v-else>
            <button
              v-if="app.hasQuietUninstall"
              type="button"
              :disabled="busy"
              :title="t.tooltips.quietAction"
              :aria-label="t.uninstaller.actions.quietUninstall"
              @click="emit('uninstall', app, true)"
              class="inline-flex items-center justify-center w-8 h-8 rounded-md border border-border bg-canvas text-emerald-400 hover:border-emerald-500/40 hover:bg-emerald-500/15 opacity-75 group-hover:opacity-100 disabled:opacity-30 transition-colors"
            >
              <Zap class="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              :disabled="busy"
              :title="t.tooltips.uninstallAction"
              @click="emit('uninstall', app, false)"
              class="flex-1 inline-flex items-center justify-center gap-1 px-2.5 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 opacity-85 group-hover:opacity-100 disabled:opacity-40 transition-[opacity,background-color,border-color,color]"
            >
              <Trash2 class="w-3.5 h-3.5" />
              <span v-if="showLabels">{{ t.uninstaller.actions.uninstall }}</span>
            </button>
          </template>
        </div>
      </article>
    </div>
  </div>
</template>
