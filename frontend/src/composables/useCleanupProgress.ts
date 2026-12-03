import { onBeforeUnmount, onMounted, ref } from 'vue'
import { CancelOperation } from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import type { system } from '../../wailsjs/go/models'
import type { CleanupProgressRow } from '../components/ui/CleanupProgressModal.vue'
import { computeSmoothedEtaSeconds } from '../utils/eta'

export interface CleanupProgressPayload {
  operation?: string
  stage: 'cleaning' | 'category_done' | 'done' | 'cancelled'
  categoryId: string
  categoryName: string
  index: number
  total: number
  completedCount: number
  removedCount: number
  skippedCount: number
  failedCount: number
  freedBytes: number
  categoryRemoved: number
  categorySkipped: number
  categoryFailed: number
  categoryFreedBytes: number
  error?: string
}

export function useCleanupProgress(
  operation: string | (() => string),
  onBusyChange?: (active: boolean) => void
) {
  const open = ref(false)
  const running = ref(false)
  const cancelling = ref(false)
  const cancelled = ref(false)
  const rows = ref<CleanupProgressRow[]>([])
  const completedCount = ref(0)
  const totalCount = ref(0)
  const freedBytes = ref(0)
  const removedCount = ref(0)
  const skippedCount = ref(0)
  const backupPath = ref('')
  const errors = ref<string[]>([])
  const elapsedMs = ref(0)
  const etaSeconds = ref<number | null>(null)

  let stopListener: (() => void) | null = null
  let tickTimer: ReturnType<typeof setInterval> | null = null
  let startedAt = 0
  let totalEstimatedBytes = 0

  function resolveOperation(): string {
    return typeof operation === 'function' ? operation() : operation
  }

  function stopTicker() {
    if (tickTimer) {
      clearInterval(tickTimer)
      tickTimer = null
    }
  }

  function recomputeTimers() {
    if (!running.value || startedAt <= 0) return
    const elapsed = Math.max(0, Date.now() - startedAt)
    elapsedMs.value = elapsed
    etaSeconds.value = computeSmoothedEtaSeconds({
      elapsedMs: elapsed,
      totalEstimatedBytes,
      freedBytes: freedBytes.value,
      totalCount: totalCount.value,
      completedCount: completedCount.value,
      previousEtaSeconds: etaSeconds.value,
    })
  }

  function setBusy(active: boolean) {
    running.value = active
    onBusyChange?.(active)
  }

  function handleProgressEvent(ev: CleanupProgressPayload | null) {
    if (!ev || !open.value) return
    if (ev.operation && ev.operation !== resolveOperation()) return

    completedCount.value = ev.completedCount ?? completedCount.value
    if (ev.total > 0) {
      totalCount.value = ev.total
    }
    freedBytes.value = ev.freedBytes ?? freedBytes.value
    removedCount.value = ev.removedCount ?? removedCount.value
    skippedCount.value = ev.skippedCount ?? skippedCount.value
    recomputeTimers()

    if (ev.stage === 'cancelled') {
      cancelled.value = true
      rows.value = rows.value.map((row) =>
        row.status === 'pending' || row.status === 'cleaning'
          ? { ...row, status: 'cancelled' }
          : row
      )
      return
    }

    if (!ev.categoryId) return
    rows.value = rows.value.map((row) => {
      if (row.id !== ev.categoryId) return row
      if (ev.stage === 'cleaning') {
        return {
          ...row,
          status: 'cleaning',
          freedBytes: ev.categoryFreedBytes ?? row.freedBytes,
          removedCount: ev.categoryRemoved ?? row.removedCount,
          skippedCount: ev.categorySkipped ?? row.skippedCount,
        }
      }
      if (ev.stage === 'category_done') {
        return {
          ...row,
          status: ev.error ? 'error' : 'done',
          freedBytes: ev.categoryFreedBytes ?? row.freedBytes,
          removedCount: ev.categoryRemoved ?? row.removedCount,
          skippedCount: ev.categorySkipped ?? row.skippedCount,
          error: ev.error || undefined,
        }
      }
      return row
    })
  }

  function start(snapshot: CleanupProgressRow[]) {
    stopTicker()
    startedAt = Date.now()
    totalEstimatedBytes = snapshot.reduce((sum, item) => sum + (item.estimatedBytes || 0), 0)
    elapsedMs.value = 0
    etaSeconds.value = null
    rows.value = snapshot
    completedCount.value = 0
    totalCount.value = snapshot.length
    freedBytes.value = 0
    removedCount.value = 0
    skippedCount.value = 0
    backupPath.value = ''
    errors.value = []
    cancelled.value = false
    cancelling.value = false
    open.value = true
    setBusy(true)
    tickTimer = setInterval(recomputeTimers, 500)
  }

  function finish(result: system.CleanResult) {
    stopTicker()
    if (startedAt > 0) {
      elapsedMs.value = Math.max(0, Date.now() - startedAt)
    }
    etaSeconds.value = null
    freedBytes.value = result.freedBytes || 0
    removedCount.value = result.removedCount || 0
    skippedCount.value = result.skippedCount || 0
    backupPath.value = result.backupPath || ''
    errors.value = result.errors || []
    cancelled.value = Boolean(result.cancelled)

    if (result.cancelled) {
      rows.value = rows.value.map((row) =>
        row.status === 'pending' || row.status === 'cleaning'
          ? { ...row, status: 'cancelled' }
          : row
      )
    } else {
      completedCount.value = totalCount.value
      rows.value = rows.value.map((row) =>
        row.status === 'pending' || row.status === 'cleaning'
          ? { ...row, status: 'done' }
          : row
      )
    }

    cancelling.value = false
    setBusy(false)
  }

  function fail(message: string) {
    stopTicker()
    if (startedAt > 0) {
      elapsedMs.value = Math.max(0, Date.now() - startedAt)
    }
    etaSeconds.value = null
    errors.value = [...errors.value, message]
    rows.value = rows.value.map((row) =>
      row.status === 'cleaning' ? { ...row, status: 'error', error: message } : row
    )
    cancelling.value = false
    setBusy(false)
  }

  async function cancel() {
    if (!running.value || cancelling.value) return
    cancelling.value = true
    try {
      await CancelOperation(resolveOperation())
    } catch {
      // Allow UI to continue waiting for in-flight category completion.
    }
  }

  function close() {
    if (running.value) return
    open.value = false
  }

  onMounted(() => {
    stopListener = EventsOn('saken:cleanup-progress', (ev: CleanupProgressPayload | null) => {
      handleProgressEvent(ev)
    })
  })

  onBeforeUnmount(() => {
    stopTicker()
    stopListener?.()
  })

  return {
    open,
    running,
    cancelling,
    cancelled,
    rows,
    completedCount,
    totalCount,
    freedBytes,
    removedCount,
    skippedCount,
    backupPath,
    errors,
    elapsedMs,
    etaSeconds,
    start,
    finish,
    fail,
    cancel,
    close,
  }
}
