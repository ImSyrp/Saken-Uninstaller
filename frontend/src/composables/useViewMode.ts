import { computed, ref, watch } from 'vue'

export type ViewMode = 'details' | 'list' | 'icons'

export function normalizeViewMode(raw: string): ViewMode {
  if (raw === 'list' || raw === 'icons') return raw
  return 'details'
}

export function useViewMode(getDefaultMode: () => string) {
  const viewMode = ref<ViewMode>(normalizeViewMode(getDefaultMode()))

  watch(getDefaultMode, (nextMode) => {
    viewMode.value = normalizeViewMode(nextMode)
  })

  const isDefaultViewMode = computed(() => viewMode.value === normalizeViewMode(getDefaultMode()))

  return {
    viewMode,
    isDefaultViewMode,
  }
}
