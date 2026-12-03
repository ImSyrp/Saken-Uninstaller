export interface EtaInput {
  elapsedMs: number
  totalEstimatedBytes: number
  freedBytes: number
  totalCount: number
  completedCount: number
  previousEtaSeconds: number | null
}

/**
 * Estimates remaining cleanup seconds using an EMA-smoothed progress ratio.
 */
export function computeSmoothedEtaSeconds(input: EtaInput): number | null {
  if (input.elapsedMs < 1500) {
    return null
  }
  let ratio = 0
  if (input.totalEstimatedBytes > 0 && input.freedBytes > 0) {
    ratio = Math.min(0.98, input.freedBytes / input.totalEstimatedBytes)
  } else if (input.totalCount > 0 && input.completedCount > 0) {
    ratio = Math.min(0.98, input.completedCount / input.totalCount)
  }
  if (ratio < 0.05) {
    return null
  }
  const rawRemaining = Math.min(3600, Math.max(1, (input.elapsedMs / 1000) * ((1 - ratio) / ratio)))
  if (input.previousEtaSeconds === null) {
    return Math.round(rawRemaining)
  }
  return Math.max(1, Math.round(input.previousEtaSeconds * 0.7 + rawRemaining * 0.3))
}
