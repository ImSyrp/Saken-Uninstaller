<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { SlidersHorizontal } from 'lucide-vue-next'
import { SaveSettings } from '../../../wailsjs/go/main/App'
import { system } from '../../../wailsjs/go/models'
import { getMessages, type Locale } from '../../i18n'
import { hasOpenModals } from '../../utils/modalStack'

const props = withDefaults(
  defineProps<{
    locale: Locale
    settings: system.AppSettings
    disabled?: boolean
  }>(),
  {
    disabled: false,
  }
)

const emit = defineEmits<{
  settingsUpdated: [settings: system.AppSettings]
  hoursChanged: []
  error: [message: string]
}>()

const t = computed(() => getMessages(props.locale))
const open = ref(false)
const saving = ref(false)
const menuRef = ref<HTMLElement | null>(null)

const effectiveIgnoreHours = computed(
  () => props.settings.junkIgnoreRecentHours ?? (props.settings.junkIgnoreRecent24h ? 24 : 0)
)
const deleteToBin = computed(() => Boolean(props.settings.junkDeleteToBin))
const hasCustomRules = computed(() => deleteToBin.value || effectiveIgnoreHours.value !== 24)

const ageRuleHint = computed(() => {
  const h = effectiveIgnoreHours.value
  const r = t.value.quickClean.rules
  if (h <= 0) return r.ageHintOff
  if (h === 24) return r.ageHintRecommended
  const label = h === 168 ? r.age7d : h === 48 ? r.age48h : `${h}h`
  return r.ageHintCustom.replace('{window}', label)
})

function handleDocClick(event: MouseEvent) {
  if (!open.value || !menuRef.value) return
  if (!menuRef.value.contains(event.target as Node)) {
    open.value = false
  }
}

function handleEscape(event: KeyboardEvent) {
  if (open.value && event.key === 'Escape' && !hasOpenModals()) {
    open.value = false
  }
}

async function updateRules(patch: { junkDeleteToBin?: boolean; junkIgnoreRecentHours?: number }) {
  if (saving.value || props.disabled) return
  const nextHours = patch.junkIgnoreRecentHours ?? effectiveIgnoreHours.value
  const nextBin = patch.junkDeleteToBin ?? deleteToBin.value
  const hoursChanged = nextHours !== effectiveIgnoreHours.value

  saving.value = true
  try {
    const payload = system.AppSettings.createFrom({
      ...props.settings,
      junkDeleteToBin: nextBin,
      junkIgnoreRecentHours: nextHours,
      junkIgnoreRecent24h: nextHours > 0,
    })
    await SaveSettings(payload)
    emit('settingsUpdated', payload)
    if (hoursChanged) {
      emit('hoursChanged')
    }
  } catch (err) {
    emit('error', err instanceof Error ? err.message : String(err))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleDocClick)
  document.addEventListener('keydown', handleEscape)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleDocClick)
  document.removeEventListener('keydown', handleEscape)
})
</script>

<template>
  <div ref="menuRef" class="relative">
    <button
      type="button"
      @click.stop="open = !open"
      class="inline-flex items-center gap-1.5 px-3 h-9 rounded-md border text-xs font-medium transition-colors"
      :class="
        open || hasCustomRules
          ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300'
          : 'border-border bg-surface text-zinc-300 hover:bg-surfaceHover hover:text-zinc-100'
      "
    >
      <SlidersHorizontal class="w-3.5 h-3.5 shrink-0" />
      <span>{{ t.quickClean.rules.btn }}</span>
      <span
        v-if="hasCustomRules"
        class="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0"
      />
    </button>

    <Transition name="sk-popover">
      <div
        v-if="open"
        class="absolute right-0 mt-1.5 w-80 rounded-lg border border-border bg-surface shadow-2xl p-3.5 z-30 flex flex-col gap-3.5"
        @click.stop
      >
        <div class="flex items-center justify-between gap-2 pb-2 border-b border-border">
          <span class="text-micro font-mono uppercase tracking-wider text-zinc-400">
            {{ t.quickClean.rules.title }}
          </span>
          <button
            v-if="hasCustomRules"
            type="button"
            :disabled="saving || disabled"
            @click="updateRules({ junkDeleteToBin: false, junkIgnoreRecentHours: 24 })"
            class="text-micro text-emerald-400 hover:text-emerald-300 disabled:opacity-40"
          >
            {{ t.quickClean.rules.resetBtn }}
          </button>
        </div>

        <!-- Deletion Mode -->
        <div class="flex flex-col gap-1.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-micro font-mono uppercase tracking-wider text-zinc-500">
              {{ t.quickClean.rules.deleteModeLabel }}
            </span>
            <span class="text-badge font-mono px-1.5 py-0.2 rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              {{ t.quickClean.rules.permanentOption }} · {{ t.quickClean.rules.recommendedTag }}
            </span>
          </div>
          <div class="grid grid-cols-2 p-0.5 rounded-md border border-border bg-canvas gap-0.5">
            <button
              type="button"
              :disabled="saving || disabled"
              @click="updateRules({ junkDeleteToBin: false })"
              class="px-2.5 py-1.5 rounded text-micro font-medium transition-colors text-center"
              :class="
                !deleteToBin
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              {{ t.quickClean.rules.permanentOption }}
            </button>
            <button
              type="button"
              :disabled="saving || disabled"
              @click="updateRules({ junkDeleteToBin: true })"
              class="px-2.5 py-1.5 rounded text-micro font-medium transition-colors text-center"
              :class="
                deleteToBin
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              {{ t.quickClean.rules.recycleOption }}
            </button>
          </div>
          <p class="text-micro text-zinc-400 leading-relaxed">
            {{ deleteToBin ? t.quickClean.rules.recycleHint : t.quickClean.rules.permanentHint }}
          </p>
        </div>

        <!-- Skip Recent Files Window -->
        <div class="flex flex-col gap-1.5 pt-2 border-t border-border">
          <div class="flex items-center justify-between gap-2">
            <span class="text-micro font-mono uppercase tracking-wider text-zinc-500">
              {{ t.quickClean.rules.ageLabel }}
            </span>
            <span class="text-badge font-mono px-1.5 py-0.2 rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              {{ t.quickClean.rules.age24h }} · {{ t.quickClean.rules.recommendedTag }}
            </span>
          </div>
          <div class="grid grid-cols-4 p-0.5 rounded-md border border-border bg-canvas gap-0.5">
            <button
              v-for="opt in [
                { hours: 0, label: t.quickClean.rules.ageOff },
                { hours: 24, label: t.quickClean.rules.age24h },
                { hours: 48, label: t.quickClean.rules.age48h },
                { hours: 168, label: t.quickClean.rules.age7d },
              ]"
              :key="opt.hours"
              type="button"
              :disabled="saving || disabled"
              @click="updateRules({ junkIgnoreRecentHours: opt.hours })"
              class="px-2 py-1.5 rounded text-micro font-medium transition-colors text-center"
              :class="
                effectiveIgnoreHours === opt.hours
                  ? 'bg-zinc-100 text-zinc-950 font-semibold'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
            >
              {{ opt.label }}
            </button>
          </div>
          <p class="text-micro text-zinc-400 leading-relaxed">
            {{ ageRuleHint }}
          </p>
        </div>
      </div>
    </Transition>
  </div>
</template>
