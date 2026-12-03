<script lang="ts" setup>
import SakenSwitch from './SakenSwitch.vue'

withDefaults(
  defineProps<{
    modelValue: boolean
    title: string
    description?: string
    badge?: string
    badgeTone?: 'neutral' | 'amber' | 'accent'
    disabled?: boolean
  }>(),
  {
    description: '',
    badge: '',
    badgeTone: 'neutral',
    disabled: false,
  }
)

defineEmits<{
  'update:modelValue': [value: boolean]
}>()

function badgeClass(tone: 'neutral' | 'amber' | 'accent'): string {
  switch (tone) {
    case 'amber':
      return 'border-warning/30 bg-warning/10 text-warning-text'
    case 'accent':
      return 'border-accent/30 bg-accent/10 text-accent-text'
    default:
      return 'border-border bg-surface text-zinc-400'
  }
}
</script>

<template>
  <button
    type="button"
    role="switch"
    :aria-checked="modelValue"
    :disabled="disabled"
    @click="$emit('update:modelValue', !modelValue)"
    class="w-full text-left group flex items-center justify-between gap-4 px-4 py-3 text-xs text-zinc-200 cursor-pointer hover:bg-surfaceHover/60 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
  >
    <div class="min-w-0 flex-1">
      <div class="flex flex-wrap items-center gap-2">
        <span class="font-medium text-zinc-100">{{ title }}</span>
        <span
          v-if="badge"
          class="font-mono text-badge px-1.5 py-0.2 rounded-full border shrink-0"
          :class="badgeClass(badgeTone)"
        >
          {{ badge }}
        </span>
      </div>
      <p v-if="description" class="text-micro text-zinc-400 leading-relaxed mt-0.5">
        {{ description }}
      </p>
    </div>
    <SakenSwitch :interactive="false" :checked="modelValue" />
  </button>
</template>
