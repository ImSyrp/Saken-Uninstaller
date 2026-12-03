<script lang="ts" setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { isTopModal, pushModal, removeModal } from '../../utils/modalStack'

const props = withDefaults(
  defineProps<{
    open: boolean
    maxWidth?: 'sm' | 'md' | 'lg' | 'xl' | '2xl' | '3xl' | '4xl'
    fixedHeight?: boolean
    panelClass?: string
    padded?: boolean
    closeOnBackdrop?: boolean
    closeOnEscape?: boolean
  }>(),
  {
    maxWidth: 'md',
    fixedHeight: false,
    panelClass: '',
    padded: true,
    closeOnBackdrop: false,
    closeOnEscape: true,
  }
)

const emit = defineEmits<{
  close: []
}>()

const WIDTH_CLASSES: Record<'sm' | 'md' | 'lg' | 'xl' | '2xl' | '3xl' | '4xl', string> = {
  sm: 'max-w-sm',
  md: 'max-w-md',
  lg: 'max-w-lg',
  xl: 'max-w-xl',
  '2xl': 'max-w-2xl',
  '3xl': 'max-w-3xl',
  '4xl': 'max-w-4xl',
}

const widthClass = computed(() => WIDTH_CLASSES[props.maxWidth])
const hasCustomHeight = computed(() => /\bh-/.test(props.panelClass))
const hasCustomMaxHeight = computed(() => props.fixedHeight || /\bmax-h-/.test(props.panelClass))
const hasCustomOverflow = computed(() => props.fixedHeight || /\boverflow-/.test(props.panelClass))
const panelRef = ref<HTMLElement | null>(null)
const modalId = Symbol('BaseModal')
let previousActiveElement: HTMLElement | null = null

function trapModalFocus(event: KeyboardEvent) {
  const panel = panelRef.value
  if (!panel) return
  const focusables = Array.from(
    panel.querySelectorAll<HTMLElement>(
      'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
    )
  ).filter((el) => el.offsetParent !== null)

  if (focusables.length === 0) {
    event.preventDefault()
    panel.focus({ preventScroll: true })
    return
  }

  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  const active = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const insidePanel = Boolean(active && panel.contains(active))

  if (event.shiftKey) {
    if (!insidePanel || active === first || active === panel) {
      event.preventDefault()
      last.focus({ preventScroll: true })
    }
    return
  }

  if (!insidePanel || active === last) {
    event.preventDefault()
    first.focus({ preventScroll: true })
  }
}

function handleKeyDown(event: KeyboardEvent) {
  if (!props.open || !isTopModal(modalId)) return
  if (event.key === 'Tab') {
    trapModalFocus(event)
    return
  }
  if (event.key !== 'Escape') return
  event.preventDefault()
  event.stopPropagation()
  event.stopImmediatePropagation()
  if (props.closeOnEscape) {
    emit('close')
  }
}

watch(
  () => props.open,
  async (isOpen) => {
    if (isOpen) {
      pushModal(modalId)
      previousActiveElement = document.activeElement instanceof HTMLElement ? document.activeElement : null
      window.addEventListener('keydown', handleKeyDown, false)
      await nextTick()
      const focusTarget = panelRef.value?.querySelector<HTMLElement>('[autofocus]') ?? panelRef.value
      focusTarget?.focus({ preventScroll: true })
    } else {
      removeModal(modalId)
      window.removeEventListener('keydown', handleKeyDown, false)
      if (previousActiveElement && previousActiveElement.isConnected) {
        previousActiveElement.focus({ preventScroll: true })
      }
      previousActiveElement = null
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  removeModal(modalId)
  window.removeEventListener('keydown', handleKeyDown, false)
})
</script>

<template>
  <Transition name="sk-modal">
    <div
      v-if="open"
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
      @click.self="closeOnBackdrop && emit('close')"
    >
      <div
        ref="panelRef"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
        class="sk-modal-panel w-full rounded-lg border border-border bg-surface flex flex-col shadow-xl outline-none"
        :class="[
          widthClass,
          padded ? 'p-5 gap-4' : '',
          fixedHeight && !hasCustomHeight ? 'h-[610px] max-h-[85vh] overflow-hidden shadow-2xl' : '',
          hasCustomMaxHeight ? '' : 'max-h-[90vh]',
          hasCustomOverflow ? '' : 'overflow-y-auto overscroll-contain',
          panelClass,
        ]"
      >
        <slot />
      </div>
    </div>
  </Transition>
</template>
