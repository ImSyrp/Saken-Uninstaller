<script lang="ts" setup>
import { ref } from 'vue'
import { FolderOpen, Plus, X } from 'lucide-vue-next'

defineProps<{
  title: string
  description?: string
  placeholder: string
  items: string[]
  emptyText: string
  addLabel: string
  browseLabel: string
  removeLabel: string
  canBrowse?: boolean
}>()

const emit = defineEmits<{
  add: [value: string]
  remove: [index: number]
  browse: []
}>()

const draftInput = ref('')

function submit() {
  const trimmed = draftInput.value.trim()
  if (!trimmed) return
  emit('add', trimmed)
  draftInput.value = ''
}
</script>

<template>
  <div class="rounded-lg border border-border bg-canvas p-4 flex flex-col gap-2.5">
    <div>
      <div class="text-xs font-medium text-zinc-200">{{ title }}</div>
      <p v-if="description" class="text-micro text-zinc-400 leading-relaxed mt-0.5">
        {{ description }}
      </p>
    </div>

    <div class="flex gap-2">
      <input
        v-model="draftInput"
        type="text"
        :placeholder="placeholder"
        @keydown.enter.prevent="submit"
        class="flex-1 h-8 px-2.5 rounded border border-border bg-surface font-mono text-xs text-zinc-100 placeholder-zinc-500 focus:outline-none focus:border-zinc-500"
      />
      <button
        v-if="canBrowse"
        type="button"
        @click="emit('browse')"
        class="inline-flex items-center gap-1 px-2.5 h-8 rounded border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover shrink-0"
      >
        <FolderOpen class="w-3.5 h-3.5" />
        <span>{{ browseLabel }}</span>
      </button>
      <button
        type="button"
        :disabled="!draftInput.trim()"
        @click="submit"
        class="inline-flex items-center gap-1 px-2.5 h-8 rounded border border-border bg-surface text-xs text-zinc-200 hover:bg-surfaceHover disabled:opacity-40 shrink-0"
      >
        <Plus class="w-3.5 h-3.5" />
        <span>{{ addLabel }}</span>
      </button>
    </div>

    <div v-if="items.length === 0" class="text-micro font-mono text-zinc-500 py-1">
      {{ emptyText }}
    </div>
    <div v-else class="sk-table-scroll max-h-40 overflow-y-auto flex flex-col gap-1">
      <div
        v-for="(entry, idx) in items"
        :key="`${entry}-${idx}`"
        class="flex items-center justify-between gap-2 px-2.5 py-1 rounded bg-surface border border-border font-mono text-micro text-zinc-300"
      >
        <span class="truncate">{{ entry }}</span>
        <button
          type="button"
          :title="removeLabel"
          :aria-label="removeLabel"
          @click="emit('remove', idx)"
          class="p-1 rounded text-zinc-500 hover:text-danger-text hover:bg-danger/10 transition-colors shrink-0"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  </div>
</template>
