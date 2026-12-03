import { onBeforeUnmount, ref } from 'vue'

export function useToast(durationMs = 2500) {
  const toastMessage = ref('')
  let toastTimer: ReturnType<typeof setTimeout> | null = null

  function clearToastTimer() {
    if (toastTimer) {
      clearTimeout(toastTimer)
      toastTimer = null
    }
  }

  function showToast(msg: string) {
    toastMessage.value = msg
    clearToastTimer()
    toastTimer = setTimeout(() => {
      toastMessage.value = ''
      toastTimer = null
    }, durationMs)
  }

  function clearToast() {
    clearToastTimer()
    toastMessage.value = ''
  }

  onBeforeUnmount(() => {
    clearToastTimer()
  })

  return {
    toastMessage,
    showToast,
    clearToast,
  }
}
