<script lang="ts" setup>
import { computed, ref } from 'vue'
import { ArrowDown, ArrowUp, FolderSearch, Trash2, Zap } from 'lucide-vue-next'
import type { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes, formatInstallDate } from '../../utils/format'
import SakenCheckbox from '../ui/SakenCheckbox.vue'
import SignatureBadge from '../ui/SignatureBadge.vue'
import { appArchLabel, appInitial, pathDisplay, sourceLabel } from './rowHelpers'
import type { ResizableCol, SortDir, SortKey } from './types'

const props = defineProps<{
  apps: system.InstalledApp[]
  selectedIds: Set<string>
  allFilteredSelected: boolean
  someFilteredSelected: boolean
  sortBy: SortKey
  sortDir: SortDir
  hasCustomColWidths: boolean
  customTableWidthPx: number
  colStyle: (col: ResizableCol) => Record<string, string>
  locale: Locale
  showSmallIcons: boolean
  showLabels: boolean
  heavyThresholdBytes: number
  busy: boolean
}>()

const emit = defineEmits<{
  toggleSelectAll: []
  toggleSelect: [id: string, shiftKey: boolean]
  sort: [key: SortKey]
  startResize: [col: ResizableCol, event: MouseEvent]
  resetColWidths: []
  inspect: [app: system.InstalledApp]
  keydownRow: [event: KeyboardEvent, app: system.InstalledApp]
  contextMenu: [event: MouseEvent, app: system.InstalledApp]
  clearIcon: [app: system.InstalledApp]
  forceClean: [app: system.InstalledApp]
  uninstall: [app: system.InstalledApp, quiet: boolean]
}>()

const t = computed(() => getMessages(props.locale))
const headerRowEl = ref<HTMLElement | null>(null)

defineExpose({ headerRowEl })
</script>

<template>
  <div class="flex-1 min-h-0 flex flex-col">
    <div
      class="sk-table-scroll flex-1 min-h-0 rounded-lg border border-border bg-surface"
      :class="hasCustomColWidths ? 'overflow-auto overscroll-contain' : 'overflow-y-auto overflow-x-hidden overscroll-y-contain'"
    >
      <div
        :style="hasCustomColWidths ? { width: `${customTableWidthPx}px`, minWidth: '100%' } : undefined"
        :class="hasCustomColWidths ? 'flex flex-col' : 'w-full flex flex-col'"
      >
        <!-- Sticky Table Header -->
        <div
          ref="headerRowEl"
          class="sticky top-0 z-10 flex items-center px-3.5 py-2 border-b border-border bg-canvas text-micro font-mono uppercase tracking-wider text-zinc-500"
        >
          <div
            data-col="app"
            :style="colStyle('app')"
            class="relative pr-3 flex items-center gap-3 truncate"
          >
            <SakenCheckbox
              size="sm"
              :checked="allFilteredSelected"
              :indeterminate="someFilteredSelected && !allFilteredSelected"
              :aria-label="t.uninstaller.actions.selectAll"
              @toggle="emit('toggleSelectAll')"
            />
            <button
              type="button"
              @click="emit('sort', 'name')"
              class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
              :class="sortBy === 'name' ? 'text-zinc-200 font-semibold' : ''"
            >
              <span>{{ t.uninstaller.columns.application }}</span>
              <component
                :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                v-if="sortBy === 'name'"
                class="w-3 h-3 text-accent-text shrink-0"
              />
            </button>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'app', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="size"
            :style="colStyle('size')"
            class="relative text-right shrink-0 truncate px-2"
          >
            <button
              type="button"
              @click="emit('sort', 'size')"
              class="inline-flex items-center justify-end gap-1 w-full uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
              :class="sortBy === 'size' ? 'text-zinc-200 font-semibold' : ''"
            >
              <component
                :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                v-if="sortBy === 'size'"
                class="w-3 h-3 text-accent-text shrink-0"
              />
              <span>{{ t.uninstaller.columns.size }}</span>
            </button>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'size', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="version"
            :style="colStyle('version')"
            :class="{ 'hidden xl:block': !hasCustomColWidths }"
            class="relative shrink-0 truncate px-2"
          >
            <span>{{ t.uninstaller.columns.version }}</span>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'version', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="type"
            :style="colStyle('type')"
            :class="{ 'hidden xl:block': !hasCustomColWidths }"
            class="relative shrink-0 truncate px-2"
          >
            <span>{{ t.uninstaller.columns.type }}</span>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'type', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="installDate"
            :style="colStyle('installDate')"
            class="relative shrink-0 truncate px-2"
          >
            <button
              type="button"
              @click="emit('sort', 'date')"
              class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
              :class="sortBy === 'date' ? 'text-zinc-200 font-semibold' : ''"
            >
              <span>{{ t.uninstaller.columns.installDate }}</span>
              <component
                :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                v-if="sortBy === 'date'"
                class="w-3 h-3 text-accent-text shrink-0"
              />
            </button>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'installDate', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="company"
            :style="colStyle('company')"
            class="relative shrink-0 truncate px-2"
          >
            <button
              type="button"
              @click="emit('sort', 'company')"
              class="inline-flex items-center gap-1 uppercase tracking-wider hover:text-zinc-200 transition-colors cursor-pointer"
              :class="sortBy === 'company' ? 'text-zinc-200 font-semibold' : ''"
            >
              <span>{{ t.uninstaller.columns.company }}</span>
              <component
                :is="sortDir === 'asc' ? ArrowUp : ArrowDown"
                v-if="sortBy === 'company'"
                class="w-3 h-3 text-accent-text shrink-0"
              />
            </button>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'company', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>

          <div
            data-col="actions"
            :style="colStyle('actions')"
            class="relative text-right shrink-0 truncate pl-2 pr-1"
          >
            <span>{{ t.uninstaller.columns.actions }}</span>
            <div
              class="absolute right-0 top-0 bottom-0 w-2 cursor-col-resize hover:bg-emerald-500/60 rounded"
              @mousedown="emit('startResize', 'actions', $event)"
              @click.stop
              @dblclick.stop="emit('resetColWidths')"
            />
          </div>
        </div>

        <!-- Table Rows -->
        <div class="divide-y divide-border">
          <article
            v-for="app in apps"
            :key="app.id"
            data-app-row
            tabindex="0"
            @mouseenter="emit('inspect', app)"
            @focus="emit('inspect', app)"
            @click="emit('inspect', app)"
            @keydown="emit('keydownRow', $event, app)"
            @contextmenu.prevent="emit('contextMenu', $event, app)"
            class="sk-virtual-row group px-3.5 hover:bg-surfaceHover transition-[background-color,box-shadow] flex items-center"
            :class="[
              showSmallIcons ? 'py-2' : 'py-3',
              selectedIds.has(app.id)
                ? 'sk-row-selected'
                : 'bg-surface sk-row-hover',
            ]"
          >
            <div
              :style="colStyle('app')"
              class="pr-3 flex items-center gap-3 overflow-hidden"
            >
              <SakenCheckbox
                size="sm"
                :checked="selectedIds.has(app.id)"
                @toggle="emit('toggleSelect', app.id, $event.shiftKey)"
              />

              <div
                class="rounded-md border border-border bg-canvas flex items-center justify-center shrink-0 overflow-hidden"
                :class="showSmallIcons ? 'w-6 h-6' : 'w-8 h-8'"
              >
                <img
                  v-if="app.iconDataUri"
                  :src="app.iconDataUri"
                  :alt="app.name"
                  loading="lazy"
                  @error="emit('clearIcon', app)"
                  class="w-full h-full object-contain p-0.5"
                />
                <span v-else class="font-mono text-xs font-semibold text-zinc-400">
                  {{ appInitial(app.name) }}
                </span>
              </div>

              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5 min-w-0">
                  <h3 class="text-row font-medium text-zinc-100 truncate">{{ app.name }}</h3>
                  <SignatureBadge
                    compact
                    :status="app.signatureStatus"
                    :signer="app.signatureSigner"
                    :bundle-flag="app.bundleFlag"
                    :bundle-reason="app.bundleReason"
                    :locale="locale"
                  />
                  <Zap
                    v-if="app.hasQuietUninstall"
                    :title="t.tooltips.quietReady"
                    class="w-3.5 h-3.5 text-emerald-400 shrink-0"
                  />
                  <span
                    v-if="sourceLabel(t, app)"
                    class="text-badge px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-300 shrink-0"
                  >
                    {{ sourceLabel(t, app) }}
                  </span>
                  <span
                    v-if="app.isOrphaned"
                    :title="t.tooltips.orphaned"
                    class="text-badge px-1.5 py-0.2 rounded-full border border-amber-500/35 bg-amber-500/10 text-warning-text cursor-help shrink-0"
                  >
                    {{ t.badges.orphaned }}
                  </span>
                </div>

                <div
                  class="mt-0.5 flex items-center gap-1.5 min-w-0"
                  :title="pathDisplay(t, app).full || undefined"
                >
                  <span
                    v-if="pathDisplay(t, app).kind"
                    class="px-1 py-[1px] rounded font-mono text-badge font-semibold tracking-wide leading-tight border shrink-0"
                    :class="
                      pathDisplay(t, app).kind === 'REG'
                        ? 'border-amber-500/30 bg-amber-500/10 text-amber-400'
                        : 'border-border bg-canvas text-zinc-400'
                    "
                  >
                    {{ pathDisplay(t, app).kind }}
                  </span>
                  <span class="text-xs font-mono text-zinc-500 truncate select-text">
                    {{ pathDisplay(t, app).label }}
                  </span>
                </div>
              </div>
            </div>

            <div
              :style="colStyle('size')"
              :title="app.sizeBytes > 0 ? undefined : t.uninstaller.meta.unknownSize"
              class="text-right font-mono tabular-nums text-ui shrink-0 truncate px-2"
              :class="
                heavyThresholdBytes > 0 && app.sizeBytes >= heavyThresholdBytes
                  ? 'text-amber-400 font-medium'
                  : app.sizeBytes > 0
                    ? 'text-zinc-200'
                    : 'text-zinc-500/50'
              "
            >
              {{ app.sizeBytes > 0 ? formatBytes(app.sizeBytes) : '—' }}
            </div>

            <div
              :style="colStyle('version')"
              :class="{ 'hidden xl:block': !hasCustomColWidths }"
              class="font-mono tabular-nums text-xs text-zinc-400 truncate shrink-0 px-2"
            >
              {{ app.version || '—' }}
            </div>

            <div
              :style="colStyle('type')"
              :class="{ 'hidden xl:block': !hasCustomColWidths }"
              class="shrink-0 truncate px-2"
            >
              <span
                class="inline-flex items-center px-1.5 py-0.5 rounded border font-mono text-badge leading-tight"
                :class="
                  appArchLabel(app) === '32-bit'
                    ? 'border-amber-500/25 bg-amber-500/10 text-amber-300'
                    : 'border-border bg-canvas text-zinc-400'
                "
              >
                {{ appArchLabel(app) }}
              </span>
            </div>

            <div :style="colStyle('installDate')" class="font-mono tabular-nums text-xs text-zinc-400 shrink-0 truncate px-2">
              {{ formatInstallDate(app.installDate) }}
            </div>

            <div :style="colStyle('company')" class="text-xs text-zinc-400 truncate shrink-0 px-2">
              {{ app.publisher || t.uninstaller.meta.unknownPublisher }}
            </div>

            <div :style="colStyle('actions')" class="flex items-center justify-end gap-1.5 shrink-0 pl-2 pr-1 overflow-hidden">
              <button
                v-if="app.isOrphaned"
                type="button"
                :disabled="busy"
                :title="t.tooltips.forceCleanAction"
                @click="emit('forceClean', app)"
                class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-amber-500/40 bg-amber-500/15 text-xs font-medium text-amber-300 hover:bg-amber-500/25 disabled:opacity-40 whitespace-nowrap shrink-0 transition-colors"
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
                  class="inline-flex items-center gap-1 px-2 h-7 rounded-md text-xs text-emerald-400 hover:bg-emerald-500/15 opacity-55 group-hover:opacity-100 disabled:opacity-30 whitespace-nowrap shrink-0 transition-opacity"
                >
                  <Zap class="w-3.5 h-3.5 shrink-0" />
                  <span v-if="showLabels">{{ t.uninstaller.actions.quietUninstall }}</span>
                </button>

                <button
                  type="button"
                  :disabled="busy"
                  :title="t.tooltips.uninstallAction"
                  @click="emit('uninstall', app, false)"
                  class="inline-flex items-center gap-1 px-2.5 h-7 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-300 opacity-85 group-hover:opacity-100 disabled:opacity-40 whitespace-nowrap shrink-0 transition-[opacity,background-color,border-color,color]"
                >
                  <Trash2 class="w-3.5 h-3.5 shrink-0" />
                  <span v-if="showLabels">{{ t.uninstaller.actions.uninstall }}</span>
                </button>
              </template>
            </div>
          </article>
        </div>
      </div>
    </div>
  </div>
</template>
