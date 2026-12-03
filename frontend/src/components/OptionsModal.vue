<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowRight,
  Clock,
  Crosshair,
  Download,
  FolderOpen,
  Globe,
  HardDrive,
  LayoutGrid,
  List,
  Loader2,
  Menu,
  Monitor,
  Moon,
  RotateCcw,
  Settings2,
  Sparkles,
  Sun,
  Table2,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import {
  BrowseTargetFile,
  BrowseTargetFolder,
  ExportPortableProfile,
  ImportPortableProfile,
  ResetSettings,
  SaveSettings,
} from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import BaseModal from './ui/BaseModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import FilterPillBar from './ui/FilterPillBar.vue'
import FormFieldLabel from './ui/FormFieldLabel.vue'
import SakenSelect, { type SakenSelectOption } from './ui/SakenSelect.vue'
import PathListEditor from './ui/PathListEditor.vue'
import SettingToggleRow from './ui/SettingToggleRow.vue'
import { getMessages, normalizeLocale } from '../i18n'

type SectionId = 'general' | 'uninstaller' | 'targetLock' | 'quickClean'
type SubTab = 'general' | 'exclude' | 'include'
type UninstallerSubTab = 'general' | 'automation' | 'exclude'
type PathInputKey = 'reg' | 'folder' | 'junkExclude' | 'junkInclude'

interface PathListConfig {
  key: PathInputKey
  title: string
  placeholder: string
  items: string[]
  canBrowse: boolean
}

const props = defineProps<{
  open: boolean
  settings: system.AppSettings
  isElevated?: boolean
}>()

const emit = defineEmits<{
  close: []
  saved: [settings: system.AppSettings]
  applied: [settings: system.AppSettings]
}>()

const section = ref<SectionId>('general')
const uninstallerSubTab = ref<UninstallerSubTab>('general')
const junkSubTab = ref<SubTab>('general')

const draft = ref<system.AppSettings>(cloneSettings(props.settings))
const initialSnapshot = ref('')
const saving = ref(false)
const confirmResetOpen = ref(false)
const confirmDiscardOpen = ref(false)
const profileBusy = ref<'export' | 'import' | ''>('')
const profileNotice = ref('')
const errorMsg = ref('')

const isDirty = computed(
  () => props.open && initialSnapshot.value !== '' && serializeSettings(draft.value) !== initialSnapshot.value
)

const t = computed(() => getMessages(draft.value.language))

const uninstallerExcludeCount = computed(
  () => (draft.value.excludedRegistryKeys?.length || 0) + (draft.value.excludedFolders?.length || 0)
)
const uninstallerAutomationCount = computed(
  () =>
    (draft.value.portableFolders?.length || 0) +
    (draft.value.preUninstallHook?.trim() ? 1 : 0) +
    (draft.value.postUninstallHook?.trim() ? 1 : 0)
)
const uninstallerTotalBadgeCount = computed(
  () => uninstallerExcludeCount.value + uninstallerAutomationCount.value
)

const junkExcludeCount = computed(() => draft.value.junkExcludedFolders?.length || 0)
const junkIncludeCount = computed(() => draft.value.junkIncludedFolders?.length || 0)
const totalJunkCustomCount = computed(() => junkExcludeCount.value + junkIncludeCount.value)

const sidebarSections = computed(() => [
  { id: 'general' as const, label: t.value.options.sections.general, icon: Settings2, count: 0 },
  {
    id: 'uninstaller' as const,
    label: t.value.options.sections.uninstaller,
    icon: Trash2,
    count: uninstallerTotalBadgeCount.value,
  },
  { id: 'targetLock' as const, label: t.value.options.sections.targetLock, icon: Crosshair, count: 0 },
  {
    id: 'quickClean' as const,
    label: t.value.options.sections.quickClean,
    icon: Sparkles,
    count: totalJunkCustomCount.value,
  },
])

const uninstallerPathLists = computed<PathListConfig[]>(() => [
  {
    key: 'reg',
    title: t.value.options.uninstaller.excludeRegistryTitle,
    placeholder: t.value.options.uninstaller.registryPlaceholder,
    items: draft.value.excludedRegistryKeys,
    canBrowse: false,
  },
  {
    key: 'folder',
    title: t.value.options.uninstaller.excludeFoldersTitle,
    placeholder: t.value.options.uninstaller.folderPlaceholder,
    items: draft.value.excludedFolders,
    canBrowse: true,
  },
])

const activeJunkPathList = computed<PathListConfig>(() =>
  junkSubTab.value === 'exclude'
    ? {
        key: 'junkExclude',
        title: t.value.options.quickClean.excludeFoldersTitle,
        placeholder: t.value.options.quickClean.folderPlaceholder,
        items: draft.value.junkExcludedFolders,
        canBrowse: true,
      }
    : {
        key: 'junkInclude',
        title: t.value.options.quickClean.includeFoldersTitle,
        placeholder: t.value.options.quickClean.folderPlaceholder,
        items: draft.value.junkIncludedFolders,
        canBrowse: true,
      }
)

function cloneSettings(src: system.AppSettings): system.AppSettings {
  const ignoreHours = src.junkIgnoreRecentHours ?? (src.junkIgnoreRecent24h ? 24 : 0)
  return system.AppSettings.createFrom({
    ...src,
    language: normalizeLocale(src.language),
    alwaysRunAsAdmin: Boolean(src.alwaysRunAsAdmin),
    scanAllUserAccounts: Boolean(src.scanAllUserAccounts),
    windowsAppsHeavyThresholdMB: src.windowsAppsHeavyThresholdMB ?? 100,
    junkIgnoreRecentHours: ignoreHours,
    junkIgnoreRecent24h: ignoreHours > 0,
    hunterMinimizeWindow: src.hunterMinimizeWindow ?? true,
    hunterShowTooltip: src.hunterShowTooltip ?? true,
    hunterAllowPortableCleanup: src.hunterAllowPortableCleanup ?? true,
    hunterClickAction: src.hunterClickAction === 'uninstall' ? 'uninstall' : 'menu',
    batchMaxConcurrency: src.batchMaxConcurrency || 2,
    uninstallTimeoutSec: src.uninstallTimeoutSec ?? 120,
    portableFolders: [...(src.portableFolders || [])],
    preUninstallHook: src.preUninstallHook || '',
    postUninstallHook: src.postUninstallHook || '',
    excludedRegistryKeys: [...(src.excludedRegistryKeys || [])],
    excludedFolders: [...(src.excludedFolders || [])],
    junkExcludedFolders: [...(src.junkExcludedFolders || [])],
    junkIncludedFolders: [...(src.junkIncludedFolders || [])],
    customTools: (src.customTools || []).map((item) => ({ ...item })),
  })
}

function serializeSettings(src: system.AppSettings): string {
  return JSON.stringify(cloneSettings(src))
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      confirmResetOpen.value = false
      confirmDiscardOpen.value = false
      return
    }
    const normalized = cloneSettings(props.settings)
    draft.value = normalized
    initialSnapshot.value = serializeSettings(normalized)
    errorMsg.value = ''
    profileNotice.value = ''
    confirmResetOpen.value = false
    confirmDiscardOpen.value = false
    section.value = 'general'
    uninstallerSubTab.value = 'general'
    junkSubTab.value = 'general'
  },
  { immediate: true }
)

watch(
  () => props.settings,
  (incoming) => {
    if (props.open && !isDirty.value) {
      const normalized = cloneSettings(incoming)
      draft.value = normalized
      initialSnapshot.value = serializeSettings(normalized)
    }
  }
)

function addUnique(list: string[], value: string) {
  const trimmed = value.trim()
  if (!trimmed) return
  if (!list.some((item) => item.toLowerCase() === trimmed.toLowerCase())) {
    list.push(trimmed)
  }
}

function removeAt(list: string[], idx: number) {
  list.splice(idx, 1)
}

function setUninstallerSubTab(id: string) {
  uninstallerSubTab.value = id === 'automation' || id === 'exclude' ? id : 'general'
}

async function browseInto(list: string[]) {
  try {
    const picked = await BrowseTargetFolder()
    if (picked) addUnique(list, picked)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function browseHookFile(which: 'pre' | 'post') {
  try {
    const picked = await BrowseTargetFile()
    if (!picked) return
    if (which === 'pre') draft.value.preUninstallHook = picked
    else draft.value.postUninstallHook = picked
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleReset() {
  confirmResetOpen.value = false
  if (saving.value) return
  saving.value = true
  errorMsg.value = ''
  try {
    const defaults = await ResetSettings()
    const normalized = cloneSettings(defaults)
    draft.value = normalized
    initialSnapshot.value = serializeSettings(normalized)
    emit('saved', defaults)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    saving.value = false
  }
}

async function handleExportProfile() {
  if (saving.value || profileBusy.value) return
  profileBusy.value = 'export'
  errorMsg.value = ''
  profileNotice.value = ''
  try {
    const res = await ExportPortableProfile()
    if (!res.cancelled) {
      profileNotice.value = t.value.options.general.profile.exportedToast
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    profileBusy.value = ''
  }
}

async function handleImportProfile() {
  if (saving.value || profileBusy.value) return
  profileBusy.value = 'import'
  errorMsg.value = ''
  profileNotice.value = ''
  try {
    const res = await ImportPortableProfile()
    if (!res.cancelled && res.settings) {
      const normalized = cloneSettings(res.settings)
      draft.value = normalized
      initialSnapshot.value = serializeSettings(normalized)
      const baseNotice = t.value.options.general.profile.importedToast
        .replace('{ignored}', String(res.ignoredFolders || 0))
        .replace('{startup}', String(res.startupWhitelisted || 0))
      const stripped = Array.isArray(res.strippedSensitiveFields) ? res.strippedSensitiveFields : []
      profileNotice.value = stripped.length > 0 && t.value.options.general.profile.strippedSensitiveHint
        ? `${baseNotice} ${t.value.options.general.profile.strippedSensitiveHint}`
        : baseNotice
      emit('applied', cloneSettings(res.settings))
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    profileBusy.value = ''
  }
}

async function handleSave() {
  if (saving.value) return
  saving.value = true
  errorMsg.value = ''
  try {
    const payload = cloneSettings(draft.value)
    await SaveSettings(payload)
    initialSnapshot.value = serializeSettings(payload)
    emit('saved', payload)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    saving.value = false
  }
}

function requestClose() {
  if (saving.value) return
  if (isDirty.value) {
    confirmDiscardOpen.value = true
    return
  }
  emit('close')
}

function confirmDiscard() {
  confirmDiscardOpen.value = false
  emit('close')
}

function handleOptionsKeyDown(event: KeyboardEvent) {
  if (!props.open || confirmResetOpen.value || confirmDiscardOpen.value || saving.value) return
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    event.preventDefault()
    void handleSave()
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleOptionsKeyDown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleOptionsKeyDown)
})

const languageOptions = computed<SakenSelectOption<string>[]>(() => [
  { value: 'en', label: 'English', badge: 'EN', icon: Globe },
  { value: 'es', label: 'Español', badge: 'ES', icon: Globe },
  { value: 'pt', label: 'Português (Brasil)', badge: 'PT', icon: Globe },
  { value: 'zh', label: '简体中文', badge: '中文', icon: Globe },
  { value: 'ja', label: '日本語', badge: 'JA', icon: Globe },
  { value: 'ru', label: 'Русский', badge: 'RU', icon: Globe },
])

const themeOptions = computed<SakenSelectOption<string>[]>(() => [
  { value: 'system', label: t.value.options.general.themes.system, icon: Monitor },
  { value: 'dark', label: t.value.options.general.themes.dark, icon: Moon },
  { value: 'light', label: t.value.options.general.themes.light, icon: Sun },
])

const heavyThresholdOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 1024, label: t.value.options.uninstaller.heavyOptions.gb1 },
  { value: 500, label: t.value.options.uninstaller.heavyOptions.mb500 },
  { value: 2048, label: t.value.options.uninstaller.heavyOptions.gb2 },
  { value: 5120, label: t.value.options.uninstaller.heavyOptions.gb5 },
  { value: 0, label: t.value.options.uninstaller.heavyOptions.off, muted: true },
])

const windowsAppsHeavyOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 100, label: t.value.options.uninstaller.windowsAppsHeavyOptions.mb100 },
  { value: 250, label: t.value.options.uninstaller.windowsAppsHeavyOptions.mb250 },
  { value: 500, label: t.value.options.uninstaller.windowsAppsHeavyOptions.mb500 },
  { value: 1024, label: t.value.options.uninstaller.windowsAppsHeavyOptions.gb1 },
  { value: 0, label: t.value.options.uninstaller.windowsAppsHeavyOptions.off, muted: true },
])

const targetClickActionOptions = computed<SakenSelectOption<string>[]>(() => [
  { value: 'menu', label: t.value.options.targetLock.clickActions.menu, icon: Menu },
  { value: 'uninstall', label: t.value.options.targetLock.clickActions.uninstall, icon: Trash2 },
])

const ignoreRecentOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 0, label: t.value.options.quickClean.ignoreRecentOptions.off, muted: true },
  { value: 24, label: t.value.options.quickClean.ignoreRecentOptions.h24 },
  { value: 48, label: t.value.options.quickClean.ignoreRecentOptions.h48 },
  { value: 168, label: t.value.options.quickClean.ignoreRecentOptions.d7 },
])

const batchConcurrencyOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 1, label: t.value.options.uninstaller.batchConcurrencyOptions.seq1 },
  { value: 2, label: t.value.options.uninstaller.batchConcurrencyOptions.par2 },
  { value: 3, label: t.value.options.uninstaller.batchConcurrencyOptions.par3 },
  { value: 4, label: t.value.options.uninstaller.batchConcurrencyOptions.par4 },
])

const hangTimeoutOptions = computed<SakenSelectOption<number>[]>(() => [
  { value: 0, label: t.value.options.uninstaller.hangTimeoutOptions.off, muted: true },
  { value: 60, label: t.value.options.uninstaller.hangTimeoutOptions.s60 },
  { value: 120, label: t.value.options.uninstaller.hangTimeoutOptions.s120 },
  { value: 180, label: t.value.options.uninstaller.hangTimeoutOptions.s180 },
  { value: 300, label: t.value.options.uninstaller.hangTimeoutOptions.s300 },
])
</script>

<template>
  <BaseModal
    :open="open"
    max-width="4xl"
    :padded="false"
    panel-class="h-[620px] max-h-[82vh] overflow-hidden shadow-2xl"
    :close-on-escape="!saving && !confirmResetOpen && !confirmDiscardOpen"
    @close="requestClose"
  >
    <!-- Header -->
      <div class="px-5 py-4 border-b border-border flex items-start justify-between gap-4 shrink-0">
        <div class="flex items-start gap-2.5">
          <Settings2 class="w-4 h-4 text-emerald-400 mt-0.5 shrink-0" />
          <div>
            <h2 class="text-sm font-semibold text-zinc-100">{{ t.options.title }}</h2>
            <p class="text-xs text-zinc-400 mt-0.5">{{ t.options.subtitle }}</p>
          </div>
        </div>
        <button
          type="button"
          :disabled="saving"
          :aria-label="t.app.windowControls.close"
          @click="requestClose"
          class="p-1.5 rounded border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors shrink-0"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <!-- Body: Sidebar + Panel -->
      <div class="flex-1 min-h-0 flex flex-col sm:flex-row">
        <aside
          role="tablist"
          class="sm:w-52 border-b sm:border-b-0 sm:border-r border-border bg-canvas p-3 flex sm:flex-col gap-1 shrink-0 overflow-x-auto"
        >
          <button
            v-for="nav in sidebarSections"
            :key="nav.id"
            type="button"
            role="tab"
            :aria-selected="section === nav.id"
            @click="section = nav.id"
            class="flex items-center justify-between gap-2 px-3 h-9 rounded-md text-xs transition-colors shrink-0 border"
            :class="
              section === nav.id
                ? 'bg-surface text-zinc-100 border-border font-medium'
                : 'text-zinc-400 hover:bg-surface/60 hover:text-zinc-200 border-transparent'
            "
          >
            <span class="flex items-center gap-2 min-w-0">
              <component
                :is="nav.icon"
                class="w-3.5 h-3.5 shrink-0"
                :class="section === nav.id ? 'text-accent-text' : 'text-zinc-500'"
              />
              <span class="truncate">{{ nav.label }}</span>
            </span>
            <span
              v-if="nav.count > 0"
              class="font-mono text-badge tabular-nums px-1.5 py-0.2 rounded-full border border-border bg-canvas text-zinc-400 shrink-0"
            >
              {{ nav.count }}
            </span>
          </button>
        </aside>

        <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-5">
          <!-- Section Context Header -->
          <div class="border-b border-border pb-3 shrink-0">
            <h3 class="text-base font-semibold text-zinc-100">{{ t.options.sections[section] }}</h3>
            <p class="text-xs text-zinc-400 mt-0.5">{{ t.options.sectionMeta[section].subtitle }}</p>
          </div>

          <!-- GENERAL -->
          <div v-if="section === 'general'" class="flex flex-col gap-5">
            <section class="flex flex-col gap-1.5">
              <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                {{ t.options.groups.appearance }}
              </span>

              <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                <div class="px-4 py-3.5 flex flex-wrap items-center justify-between gap-4">
                  <div class="min-w-0 flex-1">
                    <div class="text-xs font-medium text-zinc-100">{{ t.options.general.languageLabel }}</div>
                    <p class="text-micro text-zinc-400 mt-0.5">{{ t.options.general.languageHint }}</p>
                  </div>
                  <SakenSelect
                    v-model="draft.language"
                    :options="languageOptions"
                    size="sm"
                    surface="surface"
                    :aria-label="t.options.general.languageLabel"
                    class="w-60 shrink-0"
                  />
                </div>

                <div class="px-4 py-3.5 flex flex-wrap items-center justify-between gap-4">
                  <div class="min-w-0 flex-1">
                    <div class="text-xs font-medium text-zinc-100">{{ t.options.general.themeLabel }}</div>
                    <p class="text-micro text-zinc-400 mt-0.5">{{ t.options.general.themeHint }}</p>
                  </div>
                  <SakenSelect
                    v-model="draft.theme"
                    :options="themeOptions"
                    size="sm"
                    surface="surface"
                    :aria-label="t.options.general.themeLabel"
                    class="w-60 shrink-0"
                  />
                </div>
              </div>
            </section>

            <section class="flex flex-col gap-1.5">
              <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                {{ t.options.groups.appsLayout }}
              </span>

              <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                <div class="px-4 py-3.5 flex flex-wrap items-center justify-between gap-4">
                  <div class="min-w-0 flex-1">
                    <div class="text-xs font-medium text-zinc-100">{{ t.options.view.defaultViewMode }}</div>
                    <p class="text-micro text-zinc-400 mt-0.5">{{ t.options.viewDesc.defaultViewMode }}</p>
                  </div>

                  <div class="inline-flex items-center h-9 p-0.5 rounded-lg border border-border bg-surface shrink-0">
                    <button
                      v-for="mode in ([
                        { id: 'details', label: t.uninstaller.view.details, icon: Table2 },
                        { id: 'list', label: t.uninstaller.view.list, icon: List },
                        { id: 'icons', label: t.uninstaller.view.icons, icon: LayoutGrid },
                      ] as const)"
                      :key="mode.id"
                      type="button"
                      @click="draft.defaultViewMode = mode.id"
                      class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-xs transition-colors"
                      :class="
                        draft.defaultViewMode === mode.id
                          ? 'bg-zinc-100 text-zinc-950 font-medium'
                          : 'text-zinc-400 hover:text-zinc-200'
                      "
                    >
                      <component :is="mode.icon" class="w-3.5 h-3.5 shrink-0" />
                      <span>{{ mode.label }}</span>
                    </button>
                  </div>
                </div>

                <SettingToggleRow
                  v-model="draft.showSmallIcons"
                  :title="t.options.view.showSmallIcons"
                  :description="t.options.viewDesc.showSmallIcons"
                />

                <SettingToggleRow
                  v-model="draft.showButtonLabels"
                  :title="t.options.view.showButtonLabels"
                  :description="t.options.viewDesc.showButtonLabels"
                />

                <SettingToggleRow
                  v-model="draft.alwaysRunAsAdmin"
                  :title="t.options.general.alwaysAdminLabel"
                  :description="t.options.general.alwaysAdminHint"
                />
              </div>
            </section>

            <div class="flex flex-col gap-1.5">
              <div class="rounded-lg border border-border bg-canvas px-4 py-3.5 flex flex-wrap items-center justify-between gap-3">
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-medium text-zinc-100">{{ t.options.general.profile.title }}</div>
                  <p class="text-micro text-zinc-400 mt-0.5">{{ t.options.general.profile.hint }}</p>
                  <p v-if="profileNotice" class="text-micro font-mono text-accent-text mt-1">{{ profileNotice }}</p>
                </div>
                <div class="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    :disabled="saving || Boolean(profileBusy)"
                    @click="handleExportProfile"
                    class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
                  >
                    <Loader2 v-if="profileBusy === 'export'" class="w-3.5 h-3.5 animate-spin" />
                    <Download v-else class="w-3.5 h-3.5 text-accent-text" />
                    <span>{{ profileBusy === 'export' ? t.options.general.profile.exporting : t.options.general.profile.exportBtn }}</span>
                  </button>
                  <button
                    type="button"
                    :disabled="saving || Boolean(profileBusy)"
                    @click="handleImportProfile"
                    class="inline-flex items-center gap-1.5 px-3 h-8 rounded-md border border-border bg-surface text-xs font-medium text-zinc-200 hover:bg-surfaceHover disabled:opacity-40"
                  >
                    <Loader2 v-if="profileBusy === 'import'" class="w-3.5 h-3.5 animate-spin" />
                    <Upload v-else class="w-3.5 h-3.5 text-accent-text" />
                    <span>{{ profileBusy === 'import' ? t.options.general.profile.importing : t.options.general.profile.importBtn }}</span>
                  </button>
                </div>
              </div>

              <p class="px-0.5 text-micro text-zinc-500">
                {{ t.options.general.portableNote }}
              </p>
            </div>
          </div>

          <!-- UNINSTALLER -->
          <div v-if="section === 'uninstaller'" class="flex flex-col gap-4">
            <FilterPillBar
              :model-value="uninstallerSubTab"
              :options="[
                { id: 'general', label: t.options.subTabs.general },
                { id: 'automation', label: t.options.subTabs.automation, count: uninstallerAutomationCount },
                { id: 'exclude', label: t.options.subTabs.exclude, count: uninstallerExcludeCount },
              ]"
              :aria-label="t.options.sections.uninstaller"
              class="self-start"
              @update:model-value="setUninstallerSubTab"
            />

            <div v-if="uninstallerSubTab === 'general'" class="flex flex-col gap-5">
              <!-- Group 1: Applications List -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.appsList }}
                </span>

                <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                  <SettingToggleRow
                    v-model="draft.showSystemComponents"
                    :title="t.options.uninstaller.showSystemComponents"
                    :description="t.options.uninstallerDesc.showSystemComponents"
                  />

                  <div class="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                    <div class="min-w-0 flex-1">
                      <div class="text-xs font-medium text-zinc-100">{{ t.options.uninstaller.heavyThresholdLabel }}</div>
                      <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.uninstallerDesc.heavyThreshold }}</p>
                    </div>
                    <SakenSelect
                      v-model="draft.heavyThresholdMB"
                      :options="heavyThresholdOptions"
                      size="sm"
                      surface="surface"
                      :icon="HardDrive"
                      mono
                      :aria-label="t.options.uninstaller.heavyThresholdLabel"
                      class="w-44 shrink-0"
                    />
                  </div>

                  <div class="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                    <div class="min-w-0 flex-1">
                      <div class="text-xs font-medium text-zinc-100">{{ t.options.uninstaller.windowsAppsHeavyThresholdLabel }}</div>
                      <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.uninstallerDesc.windowsAppsHeavyThreshold }}</p>
                    </div>
                    <SakenSelect
                      v-model="draft.windowsAppsHeavyThresholdMB"
                      :options="windowsAppsHeavyOptions"
                      size="sm"
                      surface="surface"
                      :icon="HardDrive"
                      mono
                      :aria-label="t.options.uninstaller.windowsAppsHeavyThresholdLabel"
                      class="w-44 shrink-0"
                    />
                  </div>
                </div>
              </section>

              <!-- Group 2: Uninstall & Pre-Scan Safety -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.uninstallSafety }}
                </span>

                <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                  <SettingToggleRow
                    v-model="draft.askBackupOnUninstall"
                    :title="t.options.uninstaller.askBackupOnUninstall"
                    :description="t.options.uninstallerDesc.askBackupOnUninstall"
                  />

                  <SettingToggleRow
                    v-model="draft.createRegistryBackup"
                    :title="t.options.uninstaller.createRegistryBackup"
                    :description="t.options.uninstallerDesc.createRegistryBackup"
                  />

                  <SettingToggleRow
                    v-model="draft.createRestorePoint"
                    :title="t.options.uninstaller.createRestorePoint"
                    :description="t.options.uninstallerDesc.createRestorePoint"
                  />

                  <SettingToggleRow
                    v-model="draft.stopRunningProcesses"
                    :title="t.options.uninstaller.stopRunningProcesses"
                    :description="t.options.uninstallerDesc.stopRunningProcesses"
                  />
                </div>
              </section>

              <!-- Group 3: Leftover Removal -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.leftoverReview }}
                </span>

                <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                  <SettingToggleRow
                    v-model="draft.deleteLeftoversToBin"
                    :title="t.options.uninstaller.deleteLeftoversToBin"
                    :description="t.options.uninstallerDesc.deleteLeftoversToBin"
                  />

                  <SettingToggleRow
                    v-model="draft.checkAllLeftovers"
                    :title="t.options.uninstaller.checkAllLeftovers"
                    :description="t.options.uninstallerDesc.checkAllLeftovers"
                  />

                  <SettingToggleRow
                    v-model="draft.scanAllUserAccounts"
                    :title="t.options.uninstaller.scanAllUserAccounts"
                    :description="t.options.uninstallerDesc.scanAllUserAccounts"
                    :badge="!props.isElevated ? t.options.uninstaller.adminRecommendedBadge : undefined"
                    badge-tone="amber"
                  />
                </div>
              </section>
            </div>

            <div v-else-if="uninstallerSubTab === 'automation'" class="flex flex-col gap-5">
              <!-- Batch Engine & Hang Guard -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.batchEngine }}
                </span>

                <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                  <div class="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                    <div class="min-w-0 flex-1">
                      <div class="text-xs font-medium text-zinc-100">{{ t.options.uninstaller.batchConcurrency }}</div>
                      <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.uninstallerDesc.batchConcurrency }}</p>
                    </div>
                    <SakenSelect
                      v-model="draft.batchMaxConcurrency"
                      :options="batchConcurrencyOptions"
                      size="sm"
                      surface="surface"
                      mono
                      :aria-label="t.options.uninstaller.batchConcurrency"
                      class="w-44 shrink-0"
                    />
                  </div>

                  <div class="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                    <div class="min-w-0 flex-1">
                      <div class="text-xs font-medium text-zinc-100">{{ t.options.uninstaller.hangTimeout }}</div>
                      <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.uninstallerDesc.hangTimeout }}</p>
                    </div>
                    <SakenSelect
                      v-model="draft.uninstallTimeoutSec"
                      :options="hangTimeoutOptions"
                      size="sm"
                      surface="surface"
                      :icon="Clock"
                      mono
                      :aria-label="t.options.uninstaller.hangTimeout"
                      class="w-44 shrink-0"
                    />
                  </div>
                </div>
              </section>

              <!-- Custom Portable App Folders -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.portables }}
                </span>
                <PathListEditor
                  :title="t.options.uninstaller.portableFoldersTitle"
                  :description="t.options.uninstaller.portableFoldersHint"
                  :placeholder="t.options.uninstaller.portableFolderPlaceholder"
                  :items="draft.portableFolders"
                  :empty-text="t.options.emptyList"
                  :add-label="t.options.actions.add"
                  :browse-label="t.options.actions.browse"
                  :remove-label="t.options.actions.remove"
                  can-browse
                  @add="(val) => addUnique(draft.portableFolders, val)"
                  @remove="(idx) => removeAt(draft.portableFolders, idx)"
                  @browse="browseInto(draft.portableFolders)"
                />
              </section>

              <!-- Pre / Post Uninstall Hooks -->
              <section class="flex flex-col gap-1.5">
                <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                  {{ t.options.groups.hooks }}
                </span>
                <div class="rounded-lg border border-border bg-canvas p-4 flex flex-col gap-3">
                  <p class="text-micro text-zinc-400 leading-relaxed">{{ t.options.uninstallerDesc.hooks }}</p>

                  <div class="flex flex-col gap-1.5">
                    <FormFieldLabel for-id="sk-opt-prehook" :label="t.options.uninstaller.preHookLabel" />
                    <div class="flex gap-2">
                      <input
                        id="sk-opt-prehook"
                        v-model="draft.preUninstallHook"
                        type="text"
                        :placeholder="t.options.uninstaller.hookPlaceholder"
                        class="flex-1 h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
                      />
                      <button
                        type="button"
                        @click="browseHookFile('pre')"
                        class="inline-flex items-center gap-1 px-2.5 h-8 rounded border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover shrink-0"
                      >
                        <FolderOpen class="w-3.5 h-3.5" />
                        <span>{{ t.options.actions.browse }}</span>
                      </button>
                    </div>
                  </div>

                  <div class="flex flex-col gap-1.5">
                    <FormFieldLabel for-id="sk-opt-posthook" :label="t.options.uninstaller.postHookLabel" />
                    <div class="flex gap-2">
                      <input
                        id="sk-opt-posthook"
                        v-model="draft.postUninstallHook"
                        type="text"
                        :placeholder="t.options.uninstaller.hookPlaceholder"
                        class="flex-1 h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
                      />
                      <button
                        type="button"
                        @click="browseHookFile('post')"
                        class="inline-flex items-center gap-1 px-2.5 h-8 rounded border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover shrink-0"
                      >
                        <FolderOpen class="w-3.5 h-3.5" />
                        <span>{{ t.options.actions.browse }}</span>
                      </button>
                    </div>
                  </div>

                  <p class="font-mono text-micro text-zinc-500">{{ t.options.uninstaller.hooksEnvHint }}</p>
                </div>
              </section>
            </div>

            <div v-else class="flex flex-col gap-4">
              <PathListEditor
                v-for="cfg in uninstallerPathLists"
                :key="cfg.key"
                :title="cfg.title"
                :placeholder="cfg.placeholder"
                :items="cfg.items"
                :empty-text="t.options.emptyList"
                :add-label="t.options.actions.add"
                :browse-label="t.options.actions.browse"
                :remove-label="t.options.actions.remove"
                :can-browse="cfg.canBrowse"
                @add="(val) => addUnique(cfg.items, val)"
                @remove="(idx) => removeAt(cfg.items, idx)"
                @browse="browseInto(cfg.items)"
              />
            </div>
          </div>

          <!-- TARGET LOCK -->
          <div v-if="section === 'targetLock'" class="flex flex-col gap-5">
            <!-- Group 1: Reticle Behavior -->
            <section class="flex flex-col gap-1.5">
              <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                {{ t.options.groups.targetReticle }}
              </span>

              <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                <SettingToggleRow
                  v-model="draft.hunterMinimizeWindow"
                  :title="t.options.targetLock.minimizeWindow"
                  :description="t.options.targetLockDesc.minimizeWindow"
                />

                <SettingToggleRow
                  v-model="draft.hunterShowTooltip"
                  :title="t.options.targetLock.showTooltip"
                  :description="t.options.targetLockDesc.showTooltip"
                />
              </div>
            </section>

            <!-- Group 2: Capture Action & Scope -->
            <section class="flex flex-col gap-1.5">
              <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                {{ t.options.groups.targetCapture }}
              </span>

              <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                <SettingToggleRow
                  v-model="draft.hunterAllowPortableCleanup"
                  :title="t.options.targetLock.allowPortableCleanup"
                  :description="t.options.targetLockDesc.allowPortableCleanup"
                />

                <div class="px-4 py-3.5 flex flex-wrap items-center justify-between gap-4">
                  <div class="min-w-0 flex-1">
                    <div class="text-xs font-medium text-zinc-100">{{ t.options.targetLock.clickActionLabel }}</div>
                    <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.targetLockDesc.clickAction }}</p>
                  </div>
                  <SakenSelect
                    v-model="draft.hunterClickAction"
                    :options="targetClickActionOptions"
                    size="sm"
                    surface="surface"
                    :aria-label="t.options.targetLock.clickActionLabel"
                    class="w-64 max-w-full shrink-0"
                  />
                </div>
              </div>
            </section>

            <div class="flex flex-wrap items-center justify-between gap-3 px-1 pt-1 text-xs text-zinc-400">
              <span class="min-w-0 flex-1 leading-relaxed">{{ t.options.targetLock.safetyInheritedNote }}</span>
              <button
                type="button"
                @click="section = 'uninstaller'"
                class="inline-flex items-center gap-1 text-xs font-medium text-accent-text hover:underline shrink-0"
              >
                <span>{{ t.options.sections.uninstaller }}</span>
                <ArrowRight class="w-3 h-3" />
              </button>
            </div>
          </div>

          <!-- QUICK CLEAN -->
          <div v-if="section === 'quickClean'" class="flex flex-col gap-4">
            <div
              role="tablist"
              class="inline-flex items-center h-9 p-0.5 rounded-lg border border-border bg-canvas self-start shrink-0"
            >
              <button
                v-for="sub in ([
                  { id: 'general', label: t.options.subTabs.general },
                  { id: 'exclude', label: t.options.subTabs.exclude, count: junkExcludeCount },
                  { id: 'include', label: t.options.subTabs.include, count: junkIncludeCount },
                ] as Array<{ id: SubTab; label: string; count?: number }>)"
                :key="sub.id"
                type="button"
                role="tab"
                :aria-selected="junkSubTab === sub.id"
                @click="junkSubTab = sub.id"
                class="inline-flex items-center gap-1.5 h-7 px-3 rounded-md text-xs transition-colors"
                :class="
                  junkSubTab === sub.id
                    ? 'bg-zinc-100 text-zinc-950 font-medium'
                    : 'text-zinc-400 hover:text-zinc-200'
                "
              >
                <span>{{ sub.label }}</span>
                <span
                  v-if="sub.count !== undefined"
                  class="font-mono text-micro tabular-nums"
                  :class="junkSubTab === sub.id ? 'text-zinc-900 opacity-75' : 'text-zinc-500'"
                >
                  {{ sub.count }}
                </span>
              </button>
            </div>

            <section v-if="junkSubTab === 'general'" class="flex flex-col gap-1.5">
              <span class="px-0.5 text-micro font-mono uppercase tracking-wider text-zinc-500">
                {{ t.options.groups.cleanRules }}
              </span>

              <div class="rounded-lg border border-border bg-canvas divide-y divide-border overflow-hidden">
                <div class="px-4 py-3 text-xs text-zinc-200 flex flex-wrap items-center justify-between gap-3">
                  <div class="min-w-0 flex-1">
                    <div class="font-medium text-zinc-100">{{ t.options.quickClean.ignoreRecent24h }}</div>
                    <p class="text-micro text-zinc-400 leading-relaxed mt-0.5">{{ t.options.quickCleanDesc.ignoreRecent24h }}</p>
                  </div>
                  <SakenSelect
                    v-model="draft.junkIgnoreRecentHours"
                    :options="ignoreRecentOptions"
                    size="sm"
                    surface="surface"
                    :icon="Clock"
                    mono
                    :aria-label="t.options.quickClean.ignoreRecent24h"
                    @change="draft.junkIgnoreRecent24h = draft.junkIgnoreRecentHours > 0"
                    class="w-44 shrink-0"
                  />
                </div>

                <SettingToggleRow
                  v-model="draft.junkDeleteToBin"
                  :title="t.options.quickClean.deleteToBin"
                  :description="t.options.quickCleanDesc.deleteToBin"
                />
              </div>
            </section>

            <PathListEditor
              v-else
              :title="activeJunkPathList.title"
              :placeholder="activeJunkPathList.placeholder"
              :items="activeJunkPathList.items"
              :empty-text="t.options.emptyList"
              :add-label="t.options.actions.add"
              :browse-label="t.options.actions.browse"
              :remove-label="t.options.actions.remove"
              can-browse
              @add="(val) => addUnique(activeJunkPathList.items, val)"
              @remove="(idx) => removeAt(activeJunkPathList.items, idx)"
              @browse="browseInto(activeJunkPathList.items)"
            />
          </div>
        </div>
      </div>

      <div
        v-if="errorMsg"
        role="alert"
        class="px-5 py-2 border-t border-border bg-danger/10 text-xs font-mono text-danger-text flex items-center justify-between gap-3 shrink-0"
      >
        <span class="truncate">{{ errorMsg }}</span>
        <button
          type="button"
          :aria-label="t.app.windowControls.dismiss"
          @click="errorMsg = ''"
          class="p-1 rounded hover:bg-danger/20 shrink-0 transition-colors"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <!-- Footer -->
      <div class="px-5 py-3 border-t border-border bg-surface flex flex-wrap items-center justify-between gap-2 shrink-0">
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            :disabled="saving"
            @click="confirmResetOpen = true"
            class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100 disabled:opacity-40 transition-colors"
          >
            <RotateCcw class="w-3.5 h-3.5" />
            <span>{{ t.options.actions.resetDefaults }}</span>
          </button>

          <span
            v-if="isDirty"
            class="inline-flex items-center gap-1.5 px-2.5 h-7 rounded-full border border-amber-500/35 bg-amber-500/10 text-micro font-medium text-amber-300"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-amber-400 shrink-0" />
            <span>{{ t.options.unsaved.badge }}</span>
          </span>
        </div>

        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="saving"
            @click="requestClose"
            class="px-3 h-9 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover"
          >
            {{ t.options.actions.cancel }}
          </button>
          <button
            type="button"
            :disabled="saving"
            :title="t.options.unsaved.saveShortcutHint"
            @click="handleSave"
            class="inline-flex items-center gap-1.5 px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors disabled:opacity-40"
          >
            <Loader2 v-if="saving" class="w-3.5 h-3.5 animate-spin" />
            <span>{{ t.options.actions.save }}</span>
          </button>
        </div>
      </div>
  </BaseModal>

  <ConfirmModal
    :open="confirmResetOpen"
    :title="t.options.resetConfirm.title"
    :body="t.options.resetConfirm.body"
    :confirm-label="t.options.resetConfirm.confirm"
    :cancel-label="t.options.resetConfirm.cancel"
    :busy="saving"
    tone="warning"
    @cancel="confirmResetOpen = false"
    @confirm="handleReset"
  />

  <ConfirmModal
    :open="confirmDiscardOpen"
    :title="t.options.unsaved.title"
    :body="t.options.unsaved.body"
    :confirm-label="t.options.unsaved.discardBtn"
    :cancel-label="t.options.unsaved.keepEditingBtn"
    tone="warning"
    icon="alert"
    @cancel="confirmDiscardOpen = false"
    @confirm="confirmDiscard"
  />
</template>
