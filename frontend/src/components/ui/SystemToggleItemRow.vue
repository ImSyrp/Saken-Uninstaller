<script lang="ts" setup>
import { FolderOpen, KeyRound, Lock, Trash2 } from 'lucide-vue-next'
import type { Locale } from '../../i18n'
import SakenSwitch from './SakenSwitch.vue'
import SignatureBadge from './SignatureBadge.vue'

export interface ToggleItemBadge {
  label: string
  tone?: 'neutral' | 'emerald' | 'amber' | 'danger' | 'accent'
}

withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    path?: string
    badges?: ToggleItemBadge[]
    signatureStatus?: string
    signatureSigner?: string
    enabled: boolean
    busy?: boolean
    protectedItem?: boolean
    orphaned?: boolean
    canReveal?: boolean
    canOpenRegistry?: boolean
    canRemove?: boolean
    locale: Locale
    toggleAriaLabel: string
    revealTitle?: string
    registryTitle?: string
    removeTitle?: string
    protectedBadge?: string
    orphanedBadge?: string
  }>(),
  {
    subtitle: '',
    path: '',
    badges: () => [],
    signatureStatus: '',
    signatureSigner: '',
    busy: false,
    protectedItem: false,
    orphaned: false,
    canReveal: false,
    canOpenRegistry: false,
    canRemove: true,
    revealTitle: '',
    registryTitle: '',
    removeTitle: '',
    protectedBadge: 'Protected',
    orphanedBadge: 'Orphaned',
  }
)

const emit = defineEmits<{
  toggle: []
  reveal: []
  openRegistry: []
  remove: []
  inspect: []
}>()

function badgeToneClass(tone: ToggleItemBadge['tone']): string {
  switch (tone) {
    case 'emerald':
      return 'border-emerald-500/35 bg-emerald-500/10 text-emerald-300'
    case 'amber':
      return 'border-amber-500/35 bg-amber-500/10 text-amber-300'
    case 'danger':
      return 'border-danger/35 bg-danger/10 text-danger-text'
    case 'accent':
      return 'border-accent/35 bg-accent/10 text-accent-text'
    default:
      return 'border-border bg-canvas text-zinc-400'
  }
}
</script>

<template>
  <article
    @mouseenter="emit('inspect')"
    class="rounded-lg border border-border bg-surface hover:bg-surfaceHover/60 px-3.5 py-2.5 flex items-center justify-between gap-3 transition-colors"
  >
    <div class="min-w-0 flex-1 flex flex-col gap-1">
      <div class="flex flex-wrap items-center gap-1.5 min-w-0">
        <span class="text-xs font-semibold text-zinc-100 truncate">{{ title }}</span>
        <span
          v-if="orphaned"
          class="text-badge px-1.5 py-0.5 rounded-full border border-amber-500/35 bg-amber-500/10 text-amber-300 shrink-0"
        >
          {{ orphanedBadge }}
        </span>
        <span
          v-if="protectedItem"
          class="inline-flex items-center gap-1 text-badge px-1.5 py-0.5 rounded-full border border-borderStrong bg-canvas text-zinc-400 shrink-0"
        >
          <Lock class="w-2.5 h-2.5" />
          <span>{{ protectedBadge }}</span>
        </span>
        <span
          v-for="(badge, idx) in badges"
          :key="idx"
          class="font-mono text-badge px-1.5 py-0.5 rounded border shrink-0"
          :class="badgeToneClass(badge.tone)"
        >
          {{ badge.label }}
        </span>
        <SignatureBadge
          v-if="signatureStatus"
          :status="signatureStatus"
          :signer="signatureSigner"
          :compact="true"
          :locale="locale"
        />
      </div>

      <div v-if="subtitle" class="text-micro text-zinc-400 truncate" :title="subtitle">{{ subtitle }}</div>
      <div v-if="path" class="font-mono text-micro text-zinc-500 truncate" :title="path">{{ path }}</div>
    </div>

    <div class="flex items-center gap-1.5 shrink-0">
      <button
        v-if="canReveal"
        type="button"
        :title="revealTitle"
        :aria-label="revealTitle"
        @click.stop="emit('reveal')"
        class="p-1.5 rounded-md border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
      >
        <FolderOpen class="w-3.5 h-3.5" />
      </button>

      <button
        v-if="canOpenRegistry"
        type="button"
        :title="registryTitle"
        :aria-label="registryTitle"
        @click.stop="emit('openRegistry')"
        class="p-1.5 rounded-md border border-border bg-canvas text-zinc-400 hover:text-zinc-100 hover:bg-surfaceHover transition-colors"
      >
        <KeyRound class="w-3.5 h-3.5" />
      </button>

      <button
        v-if="canRemove && !protectedItem"
        type="button"
        :disabled="busy"
        :title="removeTitle"
        :aria-label="removeTitle"
        @click.stop="emit('remove')"
        class="p-1.5 rounded-md border border-border bg-canvas text-zinc-400 hover:border-danger/40 hover:bg-danger/10 hover:text-danger-text disabled:opacity-40 transition-colors"
      >
        <Trash2 class="w-3.5 h-3.5" />
      </button>

      <SakenSwitch
        :checked="enabled"
        :disabled="busy || protectedItem"
        :aria-label="toggleAriaLabel"
        class="ml-1"
        @toggle="emit('toggle')"
      />
    </div>
  </article>
</template>
