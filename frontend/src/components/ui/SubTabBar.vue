<script lang="ts" setup>
import type { Component } from 'vue'

export interface SubTabOption {
  id: string
  label: string
  count?: number | null
  icon?: Component
}

defineProps<{
  modelValue: string
  tabs: readonly SubTabOption[]
  ariaLabel?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [id: string]
  prefetch: [id: string]
}>()
</script>

<template>
  <div
    role="tablist"
    :aria-label="ariaLabel"
    class="shrink-0 inline-flex flex-wrap items-center min-h-9 p-0.5 rounded-lg border border-border bg-surface self-start"
  >
    <button
      v-for="tab in tabs"
      :key="tab.id"
      type="button"
      role="tab"
      :aria-selected="modelValue === tab.id"
      @mouseenter="emit('prefetch', tab.id)"
      @focus="emit('prefetch', tab.id)"
      @click="emit('update:modelValue', tab.id)"
      class="inline-flex items-center gap-1.5 h-7 px-3 rounded-md text-xs transition-colors whitespace-nowrap"
      :class="
        modelValue === tab.id
          ? 'bg-zinc-100 text-zinc-950 font-semibold'
          : 'text-zinc-400 hover:text-zinc-200'
      "
    >
      <component :is="tab.icon" v-if="tab.icon" class="w-3.5 h-3.5 shrink-0" />
      <span>{{ tab.label }}</span>
      <span
        v-if="tab.count !== undefined && tab.count !== null"
        class="font-mono text-micro tabular-nums"
        :class="modelValue === tab.id ? 'text-zinc-900 opacity-75' : 'text-zinc-500'"
      >
        {{ tab.count }}
      </span>
    </button>
  </div>
</template>
