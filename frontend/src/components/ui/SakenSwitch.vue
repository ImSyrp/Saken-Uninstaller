<script lang="ts" setup>
withDefaults(
  defineProps<{
    checked: boolean
    disabled?: boolean
    interactive?: boolean
    ariaLabel?: string
  }>(),
  {
    disabled: false,
    interactive: true,
  }
)

const emit = defineEmits<{
  toggle: []
}>()
</script>

<template>
  <button
    v-if="interactive"
    type="button"
    role="switch"
    :aria-checked="checked"
    :aria-label="ariaLabel"
    :disabled="disabled"
    @click.stop="emit('toggle')"
    class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors duration-150 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed group/sw focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/50"
    :class="
      checked
        ? 'border-accent-solid bg-accent-solid'
        : 'border-borderStrong bg-surface group-hover/sw:border-accent/60 group-hover:border-accent/60'
    "
  >
    <span
      class="pointer-events-none inline-block h-3.5 w-3.5 rounded-full shadow-sm transition-transform duration-150"
      :class="checked ? 'translate-x-4 bg-accent-fg' : 'translate-x-0.5 bg-zinc-400'"
    />
  </button>

  <span
    v-else
    aria-hidden="true"
    class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors duration-150"
    :class="
      checked
        ? 'border-accent-solid bg-accent-solid'
        : 'border-borderStrong bg-surface group-hover:border-accent/60'
    "
  >
    <span
      class="pointer-events-none inline-block h-3.5 w-3.5 rounded-full shadow-sm transition-transform duration-150"
      :class="checked ? 'translate-x-4 bg-accent-fg' : 'translate-x-0.5 bg-zinc-400'"
    />
  </span>
</template>
