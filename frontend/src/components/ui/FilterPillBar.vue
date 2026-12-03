<script lang="ts" setup>
export interface FilterPillOption {
  id: string
  label: string
  count?: number | null
}

defineProps<{
  modelValue: string
  options: readonly FilterPillOption[]
  ariaLabel?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [id: string]
}>()
</script>

<template>
  <div
    role="tablist"
    :aria-label="ariaLabel"
    class="inline-flex flex-wrap items-center min-h-9 p-0.5 rounded-lg border border-border bg-surface self-start"
  >
    <button
      v-for="pill in options"
      :key="pill.id"
      type="button"
      role="tab"
      :aria-selected="modelValue === pill.id"
      @click="emit('update:modelValue', pill.id)"
      class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-xs transition-colors whitespace-nowrap"
      :class="
        modelValue === pill.id
          ? 'bg-zinc-100 text-zinc-950 font-semibold'
          : 'text-zinc-400 hover:text-zinc-200'
      "
    >
      <span>{{ pill.label }}</span>
      <span
        v-if="pill.count !== undefined && pill.count !== null"
        class="font-mono text-micro tabular-nums"
        :class="modelValue === pill.id ? 'text-zinc-900 opacity-75' : 'text-zinc-500'"
      >
        {{ pill.count }}
      </span>
    </button>
  </div>
</template>
