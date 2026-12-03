import { onBeforeUnmount, onMounted, type Ref } from 'vue'
import { hasOpenModals } from '../utils/modalStack'

export function useSearchShortcut(inputRef: Ref<HTMLInputElement | null>): void {
  function handleKeyDown(event: KeyboardEvent) {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
      if (hasOpenModals() || document.querySelector('[role="dialog"]')) return
      if (!inputRef.value || inputRef.value.offsetParent === null) return
      event.preventDefault()
      inputRef.value.focus()
      inputRef.value.select()
    }
  }

  onMounted(() => {
    document.addEventListener('keydown', handleKeyDown)
  })

  onBeforeUnmount(() => {
    document.removeEventListener('keydown', handleKeyDown)
  })
}
