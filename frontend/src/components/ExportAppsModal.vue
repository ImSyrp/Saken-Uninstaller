<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import { AlertTriangle, Download, FileCode2, FileJson, Loader2, X } from 'lucide-vue-next'
import { ExportApplications } from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import BaseModal from './ui/BaseModal.vue'
import SakenCheckbox from './ui/SakenCheckbox.vue'
import { getMessages, type Locale } from '../i18n'

export type ExportFormat = 'html' | 'json'

const COLUMN_IDS = [
  'application',
  'size',
  'version',
  'type',
  'installDate',
  'company',
  'installLocation',
  'uninstallCommand',
  'website',
] as const

type ExportColumnId = (typeof COLUMN_IDS)[number]

const props = defineProps<{
  open: boolean
  format: ExportFormat
  apps: system.InstalledApp[]
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
  exported: [result: system.AppExportResult]
}>()

const t = computed(() => getMessages(props.locale))
const selectedFormat = ref<ExportFormat>('html')
const selectedColumns = ref<Set<ExportColumnId>>(new Set(COLUMN_IDS))
const exporting = ref(false)
const errorMsg = ref('')

watch(
  () => [props.open, props.format] as const,
  ([isOpen, fmt]) => {
    if (!isOpen) return
    selectedFormat.value = fmt === 'json' ? 'json' : 'html'
    selectedColumns.value = new Set(COLUMN_IDS)
    errorMsg.value = ''
  },
  { immediate: true }
)

const orderedSelectedColumns = computed(() =>
  COLUMN_IDS.filter((id) => selectedColumns.value.has(id))
)

function toggleColumn(id: ExportColumnId) {
  const next = new Set(selectedColumns.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  selectedColumns.value = next
}

function selectAllColumns() {
  selectedColumns.value = new Set(COLUMN_IDS)
}

function clearColumns() {
  selectedColumns.value = new Set()
}

async function handleExport() {
  if (exporting.value || orderedSelectedColumns.value.length === 0) return
  exporting.value = true
  errorMsg.value = ''
  try {
    const req = system.AppExportRequest.createFrom({
      format: selectedFormat.value,
      columns: orderedSelectedColumns.value,
      apps: props.apps,
    })
    const result = await ExportApplications(req)
    if (result.cancelled) {
      return
    }
    emit('exported', result)
    emit('close')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    exporting.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="lg"
    :padded="false"
    panel-class="shadow-2xl overflow-hidden"
    :close-on-escape="!exporting"
    @close="emit('close')"
  >
    <div class="px-5 py-4 border-b border-border flex items-start justify-between gap-3 shrink-0">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <component
              :is="selectedFormat === 'json' ? FileJson : FileCode2"
              class="w-4 h-4 text-emerald-400 shrink-0"
            />
            <h3 class="text-sm font-semibold text-zinc-100">
              {{ selectedFormat === 'json' ? t.uninstaller.exportModal.titleJson : t.uninstaller.exportModal.titleHtml }}
            </h3>
            <span class="font-mono text-micro px-2 py-0.5 rounded-full border border-border bg-canvas text-zinc-300 tabular-nums">
              {{ apps.length }} {{ t.uninstaller.exportModal.appsCountSuffix }}
            </span>
          </div>
          <p class="text-xs text-zinc-400 mt-1 leading-relaxed">
            {{ t.uninstaller.exportModal.subtitle }}
          </p>
        </div>

        <button
          type="button"
          :disabled="exporting"
          @click="emit('close')"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 disabled:opacity-40 shrink-0"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <div class="p-5 flex flex-col gap-4">
        <div class="flex items-center justify-between gap-3">
          <span class="text-xs font-medium text-zinc-300">{{ t.uninstaller.exportModal.formatLabel }}</span>
          <div class="inline-flex items-center p-0.5 rounded-md border border-border bg-canvas">
            <button
              type="button"
              @click="selectedFormat = 'html'"
              class="inline-flex items-center gap-1.5 px-3 py-1 rounded text-xs transition-colors"
              :class="
                selectedFormat === 'html'
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              <FileCode2 class="w-3.5 h-3.5" />
              <span>HTML</span>
            </button>
            <button
              type="button"
              @click="selectedFormat = 'json'"
              class="inline-flex items-center gap-1.5 px-3 py-1 rounded text-xs transition-colors"
              :class="
                selectedFormat === 'json'
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              <FileJson class="w-3.5 h-3.5" />
              <span>JSON</span>
            </button>
          </div>
        </div>

        <div class="flex flex-col gap-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-medium text-zinc-300">
              {{ t.uninstaller.exportModal.columnsLabel }}
              <span class="font-mono text-zinc-500">({{ orderedSelectedColumns.length }}/{{ COLUMN_IDS.length }})</span>
            </span>
            <div class="flex items-center gap-2 text-xs">
              <button
                type="button"
                @click="selectAllColumns"
                class="text-emerald-400 hover:text-emerald-300"
              >
                {{ t.uninstaller.exportModal.selectAll }}
              </button>
              <span class="text-zinc-700">·</span>
              <button
                type="button"
                @click="clearColumns"
                class="text-zinc-400 hover:text-zinc-200"
              >
                {{ t.uninstaller.exportModal.clear }}
              </button>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <button
              v-for="colId in COLUMN_IDS"
              :key="colId"
              type="button"
              role="checkbox"
              :aria-checked="selectedColumns.has(colId)"
              @click="toggleColumn(colId)"
              class="text-left group flex items-center gap-2.5 px-3 py-2 rounded-md border cursor-pointer transition-colors select-none"
              :class="
                selectedColumns.has(colId)
                  ? 'border-accent/45 bg-accent/[0.05] hover:bg-accent/[0.08]'
                  : 'border-border bg-canvas hover:bg-surfaceHover'
              "
            >
              <SakenCheckbox
                size="sm"
                :interactive="false"
                :checked="selectedColumns.has(colId)"
                class="shrink-0"
              />
              <span class="text-xs text-zinc-200 truncate">
                {{ t.uninstaller.exportModal.columns[colId] }}
              </span>
            </button>
          </div>
        </div>

        <div
          v-if="errorMsg"
          class="px-3 py-2 rounded-md border border-red-500/30 bg-red-500/10 text-red-300 text-xs flex items-center gap-2"
        >
          <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
          <span class="font-mono break-all">{{ errorMsg }}</span>
        </div>
      </div>

      <div class="px-5 py-3 border-t border-border bg-canvas flex items-center justify-end gap-2 shrink-0">
        <button
          type="button"
          :disabled="exporting"
          @click="emit('close')"
          class="px-3 h-9 rounded-md border border-border bg-surface text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-40"
        >
          {{ t.uninstaller.exportModal.cancel }}
        </button>
        <button
          type="button"
          :disabled="orderedSelectedColumns.length === 0 || exporting"
          @click="handleExport"
          class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
        >
          <Loader2 v-if="exporting" class="w-3.5 h-3.5 animate-spin" />
          <Download v-else class="w-3.5 h-3.5" />
          <span>{{ exporting ? t.uninstaller.exportModal.exporting : t.uninstaller.exportModal.exportBtn }}</span>
        </button>
      </div>
  </BaseModal>
</template>
