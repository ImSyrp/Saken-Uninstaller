<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  Check,
  Download,
  ListFilter,
  Loader2,
  Play,
  Plus,
  Sparkles,
  Upload,
  X,
} from 'lucide-vue-next'
import {
  GetBuiltInPresets,
  LoadUninstallPresetFile,
  PreviewUninstallPreset,
  SaveUninstallPresetFile,
} from '../../../wailsjs/go/main/App'
import { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { formatBytes } from '../../utils/format'
import BaseModal from '../ui/BaseModal.vue'
import ErrorBanner from '../ui/ErrorBanner.vue'
import FilterPillBar from '../ui/FilterPillBar.vue'
import FormFieldLabel from '../ui/FormFieldLabel.vue'
import ModalHeader from '../ui/ModalHeader.vue'

type PresetTab = 'builtin' | 'custom'

interface EditableRule {
  id: string
  label: string
  namePattern: string
  publisherPattern: string
  useRegex: boolean
  exclude: boolean
  bundleOnly: boolean
  unsignedOnly: boolean
  quietOnly: boolean
}

const props = defineProps<{
  open: boolean
  locale: Locale
  selectedApps: system.InstalledApp[]
}>()

const emit = defineEmits<{
  close: []
  selectApps: [ids: string[], label: string]
  runBatch: [apps: system.InstalledApp[]]
  notice: [message: string]
}>()

const t = computed(() => getMessages(props.locale))
const activeTab = ref<PresetTab>('builtin')
const builtInPresets = ref<system.UninstallPresetList[]>([])
const builtInPreviews = ref<Record<string, system.PresetMatchResult>>({})
const loadingBuiltIn = ref(false)
const ioBusy = ref(false)
const errorMsg = ref('')

const customName = ref('My Cleanup Preset')
const customRules = ref<EditableRule[]>([createBlankRule()])
const customPreview = ref<system.PresetMatchResult | null>(null)
const customPreviewLoading = ref(false)
let previewTimer: ReturnType<typeof setTimeout> | null = null

function createBlankRule(partial?: Partial<EditableRule>): EditableRule {
  return {
    id: `rule-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
    label: '',
    namePattern: '',
    publisherPattern: '',
    useRegex: false,
    exclude: false,
    bundleOnly: false,
    unsignedOnly: false,
    quietOnly: false,
    ...partial,
  }
}

function buildCustomPresetPayload(): system.UninstallPresetList {
  return system.UninstallPresetList.createFrom({
    schemaVersion: 1,
    name: customName.value.trim() || 'Custom Preset',
    description: '',
    quiet: true,
    scanLeftovers: true,
    rules: customRules.value.map((r) => ({
      id: r.id,
      label: r.label,
      namePattern: r.namePattern.trim(),
      publisherPattern: r.publisherPattern.trim(),
      signatureStatus: r.unsignedOnly ? 'unsigned' : '',
      bundleOnly: r.bundleOnly,
      quietOnly: r.quietOnly,
      useRegex: r.useRegex,
      exclude: r.exclude,
    })),
  })
}

const hasAnyRuleCriteria = computed(() =>
  customRules.value.some(
    (r) =>
      r.namePattern.trim() !== '' ||
      r.publisherPattern.trim() !== '' ||
      r.bundleOnly ||
      r.unsignedOnly ||
      r.quietOnly
  )
)

function scheduleCustomPreview() {
  if (previewTimer) clearTimeout(previewTimer)
  if (!props.open || activeTab.value !== 'custom') return
  if (!hasAnyRuleCriteria.value) {
    customPreview.value = null
    return
  }
  previewTimer = setTimeout(() => {
    void refreshCustomPreview()
  }, 200)
}

async function refreshCustomPreview() {
  if (!hasAnyRuleCriteria.value) {
    customPreview.value = null
    return
  }
  customPreviewLoading.value = true
  try {
    customPreview.value = await PreviewUninstallPreset(buildCustomPresetPayload())
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    customPreviewLoading.value = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    errorMsg.value = ''
    void loadBuiltIns()
    if (activeTab.value === 'custom' && hasAnyRuleCriteria.value) {
      void refreshCustomPreview()
    }
  },
  { immediate: true }
)

watch([customName, customRules], scheduleCustomPreview, { deep: true })

watch(activeTab, (tab) => {
  if (tab === 'custom') scheduleCustomPreview()
})

onBeforeUnmount(() => {
  if (previewTimer) clearTimeout(previewTimer)
})

async function loadBuiltIns() {
  loadingBuiltIn.value = true
  try {
    const list = await GetBuiltInPresets()
    builtInPresets.value = list || []
    const entries = await Promise.all(
      builtInPresets.value.map(async (preset) => {
        try {
          const match = await PreviewUninstallPreset(preset)
          return [preset.id || preset.name, match] as const
        } catch {
          return null
        }
      })
    )
    const nextMap: Record<string, system.PresetMatchResult> = {}
    for (const pair of entries) {
      if (pair) nextMap[pair[0]] = pair[1]
    }
    builtInPreviews.value = nextMap
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingBuiltIn.value = false
  }
}

function builtInMatch(preset: system.UninstallPresetList): system.PresetMatchResult | null {
  return builtInPreviews.value[preset.id || preset.name] || null
}

function selectBuiltIn(preset: system.UninstallPresetList) {
  const match = builtInMatch(preset)
  if (!match || match.matchedIds.length === 0) return
  emit('selectApps', match.matchedIds, preset.name)
  emit('close')
}

function runBuiltInBatch(preset: system.UninstallPresetList) {
  const match = builtInMatch(preset)
  if (!match || match.quietCount === 0) return
  emit('runBatch', match.matchedApps.filter((a) => a.hasQuietUninstall))
  emit('close')
}

async function saveBuiltInFile(preset: system.UninstallPresetList) {
  if (ioBusy.value) return
  ioBusy.value = true
  errorMsg.value = ''
  try {
    const savedPath = await SaveUninstallPresetFile(preset)
    if (savedPath) {
      emit('notice', t.value.uninstaller.presets.exportedToast)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    ioBusy.value = false
  }
}

function populateFromSelection() {
  if (props.selectedApps.length === 0) return
  const rules: EditableRule[] = props.selectedApps.slice(0, 40).map((app) =>
    createBlankRule({
      label: app.name,
      namePattern: `^${escapeRegExpLiteral(app.name)}$`,
      useRegex: true,
    })
  )
  customRules.value = rules
  if (customName.value === 'My Cleanup Preset') {
    customName.value = `Selection (${props.selectedApps.length} apps)`
  }
  activeTab.value = 'custom'
  void refreshCustomPreview()
}

function escapeRegExpLiteral(raw: string): string {
  return raw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

async function handleImportFile() {
  if (ioBusy.value) return
  ioBusy.value = true
  errorMsg.value = ''
  try {
    const loaded = await LoadUninstallPresetFile()
    if (!loaded || !loaded.name) return
    customName.value = loaded.name
    customRules.value = (loaded.rules || []).map((r) =>
      createBlankRule({
        id: r.id,
        label: r.label || '',
        namePattern: r.namePattern || '',
        publisherPattern: r.publisherPattern || '',
        useRegex: Boolean(r.useRegex),
        exclude: Boolean(r.exclude),
        bundleOnly: Boolean(r.bundleOnly),
        unsignedOnly: r.signatureStatus === 'unsigned',
        quietOnly: Boolean(r.quietOnly),
      })
    )
    if (customRules.value.length === 0) {
      customRules.value = [createBlankRule()]
    }
    activeTab.value = 'custom'
    emit('notice', t.value.uninstaller.presets.importedToast.replace('{name}', loaded.name))
    void refreshCustomPreview()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    ioBusy.value = false
  }
}

async function handleExportCustom() {
  if (ioBusy.value) return
  ioBusy.value = true
  errorMsg.value = ''
  try {
    const saved = await SaveUninstallPresetFile(buildCustomPresetPayload())
    if (saved) {
      emit('notice', t.value.uninstaller.presets.exportedToast)
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    ioBusy.value = false
  }
}

function selectCustomMatches() {
  const m = customPreview.value
  if (!m || m.matchedIds.length === 0) return
  emit('selectApps', m.matchedIds, customName.value.trim() || 'Preset')
  emit('close')
}

function runCustomBatch() {
  const m = customPreview.value
  if (!m || m.quietCount === 0) return
  emit('runBatch', m.matchedApps.filter((a) => a.hasQuietUninstall))
  emit('close')
}

function setTab(id: string) {
  activeTab.value = id === 'custom' ? 'custom' : 'builtin'
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="2xl"
    :fixed-height="true"
    :padded="false"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.uninstaller.presets.title"
      :subtitle="t.uninstaller.presets.subtitle"
      :close-label="t.app.windowControls.close"
      @close="emit('close')"
    >
      <template #icon>
        <ListFilter class="w-4 h-4 text-accent-text" />
      </template>
    </ModalHeader>

    <!-- Body -->
    <div class="flex-1 min-h-0 overflow-y-auto px-5 py-4 flex flex-col gap-4">
      <div class="flex flex-wrap items-center justify-between gap-2.5">
        <FilterPillBar
          :model-value="activeTab"
          :options="[
            { id: 'builtin', label: t.uninstaller.presets.tabs.builtin, count: builtInPresets.length },
            { id: 'custom', label: t.uninstaller.presets.tabs.custom, count: customRules.length },
          ]"
          :aria-label="t.uninstaller.presets.title"
          @update:model-value="setTab"
        />

        <div class="flex flex-wrap items-center gap-2 text-xs">
          <button
            type="button"
            :disabled="ioBusy"
            @click="handleImportFile"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            <Upload class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.uninstaller.presets.importBtn }}</span>
          </button>

          <button
            v-if="selectedApps.length > 0"
            type="button"
            @click="populateFromSelection"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-zinc-200 hover:bg-surfaceHover"
          >
            <Sparkles class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.uninstaller.presets.fromSelectionBtn.replace('{count}', String(selectedApps.length)) }}</span>
          </button>

          <button
            v-if="activeTab === 'custom'"
            type="button"
            :disabled="ioBusy || !hasAnyRuleCriteria"
            @click="handleExportCustom"
            class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
          >
            <Download class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.uninstaller.presets.exportBtn }}</span>
          </button>
        </div>
      </div>

      <ErrorBanner :message="errorMsg" :locale="locale" @dismiss="errorMsg = ''" />

      <!-- Built-In Presets -->
      <div v-if="activeTab === 'builtin'" class="flex flex-col gap-2.5">
        <div
          v-if="loadingBuiltIn && builtInPresets.length === 0"
          class="rounded-lg border border-border bg-canvas p-6 flex items-center justify-center gap-2 text-xs text-zinc-400"
        >
          <Loader2 class="w-4 h-4 animate-spin text-accent-text" />
          <span>{{ t.uninstaller.scanningApps }}</span>
        </div>

        <div
          v-for="preset in builtInPresets"
          :key="preset.id || preset.name"
          class="rounded-lg border border-border bg-canvas p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
        >
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-sm font-medium text-zinc-100">{{ preset.name }}</span>
              <span
                v-if="builtInMatch(preset)"
                class="font-mono text-micro tabular-nums px-2 py-0.5 rounded-full border border-border bg-surface text-zinc-300"
              >
                {{ t.uninstaller.presets.matchesCount.replace('{count}', String(builtInMatch(preset)!.matchedIds.length)) }}
                <template v-if="builtInMatch(preset)!.totalBytes > 0">
                  · {{ formatBytes(builtInMatch(preset)!.totalBytes) }}
                </template>
              </span>
            </div>
            <p class="text-xs text-zinc-400 mt-1">{{ preset.description }}</p>
          </div>

          <div class="flex flex-wrap items-center gap-2 shrink-0 text-xs">
            <button
              type="button"
              :disabled="ioBusy"
              @click="saveBuiltInFile(preset)"
              :title="t.uninstaller.presets.exportBtn"
              class="p-2 rounded-md border border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100"
            >
              <Download class="w-3.5 h-3.5" />
            </button>

            <button
              type="button"
              :disabled="!builtInMatch(preset)?.matchedIds.length"
              @click="selectBuiltIn(preset)"
              class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-surface text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
            >
              <Check class="w-3.5 h-3.5" />
              <span>{{ t.uninstaller.presets.selectMatchesBtn }}</span>
            </button>

            <button
              type="button"
              :disabled="!builtInMatch(preset)?.quietCount"
              @click="runBuiltInBatch(preset)"
              class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md bg-accent-solid text-accent-fg font-semibold hover:bg-accent-hover disabled:opacity-40"
            >
              <Play class="w-3.5 h-3.5" />
              <span>{{ t.uninstaller.presets.runBatchBtn.replace('{count}', String(builtInMatch(preset)?.quietCount || 0)) }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- Custom .sakenlist Builder -->
      <div v-else class="flex flex-col gap-3">
        <div class="flex flex-col gap-1.5">
          <FormFieldLabel for-id="sk-preset-name" :label="t.uninstaller.presets.presetNameLabel" />
          <input
            id="sk-preset-name"
            v-model="customName"
            type="text"
            :placeholder="t.uninstaller.presets.presetNamePlaceholder"
            class="h-9 px-3 rounded-md border border-border bg-canvas text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
          />
        </div>

        <div class="flex flex-col gap-2">
          <div
            v-for="(rule, idx) in customRules"
            :key="rule.id"
            class="rounded-lg border border-border bg-canvas p-3 flex flex-col gap-2"
          >
            <div class="flex flex-wrap items-center gap-2">
              <input
                v-model="rule.namePattern"
                type="text"
                :placeholder="t.uninstaller.presets.namePatternPlaceholder"
                class="flex-1 min-w-[160px] h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
              />
              <input
                v-model="rule.publisherPattern"
                type="text"
                :placeholder="t.uninstaller.presets.publisherPatternPlaceholder"
                class="flex-1 min-w-[140px] h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
              />
              <button
                type="button"
                @click="rule.useRegex = !rule.useRegex"
                class="h-8 px-2.5 rounded border font-mono text-micro transition-colors"
                :class="
                  rule.useRegex
                    ? 'border-accent/45 bg-accent/15 text-accent-text font-semibold'
                    : 'border-border bg-surface text-zinc-400 hover:text-zinc-200'
                "
              >
                .* {{ t.uninstaller.presets.regexBadge }}
              </button>
              <button
                type="button"
                @click="rule.exclude = !rule.exclude"
                class="h-8 px-2.5 rounded border text-micro transition-colors"
                :class="
                  rule.exclude
                    ? 'border-warning/40 bg-warning/15 text-warning-text font-medium'
                    : 'border-border bg-surface text-zinc-300 hover:bg-surfaceHover'
                "
              >
                {{ rule.exclude ? t.uninstaller.presets.excludeMode : t.uninstaller.presets.includeMode }}
              </button>
              <button
                v-if="customRules.length > 1"
                type="button"
                @click="customRules.splice(idx, 1)"
                class="p-1.5 rounded text-zinc-500 hover:text-danger-text hover:bg-danger/10"
              >
                <X class="w-3.5 h-3.5" />
              </button>
            </div>

            <div class="flex flex-wrap items-center gap-2 text-micro">
              <button
                type="button"
                @click="rule.quietOnly = !rule.quietOnly"
                class="px-2 py-0.5 rounded-full border transition-colors"
                :class="rule.quietOnly ? 'border-accent/40 bg-accent/10 text-accent-text' : 'border-border bg-surface text-zinc-400'"
              >
                {{ t.uninstaller.presets.quietOnly }}
              </button>
              <button
                type="button"
                @click="rule.bundleOnly = !rule.bundleOnly"
                class="px-2 py-0.5 rounded-full border transition-colors"
                :class="rule.bundleOnly ? 'border-warning/40 bg-warning/10 text-warning-text' : 'border-border bg-surface text-zinc-400'"
              >
                {{ t.uninstaller.presets.bundleOnly }}
              </button>
              <button
                type="button"
                @click="rule.unsignedOnly = !rule.unsignedOnly"
                class="px-2 py-0.5 rounded-full border transition-colors"
                :class="rule.unsignedOnly ? 'border-warning/40 bg-warning/10 text-warning-text' : 'border-border bg-surface text-zinc-400'"
              >
                {{ t.uninstaller.presets.unsignedOnly }}
              </button>
            </div>
          </div>

          <button
            type="button"
            @click="customRules.push(createBlankRule())"
            class="self-start inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-canvas text-xs text-zinc-200 hover:bg-surfaceHover"
          >
            <Plus class="w-3.5 h-3.5 text-accent-text" />
            <span>{{ t.uninstaller.presets.addRuleBtn }}</span>
          </button>
        </div>

        <!-- Live Rule Match Preview -->
        <div class="rounded-lg border border-border bg-canvas p-3 flex flex-col gap-2">
          <div class="flex items-center justify-between gap-2 text-xs">
            <span class="font-medium text-zinc-200">{{ t.uninstaller.presets.previewTitle }}</span>
            <span v-if="customPreviewLoading" class="inline-flex items-center gap-1 text-micro text-zinc-400">
              <Loader2 class="w-3 h-3 animate-spin" />
            </span>
            <span v-else-if="customPreview" class="font-mono text-micro tabular-nums text-accent-text">
              {{ t.uninstaller.presets.matchesCount.replace('{count}', String(customPreview.matchedIds.length)) }}
              <template v-if="customPreview.totalBytes > 0"> · {{ formatBytes(customPreview.totalBytes) }}</template>
            </span>
          </div>

          <p v-if="!hasAnyRuleCriteria" class="text-micro text-zinc-500">
            {{ t.uninstaller.presets.noRulesHint }}
          </p>
          <p v-else-if="customPreview?.ruleErrors?.length" class="text-micro font-mono text-danger-text">
            {{ customPreview.ruleErrors.join(' | ') }}
          </p>
          <p v-else-if="customPreview && customPreview.matchedApps.length === 0" class="text-micro text-zinc-500">
            {{ t.uninstaller.presets.previewEmpty }}
          </p>
          <div v-else-if="customPreview" class="flex flex-wrap gap-1.5 max-h-24 overflow-y-auto">
            <span
              v-for="app in customPreview.matchedApps"
              :key="app.id"
              class="px-2 py-0.5 rounded border border-border bg-surface text-micro text-zinc-300"
            >
              {{ app.name }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- Footer for Custom Builder -->
    <div
      v-if="activeTab === 'custom'"
      class="px-5 py-3 border-t border-border bg-surface flex flex-wrap items-center justify-end gap-2 shrink-0"
    >
      <button
        type="button"
        @click="emit('close')"
        class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
      >
        {{ t.uninstaller.uninstallModal.closeBtn }}
      </button>
      <button
        type="button"
        :disabled="!customPreview?.matchedIds.length"
        @click="selectCustomMatches"
        class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
      >
        <Check class="w-3.5 h-3.5" />
        <span>{{ t.uninstaller.presets.selectMatchesBtn }} ({{ customPreview?.matchedIds.length || 0 }})</span>
      </button>
      <button
        type="button"
        :disabled="!customPreview?.quietCount"
        @click="runCustomBatch"
        class="inline-flex items-center gap-1.5 px-3.5 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover disabled:opacity-40"
      >
        <Play class="w-3.5 h-3.5" />
        <span>{{ t.uninstaller.presets.runBatchBtn.replace('{count}', String(customPreview?.quietCount || 0)) }}</span>
      </button>
    </div>
  </BaseModal>
</template>
