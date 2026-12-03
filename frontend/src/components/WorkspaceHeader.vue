<script lang="ts" setup>
defineProps<{
  title: string
  count?: number | null
  subtitle?: string
  meta?: string
}>()
</script>

<template>
  <header class="shrink-0 min-h-[48px] flex flex-wrap items-center justify-between gap-4">
    <div class="min-w-0 flex-1">
      <div class="flex flex-wrap items-center gap-2.5 min-h-[28px]">
        <h1 class="text-xl font-semibold tracking-tight text-zinc-100 leading-7">{{ title }}</h1>
        <span
          v-if="count !== null && count !== undefined"
          class="font-mono text-xs tabular-nums text-zinc-500"
        >
          {{ count }}
        </span>
        <span
          v-if="meta"
          class="font-mono text-micro tabular-nums leading-none px-1.5 py-1 rounded border border-border bg-surface text-zinc-400"
        >
          {{ meta }}
        </span>
      </div>
      <p v-if="subtitle" :title="subtitle" class="text-xs text-zinc-400 mt-0.5 leading-4 truncate">{{ subtitle }}</p>
    </div>

    <div v-if="$slots.actions" class="flex flex-wrap items-center gap-2 shrink-0">
      <slot name="actions" />
    </div>
  </header>
</template>
