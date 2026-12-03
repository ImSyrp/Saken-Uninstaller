<script lang="ts" setup>
withDefaults(
  defineProps<{
    label: string
    hint?: string
    forId?: string
  }>(),
  {
    hint: '',
    forId: undefined,
  }
)
</script>

<template>
  <div class="px-0.5 flex items-baseline justify-between gap-2">
    <label
      :for="forId"
      class="text-micro font-mono uppercase tracking-wider text-zinc-500 select-none"
    >
      {{ label }}
    </label>
    <span v-if="hint" class="text-badge font-mono text-zinc-500 tabular-nums shrink-0">
      {{ hint }}
    </span>
  </div>
</template>
