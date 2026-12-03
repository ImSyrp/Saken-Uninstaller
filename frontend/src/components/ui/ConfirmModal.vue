<script lang="ts" setup>
import { computed } from 'vue'
import { AlertTriangle, ShieldAlert } from 'lucide-vue-next'
import BaseModal from './BaseModal.vue'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    body?: string
    confirmLabel: string
    cancelLabel: string
    tone?: 'accent' | 'warning' | 'danger'
    icon?: 'alert' | 'shield'
    maxWidth?: 'md' | 'lg' | 'xl'
    busy?: boolean
    confirmDisabled?: boolean
  }>(),
  {
    body: '',
    tone: 'warning',
    icon: 'alert',
    maxWidth: 'md',
    busy: false,
    confirmDisabled: false,
  }
)

const emit = defineEmits<{
  cancel: []
  confirm: []
}>()

const ICON_TONE_CLASSES: Record<'accent' | 'warning' | 'danger', string> = {
  accent: 'text-accent-text',
  warning: 'text-warning-text',
  danger: 'text-danger-text',
}

const CONFIRM_BTN_CLASSES: Record<'accent' | 'warning' | 'danger', string> = {
  accent: 'bg-emerald-500 text-zinc-950 hover:bg-emerald-400',
  warning: 'bg-amber-500 text-zinc-950 hover:bg-amber-400',
  danger: 'bg-red-600 text-white hover:bg-red-500',
}

const iconToneClass = computed(() => ICON_TONE_CLASSES[props.tone])
const confirmBtnClass = computed(() => CONFIRM_BTN_CLASSES[props.tone])
</script>

<template>
  <BaseModal :open="open" :max-width="maxWidth" :close-on-escape="!busy" @close="emit('cancel')">
    <div class="flex items-start gap-2.5">
      <ShieldAlert v-if="icon === 'shield'" class="w-5 h-5 shrink-0 mt-0.5" :class="iconToneClass" />
      <AlertTriangle v-else class="w-5 h-5 shrink-0 mt-0.5" :class="iconToneClass" />
      <div>
        <h3 class="text-sm font-semibold text-zinc-100">{{ title }}</h3>
        <p v-if="body" class="text-xs text-zinc-400 mt-1 leading-relaxed">{{ body }}</p>
      </div>
    </div>

    <slot />

    <div class="flex justify-end gap-2">
      <button
        type="button"
        :disabled="busy"
        @click="emit('cancel')"
        class="px-3 py-1.5 rounded-md border border-border bg-canvas text-xs text-zinc-300 hover:bg-surfaceHover disabled:opacity-50"
      >
        {{ cancelLabel }}
      </button>
      <button
        type="button"
        :disabled="busy || confirmDisabled"
        @click="emit('confirm')"
        class="px-4 py-1.5 rounded-md text-xs font-semibold transition-colors disabled:opacity-50"
        :class="confirmBtnClass"
      >
        {{ confirmLabel }}
      </button>
    </div>
  </BaseModal>
</template>
