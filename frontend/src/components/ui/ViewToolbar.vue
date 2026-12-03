<script lang="ts" setup>
// Enforces consistent two-row toolbar muscle memory: Search + primary actions on Row 1,
// filter pills anchored consistently below on Row 2.
</script>

<template>
  <div class="shrink-0 flex flex-col gap-2.5">
    <div class="flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2 min-w-0 flex-1">
        <slot name="search" />
      </div>
      <div v-if="$slots.actions" class="flex flex-wrap items-center gap-2 text-xs">
        <slot name="actions" />
      </div>
    </div>

    <div v-if="$slots.filters" class="flex flex-wrap items-center justify-between gap-2">
      <slot name="filters" />
    </div>
  </div>
</template>
