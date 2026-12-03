<script lang="ts" setup>
import { computed } from 'vue'
import { ShieldAlert, ShieldCheck, ShieldOff, ShieldX } from 'lucide-vue-next'
import { getMessages, type Locale } from '../../i18n'

const props = withDefaults(
  defineProps<{
    status?: string
    signer?: string
    bundleFlag?: boolean
    bundleReason?: string
    compact?: boolean
    locale: Locale
  }>(),
  {
    status: '',
    signer: '',
    bundleFlag: false,
    bundleReason: '',
    compact: false,
  }
)

const t = computed(() => getMessages(props.locale))

const visible = computed(() => Boolean(props.bundleFlag || props.status))

const badgeState = computed(() => {
  if (props.bundleFlag) {
    return {
      icon: ShieldAlert,
      label: t.value.signature.bundleware,
      tooltip: props.bundleReason || t.value.signature.bundleware,
      iconClass: 'text-warning-text',
      pillClass: 'border-warning/35 bg-warning/10 text-warning-text',
    }
  }
  switch (props.status) {
    case 'signed': {
      const label = props.signer
        ? t.value.signature.signedBy.replace('{signer}', props.signer)
        : t.value.signature.signed
      const tooltip = props.signer
        ? t.value.signature.verifiedTooltip.replace('{signer}', props.signer)
        : t.value.signature.signed
      return {
        icon: ShieldCheck,
        label,
        tooltip,
        iconClass: 'text-accent-text',
        pillClass: 'border-accent/30 bg-accent/10 text-accent-text',
      }
    }
    case 'invalid':
      return {
        icon: ShieldX,
        label: props.signer
          ? `${t.value.signature.invalid} (${props.signer})`
          : t.value.signature.invalid,
        tooltip: t.value.signature.invalidTooltip,
        iconClass: 'text-danger-text',
        pillClass: 'border-danger/35 bg-danger/10 text-danger-text',
      }
    case 'unsigned':
      return {
        icon: ShieldOff,
        label: t.value.signature.unsigned,
        tooltip: t.value.signature.unsignedTooltip,
        iconClass: 'text-zinc-500',
        pillClass: 'border-border bg-canvas text-zinc-400',
      }
    default:
      return null
  }
})
</script>

<template>
  <template v-if="visible && badgeState">
    <span
      v-if="compact && bundleFlag"
      :title="badgeState.tooltip"
      class="inline-flex items-center gap-1 text-badge px-1.5 py-0.2 rounded-full border shrink-0 cursor-help"
      :class="badgeState.pillClass"
    >
      <component :is="badgeState.icon" class="w-3 h-3 shrink-0" />
      <span>{{ badgeState.label }}</span>
    </span>
    <span
      v-else-if="compact"
      :title="badgeState.tooltip"
      class="inline-flex items-center shrink-0 cursor-help"
      :class="badgeState.iconClass"
    >
      <component :is="badgeState.icon" class="w-3.5 h-3.5 shrink-0" />
    </span>
    <span
      v-else
      :title="badgeState.tooltip"
      class="inline-flex items-center gap-1 text-badge px-2 py-0.5 rounded-full border shrink-0"
      :class="badgeState.pillClass"
    >
      <component :is="badgeState.icon" class="w-3 h-3 shrink-0" />
      <span class="truncate max-w-[220px]">{{ badgeState.label }}</span>
    </span>
  </template>
</template>
