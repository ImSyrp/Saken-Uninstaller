<script lang="ts" setup>
import { ExternalLink, Pencil, Trash2, Wrench } from 'lucide-vue-next'
import { isInteractiveEventTarget } from '../../utils/dom'

defineProps<{
  name: string
  description: string
  iconDataUri?: string
  commandHint?: string
  editable?: boolean
  editLabel?: string
  deleteLabel?: string
}>()

const emit = defineEmits<{
  launch: []
  edit: []
  delete: []
}>()

function onKeyActivate(event: KeyboardEvent) {
  if (isInteractiveEventTarget(event.target, event.currentTarget)) return
  event.preventDefault()
  emit('launch')
}
</script>

<template>
  <div
    role="button"
    tabindex="0"
    @click="emit('launch')"
    @keydown.enter="onKeyActivate"
    @keydown.space="onKeyActivate"
    class="group text-left rounded-md border border-border bg-canvas hover:bg-surfaceHover hover:border-borderStrong p-3.5 transition-colors flex items-start gap-3 cursor-pointer"
  >
    <div class="w-8 h-8 rounded-md border border-border bg-surface flex items-center justify-center shrink-0 overflow-hidden mt-0.5">
      <img
        v-if="iconDataUri"
        :src="iconDataUri"
        :alt="name"
        class="w-full h-full object-contain p-1"
      />
      <Wrench v-else class="w-4 h-4 text-zinc-400" />
    </div>

    <div class="min-w-0 flex-1">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-semibold text-zinc-100 truncate">{{ name }}</span>
        <div class="flex items-center gap-1 shrink-0">
          <template v-if="editable">
            <button
              type="button"
              :title="editLabel"
              :aria-label="editLabel"
              @click.stop="emit('edit')"
              class="p-1 rounded text-zinc-500 hover:text-zinc-100 hover:bg-surface transition-colors"
            >
              <Pencil class="w-3 h-3" />
            </button>
            <button
              type="button"
              :title="deleteLabel"
              :aria-label="deleteLabel"
              @click.stop="emit('delete')"
              class="p-1 rounded text-zinc-500 hover:text-danger-text hover:bg-danger/10 transition-colors"
            >
              <Trash2 class="w-3 h-3" />
            </button>
          </template>
          <ExternalLink v-else class="w-3.5 h-3.5 text-zinc-500 group-hover:text-accent-text transition-colors" />
        </div>
      </div>

      <p class="text-micro text-zinc-400 mt-1 leading-relaxed line-clamp-2">{{ description }}</p>
      <div
        v-if="commandHint"
        class="mt-1.5 font-mono text-badge text-zinc-500 truncate select-text"
        :title="commandHint"
      >
        {{ commandHint }}
      </div>
    </div>
  </div>
</template>
