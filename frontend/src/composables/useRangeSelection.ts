import { onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import { computeRangeSelection } from '../utils/selection'

export function useRangeSelection() {
  const anchorId = ref<string | null>(null)

  function toggle(
    current: Set<string>,
    orderedIds: string[],
    targetId: string,
    shiftKey: boolean,
    isSelectable?: (id: string) => boolean
  ): Set<string> {
    const res = computeRangeSelection(
      current,
      orderedIds,
      targetId,
      anchorId.value,
      shiftKey,
      isSelectable
    )
    anchorId.value = res.anchorId
    return res.next
  }

  function resetAnchor() {
    anchorId.value = null
  }

  return {
    anchorId,
    toggle,
    resetAnchor,
  }
}

export function useEscapeClearSelection(
  rootRef: Ref<HTMLElement | null>,
  canClear: () => boolean,
  onClear: () => void
): void {
  function handleKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    if (!canClear()) return
    if (!rootRef.value || rootRef.value.offsetParent === null) return
    if (document.querySelector('[role="dialog"]')) return

    const active = document.activeElement as HTMLElement | null
    if (
      active &&
      (active.tagName === 'INPUT' ||
        active.tagName === 'TEXTAREA' ||
        active.tagName === 'SELECT' ||
        active.isContentEditable)
    ) {
      return
    }

    event.preventDefault()
    onClear()
  }

  onMounted(() => {
    document.addEventListener('keydown', handleKeyDown)
  })

  onBeforeUnmount(() => {
    document.removeEventListener('keydown', handleKeyDown)
  })
}
