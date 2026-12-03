<script lang="ts">
import type { Component } from 'vue'

export interface SakenSelectOption<V extends string | number = string | number> {
  value: V
  label: string
  icon?: Component
  badge?: string
  muted?: boolean
}

let selectSeq = 0
</script>

<script lang="ts" setup generic="T extends string | number">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Check, ChevronDown } from 'lucide-vue-next'
import { isTopModal, pushModal, removeModal } from '../../utils/modalStack'

const props = withDefaults(
  defineProps<{
    modelValue: T
    options: ReadonlyArray<SakenSelectOption<T>>
    disabled?: boolean
    size?: 'sm' | 'md'
    surface?: 'surface' | 'canvas'
    prefix?: string
    icon?: Component
    mono?: boolean
    minMenuWidth?: number
    ariaLabel?: string
    title?: string
  }>(),
  {
    disabled: false,
    size: 'sm',
    surface: 'surface',
    prefix: '',
    mono: false,
    minMenuWidth: 0,
  }
)

const emit = defineEmits<{
  'update:modelValue': [value: T]
  change: [value: T]
}>()

const listboxId = `sk-select-${++selectSeq}`
const selectId = Symbol('SakenSelect')
const open = ref(false)
const highlightedIdx = ref(0)
const openUpward = ref(false)
const triggerRef = ref<HTMLButtonElement | null>(null)
const menuRef = ref<HTMLDivElement | null>(null)
const menuStyle = ref<Record<string, string>>({})

const selectedOption = computed(
  () => props.options.find((opt) => opt.value === props.modelValue) ?? props.options[0]
)

const leadingIcon = computed(() => selectedOption.value?.icon ?? props.icon)

const heightClass = computed(() => (props.size === 'md' ? 'h-9' : 'h-8'))
const surfaceClass = computed(() => (props.surface === 'canvas' ? 'bg-canvas' : 'bg-surface'))

function updatePosition() {
  const trigger = triggerRef.value
  if (!trigger) return
  const rect = trigger.getBoundingClientRect()
  const maxAllowedWidth = Math.max(120, window.innerWidth - 16)
  const desiredWidth = Math.min(Math.max(rect.width, props.minMenuWidth || 0), maxAllowedWidth)
  const left = Math.min(Math.max(8, rect.left), window.innerWidth - desiredWidth - 8)

  const estimatedHeight = Math.min(260, props.options.length * 36 + 10)
  const measuredHeight = menuRef.value ? menuRef.value.offsetHeight || estimatedHeight : estimatedHeight
  const spaceBelow = window.innerHeight - rect.bottom - 10
  const spaceAbove = rect.top - 10
  const flipUp = spaceBelow < measuredHeight && spaceAbove > spaceBelow
  openUpward.value = flipUp

  if (flipUp) {
    menuStyle.value = {
      left: `${Math.round(left)}px`,
      bottom: `${Math.round(window.innerHeight - rect.top + 5)}px`,
      width: `${Math.round(desiredWidth)}px`,
    }
  } else {
    menuStyle.value = {
      left: `${Math.round(left)}px`,
      top: `${Math.round(rect.bottom + 5)}px`,
      width: `${Math.round(desiredWidth)}px`,
    }
  }
}

function syncHighlightToValue() {
  const idx = props.options.findIndex((opt) => opt.value === props.modelValue)
  highlightedIdx.value = idx >= 0 ? idx : 0
}

function scrollHighlightedIntoView() {
  const menu = menuRef.value
  if (!menu) return
  const activeEl = menu.querySelector<HTMLElement>(`[data-opt-idx="${highlightedIdx.value}"]`)
  activeEl?.scrollIntoView({ block: 'nearest' })
}

async function openMenu() {
  if (props.disabled || props.options.length === 0 || open.value) return
  syncHighlightToValue()
  open.value = true
  updatePosition()
  await nextTick()
  updatePosition()
  scrollHighlightedIntoView()
}

function closeMenu(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  if (restoreFocus) {
    triggerRef.value?.focus({ preventScroll: true })
  }
}

function toggleMenu() {
  if (open.value) {
    closeMenu()
  } else {
    void openMenu()
  }
}

function selectOption(opt: SakenSelectOption<T>) {
  const changed = opt.value !== props.modelValue
  emit('update:modelValue', opt.value)
  if (changed) {
    emit('change', opt.value)
  }
  closeMenu(true)
}

function moveHighlight(delta: number) {
  if (props.options.length === 0) return
  const len = props.options.length
  highlightedIdx.value = (highlightedIdx.value + delta + len) % len
  scrollHighlightedIntoView()
}

function handleTriggerKeyDown(event: KeyboardEvent) {
  if (props.disabled) return
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    if (!open.value) {
      void openMenu()
    } else {
      moveHighlight(event.key === 'ArrowDown' ? 1 : -1)
    }
    return
  }
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    if (!open.value) {
      void openMenu()
    } else {
      const opt = props.options[highlightedIdx.value]
      if (opt) selectOption(opt)
    }
    return
  }
  if (event.key === 'Home' && open.value) {
    event.preventDefault()
    highlightedIdx.value = 0
    scrollHighlightedIntoView()
    return
  }
  if (event.key === 'End' && open.value) {
    event.preventDefault()
    highlightedIdx.value = Math.max(0, props.options.length - 1)
    scrollHighlightedIntoView()
    return
  }
  if (event.key === 'Tab' && open.value) {
    closeMenu()
    return
  }
  if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
    const ch = event.key.toLowerCase()
    const start = open.value ? highlightedIdx.value + 1 : 0
    const len = props.options.length
    for (let offset = 0; offset < len; offset++) {
      const idx = (start + offset) % len
      if (props.options[idx]?.label.toLowerCase().startsWith(ch)) {
        highlightedIdx.value = idx
        if (!open.value) {
          emit('update:modelValue', props.options[idx].value)
          emit('change', props.options[idx].value)
        } else {
          scrollHighlightedIntoView()
        }
        break
      }
    }
  }
}

function handleWindowKeyDown(event: KeyboardEvent) {
  if (!open.value || !isTopModal(selectId)) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    event.stopImmediatePropagation()
    closeMenu(true)
    return
  }
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    moveHighlight(event.key === 'ArrowDown' ? 1 : -1)
    return
  }
  if (event.key === 'Home') {
    event.preventDefault()
    highlightedIdx.value = 0
    scrollHighlightedIntoView()
    return
  }
  if (event.key === 'End') {
    event.preventDefault()
    highlightedIdx.value = Math.max(0, props.options.length - 1)
    scrollHighlightedIntoView()
    return
  }
  if (event.key === 'Enter') {
    const active = document.activeElement
    if (active === triggerRef.value) return
    event.preventDefault()
    const opt = props.options[highlightedIdx.value]
    if (opt) selectOption(opt)
  }
}

function handleDocMouseDown(event: MouseEvent) {
  if (!open.value) return
  const target = event.target as Node | null
  if (!target) return
  if (triggerRef.value?.contains(target) || menuRef.value?.contains(target)) return
  closeMenu()
}

function handleScrollOrResize(event: Event) {
  if (!open.value) return
  if (event.type === 'scroll' && menuRef.value && event.target instanceof Node && menuRef.value.contains(event.target)) {
    return
  }
  closeMenu()
}

function attachListeners() {
  pushModal(selectId)
  window.addEventListener('keydown', handleWindowKeyDown, true)
  document.addEventListener('mousedown', handleDocMouseDown, true)
  window.addEventListener('resize', handleScrollOrResize)
  window.addEventListener('scroll', handleScrollOrResize, true)
}

function detachListeners() {
  removeModal(selectId)
  window.removeEventListener('keydown', handleWindowKeyDown, true)
  document.removeEventListener('mousedown', handleDocMouseDown, true)
  window.removeEventListener('resize', handleScrollOrResize)
  window.removeEventListener('scroll', handleScrollOrResize, true)
}

watch(open, (isOpen) => {
  if (isOpen) {
    attachListeners()
  } else {
    detachListeners()
  }
})

watch(
  () => props.disabled,
  (isDisabled) => {
    if (isDisabled && open.value) {
      closeMenu()
    }
  }
)

onBeforeUnmount(() => {
  detachListeners()
})
</script>

<template>
  <button
    ref="triggerRef"
    type="button"
    role="combobox"
    aria-haspopup="listbox"
    :aria-expanded="open"
    :aria-controls="listboxId"
    :aria-label="ariaLabel || title || selectedOption?.label"
    :title="title"
    :disabled="disabled"
    @click="toggleMenu"
    @keydown="handleTriggerKeyDown"
    class="w-full inline-flex items-center justify-between gap-2 px-2.5 rounded-md border text-xs transition-colors cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
    :class="[
      heightClass,
      surfaceClass,
      open
        ? 'border-accent/65 ring-2 ring-accent/20'
        : 'border-border hover:border-borderStrong hover:bg-surfaceHover',
    ]"
  >
    <span class="min-w-0 flex items-center gap-1.5 flex-1 text-left">
      <component
        :is="leadingIcon"
        v-if="leadingIcon"
        class="w-3.5 h-3.5 shrink-0 transition-colors"
        :class="open ? 'text-accent-text' : 'text-zinc-400'"
      />
      <span v-if="prefix" class="text-zinc-500 shrink-0">{{ prefix }}</span>
      <span
        class="truncate font-medium"
        :class="[
          mono ? 'font-mono tabular-nums' : '',
          selectedOption?.muted ? 'text-zinc-400' : 'text-zinc-100',
        ]"
      >
        {{ selectedOption?.label ?? '' }}
      </span>
      <span
        v-if="selectedOption?.badge"
        class="font-mono text-badge px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-400 shrink-0"
      >
        {{ selectedOption.badge }}
      </span>
    </span>

    <ChevronDown
      class="w-3.5 h-3.5 shrink-0 transition-transform duration-150"
      :class="open ? 'rotate-180 text-accent-text' : 'text-zinc-400'"
    />
  </button>

  <Teleport to="body">
    <Transition name="sk-select">
      <div
        v-if="open"
        :id="listboxId"
        ref="menuRef"
        data-saken-select-menu
        role="listbox"
        :style="menuStyle"
        :class="{ 'sk-select-up': openUpward }"
        class="fixed z-[90] max-h-[260px] overflow-y-auto sk-table-scroll rounded-lg border border-borderStrong/80 bg-surface p-1 shadow-xl shadow-black/20 dark:shadow-black/60"
      >
        <button
          v-for="(opt, idx) in options"
          :key="String(opt.value)"
          :data-opt-idx="idx"
          type="button"
          role="option"
          :aria-selected="opt.value === modelValue"
          @mouseenter="highlightedIdx = idx"
          @click="selectOption(opt)"
          class="w-full px-2.5 py-2 rounded-md text-left text-xs flex items-center justify-between gap-2.5 transition-colors cursor-pointer"
          :class="
            opt.value === modelValue
              ? 'bg-accent/10 text-zinc-100 font-medium'
              : highlightedIdx === idx
                ? 'bg-surfaceHover text-zinc-100'
                : opt.muted
                  ? 'text-zinc-400'
                  : 'text-zinc-300'
          "
        >
          <span class="min-w-0 flex items-center gap-2 flex-1">
            <component
              :is="opt.icon"
              v-if="opt.icon"
              class="w-3.5 h-3.5 shrink-0"
              :class="opt.value === modelValue ? 'text-accent-text' : 'text-zinc-400'"
            />
            <span class="truncate" :class="{ 'font-mono tabular-nums': mono }">{{ opt.label }}</span>
          </span>

          <span class="flex items-center gap-1.5 shrink-0">
            <span
              v-if="opt.badge"
              class="font-mono text-badge px-1.5 py-0.2 rounded border border-border bg-canvas text-zinc-400"
            >
              {{ opt.badge }}
            </span>
            <Check
              v-if="opt.value === modelValue"
              class="w-3.5 h-3.5 text-accent-text shrink-0"
            />
          </span>
        </button>
      </div>
    </Transition>
  </Teleport>
</template>
