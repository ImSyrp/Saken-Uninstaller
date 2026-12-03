import { ref } from 'vue'
import { CreateRestorePoint, GetSessionRestorePointTime } from '../../wailsjs/go/main/App'
import { formatLocalHHMM } from '../utils/format'

export function useRestorePointSession() {
  const sessionRestorePointCreated = ref(false)
  const sessionRestorePointTime = ref('')

  async function refreshSessionRestorePoint(): Promise<void> {
    try {
      const recordedTime = await GetSessionRestorePointTime()
      if (recordedTime) {
        sessionRestorePointCreated.value = true
        sessionRestorePointTime.value = recordedTime
      }
    } catch {
      // ignore outside Wails runtime
    }
  }

  async function createSessionRestorePoint(description: string): Promise<void> {
    await CreateRestorePoint(description)
    const recordedTime = await GetSessionRestorePointTime().catch(() => '')
    sessionRestorePointCreated.value = true
    sessionRestorePointTime.value = recordedTime || formatLocalHHMM(new Date())
  }

  return {
    sessionRestorePointCreated,
    sessionRestorePointTime,
    refreshSessionRestorePoint,
    createSessionRestorePoint,
  }
}
