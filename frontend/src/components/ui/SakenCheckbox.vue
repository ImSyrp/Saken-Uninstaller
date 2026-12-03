<script lang="ts" setup>
import { computed } from 'vue'
import { Check, Minus } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    checked: boolean
    indeterminate?: boolean
    disabled?: boolean
    size?: 'sm' | 'md'
    interactive?: boolean
    ariaLabel?: string
  }>(),
  {
    indeterminate: false,
    disabled: false,
    size: 'md',
    interactive: true,
  }
)

const emit = defineEmits<{
  toggle: [event: MouseEvent]
}>()

const active = computed(() => props.checked || props.indeterminate)

const boxSizeClass = computed(() =>
  props.size === 'sm' ? 'w-4 h-4 rounded' : 'w-[18px] h-[18px] rounded-[5px]'
)

const iconSizeClass = computed(() => (props.size === 'sm' ? 'w-3 h-3' : 'w-3.5 h-3.5'))
</script>

<template>
  <button
    v-if="interactive"
    type="button"
    role="checkbox"
    :aria-checked="indeterminate ? 'mixed' : checked"
    :aria-label="ariaLabel"
    :disabled="disabled"
    @click.stop="emit('toggle', $event)"
    class="-m-1.5 p-1.5 rounded-lg inline-flex items-center justify-center shrink-0 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed group/cb focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/50"
  >
    <span
      class="inline-flex items-center justify-center border-[1.5px] transition-all duration-150 group-active/cb:scale-90"
      :class="[
        boxSizeClass,
        active
          ? 'border-accent-solid bg-accent-solid text-accent-fg shadow-sm shadow-accent/25'
          : 'border-borderStrong bg-canvas group-hover/cb:border-accent/70 group-hover/cb:bg-accent/5 group-hover:border-accent/70 group-hover:bg-accent/5',
      ]"
    >
      <Minus
        v-if="indeterminate"
        :stroke-width="3"
        class="transition-all duration-150"
        :class="[iconSizeClass, active ? 'scale-100 opacity-100' : 'scale-50 opacity-0']"
      />
      <Check
        v-else
        :stroke-width="3"
        class="transition-all duration-150"
        :class="[iconSizeClass, active ? 'scale-100 opacity-100' : 'scale-50 opacity-0']"
      />
    </span>
  </button>

  <span
    v-else
    aria-hidden="true"
    class="inline-flex items-center justify-center shrink-0 border-[1.5px] transition-all duration-150 group-active:scale-90"
    :class="[
      boxSizeClass,
      active
        ? 'border-accent-solid bg-accent-solid text-accent-fg shadow-sm shadow-accent/25'
        : 'border-borderStrong bg-canvas group-hover:border-accent/70 group-hover:bg-accent/5',
    ]"
  >
    <Minus
      v-if="indeterminate"
      :stroke-width="3"
      class="transition-all duration-150"
      :class="[iconSizeClass, active ? 'scale-100 opacity-100' : 'scale-50 opacity-0']"
    />
    <Check
      v-else
      :stroke-width="3"
      class="transition-all duration-150"
      :class="[iconSizeClass, active ? 'scale-100 opacity-100' : 'scale-50 opacity-0']"
    />
  </span>
</template>
