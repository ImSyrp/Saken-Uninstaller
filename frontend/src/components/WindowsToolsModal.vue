<script lang="ts" setup>
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  CheckCircle2,
  FolderOpen,
  Plus,
  Search,
  Wrench,
  X,
} from 'lucide-vue-next'
import {
  BrowseTargetFile,
  DeleteCustomWindowsTool,
  GetWindowsTools,
  LaunchWindowsTool,
  SaveCustomWindowsTool,
} from '../../wailsjs/go/main/App'
import { system } from '../../wailsjs/go/models'
import { getMessages, type Locale } from '../i18n'
import { localizeWindowsTool } from '../i18n/catalog'
import BaseModal from './ui/BaseModal.vue'
import ConfirmModal from './ui/ConfirmModal.vue'
import FormFieldLabel from './ui/FormFieldLabel.vue'
import ModalHeader from './ui/ModalHeader.vue'
import SubTabBar, { type SubTabOption } from './ui/SubTabBar.vue'
import ToolTileCard from './ui/ToolTileCard.vue'

const CATEGORY_ORDER = ['Diagnostics', 'System', 'Storage & Recovery', 'Custom'] as const

const props = defineProps<{
  open: boolean
  locale: Locale
}>()

const emit = defineEmits<{
  close: []
}>()

const t = computed(() => getMessages(props.locale))
const tools = ref<system.WindowsTool[]>([])
const activeCategory = ref<string>('all')
const searchQuery = ref('')
const statusMsg = ref('')
const errorMsg = ref('')
const busy = ref(false)

const formOpen = ref(false)
const editingId = ref('')
const formName = ref('')
const formCommand = ref('')
const formArgs = ref('')
const formDescription = ref('')
const confirmDeleteTarget = ref<system.WindowsTool | null>(null)

const categoryCounts = computed(() => {
  const counts: Record<string, number> = {}
  for (const tool of tools.value) {
    const key = tool.category || 'System'
    counts[key] = (counts[key] || 0) + 1
  }
  return counts
})

const categoryTabs = computed<SubTabOption[]>(() => {
  const catMap = t.value.catalog.windowsToolCategories as Record<string, string>
  const tabs: SubTabOption[] = [
    { id: 'all', label: t.value.windowsTools.allCategory, count: tools.value.length },
  ]
  for (const cat of CATEGORY_ORDER) {
    const count = categoryCounts.value[cat] || 0
    if (count > 0 || cat === 'Custom') {
      tabs.push({ id: cat, label: catMap[cat] || cat, count })
    }
  }
  return tabs
})

const groupedTools = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const filtered = tools.value.filter((tool) => {
    const rawCat = tool.category || 'System'
    if (activeCategory.value !== 'all' && rawCat !== activeCategory.value) return false
    if (!q) return true
    const localized = localizeWindowsTool(t.value, tool)
    return `${localized.name} ${localized.description} ${localized.category} ${tool.command || ''} ${tool.args || ''}`
      .toLowerCase()
      .includes(q)
  })

  const map = new Map<string, { rawCategory: string; label: string; items: system.WindowsTool[] }>()
  for (const tool of filtered) {
    const rawCat = tool.category || 'System'
    const label = localizeWindowsTool(t.value, tool).category
    const existing = map.get(rawCat)
    if (existing) {
      existing.items.push(tool)
    } else {
      map.set(rawCat, { rawCategory: rawCat, label, items: [tool] })
    }
  }
  return Array.from(map.values())
})

async function loadTools() {
  try {
    tools.value = (await GetWindowsTools()) || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      formOpen.value = false
      confirmDeleteTarget.value = null
      return
    }
    statusMsg.value = ''
    errorMsg.value = ''
    searchQuery.value = ''
    void loadTools()
  },
  { immediate: true }
)

function resetForm() {
  editingId.value = ''
  formName.value = ''
  formCommand.value = ''
  formArgs.value = ''
  formDescription.value = ''
}

function openAddForm() {
  errorMsg.value = ''
  statusMsg.value = ''
  resetForm()
  formOpen.value = true
}

function openEditForm(tool: system.WindowsTool) {
  errorMsg.value = ''
  statusMsg.value = ''
  editingId.value = tool.id
  formName.value = tool.name
  formCommand.value = tool.command || ''
  formArgs.value = tool.args || ''
  formDescription.value = tool.description === tool.command ? '' : tool.description || ''
  formOpen.value = true
}

function closeForm() {
  formOpen.value = false
  resetForm()
}

async function browseTarget() {
  try {
    const picked = await BrowseTargetFile()
    if (picked) {
      formCommand.value = picked
      if (!formName.value.trim()) {
        const base = picked.split(/[\\/]/).pop() || ''
        formName.value = base.replace(/\.(exe|msc|cpl|lnk)$/i, '')
      }
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

async function handleSaveTool() {
  if (busy.value) return
  busy.value = true
  errorMsg.value = ''
  statusMsg.value = ''
  try {
    const payload = system.CustomWindowsTool.createFrom({
      id: editingId.value,
      name: formName.value.trim(),
      command: formCommand.value.trim(),
      args: formArgs.value.trim(),
      description: formDescription.value.trim(),
    })
    const saved = await SaveCustomWindowsTool(payload)
    await loadTools()
    closeForm()
    activeCategory.value = 'Custom'
    statusMsg.value = `${t.value.windowsTools.savedMsg}: ${saved.name}`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function confirmDeleteTool() {
  const target = confirmDeleteTarget.value
  confirmDeleteTarget.value = null
  if (!target || busy.value) return
  busy.value = true
  errorMsg.value = ''
  statusMsg.value = ''
  try {
    await DeleteCustomWindowsTool(target.id)
    if (editingId.value === target.id) closeForm()
    await loadTools()
    statusMsg.value = `${t.value.windowsTools.deletedMsg}: ${target.name}`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}

async function openTool(tool: system.WindowsTool) {
  errorMsg.value = ''
  statusMsg.value = ''
  try {
    await LaunchWindowsTool(tool.id)
    statusMsg.value = `${t.value.windowsTools.launched}: ${localizeWindowsTool(t.value, tool).name}`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err)
  }
}

function toolDisplayCopy(tool: system.WindowsTool) {
  return localizeWindowsTool(t.value, tool)
}

function customCommandHint(tool: system.WindowsTool): string {
  if (!tool.isCustom || !tool.command) return ''
  return tool.args ? `${tool.command} ${tool.args}` : tool.command
}
</script>

<template>
  <BaseModal
    :open="open"
    max-width="4xl"
    :fixed-height="true"
    :padded="false"
    :close-on-escape="!busy"
    @close="emit('close')"
  >
    <ModalHeader
      :title="t.windowsTools.title"
      :subtitle="t.windowsTools.subtitle"
      :close-label="t.app.windowControls.close"
      :close-disabled="busy"
      @close="emit('close')"
    >
      <template #icon>
        <Wrench class="w-4 h-4 text-accent-text" />
      </template>
      <template #bottom>
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <SubTabBar v-model="activeCategory" :tabs="categoryTabs" />

          <div class="flex items-center gap-2 flex-1 sm:flex-initial justify-end">
            <div class="relative flex-1 sm:w-52">
              <Search class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                v-model="searchQuery"
                type="text"
                :placeholder="t.windowsTools.searchPlaceholder"
                class="w-full h-8 pl-8 pr-2.5 rounded-md border border-border bg-canvas text-xs text-zinc-100 placeholder:text-zinc-500"
              />
            </div>

            <button
              type="button"
              :disabled="busy"
              @click="formOpen ? closeForm() : openAddForm()"
              class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border text-xs font-medium transition-colors shrink-0 disabled:opacity-40"
              :class="
                formOpen
                  ? 'border-border bg-canvas text-zinc-200 hover:bg-surfaceHover'
                  : 'border-accent/40 bg-accent/10 text-accent-text hover:bg-accent/20'
              "
            >
              <X v-if="formOpen" class="w-3.5 h-3.5" />
              <Plus v-else class="w-3.5 h-3.5" />
              <span>{{ formOpen ? t.windowsTools.form.cancelBtn : t.windowsTools.addBtn }}</span>
            </button>
          </div>
        </div>
      </template>
    </ModalHeader>

    <div
      v-if="statusMsg"
      class="px-5 py-2 border-b border-border bg-accent/10 text-accent-text text-xs font-mono flex items-center gap-2 shrink-0"
    >
      <CheckCircle2 class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ statusMsg }}</span>
    </div>

    <div
      v-if="errorMsg"
      class="px-5 py-2 border-b border-border bg-danger/10 text-danger-text text-xs font-mono flex items-center gap-2 shrink-0"
    >
      <AlertTriangle class="w-3.5 h-3.5 shrink-0" />
      <span class="truncate">{{ errorMsg }}</span>
    </div>

    <div class="sk-table-scroll flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-5">
      <!-- Add / Edit Custom Tool Drawer -->
      <form
        v-if="formOpen"
        @submit.prevent="handleSaveTool"
        class="rounded-lg border border-accent/35 bg-canvas p-4 flex flex-col gap-3 shrink-0"
      >
        <div class="flex items-center justify-between gap-2">
          <h3 class="text-xs font-semibold text-zinc-100">
            {{ editingId ? t.windowsTools.form.editTitle : t.windowsTools.form.addTitle }}
          </h3>
          <span class="font-mono text-badge text-zinc-500">{{ t.windowsTools.form.uriHint }}</span>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="flex flex-col gap-1.5">
            <FormFieldLabel for-id="sk-tool-name" :label="t.windowsTools.form.nameLabel" />
            <input
              id="sk-tool-name"
              v-model="formName"
              type="text"
              maxlength="80"
              :placeholder="t.windowsTools.form.namePlaceholder"
              class="h-8 px-2.5 rounded border border-border bg-surface text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
            />
          </div>

          <div class="flex flex-col gap-1.5">
            <FormFieldLabel for-id="sk-tool-args" :label="t.windowsTools.form.argsLabel" />
            <input
              id="sk-tool-args"
              v-model="formArgs"
              type="text"
              maxlength="512"
              :placeholder="t.windowsTools.form.argsPlaceholder"
              class="h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
            />
          </div>
        </div>

        <div class="flex flex-col gap-1.5">
          <FormFieldLabel for-id="sk-tool-cmd" :label="t.windowsTools.form.commandLabel" />
          <div class="flex gap-2">
            <input
              id="sk-tool-cmd"
              v-model="formCommand"
              type="text"
              :placeholder="t.windowsTools.form.commandPlaceholder"
              class="flex-1 h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
            />
            <button
              type="button"
              @click="browseTarget"
              class="inline-flex items-center gap-1.5 px-3 h-8 rounded border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover shrink-0"
            >
              <FolderOpen class="w-3.5 h-3.5 text-accent-text" />
              <span>{{ t.windowsTools.form.browseBtn }}</span>
            </button>
          </div>
        </div>

        <div class="flex flex-wrap items-end justify-between gap-3">
          <div class="flex flex-col gap-1.5 flex-1 min-w-[200px]">
            <FormFieldLabel for-id="sk-tool-desc" :label="t.windowsTools.form.descLabel" />
            <input
              id="sk-tool-desc"
              v-model="formDescription"
              type="text"
              maxlength="200"
              :placeholder="t.windowsTools.form.descPlaceholder"
              class="h-8 px-2.5 rounded border border-border bg-surface text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-500"
            />
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <button
              type="button"
              :disabled="busy"
              @click="closeForm"
              class="px-3 h-8 rounded border border-border bg-surface text-xs text-zinc-300 hover:bg-surfaceHover"
            >
              {{ t.windowsTools.form.cancelBtn }}
            </button>
            <button
              type="submit"
              :disabled="busy || !formName.trim() || !formCommand.trim()"
              class="px-3.5 h-8 rounded bg-accent-solid text-accent-fg text-xs font-semibold hover:bg-accent-hover disabled:opacity-40 transition-colors"
            >
              {{ t.windowsTools.form.saveBtn }}
            </button>
          </div>
        </div>
      </form>

      <div
        v-if="groupedTools.length === 0"
        class="flex-1 min-h-[180px] rounded-lg border border-border bg-canvas flex flex-col items-center justify-center gap-2.5 px-6 text-center text-xs text-zinc-400"
      >
        <span>{{ activeCategory === 'Custom' && !searchQuery.trim() ? t.windowsTools.emptyCustom : t.windowsTools.emptySearch }}</span>
        <button
          v-if="activeCategory === 'Custom' && !searchQuery.trim() && !formOpen"
          type="button"
          @click="openAddForm"
          class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-accent/40 bg-accent/10 text-xs font-medium text-accent-text hover:bg-accent/20"
        >
          <Plus class="w-3.5 h-3.5" />
          <span>{{ t.windowsTools.addBtn }}</span>
        </button>
      </div>

      <section v-for="group in groupedTools" :key="group.rawCategory">
        <h3 class="text-micro font-mono uppercase tracking-wider text-zinc-500 mb-2.5">
          {{ group.label }}
        </h3>
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
          <ToolTileCard
            v-for="tool in group.items"
            :key="tool.id"
            :name="toolDisplayCopy(tool).name"
            :description="toolDisplayCopy(tool).description"
            :icon-data-uri="tool.iconDataUri"
            :command-hint="customCommandHint(tool)"
            :editable="Boolean(tool.isCustom)"
            :edit-label="t.windowsTools.editBtn"
            :delete-label="t.windowsTools.deleteBtn"
            @launch="openTool(tool)"
            @edit="openEditForm(tool)"
            @delete="confirmDeleteTarget = tool"
          />
        </div>
      </section>
    </div>

    <div class="px-5 py-3 border-t border-border bg-surface flex justify-end shrink-0">
      <button
        type="button"
        @click="emit('close')"
        class="px-4 h-9 rounded-md bg-accent-solid text-accent-fg text-ui font-semibold hover:bg-accent-hover transition-colors"
      >
        {{ t.windowsTools.close }}
      </button>
    </div>
  </BaseModal>

  <ConfirmModal
    :open="Boolean(confirmDeleteTarget)"
    :title="t.windowsTools.deleteConfirmTitle"
    :body="t.windowsTools.deleteConfirmBody.replace('{name}', confirmDeleteTarget?.name || '')"
    :cancel-label="t.windowsTools.cancelBtn"
    :confirm-label="t.windowsTools.deleteBtn"
    tone="danger"
    icon="alert"
    @cancel="confirmDeleteTarget = null"
    @confirm="confirmDeleteTool"
  />
</template>
